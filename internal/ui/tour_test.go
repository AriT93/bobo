package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/reader"
	"git.turetzky.org/bobo/bobo/internal/render"
	"git.turetzky.org/bobo/bobo/internal/siterules"
	"git.turetzky.org/bobo/bobo/internal/tour"
)

func TestParseLinkSpec(t *testing.T) {
	links := make([]render.Link, 8)
	for i := range links {
		links[i].N = i + 1
	}
	for _, c := range []struct {
		spec string
		want []int
		err  string
	}{
		{"3", []int{3}, ""},
		{" 3-5 ", []int{3, 4, 5}, ""},
		{"3,7", []int{3, 7}, ""},
		{"7, 3 1-2,3", []int{7, 3, 1, 2}, ""},
		{"*", []int{1, 2, 3, 4, 5, 6, 7, 8}, ""},
		{"9", nil, "no link 9"},
		{"0", nil, "no link 0"},
		{"5-3", nil, "backwards"},
		{"x", nil, "not a link number"},
		{"2-", nil, "not a link number"},
		{"", nil, "give a link number"},
	} {
		parsed, err := parseLinkSpec(c.spec, links)
		var got []int
		for _, l := range parsed {
			got = append(got, l.N)
		}
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%q: err %v, want %q", c.spec, err, c.err)
			}
			continue
		}
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%q = %v %v, want %v", c.spec, got, err, c.want)
		}
	}
}

// linksLoader serves a page with five links to /p1 … /p5 and a button.
type linksLoader struct{}

func (linksLoader) Load(_ context.Context, url string) (*browser.Page, error) {
	var sb strings.Builder
	sb.WriteString("<html><head><title>Index</title></head><body><p>")
	for i := 1; i <= 5; i++ {
		fmt.Fprintf(&sb, `<a href="https://l.test/p%d">page %d</a> `, i, i)
	}
	sb.WriteString(`</p><button data-bobo-id="1">go</button></body></html>`)
	return page(url, sb.String()), nil
}

func newTourModel(t *testing.T, store *tour.Store) Model {
	t.Helper()
	m := New(Config{Loader: linksLoader{}, Tour: store})
	mm, _ := tea.Model(m).Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return mm.(Model)
}

func queue(t *testing.T, m Model, spec string) Model {
	t.Helper()
	m, _ = press(m, "t")
	if m.inputKind != inputTour {
		t.Fatalf("t opened no prompt; status %q", m.status)
	}
	m = typeText(m, spec)
	m, _ = press(m, "enter")
	return m
}

func queued(store *tour.Store) []string {
	q, _ := store.List()
	var out []string
	for _, it := range q {
		out = append(out, it.URL)
	}
	return out
}

func TestTourQueueAndNext(t *testing.T) {
	store := tour.New(filepath.Join(t.TempDir(), "bobo", "tour.tsv"))
	m := newTourModel(t, store)
	m = visit(m, "https://l.test/")

	m = queue(t, m, "2-3,5")
	if m.status != "queued 3 (tour: 3)" {
		t.Fatalf("status %q", m.status)
	}
	// Already-queued links are not added twice.
	m = queue(t, m, "3,1")
	if m.status != "queued 1 (tour: 4)" {
		t.Fatalf("status %q", m.status)
	}
	if got := queued(store); !slices.Equal(got, []string{"https://l.test/p2", "https://l.test/p3", "https://l.test/p5", "https://l.test/p1"}) {
		t.Fatalf("queue %v", got)
	}
	if q, _ := store.List(); q[0].Title != "page 2" {
		t.Errorf("title %q", q[0].Title)
	}
	if v := m.View().Content; !strings.Contains(v, "tour 4") {
		t.Errorf("status bar has no tour count:\n%s", v)
	}

	// A bad answer leaves the queue as it was.
	m = queue(t, m, "9")
	if !m.statusErr || m.status != "no link 9" || store.Len() != 4 {
		t.Fatalf("status %q err %v len %d", m.status, m.statusErr, store.Len())
	}

	// . opens the head and removes it.
	m, cmd := press(m, ".")
	if cmd == nil || !m.loading || m.loadingTo != "https://l.test/p2" {
		t.Fatalf(". did not load the head: loading %v to %q", m.loading, m.loadingTo)
	}
	mm, _ := m.Update(cmd())
	m = mm.(Model)
	if m.cur.url != "https://l.test/p2" || m.tourLen != 3 || store.Len() != 3 {
		t.Fatalf("cur %q tourLen %d len %d", m.cur.url, m.tourLen, store.Len())
	}

	// An item another process adds shows in the count after the next load.
	tour.New(store.Path()).Add([]tour.Item{{URL: "https://cli.test/"}})
	m = visit(m, "https://l.test/")
	if m.tourLen != 4 {
		t.Fatalf("tourLen %d after CLI add", m.tourLen)
	}

	for range 4 {
		m, cmd = press(m, ".")
		mm, _ := m.Update(cmd())
		m = mm.(Model)
	}
	if m.cur.url != "https://cli.test/" {
		t.Fatalf("last item %q", m.cur.url)
	}
	if v := m.View().Content; strings.Contains(v, "tour ") {
		t.Errorf("empty tour still shown:\n%s", v)
	}
	m, cmd = press(m, ".")
	if cmd != nil || m.status != "tour is empty; t queues links" {
		t.Fatalf("empty . status %q", m.status)
	}
}

