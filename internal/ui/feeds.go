package ui

import (
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/ari/bobo/internal/browser"
	"git.turetzky.org/ari/bobo/internal/docs"
	"git.turetzky.org/ari/bobo/internal/feeds"
	"git.turetzky.org/ari/bobo/internal/reader"
)

var errNotFeed = fmt.Errorf("not a supported feed")

func looksLikeFeedURL(raw string) bool {
	u, e := url.Parse(raw)
	if e != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	p := strings.ToLower(u.Path)
	return strings.Contains(p, "/feed") || strings.HasSuffix(p, ".rss") || strings.HasSuffix(p, ".atom") || strings.HasSuffix(p, ".xml") || strings.HasSuffix(p, ".json")
}

func fetchFeedPage(ctx context.Context, raw string) (*browser.Page, *feeds.Feed, error) {
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if e != nil {
		return nil, nil, e
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, e := client.Do(req)
	if e != nil {
		return nil, nil, e
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, fmt.Errorf("feed HTTP status %s", resp.Status)
	}
	body, e := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if e != nil {
		return nil, nil, e
	}
	f, e := feeds.Parse(body, raw, time.Now())
	if e != nil {
		ct := strings.ToLower(resp.Header.Get("Content-Type"))
		path := strings.ToLower(uPath(raw))
		if !strings.Contains(ct, "rss+xml") && !strings.Contains(ct, "atom+xml") && !strings.Contains(ct, "feed+json") && !strings.Contains(path, "/feed") && !strings.HasSuffix(path, ".rss") && !strings.HasSuffix(path, ".atom") {
			return nil, nil, errNotFeed
		}
		return nil, nil, e
	}
	f.ETag = resp.Header.Get("ETag")
	f.Modified = resp.Header.Get("Last-Modified")
	f.Fetched = time.Now()
	f.Raw = string(body)
	var b strings.Builder
	fmt.Fprintf(&b, "<html><head><title>%s</title></head><body><h1>%s</h1>", html.EscapeString(f.Title), html.EscapeString(f.Title))
	for _, it := range f.Entries {
		title := it.Title
		if title == "" {
			title = it.URL
		}
		fmt.Fprintf(&b, "<article><h2><a href=\"%s\">%s</a></h2><p>%s · %s</p><p>%s</p></article>", html.EscapeString(it.URL), html.EscapeString(title), html.EscapeString(it.Date.Format("2006-01-02 15:04")), html.EscapeString(it.Author), html.EscapeString(feedSummary(it.Summary)))
	}
	b.WriteString("</body></html>")
	return &browser.Page{URL: raw, Title: f.Title, HTML: b.String(), Doc: docs.Info{Kind: docs.HTML}, HTTPStatus: resp.StatusCode}, &f, nil
}

func uPath(raw string) string {
	u, _ := url.Parse(raw)
	if u == nil {
		return ""
	}
	return u.Path
}

// openFeeds displays saved unread feed entries. Feed downloads are performed
// by the feed store and never require the browser.
func (m *Model) openFeeds(filter string) {
	path := m.cfg.FeedPath
	if path == "" {
		var err error
		path, err = feeds.StatePath()
		if err != nil {
			m.setStatus("feeds: "+err.Error(), true)
			return
		}
	}
	s, err := feeds.Load(path)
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
		for i, e := range list {
			d := e.Date.Format("2006-01-02")
			if d != day {
				fmt.Fprintf(&b, "<h2>%s</h2>", html.EscapeString(d))
				day = d
			}
			title := e.Title
			if title == "" {
				title = e.URL
			}
			fmt.Fprintf(&b, "<p><a href=\"%s\">%d. %s</a><br><small>%s · %s · %s</small><br>%s</p>", html.EscapeString(e.URL), i+1, html.EscapeString(title), html.EscapeString(e.Feed), html.EscapeString(e.Author), html.EscapeString(e.Date.Format("15:04")), html.EscapeString(feedSummary(e.Summary)))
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
	page := &browser.Page{URL: "feeds:", Title: "Feeds", HTML: raw, Doc: docs.Info{Kind: docs.HTML}}
	e := &entry{url: "feeds:", page: page, parsed: parsed, mode: reader.Page}
	e.res = parsed.Render(reader.Page, m.textWidth(), false)
	m.pushHistory(e)
	m.show(e, 0)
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

type feedsLoadedMsg struct {
	filter string
	err    error
}

func (m Model) loadFeeds(filter string, force bool) tea.Cmd {
	return func() tea.Msg {
		path := m.cfg.FeedPath
		if path == "" {
			var err error
			path, err = feeds.StatePath()
			if err != nil {
				return feedsLoadedMsg{filter: filter, err: err}
			}
		}
		s, err := feeds.Load(path)
		if err != nil {
			return feedsLoadedMsg{filter: filter, err: err}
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
			s.Feeds = feeds.RefreshAll(context.Background(), s.Feeds, time.Now())
			if !m.cfg.Private {
				if err := feeds.Save(path, s); err != nil {
					return feedsLoadedMsg{filter: filter, err: err}
				}
			}
		}
		return feedsLoadedMsg{filter: filter}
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

func (m *Model) feedState() (string, feeds.State, error) {
	p := m.cfg.FeedPath
	if p == "" {
		var err error
		p, err = feeds.StatePath()
		if err != nil {
			return "", feeds.State{}, err
		}
	}
	s, err := feeds.Load(p)
	return p, s, err
}

func (m *Model) markFeedEntry(index int, read bool) error {
	path, s, err := m.feedState()
	if err != nil {
		return err
	}
	if index < 0 || index >= len(m.feedItems) {
		return nil
	}
	target := m.feedItems[index]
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
	if m.cfg.Private {
		return nil
	}
	return feeds.Save(path, s)
}

func (m *Model) subscribeFeed(f feeds.Feed) error {
	path, s, err := m.feedState()
	if err != nil {
		return err
	}
	for _, old := range s.Feeds {
		if old.URL == f.URL {
			return nil
		}
	}
	s.Feeds = append(s.Feeds, f)
	if m.cfg.Private {
		return nil
	}
	return feeds.Save(path, s)
}

func (m *Model) refreshFeeds() { m.openFeeds("") }
