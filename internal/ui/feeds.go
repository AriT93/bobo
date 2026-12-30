package ui

import (
	"context"
	"fmt"
	"html"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/feeds"
	"github.com/AriT93/bobo/internal/reader"
)

// openFeeds displays saved unread feed entries. Feed downloads are performed
// by the feed store and never require the browser.
func (m *Model) openFeeds(filter string) { m.renderFeeds(filter, true, 0) }

func (m *Model) renderFeeds(filter string, push bool, y int) {
	path := m.cfg.FeedPath
	if path == "" {
		var err error
		path, err = feeds.StatePath()
		if err != nil {
			m.setStatus("feeds: "+err.Error(), true)
			return
		}
	}
	s, err := m.loadFeedState(path)
	if err != nil {
		m.setStatus("feeds: "+err.Error(), true)
		return
	}
	var list []feeds.Entry
	var failures []feeds.Feed
	for _, f := range s.Feeds {
		if filter != "" && filter != "all" && !strings.EqualFold(filter, f.Title) {
			continue
		}
		for _, e := range f.Entries {
			if filter != "all" && e.Read {
				continue
			}
			e.Feed = f.Title
			e.FeedURL = f.URL
			list = append(list, e)
		}
		if f.Error != "" {
			failures = append(failures, f)
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Date.After(list[j].Date) })
	m.feedItems = list
	m.feedPage = true
	var b strings.Builder
	if len(list) == 0 {
		b.WriteString("<p>No unread feed entries.</p>")
	} else {
		day := ""
		for _, e := range list {
			d := e.Date.Format("2006-01-02")
			if d != day {
				fmt.Fprintf(&b, "<h2>%s</h2>", html.EscapeString(d))
				day = d
			}
			title := e.Title
			if title == "" {
				title = e.URL
			}
			details := []string{e.Feed}
			if e.Author != "" {
				details = append(details, e.Author)
			}
			if tm := feeds.TimeLabel(e.Date); tm != "" {
				details = append(details, tm)
			}
			fmt.Fprintf(&b, "<p><a href=\"%s\">%s</a><br><small>%s</small><br>%s</p>", html.EscapeString(e.URL), html.EscapeString(title), html.EscapeString(strings.Join(details, " · ")), html.EscapeString(feedSummary(e.Summary)))
		}
	}
	for _, f := range failures {
		fmt.Fprintf(&b, "<p><strong>%s:</strong> %s</p>", html.EscapeString(f.Title), html.EscapeString(f.Error))
	}
	raw := "<html><head><title>Feeds</title></head><body><h1>Feeds</h1>" + b.String() + "</body></html>"
	parsed, err := reader.Parse(raw, "https://bobo.invalid/feeds", "Feeds")
	if err != nil {
		m.setStatus("feeds: "+err.Error(), true)
		return
	}
	page := &engine.Page{URL: "feeds:", Title: "Feeds", HTML: raw, Doc: docs.Info{Kind: docs.HTML}}
	feedURL := "feeds:" + filter
	page.URL = feedURL
	e := &entry{url: feedURL, page: page, parsed: parsed, mode: reader.Page}
	e.res = parsed.Render(reader.Page, m.textWidth(), false)
	m.openFeedsAt(e, y, push)
	unread := 0
	for _, f := range s.Feeds {
		for _, e := range f.Entries {
			if !e.Read {
				unread++
			}
		}
	}
	m.feedUnread = unread
	m.setStatus(fmt.Sprintf("%d unread · m marks read · R refreshes", unread), false)
}

func (m *Model) openFeedsAt(e *entry, y int, push bool) {
	if push {
		m.pushHistory(e)
	} else {
		m.cur = e
	}
	m.show(e, y)
	m.feedPage = true
}

type feedsLoadedMsg struct {
	tabID  uint64
	filter string
	push   bool
	y      int
	err    error
}

