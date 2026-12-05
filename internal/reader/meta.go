package reader

import (
	"net/url"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"git.turetzky.org/ari/bobo/internal/render"
)

// Feed is a feed the page advertises with <link rel="alternate">.
type Feed struct {
	URL   string // absolute
	Title string // may be empty
	Type  string // MIME type, lower case, without parameters
}

// Meta is document metadata that does not depend on the view.
type Meta struct {
	Canonical string // resolved <link rel="canonical">; empty when absent
	Lang      string // <html lang>
	Feeds     []Feed // in document order, without duplicates; nil when none
}

// feedTypes are the MIME types of feeds bobo hands off.
var feedTypes = map[string]bool{
	"application/rss+xml":   true,
	"application/atom+xml":  true,
	"application/feed+json": true,
}

func detectMeta(doc *html.Node, page, base *url.URL) Meta {
	var m Meta
	if root := find(doc, atom.Html); root != nil {
		m.Lang = strings.TrimSpace(render.Sanitize(attr(root, "lang")))
	}
	if base == nil {
		return m
	}
	head := find(doc, atom.Head)
	seen := map[string]bool{}
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode || n.DataAtom != atom.Link {
			continue
		}
		rels := strings.Fields(strings.ToLower(attr(n, "rel")))
		for _, rel := range rels {
			switch rel {
			case "canonical":
				if m.Canonical == "" && n.Parent == head {
					if u := metaURL(attr(n, "href"), page, base); u != "" {
						m.Canonical = u
					}
				}
			case "alternate":
				typ, _, _ := strings.Cut(attr(n, "type"), ";")
				typ = strings.ToLower(strings.TrimSpace(typ))
				if !feedTypes[typ] {
					continue
				}
				u := metaURL(attr(n, "href"), page, base)
				if u == "" || seen[u] {
					continue
				}
				seen[u] = true
				title := strings.Join(strings.Fields(render.Sanitize(attr(n, "title"))), " ")
				m.Feeds = append(m.Feeds, Feed{URL: u, Title: title, Type: typ})
			}
		}
	}
	return m
}

// metaURL resolves href against base. It accepts http and https, and
// file only on a file page.
func metaURL(href string, page, base *url.URL) string {
	href = strings.TrimSpace(href)
	if href == "" {
		return ""
	}
	u, err := base.Parse(href)
	if err != nil {
		return ""
	}
	switch u.Scheme {
	case "http", "https":
		if u.Hostname() == "" {
			return ""
		}
	case "file":
		if page == nil || page.Scheme != "file" {
			return ""
		}
	default:
		return ""
	}
	u.Fragment = ""
	return render.Sanitize(u.String())
}
