package ui

import (
	"context"
	"testing"

	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/secrets"
)

// urlLoader serves a tiny page per URL.
type urlLoader struct{}

func (urlLoader) Load(_ context.Context, url string) (*browser.Page, error) {
	return page(url, "<html><body><p>page at "+url+" with enough text to read</p></body></html>"), nil
}

func newNavModel(t *testing.T) Model {
	t.Helper()
	m := New(Config{Loader: urlLoader{}})
	mm, _ := tea.Model(m).Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return mm.(Model)
}

// visit loads url to completion.
func visit(m Model, url string) Model {
	cmd := (&m).load(url, false)
	mm, _ := m.Update(cmd())
	return mm.(Model)
}

func TestEscRejectsLateLoadResult(t *testing.T) {
	m := newNavModel(t)
	m = visit(m, "https://a.test/")
	cmd := (&m).load("https://b.test/", false)
	late := cmd() // result already queued when the user presses esc
	mm, _ := m.Update(key("esc"))
	m = mm.(Model)
	if m.loading {
		t.Fatal("still loading after esc")
	}
	mm, _ = m.Update(late)
	m = mm.(Model)
	if m.cur.url != "https://a.test/" || len(m.back) != 0 {
		t.Fatalf("cancelled load applied: cur=%s back=%d", m.cur.url, len(m.back))
	}
	if m.status != "cancelled" {
		t.Errorf("status overwritten: %q", m.status)
	}
}

func TestEscRejectsLateLoginLookup(t *testing.T) {
	fb := &fakeBrowser{fields: loginFields, after: page("https://example.com/home", "<html><body><p>home page text</p></body></html>")}
	v := fakeVault{items: []secrets.Item{{ID: "aaa111", Title: "Example", Username: "alice"}}}
	m := newLoggedModel(t, fb, v)
	mm, cmd := updateSeq(m, ",", "a", "p")
	m = mm.(Model)
	late := cmd() // lookup finished just before esc
	mm, _ = m.Update(key("esc"))
	mm, next := mm.(Model).Update(late)
	if next != nil {
		t.Fatal("cancelled lookup started a login")
	}
	if len(fb.filled) != 0 || fb.submit != "" {
		t.Fatalf("credentials filled after cancel: %v", fb.filled)
	}
	if mm.(Model).pick != nil {
		t.Fatal("picker opened after cancel")
	}
}

func TestBackDuringLoadRejectsLateResult(t *testing.T) {
	for _, reload := range []bool{false, true} {
		m := newNavModel(t)
		m = visit(m, "https://a.test/")
		m = visit(m, "https://b.test/")
		cmd := (&m).load("https://c.test/", reload)
		late := cmd()
		mm, _ := m.Update(key("H"))
		m = mm.(Model)
		if m.cur.url != "https://a.test/" || m.loading {
			t.Fatalf("reload=%v: back did not show A: %s loading=%v", reload, m.cur.url, m.loading)
		}
		mm, _ = m.Update(late)
		m = mm.(Model)
		if m.cur.url != "https://a.test/" || len(m.fwd) != 1 || m.fwd[0].url != "https://b.test/" {
			t.Fatalf("reload=%v: late result replaced history: cur=%s fwd=%d", reload, m.cur.url, len(m.fwd))
		}
	}
}

func TestForwardDuringLoadRejectsLateResult(t *testing.T) {
	for _, reload := range []bool{false, true} {
		m := newNavModel(t)
		m = visit(m, "https://a.test/")
		m = visit(m, "https://b.test/")
		(&m).goBack()
		cmd := (&m).load("https://c.test/", reload)
		late := cmd()
		mm, _ := m.Update(key("L"))
		m = mm.(Model)
		if m.cur.url != "https://b.test/" || m.loading {
			t.Fatalf("reload=%v: forward did not show B: %s", reload, m.cur.url)
		}
		mm, _ = m.Update(late)
		m = mm.(Model)
		if m.cur.url != "https://b.test/" || len(m.back) != 1 || m.back[0].url != "https://a.test/" {
			t.Fatalf("reload=%v: late result replaced page: cur=%s back=%d", reload, m.cur.url, len(m.back))
		}
	}
}
