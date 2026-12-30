package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/AriT93/bobo/internal/docs"
)

func TestBotCheckPageSetsHint(t *testing.T) {
	m := New(Config{EngineName: "bobo"})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	m = mm.(Model)
	mm, _ = m.Update(loadedMsg{seq: m.seq, entry: mustEntry(t, "https://www.google.com/sorry", "<html><body><p>Our systems have detected unusual traffic from your network.</p></body></html>")})
	got := mm.(Model)
	if !got.statusErr || !strings.Contains(got.status, ", p c opens it in Chrome") || strings.Contains(got.status, "loaded in") {
		t.Fatalf("status %q (err=%v)", got.status, got.statusErr)
	}
}

func TestEmptyHTTPRefusalAppearsInPageAndStatus(t *testing.T) {
	html := `<html><head><title>nytimes.com</title></head><body><script src="https://ct.captcha-delivery.com/c.js"></script><iframe src="https://geo.captcha-delivery.com/captcha/" title="DataDome CAPTCHA"></iframe></body></html>`
	e := mustEntry(t, "https://news.test/", html)
	e.page.HTTPStatus = 403
	e.page.Title = "nytimes.com"
	e.page.Doc.Kind = docs.HTML
	m := New(Config{EngineName: "bobo"})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	m = mm.(Model)
	mm, _ = m.Update(loadedMsg{seq: m.seq, entry: e})
	got := mm.(Model)
	if !got.statusErr || !strings.Contains(got.status, "news.test (HTTP 403, bot check)") || !strings.Contains(got.status, ", p c opens it in Chrome") {
		t.Fatalf("status %q (err=%v)", got.status, got.statusErr)
	}
	if !strings.Contains(strings.Join(got.cur.res.Plain, "\n"), "news.test (HTTP 403, bot check)") {
		t.Fatalf("page does not show refusal message: %#v", got.cur.res.Plain)
	}
	if got.cur.page.HTML != html {
		t.Fatal("refusal notice changed the captured page source")
	}
}

func TestRefusalMessageSuggestsChromeForOtherEngines(t *testing.T) {
	const source = `<html><head><title>nytimes.com</title></head><body></body></html>`
	for _, tc := range []struct {
		engine string
		want   bool
	}{{"bobo", true}, {"firefox", true}, {"chrome", false}} {
		e := mustEntry(t, "https://news.test/", source)
		e.page.HTTPStatus, e.page.Title = 403, "nytimes.com"
		m := New(Config{EngineName: tc.engine})
		mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
		m = mm.(Model)
		mm, _ = m.Update(loadedMsg{seq: m.seq, entry: e})
		got := mm.(Model)
		if strings.Contains(got.status, "opens it in Chrome") != tc.want {
			t.Errorf("engine %s status %q", tc.engine, got.status)
		}
	}
}

func TestShellQuoteURLRemovesControlsAndEscapesSingleQuotes(t *testing.T) {
	if got, want := shellQuoteURL("https://x.test/a'\nb"), `'https://x.test/a'\''b'`; got != want {
		t.Fatalf("shellQuoteURL() = %q, want %q", got, want)
	}
}

func TestNormalPageKeepsLoadedStatus(t *testing.T) {
	m := New(Config{})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	m = mm.(Model)
	mm, _ = m.Update(loadedMsg{seq: m.seq, entry: mustEntry(t, "https://ex.test/", "<html><body><p>A plain article about Go generics.</p></body></html>")})
	got := mm.(Model)
	if got.statusErr || !strings.HasPrefix(got.status, "loaded in") {
		t.Fatalf("status %q (err=%v)", got.status, got.statusErr)
	}
}
