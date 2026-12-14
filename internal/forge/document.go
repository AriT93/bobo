package forge

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"git.turetzky.org/bobo/bobo/internal/browser"
	diffdoc "git.turetzky.org/bobo/bobo/internal/diff"
	"git.turetzky.org/bobo/bobo/internal/docs"
	"git.turetzky.org/bobo/bobo/internal/localgit"
)

// Document loads and converts a forge URL. A supplied client seam keeps callers and tests independent of networking.
func Document(ctx context.Context, raw string, cfg Config, client Client) (*browser.Page, bool, error) {
	r, ok := ParseURL(raw)
	if !ok {
		return nil, false, nil
	}
	if r.Kind == KindFile {
		return nil, false, nil
	}
	if u, _ := url.Parse(raw); u != nil && u.Fragment == "bobo-web" {
		return nil, false, nil
	}
	if client == nil {
		var err error
		client, err = For(ctx, r.Host, cfg)
		if err != nil {
			return nil, true, err
		}
	}
	authenticated := Authenticated(client)
	start := time.Now()
	u, _ := url.Parse(raw)
	var body []byte
	prefix := ""
	meta := docs.Meta{CommitIndex: -1}
	var commits []Commit
	if r.Kind == KindPR || r.Number > 0 {
		pr, err := client.PR(ctx, r)
		if err != nil {
			return nil, true, err
		}
		commits, err = client.Commits(ctx, r)
		if err != nil {
			return nil, true, err
		}
		versions, err := client.Versions(ctx, r)
		if err != nil {
			return nil, true, err
		}
		if since := u.Query().Get("bobo-since"); since != "" {
			for _, v := range versions {
				if v.Before != since {
					continue
				}
				dir, _ := os.Getwd()
				if repo, openErr := localgit.Open(ctx, dir); openErr == nil && repo.HasCommit(ctx, pr.Base.SHA) && repo.HasCommit(ctx, v.Before) && repo.HasCommit(ctx, pr.Head.SHA) {
					entries, rangeErr := repo.RangeDiff(ctx, pr.Base.SHA+".."+v.Before, pr.Base.SHA+".."+pr.Head.SHA)
					if rangeErr == nil {
						page := localRangeDiffPage(raw, entries)
						page.CacheExcluded = authenticated
						return page, true, nil
					}
				}
			}
		}
		meta.Title = pr.Title
		pm := &docs.PRMeta{URL: client.WebURL(Ref{Host: r.Host, Owner: r.Owner, Repo: r.Repo, Kind: KindPR, Number: r.Number}), Title: pr.Title, State: pr.State, Author: pr.Author, Base: pr.Base.Ref, Head: pr.Head.Ref}
		root := strings.TrimSuffix(client.WebURL(Ref{Host: r.Host, Owner: r.Owner, Repo: r.Repo, Kind: KindPR, Number: r.Number}), "/")
		meta.OverviewURL = root
		for _, cm := range commits {
			cmURL := root + "/commits/" + cm.SHA
			label := cm.Short + " " + cm.Subject
			nav := docs.CommitNav{URL: cmURL, Label: label}
			meta.Commits = append(meta.Commits, nav)
			pm.Commits = append(pm.Commits, nav)
		}
		for i, v := range versions {
			before := v.Before
			if before == "" {
				continue
			}
			target := root + "/files/" + url.PathEscape(before) + "..HEAD"
			if strings.Contains(root, "/pulls/") {
				target = root + "/files?bobo-since=" + url.QueryEscape(before)
			}
			nav := docs.CommitNav{URL: target, Label: fmt.Sprintf("Since version %d (pushed %s)", i+2, dateText(v.Time))}
			meta.Versions = append(meta.Versions, nav)
			pm.Versions = append(pm.Versions, nav)
		}
		meta.PR = pm
		prefix = fmt.Sprintf("<h1>%s</h1><p>%s · %s · %s ← %s</p><p>Created %s · updated %s</p>", html.EscapeString(pr.Title), html.EscapeString(stateWord(pr.State, pr.Draft)), html.EscapeString(pr.Author), html.EscapeString(pr.Base.Ref), html.EscapeString(pr.Head.Ref), dateText(pr.Created), dateText(pr.Updated))
		if pr.Body != "" {
			if md, _, e := docs.Convert(docs.Markdown, []byte(sanitizePRMarkdown(pr.Body)), u); e == nil {
				prefix += markdownBody(md)
			}
		}
		switch r.Kind {
		case KindCommit:
			body, err = client.Diff(ctx, r)
		case KindPR:
			if r.Base != "" {
				body, err = client.DiffRange(ctx, r, r.Base, "HEAD")
			} else if q := u.Query().Get("bobo-since"); q != "" {
				body, err = client.DiffRange(ctx, r, q, "HEAD")
			} else {
				body, err = client.Diff(ctx, r)
			}
		default:
			body, err = client.Diff(ctx, r)
		}
		if err != nil {
			return nil, true, err
		}
		if r.Base != "" || u.Query().Get("bobo-since") != "" {
			prefix += "<p>Changes since this pushed version. A rebase can make this include changes from the base branch.</p>"
		}
		prefix += "<h2>Commits</h2><ul>"
		for i, cm := range commits {
			cmURL := root + "/commits/" + cm.SHA
			prefix += fmt.Sprintf("<li><a href=%q>%d. %s %s</a> — %s · %s</li>", html.EscapeString(cmURL), i+1, html.EscapeString(cm.Short), html.EscapeString(cm.Subject), html.EscapeString(cm.Author), dateText(cm.Date))
		}
		prefix += "</ul>"
		if len(versions) > 0 {
			prefix += "<h2>Versions</h2><ul>"
			for i, v := range versions {
				if i < len(meta.Versions) {
					prefix += fmt.Sprintf("<li>Version %d · pushed %s by %s · <a href=%q>changes since this version</a></li>", i+2, dateText(v.Time), html.EscapeString(v.Actor), html.EscapeString(meta.Versions[i].URL))
				}
			}
			prefix += "</ul>"
		}
		if r.Kind == KindPR {
			prefix += `<p><a href="` + html.EscapeString(root) + `/commits/` + firstSHA(commits) + `">Read commit by commit</a></p>`
		}
	} else {
		var e error
		body, e = client.Diff(ctx, r)
		if e != nil {
			return nil, true, e
		}
	}
	_, info, err := docs.Load(docs.Diff, body, u)
	if err != nil {
		return nil, true, err
	}
	if r.Kind == KindCommit && r.Path != "" && info.Diff != nil {
		var selected *diffdoc.File
		for i := range info.Diff.Files {
			f := &info.Diff.Files[i]
			if f.NewPath == r.Path || f.OldPath == r.Path {
				selected = f
				break
			}
		}
		if selected == nil {
			return nil, true, fmt.Errorf("commit %s does not change %s", r.SHA, r.Path)
		}
		filtered := *info.Diff
		filtered.Files = []diffdoc.File{*selected}
		info.Diff = &filtered
	}
	isPRCommit := r.Kind == KindCommit && r.Number > 0 && meta.PR != nil
	if isPRCommit {
		for i, c := range commits {
			if strings.EqualFold(c.SHA, r.SHA) || strings.HasPrefix(strings.ToLower(c.SHA), strings.ToLower(r.SHA)) {
				meta.CommitIndex = i
				meta.Title = fmt.Sprintf("Commit %d/%d · %s · %s", i+1, len(commits), c.Short, c.Subject)
				meta.TitleInBody = true
				prefix = fmt.Sprintf("<h1>%s</h1><p>%s · %s</p><pre>%s</pre>", html.EscapeString(meta.Title), html.EscapeString(c.Author), dateText(c.Date), html.EscapeString(c.Message))
				break
			}
		}
	}
	if r.Kind == KindPR {
		meta.Title = meta.PR.Title
		meta.TitleInBody = true
	} else if !isPRCommit || meta.CommitIndex < 0 {
		meta.Title = info.Meta.Title
	}
	info.Meta = meta
	info.Source = string(body)
	content, _, _ := docs.Convert(docs.Diff, body, u)
	if info.Diff != nil && r.Kind == KindCommit && r.Path != "" {
		content = "<!DOCTYPE html><html><head><meta charset=\"utf-8\"><title>" + html.EscapeString(info.Meta.Title) + "</title></head><body><article>\n" + info.Diff.HTML() + "</article></body></html>"
	}
	return &browser.Page{URL: raw, Title: meta.Title, HTML: prefix + markdownBody(content), Doc: info, Settled: true, Elapsed: time.Since(start), CacheExcluded: authenticated}, true, nil
}

