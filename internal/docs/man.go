package docs

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"git.turetzky.org/bobo/bobo/internal/procenv"
	"html"
	"io"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"git.turetzky.org/bobo/bobo/man"
)

func init() {
	Register(Man, convertMan)
}

// manTimeout bounds one mandoc or groff run.
const manTimeout = 30 * time.Second

// ErrNoManFormatter means neither mandoc nor groff is installed.
var ErrNoManFormatter = errors.New("reading man pages needs mandoc or groff")

// manExt matches man page file extensions: .1 through .9 with an optional
// suffix (.3p, .1ssl), .n, .l and .man.
var manExt = regexp.MustCompile(`^\.(?:[1-9][a-z]*|n|l|man)$`)

// isManPath reports whether p names a man page, also gzip-compressed.
func isManPath(p string) bool {
	p = strings.TrimSuffix(strings.ToLower(p), ".gz")
	ext := p[strings.LastIndexByte(p, '.')+1:]
	if ext == p {
		return false
	}
	return manExt.MatchString("." + ext)
}

// ManBody returns the roff text of a man page body, gunzipping it first
// when it is gzip-compressed.
func ManBody(body []byte) ([]byte, error) {
	if !bytes.HasPrefix(body, []byte{0x1f, 0x8b}) {
		return body, nil
	}
	zr, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	out, err := io.ReadAll(io.LimitReader(zr, MaxSize(Man)+1))
	if err != nil {
		return nil, err
	}
	if int64(len(out)) > MaxSize(Man) {
		return nil, fmt.Errorf("man page over %d MiB uncompressed", MaxSize(Man)>>20)
	}
	return out, nil
}

// manLookPath finds a formatter; a variable so tests can hide one.
var manLookPath = exec.LookPath

// convertMan formats roff with mandoc as HTML. Cross-references become
// man:NAME(SECTION) links. Without mandoc, groff formats plain text.
func convertMan(body []byte, _ *url.URL) (string, Meta, error) {
	body, err := ManBody(body)
	if err != nil {
		return "", Meta{}, err
	}
	if bytes.IndexByte(body[:min(len(body), 8<<10)], 0) >= 0 {
		return "", Meta{}, ErrBinary
	}
	meta := Meta{Title: manTitle(body)}
	ctx, cancel := context.WithTimeout(context.Background(), manTimeout)
	defer cancel()
	if mandoc, err := manLookPath("mandoc"); err == nil {
		out, err := runFormatter(ctx, body, mandoc, "-T", "html", "-O", "fragment,man=man:%N(%S)")
		if err != nil {
			return "", Meta{}, err
		}
		return cleanMandoc(out), meta, nil
	}
	if groff, err := manLookPath("groff"); err == nil {
		// -P-cbou: no SGR escapes, no overstrike bold or underline.
		out, err := runFormatter(ctx, body, groff, "-t", "-mandoc", "-Tutf8", "-P-cbou")
		if err != nil {
			return "", Meta{}, err
		}
		return "<pre>" + html.EscapeString(out) + "</pre>", meta, nil
	}
	return "", Meta{}, ErrNoManFormatter
}

func runFormatter(ctx context.Context, body []byte, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = procenv.WithoutNotionToken(os.Environ())
	cmd.Stdin = bytes.NewReader(body)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", fmt.Errorf("%s: %w: %s", name, err, firstLine(msg))
		}
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return string(out), nil
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(s, "\n")
	return l
}

var (
	// mandoc wraps headings and tagged items in self links.
	manPermalink = regexp.MustCompile(`(?s)<a class="permalink" href="#[^"]*">(.*?)</a>`)
	// The page header and footer repeat the title, volume and date.
	manHeadFoot = regexp.MustCompile(`(?s)<div class="(?:head|foot)"[^>]*>.*?</div>`)
	// mandoc lays out an mdoc synopsis line as a two-cell table: the
	// command name, then its arguments.
	// Inside .nf blocks mandoc ends lines with both <br/> and a newline,
	// which a <pre> shows as a blank line after each one.
	manPre      = regexp.MustCompile(`(?s)<pre>.*?</pre>`)
	manSynopsis = regexp.MustCompile(`(?s)<table class="Nm">\s*<tr>\s*<td>(.*?)</td>\s*<td>(.*?)</td>\s*</tr>\s*</table>`)
)

