package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	feedspkg "git.turetzky.org/ari/bobo/internal/feeds"
)

// openInfo shows the page info overlay for the current page.
func (m *Model) openInfo() {
	if m.cur == nil || m.cur.res == nil {
		m.setStatus("no page", true)
		return
	}
	m.saveOverlayY()
	m.showHelp = false
	m.showInfo = true
	m.infoPrefix = ""
	m.infoLines = m.pageInfo()
	m.refresh()
	m.vp.GotoTop()
	if len(m.cur.res.Feeds) > 0 {
		m.setStatus("y copies, a subscribes, s runs command · i closes", false)
	} else {
		m.setStatus("i closes", false)
	}
}

func (m *Model) closeInfo() {
	m.showInfo = false
	m.infoPrefix = ""
	m.infoLines = nil
	m.refresh()
	m.vp.SetYOffset(m.overlayY)
}

// saveOverlayY remembers the page offset before ? or i covers the page.
func (m *Model) saveOverlayY() {
	if !m.showHelp && !m.showInfo {
		m.overlayY = m.vp.YOffset()
	}
}

// pageInfo builds the overlay lines.
func (m *Model) pageInfo() []string {
	res := m.cur.res
	var b strings.Builder
	row := func(label, value string) {
		if value != "" {
			fmt.Fprintf(&b, "  %-10s %s\n", label, value)
		}
	}
	b.WriteString(styleBold("Page info") + "\n\n")
	row("URL", m.cur.url)
	if res.Canonical != "" && res.Canonical != m.cur.url {
		row("Canonical", res.Canonical)
	}
	row("Title", res.Title)
	row("Byline", res.Byline)
	meta := res.Metadata()
	if t, err := time.Parse(time.RFC3339Nano, meta.PublishedTime); err == nil {
		row("Published", t.Format(time.DateOnly))
	}
	row("Language", meta.Lang)
	row("Words", fmt.Sprint(len(strings.Fields(m.pageText()))))
	if m.cur.page != nil && m.cur.page.HTTPStatus != 0 {
		row("HTTP", fmt.Sprint(m.cur.page.HTTPStatus))
	}
	row("View", res.Mode.String())
	row("Source", m.sourceInfo())

	b.WriteString("\n" + styleBold("Feeds") + "\n\n")
	if len(res.Feeds) == 0 {
		b.WriteString("  none found\n")
	}
	for i, f := range res.Feeds {
		label := f.Title
		if label == "" {
			label = "(untitled)"
		}
		fmt.Fprintf(&b, "  [%d] %s  %s\n      %s\n", i+1, label, styleDim.Render(feedKind(f.Type)), f.URL)
	}
	if len(res.Feeds) > 0 {
		b.WriteString("\n" + styleDim.Render("  y then a number copies a URL; a subscribes; s runs the external command") + "\n")
	}
	b.WriteString("\n" + styleDim.Render("  i, q or esc closes"))
	return strings.Split(b.String(), "\n")
}

// sourceInfo says where the page on screen came from.
func (m *Model) sourceInfo() string {
	snap := m.cur.snapshot
	switch {
	case snap.source != "":
		s := "archived copy of " + snap.source
		if t, err := time.Parse("20060102150405", snap.timestamp); err == nil {
			s += ", captured " + t.Format("2006-01-02 15:04 UTC")
		}
		return s
	case m.cur.page != nil && m.cur.page.Cached:
		return "disk cache, captured " + cacheAge(m.cur.page.FetchedAt) + " ago"
	case m.fromCache:
		return "cached (back/forward, not reloaded; R reloads)"
	}
	return "live"
}

// cacheAge says how long ago a cached page was captured, in whole
// seconds, minutes or hours.
func cacheAge(fetched time.Time) string {
	age := max(0, time.Since(fetched)).Truncate(time.Second)
	switch {
	case age >= time.Hour:
		return fmt.Sprintf("%dh", age/time.Hour)
	case age >= time.Minute:
		return fmt.Sprintf("%dm", age/time.Minute)
	}
	return age.String()
}

func feedKind(typ string) string {
	switch typ {
	case "application/rss+xml":
		return "RSS"
	case "application/atom+xml":
		return "Atom"
	case "application/feed+json":
		return "JSON Feed"
	}
	return typ
}

