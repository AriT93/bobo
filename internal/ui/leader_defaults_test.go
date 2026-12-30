package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/AriT93/bobo/internal/config"
	"github.com/AriT93/bobo/internal/notion"
)

// This file pins the grouped leader layout with a fixed, reviewed table. It
// does not read the defaults back from the code under test.

type keyFixture struct {
	name  string
	mode  string
	model func(*testing.T) Model
}

func defaultKeyFixtures() []keyFixture {
	return []keyFixture{
		{"normal", modeReading, func(t *testing.T) Model { return followModel(t) }},
		{"visual", modeVisual, func(t *testing.T) Model {
			m := visualModel("one", "two")
			m.startVisual(false)
			return m
		}},
		{"diff", modeDiff, func(t *testing.T) Model { return diffTestModel(t, 100) }},
		{"pr", modePR, prOverviewKeyModel},
		{"pr diff", modeDiff, prDiffKeyModel},
		{"feeds", modeFeeds, func(t *testing.T) Model { m := followModel(t); m.feedPage = true; return m }},
		{"help", modeHelp, func(t *testing.T) Model { m := followModel(t); m.showHelp = true; return m }},
		{"info", modeInfo, func(t *testing.T) Model { m := followModel(t); m.showInfo = true; return m }},
	}
}

func (f keyFixture) build(t *testing.T) Model {
	t.Helper()
	m := f.model(t)
	if got := m.keyMode(); got != f.mode {
		t.Fatalf("%s fixture is in mode %s, want %s", f.name, got, f.mode)
	}
	return m
}

// inheritsNormal lists the fixtures that use the normal-mode bindings.
func inheritsNormal(name string) bool {
	return !slices.Contains([]string{"visual", "help", "info"}, name)
}

// keyPress builds the message for a key name such as "E" or "shift+e".
func keyPress(name string) tea.KeyPressMsg {
	if r, ok := strings.CutPrefix(name, "shift+"); ok && len(r) == 1 {
		return tea.KeyPressMsg{Code: rune(r[0]), Mod: tea.ModShift}
	}
	return key(name)
}

// pressNames presses each key in order and returns the final model.
func pressNames(m Model, names ...string) Model {
	for _, name := range names {
		next, _ := m.Update(keyPress(name))
		m = next.(Model)
	}
	return m
}

// leaderEntry is one reviewed default: the keys after the leader and the
// command each mode family runs. An empty command means the sequence is not
// installed there.
type leaderEntry struct {
	keys   string
	normal string // normal, diff, PR overview, PR diff and feeds
	visual string
}

var leaderManifest = []leaderEntry{
	{"o c", "org.protocol", "org.protocol"},
	{"o e", "org.export", ""},
	{"o o", "org.export-open", ""},
	{"o i", "", "org.inbox"},
	{"e o", "page.obsidian", ""},
	{"e n", "page.notion", "selection.notion"},
	{"e i", "", "selection.obsidian-inbox"},
	{"e d", "", "selection.obsidian-daily"},
	{"g d", "git.changes", ""},
	{"g l", "git.history", ""},
	{"a b", "auth.visible-browser", ""},
	{"a p", "auth.password-manager", ""},
	{"p a", "archive.open", ""},
	{"p c", "page.open-chrome", ""},
	{"p s", "page.save-source", ""},
	{"p u", "view.source", ""},
	{"p t", "view.live", ""},
}

// wantFor is the command a manifest entry runs in a fixture.
func (e leaderEntry) wantFor(fx keyFixture) string {
	switch {
	case fx.mode == modeVisual:
		return e.visual
	case inheritsNormal(fx.name):
		return e.normal
	}
	return ""
}

// migratedCommands are the commands whose default keys moved.
var migratedCommands = []string{
	"org.protocol", "org.export", "org.export-open", "org.inbox", "page.obsidian",
	"page.notion", "selection.notion", "git.changes", "git.history",
	"auth.visible-browser", "auth.password-manager", "archive.open", "page.open-chrome",
	"page.save-source", "view.source", "view.live",
	"selection.obsidian-inbox", "selection.obsidian-daily",
}

// migratedOnly drops everything but the migrated commands. Overlays without
// the groups still treat later keys as fresh input, so only the integrations
// are checked there.
func migratedOnly(ids []string) []string {
	return slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !slices.Contains(migratedCommands, id) })
}

func manifestKeys(leader, rest string) []string {
	return append([]string{leader}, strings.Fields(rest)...)
}

