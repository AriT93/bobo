package ui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/reader"
	"git.turetzky.org/bobo/bobo/internal/siterules"
)

type siteTestLoader struct {
	url, waitFor string
	settle       *time.Duration
}

func (l *siteTestLoader) Load(_ context.Context, url string) (*browser.Page, error) {
	l.url, l.waitFor, l.settle = url, "", nil
	return page(url, "<main><p>keep me</p><p class=ad>strip me</p></main><p>outside selection</p>"), nil
}

func (l *siteTestLoader) loadSite(ctx context.Context, url string, settle *time.Duration, waitFor string) (*browser.Page, error) {
	p, err := l.Load(ctx, url)
	l.settle, l.waitFor = settle, waitFor
	return p, err
}

func TestSiteRuleNavigationAndReload(t *testing.T) {
	rules, err := siterules.Compile([]siterules.Spec{
		{Match: "source.test", Rewrite: []string{"source", "dest"}, WaitFor: "main", Settle: "0s", Select: "main", Strip: []string{".ad"}},
		{Match: "dest.test", Rewrite: []string{"dest", "source"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	l := &siteTestLoader{}
	m := New(Config{Loader: l, SiteRules: rules})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = visit(mm.(Model), "https://source.test/topic")
	for range 2 {
		if l.url != "https://dest.test/topic" || l.waitFor != "main" || l.settle == nil || *l.settle != 0 {
			t.Errorf("load: %s with wait_for=%q settle=%v", l.url, l.waitFor, l.settle)
		}
		if m.cur.res.Mode != reader.Page {
			t.Errorf("select mode: %s", m.cur.res.Mode)
		}
		out := m.View().Content
		if !strings.Contains(out, "[rule: source.test]") || !strings.Contains(out, "keep me") ||
			strings.Contains(out, "strip me") || strings.Contains(out, "outside selection") {
			t.Errorf("view: %s", out)
		}
		updated, cmd := press(m, "R")
		mm, _ = updated.Update(cmd())
		m = mm.(Model)
	}
	m = visit(m, "https://unmatched.test/")
	if l.url != "https://unmatched.test/" || l.waitFor != "" || strings.Contains(m.View().Content, "[rule:") {
		t.Errorf("settings carried to unmatched URL: %s, %q, %s", l.url, l.waitFor, m.View().Content)
	}
}
