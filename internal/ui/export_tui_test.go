package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/bobo/bobo/internal/notion"
	"git.turetzky.org/bobo/bobo/internal/reader"
)

func tuiExportPage(t *testing.T) *entry {
	t.Helper()
	p, err := reader.Parse(`<p>body quote</p>`, "https://example.org/article", "Example title")
	if err != nil {
		t.Fatal(err)
	}
	return &entry{url: "https://example.org/article", parsed: p, res: p.Render(reader.Page, 80, false), mode: reader.Page}
}
func TestObsidianTUISave(t *testing.T) {
	vault := t.TempDir()
	m := New(Config{ObsidianVault: vault, ObsidianFolder: "Clippings"})
	m.cur = tuiExportPage(t)
	updated, _ := m.cmdSaveObsidian()
	m = updated.(Model)
	if !strings.Contains(m.status, filepathJoin(vault, "Clippings")) {
		t.Fatalf("saved path status: %q", m.status)
	}
	entries, err := os.ReadDir(filepathJoin(vault, "Clippings"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("vault files %v, %v", entries, err)
	}
}

func TestObsidianTUIAppend(t *testing.T) {
	for _, tt := range []struct {
		key, command, path string
		private            bool
	}{
		{"i", "selection.obsidian-inbox", "Quotes/Inbox.md", false},
		{"d", "selection.obsidian-daily", "Journal/today.md", true},
	} {
		t.Run(tt.key, func(t *testing.T) {
			vault := t.TempDir()
			configDir := filepath.Join(vault, ".obsidian")
			if err := os.Mkdir(configDir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(configDir, "daily-notes.json"), []byte(`{"folder":"Journal","format":"[today]","template":"Template"}`), 0600); err != nil {
				t.Fatal(err)
			}
			const template = "# {{date}}\n"
			if err := os.WriteFile(filepath.Join(vault, "Template.md"), []byte(template), 0600); err != nil {
				t.Fatal(err)
			}

			m := visualModel("first line", "second line")
			m.cfg.ObsidianVault, m.cfg.ObsidianInbox = vault, "Quotes/Inbox.md"
			m.cfg.Private = tt.private
			m.cfg.ObsidianOpen = "cli"
			m, cmd := pressSeq(m, ",", "e", tt.key)
			if cmd != nil {
				t.Fatal("append available outside visual mode")
			}
			m = keys(m, "V", "j")
			palette := m
			palette.palette = &commandPalette{mode: modeVisual}
			if rows := palette.paletteRows(tt.command); len(rows) != 1 || rows[0].command.ID != tt.command {
				t.Fatalf("palette rows = %v", rows)
			}
			m, cmd = pressSeq(m, ",", "e", tt.key)
			if cmd == nil || m.visual.active {
				t.Fatal("append did not start and exit visual mode")
			}
			updated, _ := m.Update(cmd())
			if got := updated.(Model).status; got != "appended to "+tt.path {
				t.Fatalf("status = %q", got)
			}
			body, err := os.ReadFile(filepath.Join(vault, filepath.FromSlash(tt.path)))
			want := "> first line\n> second line\n\n— [Title](https://example.org/) · "
			if tt.key == "d" {
				want = template + "\n" + want
			}
			if err != nil || !strings.HasPrefix(string(body), want) {
				t.Fatalf("note = %q, %v", body, err)
			}
		})
	}
}
func filepathJoin(parts ...string) string { return strings.Join(parts, string(os.PathSeparator)) }

func TestNotionConfirmationAndBackgroundSend(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "token-command-ran")
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("send did not use the command token")
		}
		if r.Method == http.MethodGet && r.URL.Path == "/v1/data_sources/source-title" {
			_, _ = w.Write([]byte(`{"properties":{"Name":{"type":"title"}}}`))
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if r.URL.Path != "/v1/pages" {
			t.Errorf("path %s", r.URL.Path)
		}
		if body["markdown"] != "body quote" {
			t.Errorf("markdown %v", body["markdown"])
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"url":"https://notion.so/new-page"}`))
	}))
	defer srv.Close()
	client := notion.New(notion.NewToken("test-token"))
	client.BaseURL = srv.URL
	m := New(Config{Notion: notion.Settings{
		DataSource: "source-title", TitleProp: "Name", URLProp: "URL",
		TokenCommand: []string{"sh", "-c", `: > "$1"; printf '%s\n' test-token`, "sh", marker},
	}, NotionClient: client})
	m.cur = tuiExportPage(t)
	updated, _ := updateSeq(m, ",", "e", "n")
	m = updated.(Model)
	if m.inputKind != inputConfirm || !strings.Contains(m.input.Prompt, "source-title") {
		t.Fatalf("missing confirmation: %q", m.input.Prompt)
	}
	updated, cmd := m.updateConfirm(tea.KeyPressMsg{Code: 'n', Text: "n"})
	m = updated.(Model)
	if cmd != nil || calls != 0 || !strings.Contains(m.status, "cancelled") {
		t.Fatalf("no confirmation must not send: %q calls=%d", m.status, calls)
	}
	updated, _ = updateSeq(m, ",", "e", "n")
	m = updated.(Model)
	updated, cmd = m.updateConfirm(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = updated.(Model)
	if cmd != nil || calls != 0 || m.notionPending {
		t.Fatalf("escape confirmation must not send: %q calls=%d", m.status, calls)
	}
	updated, _ = updateSeq(m, ",", "e", "n")
	m = updated.(Model)
	updated, cmd = m.updateConfirm(tea.KeyPressMsg{Code: 'y', Text: "y"})
	m = updated.(Model)
	if cmd == nil || !strings.Contains(m.status, "sending to Notion") {
		t.Fatalf("send did not start: %q", m.status)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("token command ran before the background send: %v", err)
	}
	msg := cmd().(notionSendMsg)
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("token command did not run: %v", err)
	}
	if msg.err != nil || msg.url != "https://notion.so/new-page" || !strings.Contains(msg.note, "URL") || calls != 2 {
		t.Fatalf("send result %#v calls=%d", msg, calls)
	}
	updated, _ = m.Update(msg)
	if status := updated.(Model).status; !strings.Contains(status, "URL") || !strings.Contains(status, msg.url) {
		t.Fatalf("missing URL-property note or new page URL in status %q", status)
	}
}

func TestNotionPrivateModeRefuses(t *testing.T) {
	m := New(Config{Private: true, Notion: notion.Settings{Token: notion.NewToken("test-token"), DataSource: "source"}})
	m.cur = tuiExportPage(t)
	updated, cmd := updateSeq(m, ",", "e", "n")
	m = updated.(Model)
	if cmd != nil || !strings.Contains(m.status, "private mode") || m.notionPending {
		t.Fatalf("private Notion send allowed: %q", m.status)
	}
}

func TestExportCommandsRegistered(t *testing.T) {
	for _, want := range []struct {
		mode, id string
		keys     []string
	}{
		{modeReading, "page.obsidian", []string{",", "e", "o"}},
		{modeReading, "page.notion", []string{",", "e", "n"}},
		{modeVisual, "selection.notion", []string{",", "e", "n"}},
	} {
		found := false
		for _, b := range currentUIKeymap().mapping.AllBindings() {
			if b.Mode == want.mode && b.Command == want.id && slices.Equal(b.Keys, want.keys) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s has no %s binding %v", want.id, want.mode, want.keys)
		}
	}
}