func TestLeaderManifestRunsEachCommandOnce(t *testing.T) {
	for _, fx := range defaultKeyFixtures() {
		t.Run(fx.name, func(t *testing.T) {
			invoked := recordCommands(t)
			for _, e := range leaderManifest {
				want := e.wantFor(fx)
				pressNames(fx.build(t), manifestKeys(",", e.keys)...)
				got := invoked()
				if want == "" {
					if got = migratedOnly(got); len(got) != 0 {
						t.Errorf(", %s ran %v, want no integration", e.keys, got)
					}
				} else if !slices.Equal(got, []string{want}) {
					t.Errorf(", %s ran %v, want [%s]", e.keys, got, want)
				}
			}
		})
	}
}

func TestLeaderGroupPrefixesRunNothing(t *testing.T) {
	prefixes := [][]string{{","}, {",", "o"}, {",", "e"}, {",", "g"}, {",", "a"}, {",", "p"}}
	for _, fx := range defaultKeyFixtures() {
		t.Run(fx.name, func(t *testing.T) {
			invoked := recordCommands(t)
			for _, prefix := range prefixes {
				m := pressNames(fx.build(t), prefix...)
				if got := invoked(); len(got) != 0 {
					t.Errorf("%v ran %v", prefix, got)
				}
				if len(prefix) == 1 && fx.mode != modeFollow && !slices.Equal(m.pendingSeq, prefix) {
					t.Errorf("%v left pending=%v", prefix, m.pendingSeq)
				}
			}
		})
	}
}

func TestLeaderInvalidGroupContinuationsRunNothing(t *testing.T) {
	invalid := [][]string{
		{",", "o", "d"}, {",", "o", "q"}, {",", "e", "x"}, {",", "e", "q"},
		{",", "g", "x"}, {",", "g", "q"}, {",", "a", "q"}, {",", "p", "q"}, {",", "p", "d"},
		{",", "x"},
	}
	for _, fx := range defaultKeyFixtures() {
		t.Run(fx.name, func(t *testing.T) {
			invoked := recordCommands(t)
			for _, keys := range invalid {
				m := pressNames(fx.build(t), keys...)
				got := invoked()
				if fx.mode == modeHelp || fx.mode == modeInfo {
					// These overlays have no groups, so the third key is fresh
					// input. No integration may run.
					if got = migratedOnly(got); len(got) != 0 {
						t.Errorf("%v ran %v", keys, got)
					}
					continue
				}
				if len(got) != 0 {
					t.Errorf("%v ran %v", keys, got)
				}
				if len(m.pendingSeq) != 0 || !strings.Contains(m.status, "unknown sequence") {
					t.Errorf("%v: pending=%v status=%q", keys, m.pendingSeq, m.status)
				}
				// The next independent key starts fresh.
				pressNames(m, "j")
				if got := invoked(); len(got) != 1 {
					t.Errorf("%v: fresh j ran %v", keys, got)
				}
			}
		})
	}
}

// retiredKeys are the old spellings, as reviewed, with the command each used
// to run and whether it started with the eager g prefix.
var retiredKeys = []struct {
	keys []string
	cmd  string
}{
	{[]string{"g", "c"}, "org.protocol"}, {[]string{"c"}, "org.protocol"},
	{[]string{"E"}, "org.export"}, {[]string{"shift+e"}, "org.export"},
	{[]string{"C"}, "org.export-open"}, {[]string{"shift+c"}, "org.export-open"},
	{[]string{"a"}, "org.inbox"},
	{[]string{"g", "O"}, "page.obsidian"}, {[]string{"g", "N"}, "page.notion"},
	{[]string{"D"}, "git.changes"}, {[]string{"g", "l"}, "git.history"},
	{[]string{"B"}, "auth.visible-browser"}, {[]string{"shift+b"}, "auth.visible-browser"},
	{[]string{"P"}, "auth.password-manager"}, {[]string{"shift+p"}, "auth.password-manager"},
	{[]string{"A"}, "archive.open"}, {[]string{"shift+a"}, "archive.open"},
	{[]string{"S"}, "page.save-source"}, {[]string{"shift+s"}, "page.save-source"},
	{[]string{"U"}, "view.source"}, {[]string{"shift+u"}, "view.source"},
	{[]string{"T"}, "view.live"},
}