func (m Model) updateInfoLegacy(key string) (tea.Model, tea.Cmd) {
	if m.infoPrefix != "" {
		return m.pickInfoFeed(key)
	}
	switch key {
	case "i", "q", "esc", "enter":
		return m.cmdClosePageInfo()
	case "y":
		return m.cmdCopyInfoFeed()
	case "a":
		return m.cmdAddInfoFeed()
	case "s":
		return m.cmdRunInfoFeedCommand()
	case "j", "down":
		return m.cmdScrollDown()
	case "k", "up":
		return m.cmdScrollUp()
	case "space", " ", "pgdown":
		return m.cmdPageDown()
	case "b", "pgup":
		return m.cmdPageUp()
	case "g", "home":
		return m.cmdViewportTop()
	case "G", "shift+g", "end":
		return m.cmdViewportBottom()
	}
	return m, nil
}

const (
	infoFeedCopy    = "y"
	infoFeedAdd     = "a"
	infoFeedCommand = "s"
)

func (m Model) pickInfoFeed(key string) (tea.Model, tea.Cmd) {
	action := m.infoPrefix
	m.infoPrefix = ""
	if len(key) != 1 || key[0] < '1' || key[0] > '9' {
		m.setStatus("", false)
		return m, nil
	}
	n := int(key[0] - '0')
	feeds := m.cur.res.Feeds
	if n > len(feeds) {
		m.setStatus(fmt.Sprintf("no feed %d", n), true)
		return m, nil
	}
	u := feeds[n-1].URL
	switch action {
	case infoFeedCopy:
		m.setStatus(m.copyStatus(u))
		return m, tea.SetClipboard(u)
	case infoFeedAdd:
		if err := m.subscribeFeed(feedspkg.Feed{URL: u, Title: feeds[n-1].Title}); err != nil {
			m.setStatus("subscribe: "+err.Error(), true)
		} else {
			m.setStatus("subscribed to "+u, false)
		}
		m.closeInfo()
		return m, nil
	}
	return m, m.subscribe(u)
}

func (m Model) cmdClosePageInfo() (tea.Model, tea.Cmd) {
	m.closeInfo()
	m.setStatus("", false)
	return m, nil
}

func (m Model) cmdCopyInfoFeed() (tea.Model, tea.Cmd) {
	return m.startInfoFeedPick(infoFeedCopy, "copies")
}

func (m Model) cmdAddInfoFeed() (tea.Model, tea.Cmd) {
	return m.startInfoFeedPick(infoFeedAdd, "adds")
}

func (m Model) cmdRunInfoFeedCommand() (tea.Model, tea.Cmd) {
	return m.startInfoFeedPick(infoFeedCommand, "subscribes to")
}

func (m Model) startInfoFeedPick(action, verb string) (tea.Model, tea.Cmd) {
	if m.cur == nil || m.cur.res == nil || len(m.cur.res.Feeds) == 0 {
		m.setStatus("this page lists no feeds", true)
		return m, nil
	}
	if action == infoFeedCommand && m.subscribeCmd() == "" {
		m.setStatus("set BOBO_SUBSCRIBE_CMD or general.subscribe (the feed URL is $1), then press s", true)
		return m, nil
	}
	m.infoPrefix = action
	m.setStatus(fmt.Sprintf("%s then 1-%d %s a feed", action, min(len(m.cur.res.Feeds), 9), verb), false)
	return m, nil
}

func (m *Model) subscribeCmd() string {
	return strings.TrimSpace(firstSet(m.cfg.Subscribe, os.Getenv("BOBO_SUBSCRIBE_CMD")))
}

// subscribe runs the subscribe command with sh -c, the feed URL as $1.
// It runs in the background like a | command; the status line shows the
// exit status and the last line of output.
func (m *Model) subscribe(feed string) tea.Cmd {
	script := m.subscribeCmd()
	if script == "" {
		m.setStatus("set BOBO_SUBSCRIBE_CMD or general.subscribe (the feed URL is $1), then press s", true)
		return nil
	}
	if m.cmdRun != nil {
		m.setStatus(m.cmdRun.name+" is still running; ctrl+c cancels it", true)
		return nil
	}
	url, title := m.cur.url, m.cur.res.Title
	m.cmdSeq++
	seq, name := m.cmdSeq, "subscribe"
	tabID := m.currentTabID()
	ctx, cancel := context.WithCancel(context.Background())
	m.cmdRun = &runningCmd{seq: seq, name: name, cancel: cancel}
	m.setStatus("subscribing to "+feed+" … (ctrl+c cancels)", false)
	return func() tea.Msg {
		defer cancel()
		cmd := shellCmd(ctx, script, url, title)
		cmd.Args = append(cmd.Args, "bobo", feed) // $0 and $1
		last, code, err := runShell(ctx, cmd, nil)
		if errors.Is(err, context.Canceled) {
			return cmdDoneMsg{tabID: tabID, seq: seq, name: name, cancelled: true}
		}
		return cmdDoneMsg{tabID: tabID, seq: seq, name: name, last: last, code: code, err: err}
	}
}
