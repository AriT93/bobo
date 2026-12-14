package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/docs"
	"git.turetzky.org/bobo/bobo/internal/reader"
)

// recordCommands replaces every command handler with a recorder for the
// rest of the test and returns the IDs invoked so far.
func recordCommands(t *testing.T) func() []string {
	t.Helper()
	cmds := currentUIKeymap().commands
	saved := make(map[string]commandHandler, len(cmds))
	var got []string
	for id, h := range cmds {
		saved[id] = h
		cmds[id] = func(m Model, _ commandArgs) (tea.Model, tea.Cmd) {
			got = append(got, id)
			return m, nil
		}
	}
	t.Cleanup(func() {
		for id, h := range saved {
			cmds[id] = h
		}
	})
	return func() []string {
		out := got
		got = nil
		return out
	}
}

func prOverviewKeyModel(t *testing.T) Model {
	t.Helper()
	const overview = "https://github.com/o/r/pull/3"
	m := New(Config{})
	m.width, m.height = 90, 20
	m.cur = mustEntry(t, overview, "<h1>PR</h1>")
	m.cur.res = m.cur.parsed.Render(reader.Reader, 90, false)
	m.cur.page = &browser.Page{Doc: docs.Info{Meta: docs.Meta{
		PR:          &docs.PRMeta{URL: overview},
		OverviewURL: overview,
		CommitIndex: -1,
		Commits:     []docs.CommitNav{{URL: overview + "/commits/aaaaaaa", Label: "First"}},
	}}}
	return m
}

// A PR diff is in diff mode, so its PR controls arrive through the normal
// input layer. Moving or retiring those keys must keep them reachable here.
func TestPRAndDiffKeysReachTheirCommands(t *testing.T) {
	pr := map[string]string{"J": "pr.next-commit", "K": "pr.previous-commit", "p": "pr.pick", "X": "pr.review"}
	diff := map[string]string{"s": "diff.layout", "W": "diff.whitespace", "F": "diff.filter", "}": "diff.next-hunk", "{": "diff.previous-hunk"}
	for _, fx := range []struct {
		name  string
		mode  string
		model func(*testing.T) Model
		keys  []map[string]string
	}{
		{"PR diff", modeDiff, prDiffKeyModel, []map[string]string{pr, diff}},
		{"PR overview", modePR, prOverviewKeyModel, []map[string]string{pr}},
	} {
		t.Run(fx.name, func(t *testing.T) {
			if got := fx.model(t).keyMode(); got != fx.mode {
				t.Fatalf("keyMode = %s, want %s", got, fx.mode)
			}
			invoked := recordCommands(t)
			for _, keys := range fx.keys {
				for key, want := range keys {
					m := fx.model(t)
					m.Update(tea.KeyPressMsg{Code: rune(key[0]), Text: key})
					if got := invoked(); len(got) != 1 || got[0] != want {
						t.Errorf("%s ran %v, want [%s]", key, got, want)
					}
				}
			}
		})
	}
}