// retiredInMode reports whether an old spelling is meant to be inert in a mode.
// Plain "a" is the page-info feed key in normal mode and "c" centers text, so
// only the visual forms of those two were retired.
func retiredInMode(keys []string, mode string) bool {
	if keys[0] == "g" && len(keys) == 2 {
		switch mode {
		case modeHelp, modeInfo:
			// These overlays have no g prefix. The second stroke is its own key.
			return false
		case modeVisual:
			// Only the selection Notion form existed in visual mode.
			return keys[1] == "N"
		}
	}
	if len(keys) == 1 && (keys[0] == "a" || keys[0] == "c") {
		return mode == modeVisual
	}
	return true
}

func TestRetiredKeysAreInert(t *testing.T) {
	for _, fx := range defaultKeyFixtures() {
		t.Run(fx.name, func(t *testing.T) {
			invoked := recordCommands(t)
			for _, old := range retiredKeys {
				if !retiredInMode(old.keys, fx.mode) {
					continue
				}
				pressNames(fx.build(t), old.keys...)
				got := invoked()
				// The eager g still goes to the top of the page.
				if old.keys[0] == "g" {
					got = slices.DeleteFunc(got, func(id string) bool { return id == "nav.top" })
				}
				if len(got) != 0 {
					t.Errorf("%v ran %v, want it inert (was %s)", old.keys, got, old.cmd)
				}
			}
		})
	}
}

// legacySnippet returns the TOML block from the migration section of
// docs/config.md, so the documented snippet is the one under test.
func legacySnippet(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "config.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(string(raw), "### Migrating from the old keys")
	if !ok {
		t.Fatal("docs/config.md has no migration section")
	}
	_, block, ok := strings.Cut(after, "```toml\n")
	if !ok {
		t.Fatal("migration section has no toml block")
	}
	snippet, _, ok := strings.Cut(block, "```")
	if !ok {
		t.Fatal("unterminated toml block")
	}
	return snippet
}

func configuredFromTOML(t *testing.T, toml string) config.Keys {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	file, _, err := config.Load(path, true)
	if err != nil {
		t.Fatalf("snippet does not parse: %v", err)
	}
	return file.Keys
}

func TestLegacyKeySnippetRestoresOldKeys(t *testing.T) {
	keys := configuredFromTOML(t, legacySnippet(t))
	km, err := ConfiguredKeymap(keys.Leader, keys.Modes)
	if err != nil {
		t.Fatalf("snippet does not compile: %v", err)
	}
	for _, fx := range defaultKeyFixtures() {
		t.Run(fx.name, func(t *testing.T) {
			invoked := recordCommands(t)
			for _, old := range retiredKeys {
				if !retiredInMode(old.keys, fx.mode) {
					continue
				}
				// Visual mode restores only its own three keys.
				visualOld := slices.ContainsFunc([][]string{{"c"}, {"a"}, {"g", "N"}}, func(k []string) bool { return slices.Equal(k, old.keys) })
				want := old.cmd
				switch {
				case fx.mode == modeVisual && visualOld:
					if slices.Equal(old.keys, []string{"g", "N"}) {
						want = "selection.notion"
					}
				case fx.mode == modeHelp:
					// The help overlay falls back to normal bindings, as it does
					// for any other user binding, except the visible browser.
					if old.cmd == "auth.visible-browser" {
						want = ""
					}
				case fx.mode == modeVisual || fx.mode == modeInfo:
					want = ""
				case visualOld && !slices.Equal(old.keys, []string{"g", "N"}):
					// Plain "c" and "a" are not retired in normal mode.
					continue
				}
				m := fx.build(t)
				m.cfg.Keymap = km
				pressNames(m, old.keys...)
				got := invoked()
				if old.keys[0] == "g" && fx.mode != modeVisual {
					got = slices.DeleteFunc(got, func(id string) bool { return id == "nav.top" })
				}
				switch {
				case want == "" && len(got) != 0:
					t.Errorf("%v ran %v, want nothing", old.keys, got)
				case want != "" && !slices.Equal(got, []string{want}):
					t.Errorf("%v ran %v, want [%s]", old.keys, got, want)
				}
			}
		})
	}
}

