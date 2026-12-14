package ui

import (
	"encoding/base64"
	"fmt"
	"html"
	"sort"
	"strings"
	"time"

	"git.turetzky.org/bobo/bobo/internal/bookmarks"
	"git.turetzky.org/bobo/bobo/internal/brand"
	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/docs"
	"git.turetzky.org/bobo/bobo/internal/feeds"
	"git.turetzky.org/bobo/bobo/internal/history"
	"git.turetzky.org/bobo/bobo/internal/reader"
	"git.turetzky.org/bobo/bobo/internal/tour"
)

// internalHTML wraps an internal page's body in a document with its title.
func internalHTML(title, body string) string {
	return fmt.Sprintf("<html><head><title>%s</title></head><body><h1>%s</h1>%s</body></html>", html.EscapeString(title), html.EscapeString(title), body)
}

func internalPage(url, title, body string) (*entry, error) {
	raw := internalHTML(title, body)
	p, e := reader.Parse(raw, "https://bobo.invalid/"+url, title)
	if e != nil {
		return nil, e
	}
	page := &browser.Page{URL: url, Title: title, HTML: raw, Doc: docs.Info{Kind: docs.HTML}}
	ent := &entry{url: url, page: page, parsed: p, mode: reader.Page}
	ent.res = p.Render(reader.Page, 80, false)
	return ent, nil
}

func (m *Model) internalStorePaths() (string, string, error) {
	bp := m.cfg.BookmarkPath
	if bp == "" {
		var e error
		bp, e = bookmarks.DefaultPath()
		if e != nil {
			return "", "", e
		}
	}
	fp := m.cfg.FeedPath
	if fp == "" {
		var e error
		fp, e = feeds.StatePath()
		if e != nil {
			return "", "", e
		}
	}
	return bp, fp, nil
}

func (m *Model) renderBookmarks(push bool, y int) {
	bp, _, e := m.internalStorePaths()
	if e != nil {
		m.setStatus("bookmarks: "+e.Error(), true)
		return
	}
	items, e := bookmarks.New(bp, m.cfg.Private).List()
	if e != nil {
		m.setStatus("bookmarks: "+e.Error(), true)
		return
	}
	ent, err := internalPage("bookmarks:", "Bookmarks", bookmarksBody(items))
	if err != nil {
		m.setStatus("bookmarks: "+err.Error(), true)
		return
	}
	m.showInternal(ent, push, y)
	m.setStatus(fmt.Sprintf("%d bookmarks · * removes selected", len(items)), false)
}

func (m *Model) renderHome(push bool, y int) {
	bp, fp, e := m.internalStorePaths()
	if e != nil {
		m.setStatus("home: "+e.Error(), true)
		return
	}
	d := homeData{Version: m.cfg.Version, Icon: true}
	if d.Bookmarks, e = bookmarks.New(bp, m.cfg.Private).List(); e != nil {
		m.setStatus("home: "+e.Error(), true)
		return
	}
	fs, e := feeds.Load(fp)
	if e != nil {
		m.setStatus("home: "+e.Error(), true)
		return
	}
	d.Unread = unreadEntries(fs)
	m.feedItems = d.Unread // opening an entry from home marks it read
	if m.cfg.Tour != nil {
		d.Tour, _ = m.cfg.Tour.List()
	}
	if m.cfg.History != nil {
		d.Recent, _ = m.cfg.History.Latest()
	}
	ent, err := internalPage("home:", "Home", homeBody(d))
	if err != nil {
		m.setStatus("home: "+err.Error(), true)
		return
	}
	m.showInternal(ent, push, y)
	m.setStatus("o open · ? keys · * bookmark", false)
}

func (m *Model) showInternal(e *entry, push bool, y int) {
	if push {
		m.pushHistory(e)
	} else {
		m.cur = e
	}
	m.feedPage = false
	m.show(e, y)
}

func (m *Model) toggleBookmark() {
	if m.cur == nil {
		return
	}
	url, title := m.cur.url, ""
	if m.cur.page != nil {
		title = m.cur.page.Title
	}
	internal := url == "home:" || url == "bookmarks:"
	if internal {
		if m.cur.res == nil || m.selected < 1 || m.selected > len(m.cur.res.Links) {
			m.setStatus("select a bookmark link first", false)
			return
		}
		url = m.cur.res.Links[m.selected-1].URL
	}
	if m.cfg.Private {
		m.setStatus("bookmarks are disabled in private mode", false)
		return
	}
	path := m.cfg.BookmarkPath
	if path == "" {
		var err error
		path, err = bookmarks.DefaultPath()
		if err != nil {
			m.setStatus("bookmarks: "+err.Error(), true)
			return
		}
	}
	store := bookmarks.New(path, false)
	if internal {
		items, err := store.List()
		if err != nil {
			m.setStatus("bookmarks: "+err.Error(), true)
			return
		}
		found := false
		for _, item := range items {
			if item.URL == url {
				found = true
				break
			}
		}
		if !found {
			m.setStatus("not bookmarked", false)
			return
		}
		if err := store.Remove(url); err != nil {
			m.setStatus("bookmarks: "+err.Error(), true)
			return
		}
		y := m.vp.YOffset()
		if m.cur.url == "home:" {
			m.renderHome(false, y)
		} else {
			m.renderBookmarks(false, y)
		}
		m.selected = 0
		m.setStatus("bookmark removed", false)
		return
	}
	added, err := store.Toggle(url, title, time.Now())
	if err != nil {
		m.setStatus("bookmarks: "+err.Error(), true)
		return
	}
	if added {
		m.setStatus("bookmarked: "+title, false)
	} else {
		m.setStatus("bookmark removed", false)
	}
}