func TestTourQueueAll(t *testing.T) {
	store := tour.New(filepath.Join(t.TempDir(), "bobo", "tour.tsv"))
	m := New(Config{Loader: linksLoader{}, Tour: store, Mode: reader.Page})
	mm, _ := tea.Model(m).Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = visit(mm.(Model), "https://l.test/")
	n := len(m.cur.res.Links)
	if n != 6 {
		t.Fatalf("%d links, want 5 links and a button", n)
	}
	m = queue(t, m, "*")
	if m.status != "queued 5 (tour: 5)" {
		t.Fatalf("status %q", m.status)
	}
}

func TestSiteSelectionWithFollowAndTour(t *testing.T) {
	rules, err := siterules.Compile([]siterules.Spec{{Match: "l.test", Select: "a:nth-of-type(even)"}})
	if err != nil {
		t.Fatal(err)
	}
	store := tour.New(filepath.Join(t.TempDir(), "bobo", "tour.tsv"))
	m := New(Config{Loader: linksLoader{}, Tour: store, SiteRules: rules})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = visit(mm.(Model), "https://l.test/")
	links := m.cur.res.Links
	if len(links) != 2 || links[0].N != 2 || links[1].N != 4 {
		t.Fatalf("expected displayed links 2 and 4, got %v", links)
	}

	m = queue(t, m, "2-4")
	if got := queued(store); !slices.Equal(got, []string{"https://l.test/p2", "https://l.test/p4"}) {
		t.Fatalf("tour queued %v", got)
	}

	m, _ = press(m, "4")
	matches := m.followMatches()
	if len(matches) != 1 || matches[0].N != 4 {
		t.Fatalf("numbered follow matched %v", matches)
	}
	m, cmd := press(m, "enter")
	if cmd == nil || m.loadingTo != "https://l.test/p4" {
		t.Fatalf("numbered follow opens %q", m.loadingTo)
	}
	mm, _ = m.Update(cmd())
	m = mm.(Model)

	m, _ = press(m, "]")
	m, cmd = press(m, "enter")
	if cmd == nil || m.loadingTo != "https://l.test/p2" {
		t.Fatalf("selected link opens %q", m.loadingTo)
	}
	mm, _ = m.Update(cmd())
	m = mm.(Model)

	m, cmd = press(m, ".")
	if cmd == nil || m.loadingTo != "https://l.test/p2" || m.tourLen != 1 {
		t.Fatalf("next tour item opens %q with %d remaining", m.loadingTo, m.tourLen)
	}
	mm, _ = m.Update(cmd())
	m = mm.(Model)
	if m.cur.rule.ID != "l.test" {
		t.Fatalf("tour navigation lost its site rule: %q", m.cur.rule.ID)
	}
}

func TestTourNoLinks(t *testing.T) {
	m := newTourModel(t, tour.New(filepath.Join(t.TempDir(), "tour.tsv")))
	m, _ = press(m, "t")
	if m.inputKind != inputNone || m.status != "no links to queue" {
		t.Fatalf("kind %v status %q", m.inputKind, m.status)
	}
	m = New(Config{Loader: linksLoader{}})
	m, _ = press(m, "t")
	if !strings.HasPrefix(m.status, "tour is off") {
		t.Fatalf("nil tour status %q", m.status)
	}
}

func TestStartTourOpensHead(t *testing.T) {
	store := tour.New(filepath.Join(t.TempDir(), "bobo", "tour.tsv"))
	store.Add([]tour.Item{{URL: "https://l.test/a"}, {URL: "https://l.test/b"}})
	m := New(Config{Loader: linksLoader{}, Tour: store, StartTour: true})
	if m.tourLen != 2 {
		t.Fatalf("tourLen %d", m.tourLen)
	}
	mm, _ := tea.Model(m).Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	mm, cmd := mm.Update(tourStartMsg{})
	mm, _ = mm.Update(cmd())
	m = mm.(Model)
	if m.cur == nil || m.cur.url != "https://l.test/a" || store.Len() != 1 {
		t.Fatalf("cur %v len %d", m.cur, store.Len())
	}
}
