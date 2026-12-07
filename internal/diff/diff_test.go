package diff

import (
	"os"
	"strings"
	"testing"
)

func TestRealGitReviewFixture(t *testing.T) {
	body, err := os.ReadFile("testdata/review.diff")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Files) != 2 {
		t.Fatalf("got %d files", len(p.Files))
	}
	goFile, lock := p.Files[0], p.Files[1]
	if goFile.NewPath != "internal/diff/sample.go" || goFile.Added <= goFile.Deleted {
		t.Fatalf("unequal change block missing: %#v", goFile)
	}
	if !lock.Generated || lock.NewPath != "package-lock.json" {
		t.Fatalf("lockfile not detected as generated: %#v", lock)
	}
	for _, line := range goFile.Hunks[0].Lines {
		if line.Op == "add" && (line.OldNo != 0 || line.NewNo == 0) {
			t.Fatalf("bad added line numbers: %#v", line)
		}
		if line.Op == "del" && (line.NewNo != 0 || line.OldNo == 0) {
			t.Fatalf("bad removed line numbers: %#v", line)
		}
	}
}

func TestParseUnified(t *testing.T) {
	got, err := Parse([]byte("diff --git a/a.go b/a.go\nindex 1..2 100644\n--- a/a.go\n+++ b/a.go\n@@ -1,2 +1,2 @@ func f\n old\n-removed\n+added\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Files) != 1 || got.Files[0].Added != 1 || got.Files[0].Deleted != 1 || got.Files[0].Hunks[0].Section != "func f" {
		t.Fatalf("unexpected parse: %#v", got)
	}
}

func TestDocumentWordCountsAndSummary(t *testing.T) {
	patch, err := Parse([]byte("diff --git a/guide.md b/guide.md\n--- a/guide.md\n+++ b/guide.md\n@@ -1 +1 @@\n-old words here\n+new prose now\n"))
	if err != nil {
		t.Fatal(err)
	}
	f := patch.Files[0]
	if f.Added != 1 || f.Deleted != 1 || f.AddedWords != 3 || f.DeletedWords != 3 {
		t.Fatalf("file counts: %#v", f)
	}
	html := patch.HTML()
	if !strings.Contains(html, "+3 words −3 words") || !strings.Contains(html, "documents (+3 words −3 words)") {
		t.Fatalf("word counts missing from summary: %s", html)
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

func TestPairWordsUsesLCSAndBestMatch(t *testing.T) {
	lines := []Line{{Op: "del", Text: "alpha keep keep old"}, {Op: "del", Text: "obsolete line"}, {Op: "add", Text: "alpha keep keep new"}}
	pairWords(lines)
	if lines[0].Pair != 3 || lines[2].Pair != 1 || lines[1].Pair != 0 {
		t.Fatalf("unexpected best-match pairs: %#v", lines)
	}
	if lines[0].Spans[0].Op != "" || lines[0].Spans[2].Op != "" || lines[0].Spans[4].Op != "" || lines[0].Spans[6].Op != "change" {
		t.Fatalf("LCS marked shared repeated words: %#v", lines[0].Spans)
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

func TestParseFileStatusesAndGNU(t *testing.T) {
	cases := []struct{ name, body, status, oldPath, newPath string }{
		{"new", "diff --git a/new.txt b/new.txt\nnew file mode 100644\n--- /dev/null\n+++ b/new.txt\n@@ -0,0 +1 @@\n+x\n", "added", "", "new.txt"},
		{"deleted", "diff --git a/gone.txt b/gone.txt\ndeleted file mode 100644\n--- a/gone.txt\n+++ /dev/null\n@@ -1 +0,0 @@\n-x\n", "deleted", "gone.txt", ""},
		{"rename", "diff --git a/old b/new\nsimilarity index 100%\nrename from old\nrename to new\n", "renamed", "old", "new"},
		{"mode", "diff --git a/run b/run\nold mode 100644\nnew mode 100755\n", "mode", "run", "run"},
		{"binary", "diff --git a/image.bin b/image.bin\nindex 1..2 100644\nBinary files a/image.bin and b/image.bin differ\n", "binary", "image.bin", "image.bin"},
		{"gnu", "--- old.txt\n+++ new.txt\n@@ -1 +1 @@\n-old\n+new\n", "modified", "old.txt", "new.txt"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Parse([]byte(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			f := p.Files[0]
			if f.Status != tc.status || f.OldPath != tc.oldPath || f.NewPath != tc.newPath {
				t.Fatalf("file = %#v", f)
			}
		})
	}
}

// TestIndexLineIsNotModeChange covers the usual git diff header: the
// "index a..b 100644" line names one mode, which is not a mode change.
func TestIndexLineIsNotModeChange(t *testing.T) {
	in := "diff --git a/x.go b/x.go\nindex 1111111..2222222 100644\n--- a/x.go\n+++ b/x.go\n@@ -1,2 +1,2 @@\n package x\n-var a = 1\n+var a = 2\n"
	p, err := Parse([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Files[0].Status; got != "modified" {
		t.Errorf("status = %q, want modified", got)
	}
	mode := "diff --git a/run.sh b/run.sh\nold mode 100644\nnew mode 100755\n"
	if p, err = Parse([]byte(mode)); err != nil {
		t.Fatal(err)
	}
	if got := p.Files[0].Status; got != "mode" {
		t.Errorf("mode-only status = %q, want mode", got)
	}
}
