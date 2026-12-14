package ui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/bobo/bobo/internal/browser"
)

type sourceHistoryLoader struct{}

func (sourceHistoryLoader) Load(_ context.Context, u string) (*browser.Page, error) {
	var body strings.Builder
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&body, "<p>Section %d with text to scroll through.</p>", i)
	}
	return &browser.Page{URL: u, Title: "Source history", HTML: "<html><body>" + body.String() + "</body></html>", ServedSource: "<html><body><p>original response</p></body></html>", ServedCaptured: true}, nil
}

func TestServedSourceLinks(t *testing.T) {
	got := servedSourceLinks(`<a href="/next">Next</a><img src="/img.png"><form action="/send"></form><a href="javascript:alert(1)">bad</a>`, "https://example.test/a")
	if len(got) != 3 {
		t.Fatalf("links = %+v", got)
	}
	want := []string{"https://example.test/next", "https://example.test/img.png", "https://example.test/send"}
	for i := range want {
		if got[i].N != i+1 || got[i].URL != want[i] {
			t.Errorf("link %d = %+v", i, got[i])
		}
	}
}

func TestServedSourceHistoryBackAndForward(t *testing.T) {
	m := New(Config{Loader: sourceHistoryLoader{}})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	m = mm.(Model)
	m = visit(m, "https://example.test/page")
	m.vp.SetYOffset(8)
	wantY := m.vp.YOffset()
	if wantY == 0 {
		t.Fatal("fixture page did not scroll")
	}
	m, cmd := pressSeq(m, ",", "p", "u")
	if cmd == nil {
		t.Fatal("U did not start a source navigation")
	}
	m = runCmd(t, m, cmd)
	if len(m.back) != 1 || !m.cur.servedView {
		t.Fatalf("U did not push served source: back=%d served=%v", len(m.back), m.cur.servedView)
	}
	m, _ = press(m, "H")
	if m.cur.servedView || m.cur.url != "https://example.test/page" || m.vp.YOffset() != wantY {
		t.Fatalf("H returned to url=%s served=%v y=%d want %d", m.cur.url, m.cur.servedView, m.vp.YOffset(), wantY)
	}
	m, _ = press(m, "L")
	if !m.cur.servedView || len(m.back) == 0 {
		t.Fatalf("L did not return to served source: served=%v back=%d", m.cur.servedView, len(m.back))
	}
}

func TestServedSourceViewIsPerTab(t *testing.T) {
	loader := sourceHistoryLoader{}
	m := New(Config{Loader: loader})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	m = mm.(Model)
	m = visit(m, "https://example.test/served")
	m, cmd := pressSeq(m, ",", "p", "u")
	m = runCmd(t, m, cmd)
	if !m.cur.servedView {
		t.Fatal("U did not show served source")
	}

	m.newTab("")
	m.inputKind = inputNone
	m.tabs[m.activeTab].loader = loader
	m = runCmd(t, m, m.load("https://example.test/normal", false))
	if m.cur.served || m.cur.servedView {
		t.Fatal("normal page inherited served-source state")
	}
	if cmd := m.switchTab(0); cmd != nil {
		t.Fatal("switching to the cached served-source tab unexpectedly reloaded")
	}
	if !m.cur.served || !m.cur.servedView {
		t.Fatal("served-source tab lost its source view after switching")
	}
	if cmd := m.switchTab(1); cmd != nil {
		t.Fatal("switching to the cached normal tab unexpectedly reloaded")
	}
	if m.cur.served || m.cur.servedView {
		t.Fatal("normal tab inherited served-source state after switching")
	}
}
