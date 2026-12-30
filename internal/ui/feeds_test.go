package ui

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/feeds"
	"github.com/AriT93/bobo/internal/reader"
)

func TestFeedsPageModel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "feeds.json")
	err := feeds.Save(path, feeds.State{Feeds: []feeds.Feed{{Title: "Example", URL: "https://feed.test/rss", Entries: []feeds.Entry{{ID: "one", Title: "New entry", URL: "https://article.test/1", Date: time.Now(), Summary: "A summary"}, {ID: "old", Title: "Read entry", URL: "https://article.test/2", Read: true}}}}})
	if err != nil {
		t.Fatal(err)
	}
	m := New(Config{FeedPath: path})
	m.openFeeds("")
	if !m.feedPage || len(m.feedItems) != 1 || !strings.Contains(strings.Join(m.cur.res.Plain, "\n"), "New entry") {
		t.Fatalf("feed page not rendered: %+v", m.feedItems)
	}
	if strings.Contains(strings.Join(m.cur.res.Plain, "\n"), "1. New entry") {
		t.Fatal("entry has a duplicate manual number")
	}
}

func TestFeedListDateFormatting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "feeds.json")
	state := feeds.State{Feeds: []feeds.Feed{{Title: "News", URL: "https://feed.test", Entries: []feeds.Entry{{ID: "date", Title: "Go Turns 17", URL: "https://article.test/17", Date: time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)}, {ID: "timed", Title: "Timed item", URL: "https://article.test/timed", Date: time.Date(2025, 1, 1, 12, 30, 0, 0, time.UTC)}}}}}
	if err := feeds.Save(path, state); err != nil {
		t.Fatal(err)
	}
	m := New(Config{FeedPath: path})
	m.openFeeds("")
	text := strings.Join(m.cur.res.Plain, "\n")
	if strings.Contains(text, "00:00") {
		t.Fatal("midnight time should be omitted")
	}
	if !strings.Contains(text, "12:30") {
		t.Fatal("non-midnight time missing")
	}
	if strings.Contains(text, "1. Go Turns 17") {
		t.Fatal("feed entry has duplicate number")
	}
}

func TestFeedHistoryRendersFromStateAndRefreshStaysInFeedReader(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = io.WriteString(w, `<rss><channel><title>News</title><item><guid>live</guid><title>Fresh</title><link>https://article.test/fresh</link></item></channel></rss>`)
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "feeds.json")
	state := feeds.State{Feeds: []feeds.Feed{{Title: "News", URL: server.URL + "/extensionless", Fetched: time.Now(), Entries: []feeds.Entry{{ID: "one", Title: "Saved item", URL: "https://article.test/one", Date: time.Now()}}}}}
	if err := feeds.Save(path, state); err != nil {
		t.Fatal(err)
	}
	for _, filter := range []string{"", "News"} {
		t.Run(filter, func(t *testing.T) {
			calls := 0
			m := New(Config{FeedPath: path, Loader: feedTestLoader{calls: &calls}})
			m = openTestPage(t, m, "https://before.test/")
			m.openFeeds(filter)
			article := mustEntry(t, "https://article.test/current", "<html><body><p>Current article content</p></body></html>")
			m.pushHistory(article)
			m.goBack()
			if !m.feedPage || !strings.HasPrefix(m.cur.url, "feeds:") || m.feedUnread != 1 {
				t.Fatalf("back did not rebuild feed list: %s unread=%d", m.cur.url, m.feedUnread)
			}
			m.width, m.height = 80, 24
			m.layout()
			if !strings.Contains(m.View().Content, "1 unread") {
				t.Fatalf("title bar unread count missing: %q", m.View().Content)
			}
			m.goForward()
			if m.feedPage || m.cur.url != "https://article.test/current" {
				t.Fatal("forward did not restore article")
			}
			m.goBack()
			m.goBack()
			m.goForward()
			if !m.feedPage || !strings.HasPrefix(m.cur.url, "feeds:") {
				t.Fatalf("forward did not rebuild feed page: %s", m.cur.url)
			}
			before := calls
			mm, cmd := m.Update(key("R"))
			m = mm.(Model)
			if cmd == nil {
				t.Fatal("R did not start a feed refresh")
			}
			msg := cmd()
			mm, _ = m.Update(msg)
			m = mm.(Model)
			if !m.feedPage || !strings.HasPrefix(m.cur.url, "feeds:") || calls != before {
				t.Fatalf("R left feed reader or used browser: url=%s calls=%d/%d", m.cur.url, calls, before)
			}
		})
	}
}

type feedTestLoader struct{ calls *int }

func (l feedTestLoader) Load(_ context.Context, u string) (*engine.Page, error) {
	(*l.calls)++
	return page(u, "<html><body><p>Loaded page</p></body></html>"), nil
}
func openTestPage(t *testing.T, m Model, u string) Model {
	t.Helper()
	cmd := (&m).load(u, false)
	mm, _ := m.Update(cmd())
	return mm.(Model)
}

func TestFeedFollowUsesReaderMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "feeds.json")
	if err := feeds.Save(path, feeds.State{Feeds: []feeds.Feed{{Title: "News", URL: "https://feed.test", Entries: []feeds.Entry{{ID: "1", Title: "Article", URL: "https://article.test/1", Date: time.Now()}}}}}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	m := New(Config{FeedPath: path, Loader: feedTestLoader{calls: &calls}, Mode: reader.Page})
	m.openFeeds("")
	m.mode = reader.Page
	if len(m.cur.res.Links) == 0 {
		t.Fatal("feed entry has no link")
	}
	cmd := m.openLink(m.cur.res.Links[0])
	msg, ok := cmd().(loadedMsg)
	if !ok || msg.err != nil {
		t.Fatalf("article load: %T %v", msg, msg.err)
	}
	if msg.entry.mode != reader.Reader {
		t.Fatalf("feed article mode=%s, want reader", msg.entry.mode)
	}
}

func TestPrivateFeedSubscriptionPersistsWithoutReadState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "feeds.json")
	m := New(Config{FeedPath: path, Private: true})
	if err := m.subscribeFeed(feeds.Feed{Title: "News", URL: "https://feed.test/rss"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), "feeds.toml")); err != nil {
		t.Fatalf("subscription missing: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("private subscription wrote read state: %v", err)
	}
	if _, err := os.Stat(path + ".lock"); err != nil {
		t.Fatalf("private subscription did not use the shared lock: %v", err)
	}
}
