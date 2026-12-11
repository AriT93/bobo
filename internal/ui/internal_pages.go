package ui

import (
	"encoding/base64"
	"fmt"
	"html"
	"sort"
	"strings"
	"time"

	"git.turetzky.org/ari/bobo/internal/bookmarks"
	"git.turetzky.org/ari/bobo/internal/brand"
	"git.turetzky.org/ari/bobo/internal/browser"
	"git.turetzky.org/ari/bobo/internal/docs"
	"git.turetzky.org/ari/bobo/internal/feeds"
	"git.turetzky.org/ari/bobo/internal/history"
	"git.turetzky.org/ari/bobo/internal/reader"
	"git.turetzky.org/ari/bobo/internal/tour"
)

func internalPage(url, title, body string) (*entry, error) {
	raw := fmt.Sprintf("<html><head><title>%s</title></head><body><h1>%s</h1>%s</body></html>", html.EscapeString(title), html.EscapeString(title), body)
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
	var b strings.Builder
	if len(items) == 0 {
		b.WriteString("<p>No bookmarks yet. Press * on a page to save it.</p>")
	} else {
		for _, x := range items {
			label := x.Title
			if label == "" {
				label = x.URL
			}
			fmt.Fprintf(&b, "<p><a href=\"%s\">%s</a><br><small>%s · %s</small></p>", html.EscapeString(x.URL), html.EscapeString(label), html.EscapeString(x.URL), html.EscapeString(x.Added.Format("2006-01-02")))
		}
	}
	ent, err := internalPage("bookmarks:", "Bookmarks", b.String())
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
	bs, e := bookmarks.New(bp, m.cfg.Private).List()
	if e != nil {
		m.setStatus("home: "+e.Error(), true)
		return
	}
	fs, e := feeds.Load(fp)
	if e != nil {
		m.setStatus("home: "+e.Error(), true)
		return
	}
	var b strings.Builder
	icon := "data:image/png;base64," + base64.StdEncoding.EncodeToString(brand.PNG)
	fmt.Fprintf(&b, "<p><img src=\"%s\" alt=\"\" width=\"128\" height=\"128\"> <strong>bobo %s</strong><br><small>o open · ? keys · * bookmark</small></p>", icon, html.EscapeString(m.cfg.Version))
	b.WriteString("<h2>Bookmarks</h2>")
	if len(bs) == 0 {
		b.WriteString("<p>Press * on a page to bookmark it.</p>")
	} else {
		for _, x := range bs[:min(12, len(bs))] {
			label := x.Title
			if label == "" {
				label = x.URL
			}
			fmt.Fprintf(&b, "<p><a href=\"%s\">%s</a></p>", html.EscapeString(x.URL), html.EscapeString(label))
		}
		if len(bs) > 12 {
			fmt.Fprintf(&b, "<p><a href=\"bookmarks:\">All bookmarks (%d)</a></p>", len(bs))
		}
	}
	var unread []feeds.Entry
	total := 0
	for _, f := range fs.Feeds {
		for _, x := range f.Entries {
			if !x.Read {
				x.Feed = f.Title
				x.FeedURL = f.URL
				unread = append(unread, x)
				total++
			}
		}
	}
	sort.SliceStable(unread, func(i, j int) bool { return unread[i].Date.After(unread[j].Date) })
	m.feedItems = unread
	b.WriteString("<h2>Feeds</h2>")
	if len(unread) == 0 {
		b.WriteString("<p>No unread feed entries. Press a on a feed page to subscribe, or run bobo -feeds.</p>")
	} else {
		for _, x := range unread[:min(8, len(unread))] {
			title := x.Title
			if title == "" {
				title = x.URL
			}
			fmt.Fprintf(&b, "<p><a href=\"%s\">%s</a><br><small>%s · %s</small></p>", html.EscapeString(x.URL), html.EscapeString(title), html.EscapeString(x.Feed), html.EscapeString(feeds.TimeLabel(x.Date)))
		}
		fmt.Fprintf(&b, "<p><a href=\"feeds:\">All unread (%d)</a></p>", total)
	}
	var queued []tour.Item
	if m.cfg.Tour != nil {
		queued, _ = m.cfg.Tour.List()
	}
	b.WriteString("<h2>Tour</h2>")
	if len(queued) == 0 {
		b.WriteString("<p>No queued stops. Use t to queue links, then . to open the next.</p>")
	} else {
		for _, x := range queued[:min(8, len(queued))] {
			title := x.Title
			if title == "" {
				title = x.URL
			}
			fmt.Fprintf(&b, "<p><a href=\"%s\">%s</a></p>", html.EscapeString(x.URL), html.EscapeString(title))
		}
		b.WriteString("<p>. opens the next stop.</p>")
	}
	if m.cfg.History != nil {
		recent, err := m.cfg.History.Latest()
		if err == nil && len(recent) > 0 {
			b.WriteString("<h2>Recent history</h2>")
			for _, x := range recent[:min(8, len(recent))] {
				title := x.Title
				if title == "" {
					title = x.URL
				}
				fmt.Fprintf(&b, "<p><a href=\"%s\">%s</a></p>", html.EscapeString(x.URL), html.EscapeString(title))
			}
		}
	}
	ent, err := internalPage("home:", "Home", b.String())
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

// BuildInternalPage is used by CLI dumps and returns the stored internal HTML.
func BuildInternalPage(url, version string, bs []bookmarks.Item, fs feeds.State, qs []tour.Item, recent []history.Entry) (string, error) {
	var b strings.Builder
	if url == "bookmarks:" {
		if len(bs) == 0 {
			b.WriteString("<p>No bookmarks yet. Press * on a page to save it.</p>")
		}
		for _, x := range bs {
			label := x.Title
			if label == "" {
				label = x.URL
			}
			fmt.Fprintf(&b, "<p><a href=\"%s\">%s</a><br><small>%s · %s</small></p>", html.EscapeString(x.URL), html.EscapeString(label), html.EscapeString(x.URL), html.EscapeString(x.Added.Format("2006-01-02")))
		}
		return fmt.Sprintf("<html><head><title>Bookmarks</title></head><body><h1>Bookmarks</h1>%s</body></html>", b.String()), nil
	}
	if url != "home:" {
		return "", fmt.Errorf("unsupported internal page %q", url)
	}
	fmt.Fprintf(&b, "<p><strong>bobo %s</strong><br><small>o open · ? keys · * bookmark</small></p>", html.EscapeString(version))
	b.WriteString("<h2>Bookmarks</h2>")
	if len(bs) == 0 {
		b.WriteString("<p>Press * on a page to bookmark it.</p>")
	} else {
		for _, x := range bs[:min(12, len(bs))] {
			label := x.Title
			if label == "" {
				label = x.URL
			}
			fmt.Fprintf(&b, "<p><a href=\"%s\">%s</a></p>", html.EscapeString(x.URL), html.EscapeString(label))
		}
		if len(bs) > 12 {
			fmt.Fprintf(&b, "<p><a href=\"bookmarks:\">All bookmarks (%d)</a></p>", len(bs))
		}
	}
	var unread []feeds.Entry
	total := 0
	for _, f := range fs.Feeds {
		for _, x := range f.Entries {
			if !x.Read {
				x.Feed = f.Title
				unread = append(unread, x)
				total++
			}
		}
	}
	sort.SliceStable(unread, func(i, j int) bool { return unread[i].Date.After(unread[j].Date) })
	b.WriteString("<h2>Feeds</h2>")
	if len(unread) == 0 {
		b.WriteString("<p>No unread feed entries. Press a on a feed page to subscribe, or run bobo -feeds.</p>")
	} else {
		for _, x := range unread[:min(8, len(unread))] {
			label := x.Title
			if label == "" {
				label = x.URL
			}
			fmt.Fprintf(&b, "<p><a href=\"%s\">%s</a><br><small>%s · %s</small></p>", html.EscapeString(x.URL), html.EscapeString(label), html.EscapeString(x.Feed), html.EscapeString(feeds.TimeLabel(x.Date)))
		}
		fmt.Fprintf(&b, "<p><a href=\"feeds:\">All unread (%d)</a></p>", total)
	}
	b.WriteString("<h2>Tour</h2>")
	if len(qs) == 0 {
		b.WriteString("<p>No queued stops. Use t to queue links, then . to open the next.</p>")
	} else {
		for _, x := range qs[:min(8, len(qs))] {
			label := x.Title
			if label == "" {
				label = x.URL
			}
			fmt.Fprintf(&b, "<p><a href=\"%s\">%s</a></p>", html.EscapeString(x.URL), html.EscapeString(label))
		}
		b.WriteString("<p>. opens the next stop.</p>")
	}
	if len(recent) > 0 {
		b.WriteString("<h2>Recent history</h2>")
		for _, x := range recent[:min(8, len(recent))] {
			label := x.Title
			if label == "" {
				label = x.URL
			}
			fmt.Fprintf(&b, "<p><a href=\"%s\">%s</a></p>", html.EscapeString(x.URL), html.EscapeString(label))
		}
	}
	return fmt.Sprintf("<html><head><title>Home</title></head><body><h1>Home</h1>%s</body></html>", b.String()), nil
}
