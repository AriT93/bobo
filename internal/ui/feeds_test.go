package ui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.turetzky.org/ari/bobo/internal/feeds"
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
}