// manXref matches a man(7) cross-reference, which mandoc prints as bold
// text, not a link: <b>git-add</b>(1).
var manXref = regexp.MustCompile(`<b>([A-Za-z0-9_][A-Za-z0-9_.:+-]*)</b>\(([1-9][a-z]*)\)`)

// manAnchor matches a link, so cross-references inside one stay as they are.
var manAnchor = regexp.MustCompile(`(?s)<a\b.*?</a>`)

func linkXrefs(s string) string {
	var out strings.Builder
	last := 0
	for _, loc := range manAnchor.FindAllStringIndex(s, -1) {
		out.WriteString(manXref.ReplaceAllString(s[last:loc[0]], `<a class="Xr" href="man:$1($2)"><b>$1</b>($2)</a>`))
		out.WriteString(s[loc[0]:loc[1]])
		last = loc[1]
	}
	out.WriteString(manXref.ReplaceAllString(s[last:], `<a class="Xr" href="man:$1($2)"><b>$1</b>($2)</a>`))
	return out.String()
}

func cleanMandoc(s string) string {
	s = manHeadFoot.ReplaceAllString(s, "")
	s = linkXrefs(s)
	s = manSynopsis.ReplaceAllString(s, `<p class="Nm">$1 $2</p>`)
	s = manPre.ReplaceAllStringFunc(s, func(pre string) string {
		return strings.ReplaceAll(pre, "\n<br/>\n", "\n")
	})
	return manPermalink.ReplaceAllString(s, "$1")
}

// manTitleLine matches the man(7) .TH or mdoc(7) .Dt title macro.
var manTitleLine = regexp.MustCompile(`(?m)^[.']\s*(?:TH|Dt)\s+("[^"]*"|\S+)\s+("[^"]*"|\S+)`)

// manTitle returns "name(section)" from the title macro, lowercasing an
// all-caps name as man(1) shows it in prose.
func manTitle(body []byte) string {
	m := manTitleLine.FindSubmatch(body)
	if m == nil {
		return ""
	}
	name, sec := strings.Trim(string(m[1]), `"`), strings.Trim(string(m[2]), `"`)
	name = strings.ReplaceAll(name, `\-`, "-")
	if name == strings.ToUpper(name) {
		name = strings.ToLower(name)
	}
	return name + "(" + sec + ")"
}

// manRef matches the opaque part of a man: URL, "ls" or "ls(1)". "1/ls"
// is not accepted: the section goes in parentheses, as in
// cross-references.
var manRef = regexp.MustCompile(`^([^()/\s]+)(?:\(([0-9a-zA-Z]+)\))?$`)

// ParseManURL splits a man:NAME or man:NAME(SECTION) URL.
func ParseManURL(raw string) (name, section string, ok bool) {
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "man") || u.Opaque == "" {
		return "", "", false
	}
	ref, err := url.PathUnescape(u.Opaque)
	if err != nil {
		return "", "", false
	}
	m := manRef.FindStringSubmatch(ref)
	if m == nil || strings.HasPrefix(m[1], "-") {
		return "", "", false
	}
	return m[1], m[2], true
}

// manPathCommand runs man -w; a variable so tests can fake it.
var manPathCommand = func(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "man", args...)
	cmd.Env = procenv.WithoutNotionToken(os.Environ())
	return cmd.Output()
}

// FindManPage returns the file man(1) would show for name and an optional
// section.
func FindManPage(ctx context.Context, name, section string) (string, error) {
	args := []string{"-w"}
	if section != "" {
		args = append(args, section)
	}
	// No "--": macOS man treats it as a page name. ParseManURL rejects
	// names that start with "-".
	args = append(args, name)
	out, err := manPathCommand(ctx, args...)
	p := strings.TrimSpace(firstLine(string(out)))
	if err != nil || p == "" {
		ref := name
		if section != "" {
			ref += "(" + section + ")"
		}
		return "", fmt.Errorf("no manual entry for %s", ref)
	}
	return p, nil
}

// FindManPageOrBuiltin finds a system page, falling back to bobo's embedded page.
func FindManPageOrBuiltin(ctx context.Context, name, section string) (path string, body []byte, builtIn bool, err error) {
	path, err = FindManPage(ctx, name, section)
	if err == nil {
		return path, nil, false, nil
	}
	if strings.EqualFold(name, "bobo") && (section == "" || section == "1") {
		return "", man.Page, true, nil
	}
	return "", nil, false, err
}