// homeData is what the start page shows.
type homeData struct {
	Version   string
	Icon      bool // show the icon; off for -dump
	Bookmarks []bookmarks.Item
	Unread    []feeds.Entry // newest first, from unreadEntries
	Tour      []tour.Item
	Recent    []history.Entry
}

// unreadEntries lists unread feed entries, newest first, with their feed's
// title and URL filled in.
func unreadEntries(fs feeds.State) []feeds.Entry {
	var unread []feeds.Entry
	for _, f := range fs.Feeds {
		for _, x := range f.Entries {
			if !x.Read {
				x.Feed = f.Title
				x.FeedURL = f.URL
				unread = append(unread, x)
			}
		}
	}
	sort.SliceStable(unread, func(i, j int) bool { return unread[i].Date.After(unread[j].Date) })
	return unread
}

// isInternalURL reports whether u is one of bobo's own pages.
func isInternalURL(u string) bool {
	for _, p := range []string{"home:", "bookmarks:", "feeds:"} {
		if strings.HasPrefix(u, p) {
			return true
		}
	}
	return false
}

func linkPara(url, label string) string {
	if label == "" {
		label = url
	}
	return fmt.Sprintf("<p><a href=\"%s\">%s</a></p>", html.EscapeString(url), html.EscapeString(label))
}

func bookmarksBody(items []bookmarks.Item) string {
	if len(items) == 0 {
		return "<p>No bookmarks yet. Press * on a page to save it.</p>"
	}
	var b strings.Builder
	for _, x := range items {
		label := x.Title
		if label == "" {
			label = x.URL
		}
		fmt.Fprintf(&b, "<p><a href=\"%s\">%s</a><br><small>%s · %s</small></p>", html.EscapeString(x.URL), html.EscapeString(label), html.EscapeString(x.URL), html.EscapeString(x.Added.Format("2006-01-02")))
	}
	return b.String()
}

func homeBody(d homeData) string {
	var b strings.Builder
	b.WriteString("<p>")
	if d.Icon {
		icon := "data:image/png;base64," + base64.StdEncoding.EncodeToString(brand.SmallPNG)
		fmt.Fprintf(&b, "<img src=\"%s\" alt=\"\"> ", icon)
	}
	fmt.Fprintf(&b, "<strong>bobo %s</strong><br><small>o open · ? keys · * bookmark</small></p>", html.EscapeString(d.Version))

	b.WriteString("<h2>Bookmarks</h2>")
	if len(d.Bookmarks) == 0 {
		b.WriteString("<p>Press * on a page to bookmark it.</p>")
	}
	for _, x := range d.Bookmarks[:min(12, len(d.Bookmarks))] {
		b.WriteString(linkPara(x.URL, x.Title))
	}
	if len(d.Bookmarks) > 12 {
		fmt.Fprintf(&b, "<p><a href=\"bookmarks:\">All bookmarks (%d)</a></p>", len(d.Bookmarks))
	}

	b.WriteString("<h2>Feeds</h2>")
	if len(d.Unread) == 0 {
		b.WriteString("<p>No unread feed entries. Press a on a feed page to subscribe, or run bobo -feeds.</p>")
	} else {
		for _, x := range d.Unread[:min(8, len(d.Unread))] {
			label := x.Title
			if label == "" {
				label = x.URL
			}
			fmt.Fprintf(&b, "<p><a href=\"%s\">%s</a><br><small>%s · %s</small></p>", html.EscapeString(x.URL), html.EscapeString(label), html.EscapeString(x.Feed), html.EscapeString(feeds.TimeLabel(x.Date)))
		}
		fmt.Fprintf(&b, "<p><a href=\"feeds:\">All unread (%d)</a></p>", len(d.Unread))
	}

	b.WriteString("<h2>Tour</h2>")
	if len(d.Tour) == 0 {
		b.WriteString("<p>No queued stops. Use t to queue links, then . to open the next.</p>")
	} else {
		for _, x := range d.Tour[:min(8, len(d.Tour))] {
			b.WriteString(linkPara(x.URL, x.Title))
		}
		b.WriteString("<p>. opens the next stop.</p>")
	}

	var recent []history.Entry
	for _, x := range d.Recent {
		if !isInternalURL(x.URL) {
			recent = append(recent, x)
		}
	}
	if len(recent) > 0 {
		b.WriteString("<h2>Recent history</h2>")
		for _, x := range recent[:min(8, len(recent))] {
			b.WriteString(linkPara(x.URL, x.Title))
		}
	}
	return b.String()
}

// BuildInternalPage returns the HTML of home: or bookmarks: for -dump,
// without the icon.
func BuildInternalPage(url, version string, bs []bookmarks.Item, fs feeds.State, qs []tour.Item, recent []history.Entry) (string, error) {
	switch url {
	case "bookmarks:":
		return internalHTML("Bookmarks", bookmarksBody(bs)), nil
	case "home:":
		return internalHTML("Home", homeBody(homeData{Version: version, Bookmarks: bs, Unread: unreadEntries(fs), Tour: qs, Recent: recent})), nil
	}
	return "", fmt.Errorf("unsupported internal page %q", url)
}