func TestLegacySnippetKeepsNewSequences(t *testing.T) {
	keys := configuredFromTOML(t, legacySnippet(t))
	km, err := ConfiguredKeymap(keys.Leader, keys.Modes)
	if err != nil {
		t.Fatal(err)
	}
	invoked := recordCommands(t)
	for _, fx := range defaultKeyFixtures()[:2] {
		for _, e := range leaderManifest {
			want := e.wantFor(fx)
			if want == "" {
				continue
			}
			m := fx.build(t)
			m.cfg.Keymap = km
			pressNames(m, manifestKeys(",", e.keys)...)
			if got := invoked(); !slices.Equal(got, []string{want}) {
				t.Errorf("%s: , %s ran %v, want [%s]", fx.name, e.keys, got, want)
			}
		}
	}
}

func TestSemicolonLeaderMovesEveryGroup(t *testing.T) {
	leader := ";"
	km, err := ConfiguredKeymap(&leader, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, fx := range defaultKeyFixtures() {
		t.Run(fx.name, func(t *testing.T) {
			invoked := recordCommands(t)
			for _, e := range leaderManifest {
				want := e.wantFor(fx)
				m := fx.build(t)
				m.cfg.Keymap = km
				pressNames(m, manifestKeys(";", e.keys)...)
				got := invoked()
				if want == "" {
					got = migratedOnly(got)
				}
				if want == "" && len(got) != 0 || want != "" && !slices.Equal(got, []string{want}) {
					t.Errorf("; %s ran %v, want %q", e.keys, got, want)
				}
				// The old comma chain no longer reaches the command.
				m = fx.build(t)
				m.cfg.Keymap = km
				pressNames(m, manifestKeys(",", e.keys)...)
				if got := migratedOnly(invoked()); len(got) != 0 {
					t.Errorf(", %s still ran %v with leader ;", e.keys, got)
				}
			}
			// The double leader opens the palette and the leader help still works.
			m := fx.build(t)
			m.cfg.Keymap = km
			pressNames(m, ";", ";")
			if got := invoked(); !slices.Equal(got, []string{"palette.open"}) {
				t.Errorf(";; ran %v", got)
			}
			pressNames(m, ",", ",")
			if got := invoked(); slices.Contains(got, "palette.open") {
				t.Errorf(",, still opens the palette")
			}
		})
	}
}

func TestLeaderHintsListGroupMembers(t *testing.T) {
	m := pressNames(followModel(t), ",")
	for _, want := range []string{"o", "e", "g", "a", "p"} {
		if !strings.Contains(m.status, "  "+want+" ") && !strings.Contains(m.status, "  "+want) {
			t.Errorf("leader hint %q lacks group %s", m.status, want)
		}
	}
	m = pressNames(followModel(t), ",", "p")
	for _, want := range []string{"a open Wayback copy", "s save captured DOM", "u open served source", "t toggle live updates"} {
		if !strings.Contains(m.status, want) {
			t.Errorf("p group hint %q lacks %q", m.status, want)
		}
	}
}

func notionModel(t *testing.T, private bool) Model {
	t.Helper()
	m := visualModel("quote me")
	m.cfg.Private = private
	m.cfg.Notion.Token = notion.NewToken("test-token")
	m.cfg.Notion.DataSource = "source-title"
	return m
}

// The Notion keys keep their confirmation, cancellation and private-mode
// refusal when reached through the leader sequences.
func TestNotionLeaderKeysKeepSafety(t *testing.T) {
	t.Run("selection confirms and cancels", func(t *testing.T) {
		m := pressNames(notionModel(t, false), "V")
		next, cmd := updateSeq(m, ",", "e", "n")
		m = next.(Model)
		if cmd != nil || m.inputKind != inputConfirm || !m.notionPending || !strings.Contains(m.input.Prompt, "source-title") {
			t.Fatalf("no confirmation: kind=%v pending=%v prompt=%q", m.inputKind, m.notionPending, m.input.Prompt)
		}
		next, cmd = m.updateConfirm(key("n"))
		m = next.(Model)
		if cmd != nil || m.notionPending || !strings.Contains(m.status, "cancelled") {
			t.Fatalf("cancel sent: status=%q pending=%v", m.status, m.notionPending)
		}
	})
	t.Run("selection private mode", func(t *testing.T) {
		m := pressNames(notionModel(t, true), "V")
		next, cmd := updateSeq(m, ",", "e", "n")
		m = next.(Model)
		if cmd != nil || m.notionPending || m.inputKind == inputConfirm || !strings.Contains(m.status, "private mode") {
			t.Fatalf("private selection send allowed: %q", m.status)
		}
	})
	t.Run("page escape cancels", func(t *testing.T) {
		m := notionModel(t, false)
		m.cur = tuiExportPage(t)
		next, _ := updateSeq(m, ",", "e", "n")
		m = next.(Model)
		if m.inputKind != inputConfirm {
			t.Fatalf("no confirmation: %q", m.status)
		}
		next, cmd := m.updateConfirm(tea.KeyPressMsg{Code: tea.KeyEscape})
		m = next.(Model)
		if cmd != nil || m.notionPending {
			t.Fatalf("escape sent: %q", m.status)
		}
	})
}

// Runtime help, the palette and the generated key reference all spell the
// full sequence, not just its last stroke.
func TestLeaderSequencesAgreeAcrossSurfaces(t *testing.T) {
	keysDoc, err := os.ReadFile(filepath.Join("..", "..", "docs", "keys.md"))
	if err != nil {
		t.Fatal(err)
	}
	help := followModel(t).runtimeHelp()
	rowKeys := map[string]map[string][]string{modeReading: {}, modeVisual: {}}
	for mode := range rowKeys {
		m := followModel(t)
		m.palette = &commandPalette{mode: mode}
		for _, row := range m.paletteRows("") {
			rowKeys[mode][row.command.ID] = row.keys
		}
	}
	entries := map[string][]KeymapEntry{}
	for _, e := range DefaultKeymapEntries() {
		entries[e.ID] = append(entries[e.ID], e)
	}
	for _, e := range leaderManifest {
		for _, c := range []struct{ mode, cmd, prefix string }{
			{modeReading, e.normal, ""}, {modeVisual, e.visual, "[visual] "},
		} {
			if c.cmd == "" {
				continue
			}
			label := c.prefix + ", " + e.keys
			if !strings.Contains(help, label) || !strings.Contains(help, "["+c.cmd+"]") {
				t.Errorf("runtime help lacks %q for %s", label, c.cmd)
			}
			// The visual palette lists its own keys without the mode tag.
			want := ", " + e.keys
			if c.mode == modeReading {
				want = label
			}
			if !slices.Contains(rowKeys[c.mode][c.cmd], want) {
				t.Errorf("%s palette keys for %s = %q, want %q", c.mode, c.cmd, rowKeys[c.mode][c.cmd], want)
			}
			var doc bool
			for _, line := range strings.Split(string(keysDoc), "\n") {
				if strings.Contains(line, "("+c.cmd+")") && strings.Contains(line, label) {
					doc = true
				}
			}
			if !doc {
				t.Errorf("docs/keys.md lacks %q for %s", label, c.cmd)
			}
			found := slices.ContainsFunc(entries[c.cmd], func(d KeymapEntry) bool {
				mode := "reading"
				if c.mode == modeVisual {
					mode = modeVisual
				}
				return d.Mode == mode && slices.Equal(d.Keys, append([]string{","}, strings.Fields(e.keys)...))
			})
			if !found {
				t.Errorf("default entries lack %s %v", c.cmd, e.keys)
			}
		}
	}
}

// A retired g form is inert. The eager g has already jumped, and the
// second stroke does nothing else.
func TestRetiredGFormsAreInert(t *testing.T) {
	for _, keys := range [][]string{{"g", "c"}, {"g", "O"}, {"g", "N"}, {"g", "l"}} {
		invoked := recordCommands(t)
		m := pressNames(followModel(t), keys...)
		if got := invoked(); !slices.Equal(got, []string{"nav.top"}) || m.status != "" || len(m.pendingSeq) != 0 {
			t.Errorf("%v: ran %v status=%q pending=%v", keys, got, m.status, m.pendingSeq)
		}
	}
}

// Text contexts never get the specialist groups. Follow filters, the diff
// file picker and the palette query take their text literally.
func TestSpecialistGroupsAbsentFromTextModes(t *testing.T) {
	km := currentUIKeymap().effective
	for _, id := range migratedCommands {
		for _, b := range km.Bindings(modeFollow) {
			if b.Command == id {
				t.Errorf("follow mode binds %s at %v", id, b.Keys)
			}
		}
	}
}

// The leader starts a fresh sequence after a g prefix or armed bracket.
func TestLeaderRestartsAfterPendingPrefix(t *testing.T) {
	for _, prefix := range []string{"g", "]", "["} {
		invoked := recordCommands(t)
		pressNames(followModel(t), prefix, ",", "p", "a")
		got := invoked()
		if len(got) == 0 || got[len(got)-1] != "archive.open" {
			t.Errorf("%s then , p a ran %v", prefix, got)
		}
	}
}
