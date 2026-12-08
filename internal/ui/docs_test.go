package ui

import (
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/ari/bobo/internal/reader"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// plainView is the current document as unstyled text with its title.
func plainView(m Model) string {
	if m.cur == nil || m.cur.res == nil {
		return ""
	}
	return m.cur.res.Title + "\n" + strings.Join(m.cur.res.Plain, "\n")
}

func fileURL(path string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
}

// Local Org notes load without any browser, r toggles formatted and
// source views, and a file: link opens the linked note in bobo.
func TestOrgNoteToggleAndFollow(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.org"), "#+title: Note A\n\n* Heading\nSee [[file:b.org][note b]].\n")
	writeFile(t, filepath.Join(dir, "b.org"), "#+title: Note B\n\nBody of b.\n")

	m := New(Config{Mode: reader.Page}) // no Loader and no StartLoader
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = visit(mm.(Model), fileURL(filepath.Join(dir, "a.org")))
	if m.cur == nil || m.statusErr {
		t.Fatalf("load failed: %q", m.status)
	}
	view := plainView(m)
	if m.cur.res.Mode != reader.Reader || !strings.Contains(view, "Note A") || !strings.Contains(view, "Heading\n──") || strings.Contains(view, "#+title") {
		t.Fatalf("want formatted view despite -page, got mode %v:\n%s", m.cur.res.Mode, view)
	}

	m, _ = press(m, "r")
	if view := plainView(m); !strings.Contains(view, "#+title: Note A") || !strings.Contains(view, "[[file:b.org][note b]]") || m.status != "source view" {
		t.Fatalf("r should show the source, status %q:\n%s", m.status, view)
	}
	if m.mode != reader.Page {
		t.Fatalf("source toggle changed the page-view preference to %v", m.mode)
	}
	m, _ = press(m, "r")
	if strings.Contains(plainView(m), "#+title") || m.status != "formatted view" {
		t.Fatalf("second r should restore the formatted view, status %q", m.status)
	}

	mm, _ = m.Update(key("]"))
	mm, cmd := mm.Update(key("enter"))
	if cmd == nil {
		t.Fatal("enter on the link started no load")
	}
	mm, _ = mm.Update(cmd())
	m = mm.(Model)
	if m.cur == nil || !strings.HasSuffix(m.cur.url, "/b.org") || !strings.Contains(plainView(m), "Body of b.") {
		t.Fatalf("follow did not open b.org: url %v status %q", m.cur.url, m.status)
	}
}

func TestMissingLocalNoteFails(t *testing.T) {
	m := New(Config{})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = visit(mm.(Model), fileURL(filepath.Join(t.TempDir(), "gone.md")))
	if !m.statusErr || !strings.Contains(m.status, "gone.md") {
		t.Fatalf("status %q", m.status)
	}
}

func TestOpenPromptLoadsGitURL(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	run := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.name", "Test")
	run("config", "user.email", "test@example.org")
	run("config", "commit.gpgsign", "false")
	writeFile(t, filepath.Join(dir, "file.txt"), "one\n")
	run("add", "--", "file.txt")
	run("commit", "-m", "first")
	m := New(Config{})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = mm.(Model)
	m, _ = press(m, "o")
	m = typeText(m, "git:HEAD")
	mm, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("enter started no git URL load")
	}
	msg := cmd()
	mm, _ = mm.Update(msg)
	m = mm.(Model)
	if m.cur == nil || m.cur.url != "git:HEAD" || m.statusErr || !strings.Contains(plainView(m), "file.txt") {
		t.Fatalf("git URL prompt load: url=%v status=%q view=%s", m.cur, m.status, plainView(m))
	}
}

func TestDirectoryPageChangesAndHistoryKeys(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	run := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.name", "Test")
	run("config", "user.email", "test@example.org")
	run("config", "commit.gpgsign", "false")
	writeFile(t, filepath.Join(dir, "file.txt"), "one\n")
	run("add", "--", "file.txt")
	run("commit", "-m", "first")
	writeFile(t, filepath.Join(dir, "file.txt"), "two\n")

	for _, tc := range []struct {
		key, wantURL, wantText string
	}{
		{"D", "git:diff", "two"},
		{"gl", "git:log", "first"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			m := New(Config{})
			m.cur = mustEntry(t, fileURL(dir), "<p>directory</p>")
			if tc.key == "D" {
				mm, cmd := m.Update(tea.KeyPressMsg{Code: 'D', Text: "D"})
				m = mm.(Model)
				if cmd == nil {
					t.Fatalf("D returned no command: %s", m.status)
				}
				mm, _ = m.Update(cmd())
				m = mm.(Model)
			} else {
				cmd := m.localGitURL(true)
				if cmd == nil {
					t.Fatalf("gl returned no command: %s", m.status)
				}
				mm, _ := m.Update(cmd())
				m = mm.(Model)
			}
			if m.cur == nil || !strings.HasPrefix(m.cur.url, tc.wantURL) || !strings.Contains(plainView(m), tc.wantText) {
				t.Fatalf("page URL=%v view=%s status=%q", m.cur, plainView(m), m.status)
			}
		})
	}
}
