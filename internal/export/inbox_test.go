package export

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestEscapeOrgBlock(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"plain", "plain"},
		{"* heading", ",* heading"},
		{"** sub", ",** sub"},
		{"#+end_quote", ",#+end_quote"},
		{"#+END_QUOTE", ",#+END_QUOTE"},
		{"  #+end_quote", "  ,#+end_quote"},
		{",* already", ",,* already"},
		{"a * b", "a * b"},
		{"# comment", "# comment"},
		{"x\n* y\nz", "x\n,* y\nz"},
	} {
		if got := EscapeOrgBlock(tc.in); got != tc.want {
			t.Errorf("EscapeOrgBlock(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestInboxEntryGolden(t *testing.T) {
	now := time.Date(2026, 12, 4, 14, 3, 0, 0, time.UTC)
	got := InboxEntry("first line\n* not a heading\n#+end_quote", "https://example.org/a", "A Title", now)
	want := `
* A Title
:PROPERTIES:
:ROAM_REFS: https://example.org/a
:CAPTURED: [2026-12-04 Fri 14:03]
:END:
#+begin_quote
first line
,* not a heading
,#+end_quote
#+end_quote
[[https://example.org/a][A Title]]
`
	if got != want {
		t.Fatalf("entry:\n%s\nwant:\n%s", got, want)
	}
	quote := OrgQuote("first line\n* not a heading\n#+end_quote", "https://example.org/a", "A Title")
	if !strings.Contains(got, "\n"+quote+"\n") {
		t.Fatal("entry quote differs from OrgQuote")
	}
}

func TestInboxEntryNonWeb(t *testing.T) {
	got := InboxEntry("x", "file:///tmp/a.html", "", time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC))
	if strings.Contains(got, "ROAM_REFS") {
		t.Fatal("ROAM_REFS for a non-web source")
	}
	if !strings.HasPrefix(got, "\n* file:///tmp/a.html\n") {
		t.Fatalf("heading: %q", got)
	}
}

func TestAppendInboxCreatesPrivateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "inbox.org")
	if err := AppendInbox(path, "\n* one\n"); err != nil {
		t.Fatal(err)
	}
	if err := AppendInbox(path, "\n* two\n"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := InboxHeader + "\n* one\n\n* two\n"; string(b) != want {
		t.Fatalf("%q want %q", b, want)
	}
	fi, _ := os.Stat(path)
	if fi.Mode().Perm() != 0600 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
	di, _ := os.Stat(filepath.Dir(path))
	if di.Mode().Perm() != 0700 {
		t.Fatalf("dir mode %v", di.Mode().Perm())
	}
}

func TestAppendInboxKeepsExistingContent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "inbox.org")
	os.WriteFile(path, []byte("mine\n"), 0644)
	if err := AppendInbox(path, "\n* x\n"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if string(b) != "mine\n\n* x\n" {
		t.Fatalf("%q", b)
	}
}

func TestAppendInboxThroughOwnedSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	path := filepath.Join(dir, "inbox.org")
	if err := os.WriteFile(target, []byte("safe"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if err := AppendInbox(path, "+entry"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(target); string(got) != "safe+entry" {
		t.Fatalf("symlink target not updated: %q", got)
	}
	if fi, err := os.Lstat(path); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("symlink not preserved: %v, %v", fi, err)
	}
}

func TestAppendInboxConcurrentEntriesStayWhole(t *testing.T) {
	path := filepath.Join(t.TempDir(), "inbox.org")
	entry := func(c byte) string { return "\n* " + strings.Repeat(string(c), 4000) + "\n" }
	var wg sync.WaitGroup
	for _, c := range []byte("abcdefgh") {
		wg.Go(func() {
			if err := AppendInbox(path, entry(c)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	b, _ := os.ReadFile(path)
	body := strings.TrimPrefix(string(b), InboxHeader)
	for _, c := range []byte("abcdefgh") {
		if strings.Count(body, entry(c)) != 1 {
			t.Fatalf("entry %c missing or split", c)
		}
	}
}

func TestInboxElisp(t *testing.T) {
	got := InboxElisp(`/tmp/a "b"\c.org`, "\n* q \"x\" \\ y\n")
	want := `(with-current-buffer (find-file-noselect "/tmp/a \"b\"\\c.org") (save-excursion (goto-char (point-max)) (insert "` + "\n" + `* q \"x\" \\ y` + "\n" + `")) (save-buffer) nil)`
	if got != want {
		t.Fatalf("%s\nwant\n%s", got, want)
	}
}

// A document chooses its title; it must stay inside the link.
func TestOrgLinkCannotBeLeft(t *testing.T) {
	got := OrgQuote("text", "https://a.test/x]][[elisp:(evil)", "Book]] [[elisp:(evil)][x\n# Local Variables:\n# eval: (evil)\n# End:")
	const want = "#+begin_quote\ntext\n#+end_quote\n[[https://a.test/x%5D%5D%5B%5Belisp:(evil)][Book}} {{elisp:(evil)}{x # Local Variables: # eval: (evil) # End:]]"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if got := OrgQuote("t", "https://a.test", " "); !strings.HasSuffix(got, "[[https://a.test]]") {
		t.Error(got)
	}
}