func localRangeDiffPage(raw string, entries []localgit.RangeDiffEntry) *browser.Page {
	var b strings.Builder
	b.WriteString("# Changes since this PR version\n\n")
	for _, e := range entries {
		fmt.Fprintf(&b, "## %s: %s\n\n", e.Status, e.Subject)
		if e.Interdiff != "" {
			b.WriteString("```diff\n" + e.Interdiff + "```\n\n")
		}
	}
	u, _ := url.Parse(raw)
	htmlText, info, _ := docs.Load(docs.Markdown, []byte(b.String()), u)
	info.Meta.Title = "PR changes since version"
	return &browser.Page{URL: raw, Title: info.Meta.Title, HTML: htmlText, Doc: info, Settled: true}
}

func dateText(t time.Time) string {
	if t.IsZero() {
		return "date unknown"
	}
	delta := time.Since(t)
	future := delta < 0
	if future {
		delta = -delta
	}
	var rel string
	switch {
	case delta < time.Hour:
		n := max(1, int(delta.Minutes()))
		rel = relativeN(n, "minute", future)
	case delta < 24*time.Hour:
		rel = relativeN(int(delta.Hours()), "hour", future)
	case delta < 30*24*time.Hour:
		rel = relativeN(int(delta.Hours()/24), "day", future)
	case delta < 365*24*time.Hour:
		rel = relativeN(int(delta.Hours()/(24*30.4375)), "month", future)
	default:
		rel = relativeN(int(delta.Hours()/(24*365.2425)), "year", future)
	}
	return fmt.Sprintf("%s (%s)", rel, t.Format("2006-01-02"))
}

