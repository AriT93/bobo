package export

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"git.turetzky.org/bobo/bobo/internal/reader"
)

const testID = "6f1e2d3c-4b5a-4968-8776-655443322110"

func fixedID(id string) Options { return Options{NewID: func() string { return id }} }

var testDate = time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)

func testPage(t *testing.T) *reader.Result {
	t.Helper()
	p, err := reader.Parse(`<p>Body text</p>`, "https://example.org/a", "Page")
	if err != nil {
		t.Fatal(err)
	}
	return p.RenderOrg(reader.Page)
}

func TestOrg(t *testing.T) {
	p, err := reader.Parse(`<h2>Heading</h2><p>Hello <a href="/next">next</a>.</p><ul><li>Item</li></ul><pre>a
b</pre>`, "https://example.org/final", "Title\nline")
	if err != nil {
		t.Fatal(err)
	}
	res := p.RenderOrg(reader.Reader)
	if res.Mode != reader.Page {
		t.Fatal("expected fallback")
	}
	got := Org(res, "https://example.org/final", time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC), fixedID(testID))
	want := ":PROPERTIES:\n:ID: " + testID + "\n:ROAM_REFS: https://example.org/final\n:END:\n#+title: Title line\n#+source: https://example.org/final\n#+date: [2026-11-27 Fri]\n#+filetags: :web:\n\n** Heading\n\nHello [[https://example.org/next][next]].\n\n- Item\n\n#+begin_example\n  a\n  b\n#+end_example\n"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	dir := filepath.Join(t.TempDir(), "exports")
	first, err := SaveOrg(dir, got)
	if err != nil {
		t.Fatal(err)
	}
	second, err := SaveOrg(dir, "second")
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("overwrote export")
	}
	data, err := os.ReadFile(first)
	if err != nil || string(data) != got {
		t.Fatalf("saved: %q, %v", data, err)
	}
	if _, err := SaveOrg(first, "bad"); err == nil {
		t.Fatal("expected invalid directory error")
	}
	t.Chdir(t.TempDir())
	name, err := SaveOrg("", "default")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(name, ".org") {
		t.Fatal(name)
	}
	if _, err := os.Stat(name); err != nil {
		t.Fatal(err)
	}
}

func TestOrgHeaderOptions(t *testing.T) {
	res := testPage(t)
	header := func(source string, opts Options) string {
		t.Helper()
		got := Org(res, source, testDate, opts)
		end := strings.Index(got, "\n\nBody text")
		if end < 0 {
			t.Fatalf("no body separator: %q", got)
		}
		return got[:end]
	}
	fixed := fixedID(testID)
	cases := []struct {
		name   string
		source string
		opts   Options
		want   string
	}{
		{"default tags, no setupfile", "https://example.org/a", fixed,
			":PROPERTIES:\n:ID: " + testID + "\n:ROAM_REFS: https://example.org/a\n:END:\n#+title: Page\n#+source: https://example.org/a\n#+date: [2026-11-27 Fri]\n#+filetags: :web:"},
		{"comma tags", "https://example.org/a", Options{Filetags: "web,research", NewID: fixed.NewID},
			":PROPERTIES:\n:ID: " + testID + "\n:ROAM_REFS: https://example.org/a\n:END:\n#+title: Page\n#+source: https://example.org/a\n#+date: [2026-11-27 Fri]\n#+filetags: :web:research:"},
		{"colon tags", "https://example.org/a", Options{Filetags: " :web:research: ", NewID: fixed.NewID},
			":PROPERTIES:\n:ID: " + testID + "\n:ROAM_REFS: https://example.org/a\n:END:\n#+title: Page\n#+source: https://example.org/a\n#+date: [2026-11-27 Fri]\n#+filetags: :web:research:"},
		{"separator-only tags fall back", "https://example.org/a", Options{Filetags: " ,: ", NewID: fixed.NewID},
			":PROPERTIES:\n:ID: " + testID + "\n:ROAM_REFS: https://example.org/a\n:END:\n#+title: Page\n#+source: https://example.org/a\n#+date: [2026-11-27 Fri]\n#+filetags: :web:"},
		{"setupfile", "https://example.org/a", Options{Setupfile: " pdf-export-template.setup ", NewID: fixed.NewID},
			":PROPERTIES:\n:ID: " + testID + "\n:ROAM_REFS: https://example.org/a\n:END:\n#+title: Page\n#+source: https://example.org/a\n#+date: [2026-11-27 Fri]\n#+filetags: :web:\n#+SETUPFILE: pdf-export-template.setup"},
		{"setupfile newline stays one line", "https://example.org/a", Options{Setupfile: "a.setup\nb", NewID: fixed.NewID},
			":PROPERTIES:\n:ID: " + testID + "\n:ROAM_REFS: https://example.org/a\n:END:\n#+title: Page\n#+source: https://example.org/a\n#+date: [2026-11-27 Fri]\n#+filetags: :web:\n#+SETUPFILE: a.setup b"},
		{"data URL has no ROAM_REFS", "data:text/html,<p>x</p>", fixed,
			":PROPERTIES:\n:ID: " + testID + "\n:END:\n#+title: Page\n#+source: data:text/html,<p>x</p>\n#+date: [2026-11-27 Fri]\n#+filetags: :web:"},
		{"HTTP scheme is case-insensitive", "HTTP://Example.org/a", fixed,
			":PROPERTIES:\n:ID: " + testID + "\n:ROAM_REFS: HTTP://Example.org/a\n:END:\n#+title: Page\n#+source: HTTP://Example.org/a\n#+date: [2026-11-27 Fri]\n#+filetags: :web:"},
	}
	for _, tc := range cases {
		if got := header(tc.source, tc.opts); got != tc.want {
			t.Errorf("%s:\ngot  %q\nwant %q", tc.name, got, tc.want)
		}
	}
}

func TestOrgIDIsUniqueUUID(t *testing.T) {
	res := testPage(t)
	uuid := regexp.MustCompile(`(?m)^:PROPERTIES:\n:ID: ([0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12})\n`)
	var ids []string
	for range 2 {
		m := uuid.FindStringSubmatch(Org(res, "https://example.org/a", testDate, Options{}))
		if m == nil {
			t.Fatal("drawer does not start the file with a UUID ID")
		}
		ids = append(ids, m[1])
	}
	if ids[0] == ids[1] {
		t.Fatalf("same ID twice: %s", ids[0])
	}
}

func TestOptionsFromEnv(t *testing.T) {
	env := map[string]string{"BOBO_ORG_FILETAGS": "web,research", "BOBO_ORG_SETUPFILE": "x.setup"}
	got := OptionsFromEnv(func(k string) string { return env[k] })
	if got.Filetags != "web,research" || got.Setupfile != "x.setup" {
		t.Fatalf("%+v", got)
	}
	got = OptionsFromEnv(func(string) string { return "" })
	if got.Filetags != "" || got.Setupfile != "" {
		t.Fatalf("unset env should leave zero options: %+v", got)
	}
}
