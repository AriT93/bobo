package ui

import (
	"reflect"
	"strings"
	"testing"

	"git.turetzky.org/bobo/bobo/internal/reader"
)

func handoffModel(t *testing.T, target string) Model {
	t.Helper()
	m := New(Config{Mode: reader.Page, Loader: &fakeBrowser{}})
	const pageURL = "https://example.test/start"
	raw := `<p><a href="` + target + `">handoff</a></p>`
	p, err := reader.Parse(raw, pageURL, "")
	if err != nil {
		t.Fatal(err)
	}
	m.show(&entry{url: pageURL, page: page(pageURL, raw), parsed: p, mode: reader.Page}, 0)
	m.selected = 1
	return m
}

func TestWebLinksToHandoffTargetsAskAndShowResolvedTarget(t *testing.T) {
	for _, target := range []string{"file:///tmp/readme.md", "man:printf(3)", "customapp://open/item"} {
		t.Run(target, func(t *testing.T) {
			m := handoffModel(t, target)
			m, cmd := press(m, "enter")
			if m.inputKind != inputConfirm || !strings.Contains(m.input.Prompt, target) || m.handoffTarget != target {
				t.Fatalf("prompt=%q target=%q cmd=%v", m.input.Prompt, m.handoffTarget, cmd != nil)
			}
		})
	}
}

func TestHandoffNavigationConfirmationYesAndNo(t *testing.T) {
	for _, answer := range []string{"y", "n"} {
		t.Run(answer, func(t *testing.T) {
			m := handoffModel(t, "man:printf(3)")
			m, _ = press(m, "enter")
			m, cmd := press(m, answer)
			if answer == "y" {
				if cmd == nil || m.loadingTo != "man:printf(3)" {
					t.Fatalf("yes did not navigate: target=%q cmd=%v", m.loadingTo, cmd != nil)
				}
			} else if cmd != nil || m.loading || m.handoffTarget != "" {
				t.Fatalf("no caused action: loading=%v target=%q cmd=%v", m.loading, m.handoffTarget, cmd != nil)
			}
		})
	}
}

func TestExplicitTargetsDoNotAsk(t *testing.T) {
	for _, target := range []string{"file:///tmp/readme.md", "man:printf(3)", "customapp://open/item"} {
		t.Run(target, func(t *testing.T) {
			m := New(Config{Loader: &fakeBrowser{}})
			for _, source := range []string{"typed", "bookmark", "history"} {
				m.inputKind = inputNone
				m.handoffTarget = ""
				cmd := m.load(target, false)
				if cmd == nil || m.inputKind == inputConfirm {
					t.Fatalf("%s target prompted or did not load", source)
				}
			}
		})
	}
}

func TestExternalOpenerConfirmationYesAndNo(t *testing.T) {
	for _, answer := range []string{"y", "n"} {
		t.Run(answer, func(t *testing.T) {
			m := handoffModel(t, "file:///tmp/readme.md")
			var got []string
			m.cfg.Opener = "viewer --new"
			m.cfg.StartOpener = func(argv []string) error { got = append([]string(nil), argv...); return nil }
			m, _ = press(m, "x")
			if m.inputKind != inputConfirm || !strings.Contains(m.input.Prompt, "file:///tmp/readme.md") {
				t.Fatal("x did not ask with target")
			}
			m, cmd := press(m, answer)
			if answer == "y" {
				if cmd == nil {
					t.Fatal("yes did not start opener")
				}
				m = runCmd(t, m, cmd)
				if !reflect.DeepEqual(got, []string{"viewer", "--new", "file:///tmp/readme.md"}) {
					t.Fatalf("argv=%q", got)
				}
			} else if cmd != nil || len(got) != 0 || m.loading {
				t.Fatalf("no caused action: argv=%q cmd=%v loading=%v", got, cmd != nil, m.loading)
			}
		})
	}
}

func TestOpenerRejectsInvalidOperands(t *testing.T) {
	for _, target := range []string{"not a url", "javascript:alert(1)", "file:", "https://user:pass@example.test/"} {
		t.Run(target, func(t *testing.T) {
			m := visualModel("page")
			m.cur.url = target
			m.cfg.Opener = "viewer"
			if cmd := m.openTarget(); cmd != nil || !m.statusErr || !strings.Contains(m.status, "invalid opener target") {
				t.Fatalf("target accepted: %q cmd=%v", target, cmd != nil)
			}
		})
	}
}