func relativeN(n int, unit string, future bool) string {
	if n < 1 {
		n = 1
	}
	if n != 1 {
		unit += "s"
	}
	if future {
		return fmt.Sprintf("in %d %s", n, unit)
	}
	return fmt.Sprintf("%d %s ago", n, unit)
}
func stateWord(s string, draft bool) string {
	if draft {
		return "draft"
	}
	switch strings.ToLower(s) {
	case "merged", "closed", "open":
		return strings.ToLower(s)
	}
	return s
}
func firstSHA(cs []Commit) string {
	if len(cs) == 0 {
		return ""
	}
	return cs[0].SHA
}

func markdownBody(s string) string {
	if i := strings.Index(s, "<article>"); i >= 0 {
		s = s[i+len("<article>"):]
		if j := strings.LastIndex(s, "</article>"); j >= 0 {
			s = s[:j]
		}
	}
	return s
}

var (
	prDetails = regexp.MustCompile(`(?is)<details\b[^>]*>(.*?)</details\s*>`)
	prSummary = regexp.MustCompile(`(?is)<summary\b[^>]*>(.*?)</summary\s*>`)
	prTags    = regexp.MustCompile(`(?s)<[^>]*>`)
)

// sanitizePRMarkdown turns forge-specific details disclosures into readable
// Markdown and strips other raw HTML tags while preserving their text.
func sanitizePRMarkdown(source string) string {
	source = prDetails.ReplaceAllStringFunc(source, func(block string) string {
		inside := prDetails.FindStringSubmatch(block)[1]
		title := "Details"
		if match := prSummary.FindStringSubmatch(inside); len(match) > 1 {
			title = strings.TrimSpace(prTags.ReplaceAllString(match[1], ""))
			inside = prSummary.ReplaceAllString(inside, "")
		}
		inside = strings.TrimSpace(prTags.ReplaceAllString(inside, ""))
		return "\n### " + title + "\n\n" + inside + "\n\n"
	})
	return prTags.ReplaceAllString(source, "")
}
