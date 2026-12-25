package browser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	stdhtml "html"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"

	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/localgit"
)

// ErrTooLarge marks a document over docs.MaxSize.
var ErrTooLarge = errors.New("document too large")

// LocalDocument reads a file:// URL whose extension names a document type
// with a converter and converts it without Chromium. A man:NAME or
// man:NAME(SECTION) URL reads the page man(1) finds. ok is false when the
// URL is neither; then Chromium loads it.
func LocalDocument(rawURL string) (*Page, bool, error) {
	return LocalDocumentWithOptions(context.Background(), rawURL, docs.Options{})
}

// LocalDocumentWithOptions also supplies cancellation and converter options.
func LocalDocumentWithOptions(ctx context.Context, rawURL string, opts docs.Options) (p *Page, ok bool, err error) {
	u, err := url.Parse(rawURL)
	if err == nil && strings.EqualFold(u.Scheme, "git") {
		p, err := loadGitPage(ctx, rawURL)
		return p, true, err
	}
	if err == nil && strings.EqualFold(u.Scheme, "man") {
		p, err := loadManPage(ctx, rawURL)
		return p, true, err
	}
	if err != nil || !strings.EqualFold(u.Scheme, "file") || u.Path == "" {
		return nil, false, nil
	}
	kind := docs.ByExtension(u.Path)
	sniff := docs.NeedsResponseBody(rawURL, "")
	if (kind == docs.HTML || !docs.Registered(kind)) && !sniff {
		return nil, false, nil
	}
	start := time.Now()
	u.Fragment = ""
	if kind == docs.PDF || kind == docs.EPUB {
		p, err := loadLocalDocument(ctx, kind, u, opts, start)
		return p, true, err
	}
	f, err := os.Open(filepath.FromSlash(u.Path))
	if err != nil {
		return nil, true, err
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.IsDir() {
		return nil, false, nil
	}
	body, err := readCapped(f, docs.MaxSize(kind))
	if err != nil {
		return nil, true, fmt.Errorf("%s: %w", u.Path, err)
	}
	kind = docs.DetectResponse(rawURL, "", body)
	if kind == docs.HTML || !docs.Registered(kind) {
		return nil, false, nil
	}
	p, err = convertPage(kind, body, u)
	if err != nil {
		return nil, true, err
	}
	p.Elapsed = time.Since(start)
	return p, true, nil
}

func loadGitPage(ctx context.Context, rawURL string) (*Page, error) {
	ref, ok := localgit.ParseURL(rawURL)
	if !ok {
		return nil, fmt.Errorf("invalid git URL")
	}
	dir := ref.Repo
	if dir == "" {
		var err error
		dir, err = os.Getwd()
		if err != nil {
			return nil, err
		}
	}
	repo, err := localgit.Open(ctx, dir)
	if err != nil {
		return nil, fmt.Errorf("not a git repository")
	}
	var body []byte
	title := ""
	meta := docs.Meta{CommitIndex: -1}
	kind := docs.Diff
	repoQuery := "?repo=" + url.QueryEscape(repo.Root)
	overview := ""
	var commitInfo *localgit.Commit
	switch ref.Kind {
	case "workdiff":
		body, err = repo.DiffWorktreePath(ctx, ref.Path)
		title = "Working changes"
		if ref.Path != "" {
			meta.Commits, meta.CommitIndex = fileNav(ctx, repo, ref.Path, "")
		}
	case "commit":
		commit, commitErr := repo.Commit(ctx, ref.A)
		if commitErr != nil {
			return nil, commitErr
		}
		commitInfo = &commit
		if ref.Path != "" {
			body, err = repo.DiffCommitPath(ctx, ref.A, ref.Path)
		} else {
			body, err = repo.DiffCommit(ctx, ref.A)
		}
		title = commitTitle(commit, 0, 0)
		if ref.Range != "" {
			parts := strings.SplitN(ref.Range, "..", 2)
			if len(parts) == 2 {
				if commits, e := repo.Commits(ctx, parts[0], parts[1]); e == nil {
					for i, c := range commits {
						meta.Commits = append(meta.Commits, docs.CommitNav{URL: "git:" + c.SHA + "?repo=" + url.QueryEscape(repo.Root) + "&range=" + url.QueryEscape(ref.Range), Label: c.SHA[:min(12, len(c.SHA))]})
						if c.SHA == ref.A {
							meta.CommitIndex = i
						}
					}
				}
			}
		}
		if ref.Path != "" && ref.Range == "" {
			meta.Commits, meta.CommitIndex = fileNav(ctx, repo, ref.Path, commit.SHA)
		}
		if meta.CommitIndex >= 0 {
			title = commitTitle(commit, meta.CommitIndex+1, len(meta.Commits))
		}
	case "range":
		var commits []localgit.Commit
		commits, err = repo.Commits(ctx, ref.A, ref.B)
		if err == nil {
			var b, patches strings.Builder
			b.WriteString("# " + ref.A + ".." + ref.B + "\n\n")
			for _, c := range commits {
				commitURL := "git:" + c.SHA + repoQuery + "&range=" + url.QueryEscape(ref.A+".."+ref.B)
				meta.Commits = append(meta.Commits, docs.CommitNav{URL: commitURL, Label: c.SHA[:min(12, len(c.SHA))]})
				fmt.Fprintf(&b, "- [%s](%s) %s — %s\n", c.SHA[:min(12, len(c.SHA))], commitURL, c.Subject, c.Author)
			}
			for _, c := range commits {
				patch, e := repo.DiffCommit(ctx, c.SHA)
				if e != nil {
					err = e
					break
				}
				patches.Write(patch)
			}
			overview, body = b.String(), []byte(patches.String())
		}
		title = "Range " + ref.A + ".." + ref.B
	case "triple":
		body, err = repo.DiffTriple(ctx, ref.A, ref.B)
		title = "Diff " + ref.A + "..." + ref.B
	case "log":
		kind = docs.Markdown
		var commits []localgit.Commit
		if ref.Rev == "" {
			commits, err = repo.FileHistory(ctx, ref.Path)
		} else {
			commits, err = repo.FileHistoryAt(ctx, ref.Rev, ref.Path)
		}
		var b strings.Builder
		fmt.Fprintf(&b, "# History: %s\n\n", ref.Path)
		for _, c := range commits {
			fmt.Fprintf(&b, "- [%s](git:%s?path=%s&repo=%s) %s — %s (%s)\n", c.SHA[:min(12, len(c.SHA))], c.SHA, url.QueryEscape(ref.Path), url.QueryEscape(repo.Root), c.Subject, c.Author, c.Date.Format("2006-01-02"))
		}
		body = []byte(b.String())
		title = "History: " + ref.Path
	case "range-diff":
		kind = docs.Markdown
		var entries []localgit.RangeDiffEntry
		entries, err = repo.RangeDiff(ctx, ref.A, ref.B)
		var b strings.Builder
		b.WriteString("# Range diff\n\n")
		for _, e := range entries {
			fmt.Fprintf(&b, "## %s: %s\n\n%s\n", e.Status, e.Subject, e.Interdiff)
		}
		body = []byte(b.String())
		title = "Range diff"
	default:
		err = fmt.Errorf("unsupported git URL")
	}
	if err != nil {
		return nil, err
	}
	u, _ := url.Parse(rawURL)
	html, info, err := docs.Load(kind, body, u)
	if err != nil {
		return nil, err
	}
	info.Meta.Title, info.Meta.Commits, info.Meta.CommitIndex = title, meta.Commits, meta.CommitIndex
	if commitInfo != nil {
		info.Meta.TitleInBody = true
		header := fmt.Sprintf("<h1>%s</h1><p>%s · %s</p><pre>%s</pre>", stdhtml.EscapeString(title), stdhtml.EscapeString(commitInfo.Author), commitInfo.Date.Format("2006-01-02"), stdhtml.EscapeString(commitInfo.Message))
		if i := strings.Index(html, "<article>"); i >= 0 {
			i += len("<article>")
			html = html[:i] + header + html[i:]
		}
	}
	if overview != "" {
		summary, _, _ := docs.Convert(docs.Markdown, []byte(overview), u)
		html = summary + html
	}
	return &Page{URL: rawURL, Title: title, HTML: html, Doc: info, Settled: true}, nil
}

// fileNav lists a file's commits oldest first for J and K, followed by the
// working tree changes when the file has any. current is the SHA on screen;
// empty means the working tree changes. The index is -1 when current is not
// in the list.
func fileNav(ctx context.Context, repo *localgit.Repo, path, current string) ([]docs.CommitNav, int) {
	commits, err := repo.FileHistory(ctx, path)
	if err != nil {
		return nil, -1
	}
	root := url.QueryEscape(repo.Root)
	var nav []docs.CommitNav
	index := -1
	for i := len(commits) - 1; i >= 0; i-- {
		c := commits[i]
		if current != "" && c.SHA == current {
			index = len(nav)
		}
		nav = append(nav, docs.CommitNav{URL: "git:" + c.SHA + "?path=" + url.QueryEscape(path) + "&repo=" + root, Label: c.SHA[:min(12, len(c.SHA))]})
	}
	if changed, e := repo.WorkDiff(ctx, path); e == nil && len(changed) > 0 {
		if current == "" {
			index = len(nav)
		}
		nav = append(nav, docs.CommitNav{URL: "git:diff/" + url.PathEscape(path) + "?repo=" + root, Label: "working changes"})
	}
	if len(nav) == 0 {
		return nil, -1
	}
	return nav, index
}

func commitTitle(c localgit.Commit, index, total int) string {
	short := c.SHA[:min(7, len(c.SHA))]
	label := short + " · " + c.Subject
	if index > 0 && total > 0 {
		return fmt.Sprintf("Commit %d/%d · %s", index, total, label)
	}
	return "Commit " + label
}

// loadManPage finds and formats the page a man: URL names. The page keeps
// the man: URL, so history and links show "man:ls(1)", not a file path.
func loadManPage(ctx context.Context, rawURL string) (*Page, error) {
	start := time.Now()
	name, section, ok := docs.ParseManURL(rawURL)
	if !ok {
		return nil, fmt.Errorf("bad man page URL %q (use man:NAME or man:NAME(SECTION))", rawURL)
	}
	path, body, builtIn, err := docs.FindManPageOrBuiltin(ctx, name, section)
	if err != nil {
		return nil, err
	}
	if !builtIn {
		f, e := os.Open(path)
		if e != nil {
			return nil, e
		}
		defer f.Close()
		body, err = readCapped(f, docs.MaxSize(docs.Man))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}

	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	u.Fragment = ""
	p, err := convertPage(docs.Man, body, u)
	if err != nil {
		return nil, err
	}
	if p.Title == "" {
		p.Title = name
		if section != "" {
			p.Title += "(" + section + ")"
		}
	}
	if builtIn {
		p.Title += " · built-in copy"
	}
	p.Elapsed = time.Since(start)
	return p, nil
}

func readCapped(r io.Reader, max int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > max {
		return nil, fmt.Errorf("%w (over %d MiB)", ErrTooLarge, max>>20)
	}
	return body, nil
}

// convertPage converts a document body into a Page for the reader.
func convertPage(kind docs.Kind, body []byte, u *url.URL) (*Page, error) {
	if kind == docs.Image {
		return imagePage(body, u, "")
	}
	html, info, err := docs.Load(kind, body, u)
	if err != nil {
		return nil, fmt.Errorf("convert %s: %w", kind, err)
	}
	return &Page{URL: u.String(), Title: info.Meta.Title, HTML: html, Doc: info, Settled: true}, nil
}

// mainResponse is the last main-frame document response of a navigation.
type mainResponse struct {
	id      network.RequestID
	url     string
	mime    string
	status  int
	headers map[string]string
}

func safeHeaders(src network.Headers) map[string]string {
	out := make(map[string]string)
	for k, v := range src {
		key := strings.ToLower(k)
		if key == "set-cookie" || key == "set-cookie2" || key == "authorization" || key == "proxy-authorization" {
			continue
		}
		out[k] = fmt.Sprint(v)
	}
	return out
}

func (b *Browser) captureServedSource(ctx context.Context, p *Page) {
	r := b.nav.response()
	if r.id == "" {
		return
	}
	p.HTTPStatus, p.ResponseHeaders = r.status, r.headers
	for k, v := range r.headers {
		if strings.EqualFold(k, "Cache-Control") {
			for _, directive := range strings.Split(fmt.Sprint(v), ",") {
				if strings.EqualFold(strings.TrimSpace(strings.SplitN(directive, "=", 2)[0]), "no-store") {
					p.CacheExcluded = true
				}
			}
		}
	}
	if r.status == 304 || docs.Detect(r.url, r.mime) == docs.Image {
		return
	}
	c, cancel := context.WithTimeout(b.tab, 5*time.Second)
	stop := context.AfterFunc(ctx, cancel)
	defer func() { stop(); cancel() }()
	res, err := chromedp.Call(c, network.GetResponseBody, network.GetResponseBodyParams{RequestID: r.id})
	if err == nil {
		body := res.Body
		if len(body) > 2<<20 {
			p.ServedTruncated = true
			body = body[:2<<20]
		}
		p.ServedSource = string(body)
		p.ServedCaptured = true
	}
}

func (n *navState) setResponse(r mainResponse) {
	n.mu.Lock()
	n.resp = r
	n.mu.Unlock()
}

func (n *navState) response() mainResponse {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.resp
}

// convertDocument replaces a captured page with its converted document
// when the main response is Markdown, Org or another registered type
// (by MIME type, or by extension for text/plain). The body comes from
// Network.getResponseBody, so cookies, the profile and basic auth applied
// to the request. Headless Chromium shows text/* responses as a <pre>
// document; when the body is no longer available that text is used.
func (b *Browser) convertDocument(ctx context.Context, p *Page) (*Page, error) {
	resp := b.nav.response()
	if resp.id == "" {
		return p, nil
	}
	kind := docs.Detect(firstNonEmpty(resp.url, p.URL), resp.mime)
	inspect := docs.NeedsResponseBody(firstNonEmpty(resp.url, p.URL), resp.mime)
	if (kind == docs.HTML || !docs.Registered(kind)) && !inspect {
		return p, nil
	}
	bctx, cancel := context.WithTimeout(b.tab, 10*time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	res, err := chromedp.Call(bctx, network.GetResponseBody, network.GetResponseBodyParams{RequestID: resp.id})
	body := res.Body
	if (err != nil || len(body) == 0) && kind != docs.PDF && kind != docs.EPUB {
		text, terr := chromedp.Run(bctx, chromedp.Evaluate[string](`(() => { const pre = document.querySelector("body > pre"); return pre ? pre.textContent : (document.body ? document.body.innerText : "") })()`))
		if terr == nil {
			body, err = []byte(text), nil
		}
	}
	if cerr := ctx.Err(); cerr != nil {
		return nil, cerr
	}
	if err != nil {
		return nil, fmt.Errorf("read %s body: %w", kind, err)
	}
	kind = docs.DetectResponse(firstNonEmpty(resp.url, p.URL), resp.mime, body)
	if kind == docs.HTML || !docs.Registered(kind) {
		return p, nil
	}
	if kind == docs.Feed {
		conv, _, err := convertFeedResponse(firstNonEmpty(resp.url, p.URL), resp.mime, body)
		if err != nil {
			return nil, err
		}
		conv.URL, conv.Elapsed, conv.HTTPStatus, conv.Settled = p.URL, p.Elapsed, p.HTTPStatus, p.Settled
		conv.FetchedAt, conv.CacheExcluded = p.FetchedAt, p.CacheExcluded
		copyServed(conv, p, body)
		return conv, nil
	}
	if int64(len(body)) > docs.MaxSize(kind) {
		return nil, fmt.Errorf("%w (over %d MiB)", ErrTooLarge, docs.MaxSize(kind)>>20)
	}
	u, err := url.Parse(p.URL)
	if err != nil {
		return nil, err
	}
	var conv *Page
	if kind == docs.Image {
		conv, err = imagePage(body, u, resp.mime)
	} else if kind == docs.PDF || kind == docs.EPUB {
		conv, err = convertStream(ctx, kind, u, bytes.NewReader(body), b.docOptions(), time.Now(), p.HTTPStatus)
	} else {
		conv, err = convertPage(kind, body, u)
	}
	if err != nil {
		return nil, err
	}
	conv.URL, conv.Elapsed, conv.HTTPStatus, conv.Settled = p.URL, p.Elapsed, p.HTTPStatus, p.Settled
	conv.FetchedAt, conv.CacheExcluded = p.FetchedAt, p.CacheExcluded
	conv.ServedSource, conv.ServedCaptured, conv.ServedTruncated, conv.ResponseHeaders = p.ServedSource, p.ServedCaptured, p.ServedTruncated, p.ResponseHeaders
	return conv, nil
}

func convertFeedResponse(rawURL, mimeType string, body []byte) (*Page, bool, error) {
	if docs.DetectResponse(rawURL, mimeType, body) != docs.Feed {
		return nil, false, nil
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, true, err
	}
	p, err := convertPage(docs.Feed, body, u)
	return p, true, err
}

// ConvertSource rebuilds the page for a Markdown, Org, source or man page
// document from its source text, as the disk cache stores it.
func ConvertSource(kind docs.Kind, source []byte, rawURL string) (*Page, error) {
	if !docs.HasSource(kind) {
		return nil, fmt.Errorf("cannot rebuild a %s document from source", kind)
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	return convertPage(kind, source, u)
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

// copyServed carries the served response onto a converted feed page. When
// Chrome gave no body for the main response, the feed body read for
// conversion is the served source.
func copyServed(conv, p *Page, body []byte) {
	conv.ServedSource, conv.ServedCaptured, conv.ServedTruncated, conv.ResponseHeaders = p.ServedSource, p.ServedCaptured, p.ServedTruncated, p.ResponseHeaders
	if conv.ServedCaptured {
		return
	}
	if len(body) > 2<<20 {
		conv.ServedTruncated = true
		body = body[:2<<20]
	}
	conv.ServedSource, conv.ServedCaptured = string(body), true
}

func imagePage(body []byte, u *url.URL, media string) (*Page, error) {
	html, meta, err := docs.ImageDocument(body, u, media)
	if err != nil {
		return nil, err
	}
	return &Page{URL: u.String(), Title: meta.Title, HTML: html, Doc: docs.Info{Kind: docs.Image, Meta: meta}, Settled: true, ServedSource: html, ServedCaptured: true}, nil
}
