package diff

import (
	"strings"
	"testing"
)

func TestParseUnified(t *testing.T) {
	got, err := Parse([]byte("diff --git a/a.go b/a.go\nindex 1..2 100644\n--- a/a.go\n+++ b/a.go\n@@ -1,2 +1,2 @@ func f\n old\n-removed\n+added\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Files) != 1 || got.Files[0].Added != 1 || got.Files[0].Deleted != 1 || got.Files[0].Hunks[0].Section != "func f" {
		t.Fatalf("unexpected parse: %#v", got)
	}
}

func TestGenerated(t *testing.T) {
	if !isGenerated("package-lock.json") || !isGenerated("x.pb.go") || isGenerated("main.go") {
		t.Fatal("generated detection")
	}
}

func TestPairWords(t *testing.T) {
	lines := []Line{{Op: "del", Text: "alpha old value"}, {Op: "add", Text: "alpha new value"}}
	pairWords(lines)
	if len(lines[0].Spans) != 5 || lines[0].Spans[2].Op != "change" || len(lines[1].Spans) != 5 || lines[1].Spans[2].Op != "change" {
		t.Fatalf("word spans: %#v", lines)
	}
}

func TestFileKind(t *testing.T) {
	for _, tc := range []struct{ path, want string }{{"README.md", "documents"}, {"pkg_test.go", "tests"}, {"go.mod", "config"}, {"main.go", "code"}, {"go.sum", "generated"}} {
		if got := fileKind(File{NewPath: tc.path}); got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.path, got, tc.want)
		}
	}
}

func TestFormatPatchMultipleCommits(t *testing.T) {
	part := func(id, subject, name string) string {
		return "From " + id + strings.Repeat("0", 40-len(id)) + " Mon Sep 17 00:00:00 2001\nFrom: A <a@b>\nSubject: [PATCH] " + subject + "\n\nCommit body\n\ndiff --git a/" + name + " b/" + name + "\n--- a/" + name + "\n+++ b/" + name + "\n@@ -1 +1 @@\n-old\n+new\n"
	}
	got, err := Parse([]byte(part("1111111", "first", "a.txt") + part("2222222", "second", "b.txt")))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Commits) != 2 || len(got.Files) != 2 || got.Files[0].Commit != 0 || got.Files[1].Commit != 1 || firstLine(got.Commits[1]) != "[PATCH] second" {
		t.Fatalf("parsed commits: %#v", got)
	}
}
