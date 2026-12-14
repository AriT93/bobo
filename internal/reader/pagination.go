package reader

import (
	"net/url"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"git.turetzky.org/bobo/bobo/internal/render"
)

// Pagination contains the resolved next and previous page URLs, when found.
type Pagination struct {
	NextURL string
	PrevURL string
}

type pageCandidate struct {
	url        string
	rank       int
	sameOrigin bool
}

func detectPagination(doc *html.Node, page, base *url.URL) Pagination {
	if base == nil {
		return Pagination{}
	}
	var next, prev pageCandidate
	head := find(doc, atom.Head)
	for n := range doc.Descendants() {
		var rank int
		switch n.DataAtom {
		case atom.Link:
			if n.Parent != head {
				continue
			}
			rank = 1
		case atom.A:
			rank = 2
		default:
			continue
		}

		nextRank, prevRank := 0, 0
		for _, rel := range strings.Fields(strings.ToLower(attr(n, "rel"))) {
			switch rel {
			case "next":
				nextRank = rank
			case "prev", "previous":
				prevRank = rank
			}
		}
		if n.DataAtom == atom.A {
			markers := strings.ToLower(attr(n, "class") + " " + attr(n, "id"))
			if nextRank == 0 && strings.Contains(markers, "next") {
				nextRank = 3
			}
			if prevRank == 0 && strings.Contains(markers, "prev") {
				prevRank = 3
			}
			if nextRank == 0 || prevRank == 0 {
				switch strings.ToLower(strings.Join(strings.Fields(paginationLabel(n)), " ")) {
				case "next", "next page", "older", "›", "»", "→":
					if nextRank == 0 {
						nextRank = 4
					}
				case "newer", "previous", "prev", "‹", "«", "←":
					if prevRank == 0 {
						prevRank = 4
					}
				}
			}
		}
		if nextRank == 0 && prevRank == 0 {
			continue
		}
		u := paginationURL(attr(n, "href"), page, base)
		if u == nil {
			continue
		}
		same := samePageOrigin(page, u)
		next.consider(u, nextRank, same)
		prev.consider(u, prevRank, same)
	}
	return Pagination{NextURL: next.url, PrevURL: prev.url}
}

func (c *pageCandidate) consider(u *url.URL, rank int, same bool) {
	if rank != 0 && (c.rank == 0 || rank < c.rank || (rank == c.rank && same && !c.sameOrigin)) {
		*c = pageCandidate{url: render.Sanitize(u.String()), rank: rank, sameOrigin: same}
	}
}

func paginationURL(href string, page, base *url.URL) *url.URL {
	href = strings.TrimSpace(href)
	if href == "" || strings.HasPrefix(href, "#") {
		return nil
	}
	u, err := base.Parse(href)
	if err != nil {
		return nil
	}
	switch u.Scheme {
	case "http", "https":
		if u.Hostname() == "" {
			return nil
		}
	case "file":
		if page == nil || page.Scheme != "file" {
			return nil
		}
	default:
		return nil
	}
	if page != nil && samePageOrigin(page, u) && page.EscapedPath() == u.EscapedPath() &&
		page.RawQuery == u.RawQuery && page.ForceQuery == u.ForceQuery {
		return nil
	}
	return u
}

func samePageOrigin(page, u *url.URL) bool {
	return page != nil && page.Scheme == u.Scheme && strings.EqualFold(page.Hostname(), u.Hostname()) &&
		effectivePagePort(page) == effectivePagePort(u)
}

func effectivePagePort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	switch u.Scheme {
	case "http":
		return "80"
	case "https":
		return "443"
	}
	return ""
}

func paginationLabel(n *html.Node) string {
	for _, a := range n.Attr {
		if a.Key == "data-bobo-link-label" {
			return a.Val
		}
	}
	for ancestor := n; ancestor != nil; ancestor = ancestor.Parent {
		if paginationHidden(ancestor) {
			return ""
		}
	}
	var label strings.Builder
	paginationText(n, &label)
	return label.String()
}

func paginationHidden(n *html.Node) bool {
	switch n.DataAtom {
	case atom.Script, atom.Style, atom.Template, atom.Noscript:
		return true
	}
	return render.Hidden(n)
}

func paginationText(n *html.Node, text *strings.Builder) {
	if paginationHidden(n) {
		return
	}
	if n.Type == html.TextNode {
		text.WriteString(n.Data)
	} else if n.DataAtom == atom.Br {
		text.WriteByte(' ')
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		paginationText(c, text)
	}
}
