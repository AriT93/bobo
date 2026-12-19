package export

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMomentDate(t *testing.T) {
	date := time.Date(2026, 1, 3, 14, 5, 7, 0, time.FixedZone("test", -8*60*60))
	for _, tt := range []struct{ format, want string }{
		{"YYYY/MM/YYYY-MM-DD", "2026/01/2026-01-03"},
		{"dddd, MMMM Do YYYY", "Saturday, January 3rd 2026"},
		{"[Today is] dddd [YYYY/MM]", "Today is Saturday YYYY/MM"},
		{"YYYYMMDD YY MMM M DDDD DDD DD D ddd dd d", "20260103 26 Jan 1 003 3 03 3 Sat Sa 6"},
		{"HH H hh h mm ss A a Q W WW gggg GGGG", "14 14 02 2 05 07 PM pm 1 1 01 2026 2026"},
	} {
		got, err := momentDate(tt.format, date)
		if err != nil || got != tt.want {
			t.Errorf("%q = %q, %v, want %q", tt.format, got, err, tt.want)
		}
	}
	for _, tt := range []struct {
		day  int
		want string
	}{{1, "1st"}, {2, "2nd"}, {11, "11th"}, {12, "12th"}, {13, "13th"}, {21, "21st"}, {22, "22nd"}, {23, "23rd"}} {
		got, err := momentDate("Do", date.AddDate(0, 0, tt.day-date.Day()))
		if got != tt.want || err != nil {
			t.Errorf("ordinal day %d = %q, %v, want %q", tt.day, got, err, tt.want)
		}
	}
	// The local calendar date, English week year, and ISO week year can differ.
	boundary := time.Date(2022, 1, 1, 23, 0, 0, 0, date.Location())
	if got, err := momentDate("YYYY-MM-DD gggg GGGG-WW", boundary); got != "2022-01-01 2022 2021-52" || err != nil {
		t.Fatalf("week years = %q, %v", got, err)
	}
	for _, token := range []string{"ZZ", "SSS", "Qo", "MMMMM", "[unclosed"} {
		if _, err := momentDate("YYYY "+token, date); err == nil || !strings.Contains(err.Error(), token) {
			t.Errorf("token %q: %v", token, err)
		}
	}
}

func TestObsidianInboxAppend(t *testing.T) {
	vault := t.TempDir()
	now := time.Date(2026, 12, 19, 14, 5, 0, 0, time.Local)
	quote := ObsidianQuote("first selected line\nsecond selected line", "https://page.url", "Page title", now)
	const want = "> first selected line\n> second selected line\n\n— [Page title](https://page.url) · 2026-12-19 14:05\n"
	if quote != want {
		t.Fatalf("quote = %q, want %q", quote, want)
	}
	for range 2 {
		path, err := AppendObsidianInbox(vault, "Notes/Inbox.md", quote)
		if err != nil || path != "Notes/Inbox.md" {
			t.Fatalf("path = %q, %v", path, err)
		}
	}
	assertObsidianContents(t, vault, "Notes/Inbox.md", "\n"+want+"\n"+want)
	if path, err := AppendObsidianInbox(vault, "", quote); err != nil || path != "Inbox.md" {
		t.Fatalf("default path = %q, %v", path, err)
	}
	if _, err := AppendObsidianInbox(vault, "../outside.md", quote); err == nil {
		t.Fatal("accepted a path outside the vault")
	}
	if runtime.GOOS != "windows" {
		outside := t.TempDir()
		if err := os.Symlink(outside, filepath.Join(vault, "Outside")); err != nil {
			t.Fatal(err)
		}
		if _, err := AppendObsidianInbox(vault, "Outside/test.md", quote); err == nil {
			t.Fatal("accepted a directory symlink outside the vault")
		}
	}
}

func TestObsidianDailyAppend(t *testing.T) {
	vault := t.TempDir()
	now := time.Date(2026, 12, 19, 23, 30, 0, 0, time.FixedZone("test", -8*60*60))
	const entry = "> quote\n"
	const defaultDaily = "2026-12-19.md"
	config := filepath.Join(vault, ".obsidian", "daily-notes.json")
	if err := os.MkdirAll(config, 0700); err != nil {
		t.Fatal(err)
	}
	// A directory in place of the JSON file is unreadable.
	if path, err := AppendObsidianDaily(vault, entry, now); path != defaultDaily || err != nil {
		t.Fatalf("default daily = %q, %v", path, err)
	}
	assertObsidianContents(t, vault, defaultDaily, "\n"+entry)
	if err := os.Remove(config); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte(`{"folder":"dailies","format":"YYYY/MM/YYYY-MM-DD","template":"Daily Template"}`), 0600); err != nil {
		t.Fatal(err)
	}
	template := filepath.Join(vault, "Daily Template.md")
	const initial = "# {{date}}\r\n\r\nStart here"
	if err := os.WriteFile(template, []byte(initial), 0600); err != nil {
		t.Fatal(err)
	}
	const daily = "dailies/2026/12/2026-12-19.md"
	if path, err := AppendObsidianDaily(vault, entry, now); path != daily || err != nil {
		t.Fatalf("daily = %q, %v", path, err)
	}
	if err := os.Remove(template); err != nil {
		t.Fatal(err)
	}
	if path, err := AppendObsidianDaily(vault, entry, now); path != daily || err != nil {
		t.Fatalf("existing daily = %q, %v", path, err)
	}
	assertObsidianContents(t, vault, daily, initial+"\n\n"+entry+"\n"+entry)

	if err := os.WriteFile(config, []byte(`{"format":"YYYY ZZ"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := AppendObsidianDaily(vault, entry, now); err == nil || !strings.Contains(err.Error(), `token "ZZ"`) {
		t.Fatalf("unsupported format = %v", err)
	}
}

func TestObsidianConcurrentAppends(t *testing.T) {
	vault := t.TempDir()
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			if _, err := AppendObsidianInbox(vault, "notes/Inbox.md", fmt.Sprintf("> quote %d\n\n— source %d\n", i, i)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	got, err := os.ReadFile(filepath.Join(vault, "notes", "Inbox.md"))
	if err != nil {
		t.Fatal(err)
	}
	for i := range 12 {
		if entry := fmt.Sprintf("\n> quote %d\n\n— source %d\n", i, i); strings.Count(string(got), entry) != 1 {
			t.Errorf("missing or duplicate %q in %q", entry, got)
		}
	}
}

func assertObsidianContents(t *testing.T, vault, path, want string) {
	t.Helper()
	if got, err := os.ReadFile(filepath.Join(vault, filepath.FromSlash(path))); err != nil || string(got) != want {
		t.Fatalf("%s = %q, %v, want %q", path, got, err, want)
	}
}
