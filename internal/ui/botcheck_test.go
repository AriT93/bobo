package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/AriT93/bobo/internal/docs"
)

func TestBotCheckPageSetsHint(t *testing.T) {
	m := New(Config{})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	m = mm.(Model)
	mm, _ = m.Update(loadedMsg{seq: m.seq, entry: mustEntry(t, "https://www.google.com/sorry", "<html><body><p>Our systems have detected unusual traffic from your network.</p></body></html>")})
	got := mm.(Model)
	if !got.statusErr || !strings.Contains(got.status, "-search") || strings.Contains(got.status, "loaded in") {
		t.Fatalf("status %q (err=%v)", got.status, got.statusErr)
	}
}

func TestEmptyHTTPRefusalAppearsInPageAndStatus(t *testing.T) {
	html := `<html><head><title>nytimes.com</title></head><body><script src="https://ct.captcha-delivery.com/c.js"></script><iframe src="https://geo.captcha-delivery.com/captcha/" title="DataDome CAPTCHA"></iframe></body></html>`
	e := mustEntry(t, "https://news.test/", html)
	e.page.HTTPStatus = 403
	e.page.Title = "nytimes.com"
	e.page.Doc.Kind = docs.HTML
	m := New(Config{})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	m = mm.(Model)
	mm, _ = m.Update(loadedMsg{seq: m.seq, entry: e})
	got := mm.(Model)
	if !got.statusErr || !strings.Contains(got.status, "HTTP 403, bot check") || !strings.Contains(got.status, "-engine chrome") {
		t.Fatalf("status %q (err=%v)", got.status, got.statusErr)
	}
	if !strings.Contains(strings.Join(got.cur.res.Plain, "\n"), "HTTP 403, bot check") {
		t.Fatalf("page does not show refusal message: %#v", got.cur.res.Plain)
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
