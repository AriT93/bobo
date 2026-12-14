package ui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/bobo/bobo/internal/browser"
)

type archiveTestLoader struct{}

func (archiveTestLoader) Load(_ context.Context, u string) (*browser.Page, error) {
	switch u {
	case "https://example.test/dead":
		return nil, errors.New("unreachable")
	case "https://example.test/404":
		p := page(u, "<p>Page not found.</p>")
		p.HTTPStatus = 404
		return p, nil
	case "https://example.test/410":
		p := page(u, "<p>Page gone.</p>")
		p.HTTPStatus = 410
		return p, nil
	case "https://example.test/empty":
		return page(u, "<title>Empty</title>"), nil
	default:
		return page(u, `<p>Page contents and a <a href="https://example.test/selected">link</a>.</p>`), nil
	}
}

func TestArchiveKey(t *testing.T) {
	const replay = "https://web.archive.org/web/20190403100405id_/https://example.test/snapshot"
	for _, tc := range []struct {
		path, target     string
		hint, selectLink bool
	}{
		{"ok", "ok", false, false},
		{"ok", "selected", false, true},
		{"dead", "dead", true, false},
		{"404", "404", true, false},
		{"410", "410", true, false},
		{"empty", "empty", true, false},
	} {
		t.Run(tc.target, func(t *testing.T) {
			target := "https://example.test/" + tc.target
			m := New(Config{Loader: archiveTestLoader{}, Archive: func(_ context.Context, url, ts string) (string, string, error) {
				if url != target || ts != "" {
					t.Errorf("lookup = %s %s, want %s and an empty timestamp", url, ts, target)
				}
				return replay, "20190403100405", nil
			}})
			mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
			m = visit(mm.(Model), "https://example.test/"+tc.path)
			if got := strings.Contains(m.status, ", p a: archived copy"); got != tc.hint {
				t.Errorf("unexpected status %q", m.status)
			}
			if tc.selectLink {
				mm, _ = m.Update(key("]"))
				m = mm.(Model)
			}
			mm, cmd := updateSeq(m, ",", "p", "a")
			if cmd == nil {
				t.Fatal("archive key started no load")
			}
			mm, _ = mm.Update(cmd())
			m = mm.(Model)
			if !strings.Contains(m.View().Content, "[archive 2019-04-03]") {
				t.Errorf("missing archive marker, status %q", m.status)
			}
			for _, line := range []string{":ROAM_REFS: " + target, "#+source: " + target, "#+archived: " + replay} {
				if !strings.Contains(m.orgContent(), line+"\n") {
					t.Errorf("archive Org export missing %q", line)
				}
			}
			mm, cmd = m.Update(key("R"))
			mm, _ = mm.Update(cmd())
			if !strings.Contains(mm.View().Content, "[archive 2019-04-03]") {
				t.Error("reload lost the archive marker")
			}
		})
	}
}