func (m Model) loadFeeds(filter string, force, push bool, y int) tea.Cmd {
	tabID := m.currentTabID()
	return func() tea.Msg {
		path := m.cfg.FeedPath
		if path == "" {
			var err error
			path, err = feeds.StatePath()
			if err != nil {
				return feedsLoadedMsg{tabID: tabID, filter: filter, push: push, y: y, err: err}
			}
		}
		s, err := m.loadFeedState(path)
		if err != nil {
			return feedsLoadedMsg{tabID: tabID, filter: filter, push: push, y: y, err: err}
		}
		stale := force
		refreshAfter := m.cfg.FeedRefresh
		if refreshAfter <= 0 {
			refreshAfter = 30 * time.Minute
		}
		for _, f := range s.Feeds {
			if f.Fetched.IsZero() || time.Since(f.Fetched) > refreshAfter {
				stale = true
			}
		}
		if stale && len(s.Feeds) > 0 {
			fetched := feeds.RefreshAll(context.Background(), s.Feeds, time.Now())
			if !m.cfg.Private {
				if err := feeds.MergeRefresh(path, fetched); err != nil {
					return feedsLoadedMsg{tabID: tabID, filter: filter, push: push, y: y, err: err}
				}
			}
		}
		return feedsLoadedMsg{tabID: tabID, filter: filter, push: push, y: y}
	}
}

func feedSummary(s string) string {
	words := strings.Fields(s)
	if len(words) > 50 {
		words = words[:50]
		return strings.Join(words, " ") + "…"
	}
	return strings.Join(words, " ")
}

func (m *Model) toggleFeedRaw() {
	if m.cur == nil || m.cur.feedSource == nil {
		return
	}
	if m.cur.parsed == m.cur.feedParsed {
		raw := "<html><head><title>Feed source</title></head><body><pre>" + html.EscapeString(m.cur.feedSource.Raw) + "</pre></body></html>"
		p, err := reader.Parse(raw, m.cur.url, "Feed source")
		if err != nil {
			m.setStatus("feed source: "+err.Error(), true)
			return
		}
		m.cur.parsed = p
		m.setStatus("raw feed source · r restores entries", false)
	} else {
		m.cur.parsed = m.cur.feedParsed
		m.setStatus("feed entries", false)
	}
	m.rerender()
	m.refresh()
}

func (m *Model) loadFeedState(path string) (feeds.State, error) {
	if m.cfg.Private {
		return feeds.LoadNoLock(path)
	}
	return feeds.Load(path)
}

func (m *Model) markFeedEntry(index int, read bool) error {
	if index < 0 || index >= len(m.feedItems) {
		return nil
	}
	if m.cfg.Private {
		return nil
	}
	path := m.cfg.FeedPath
	if path == "" {
		var err error
		path, err = feeds.StatePath()
		if err != nil {
			return err
		}
	}
	target := m.feedItems[index]
	return feeds.Update(path, func(s *feeds.State) error {
		for fi := range s.Feeds {
			if s.Feeds[fi].URL == target.FeedURL {
				for ei := range s.Feeds[fi].Entries {
					e := &s.Feeds[fi].Entries[ei]
					key := e.ID
					if key == "" {
						key = e.URL
					}
					want := target.ID
					if want == "" {
						want = target.URL
					}
					if key == want {
						e.Read = read
					}
				}
			}
		}
		return nil
	})
}

func (m *Model) subscribeFeed(f feeds.Feed) error {
	path := m.cfg.FeedPath
	if path == "" {
		var err error
		path, err = feeds.StatePath()
		if err != nil {
			return err
		}
	}
	if m.cfg.Private {
		s, err := feeds.LoadNoLock(path)
		if err != nil {
			return err
		}
		for _, old := range s.Feeds {
			if old.URL == f.URL {
				return feeds.SaveSubscriptionsNoLock(path, s)
			}
		}
		s.Feeds = append(s.Feeds, f)
		return feeds.SaveSubscriptionsNoLock(path, s)
	}
	return feeds.Update(path, func(s *feeds.State) error {
		for _, old := range s.Feeds {
			if old.URL == f.URL {
				return nil
			}
		}
		s.Feeds = append(s.Feeds, f)
		return nil
	})
}
