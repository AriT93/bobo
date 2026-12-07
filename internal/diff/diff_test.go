package diff

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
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

func TestCRLFHunkLinesLoseCarriageReturn(t *testing.T) {
	p, err := Parse([]byte("diff --git a/a.txt b/a.txt\r\n--- a/a.txt\r\n+++ b/a.txt\r\n@@ -1 +1 @@\r\n-old\r\n+new\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range p.Files[0].Hunks[0].Lines {
		if strings.ContainsRune(line.Text, '\r') {
			t.Fatalf("CR retained: %#v", line)
		}
	}
	if html := p.HTML(); strings.ContainsRune(html, '\r') {
		t.Fatalf("HTML retained carriage return: %q", html)
	}
}

func TestWordSpanLimitFallsBackToWholeLine(t *testing.T) {
	long := strings.Repeat("word ", 1000)
	lines := []Line{{Op: "del", Text: long}, {Op: "add", Text: long + "new"}}
	pairWords(lines)
	if lines[0].Pair != 0 || len(lines[0].Spans) != 0 || len(lines[1].Spans) != 0 {
		t.Fatalf("oversize line was word-paired: %#v", lines)
	}
}

func TestLargeRewriteSkipsQuadraticPairing(t *testing.T) {
	lines := make([]Line, 0, 2000)
	for i := 0; i < 1000; i++ {
		lines = append(lines, Line{Op: "del", Text: fmt.Sprintf("old line %d", i)})
	}
	for i := 0; i < 1000; i++ {
		lines = append(lines, Line{Op: "add", Text: fmt.Sprintf("new line %d", i)})
	}
	start := time.Now()
	pairWords(lines)
	if time.Since(start) > time.Second {
		t.Fatal("large rewrite pairing exceeded one second")
	}
	for _, line := range lines {
		if line.Pair != 0 {
			t.Fatal("large rewrite should remain unpaired")
		}
	}
}

func TestGitPathsWithTopLevelABDirectories(t *testing.T) {
	for _, in := range []struct{ body, old, new string }{
		{"diff --git a/a/x.go b/a/x.go\n--- a/a/x.go\n+++ b/a/x.go\n@@ -1 +1 @@\n-old\n+new\n", "a/x.go", "a/x.go"},
		{"diff --git a/b/old.go b/b/new.go\nsimilarity index 50%\nrename from b/old.go\nrename to b/new.go\n", "b/old.go", "b/new.go"},
	} {
		p, err := Parse([]byte(in.body))
		if err != nil {
			t.Fatal(err)
		}
		if p.Files[0].OldPath != in.old || p.Files[0].NewPath != in.new {
			t.Errorf("paths = %q -> %q, want %q -> %q", p.Files[0].OldPath, p.Files[0].NewPath, in.old, in.new)
		}
	}
}

func TestPlainDiffHeaderRecoverySkipsHunkBodies(t *testing.T) {
	body := "--- a/old note.md\tdate\n+++ b/new note.md\tdate\n@@ -1 +1 @@\n--- body header\n+++ body header\n"
	p, err := Parse([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Files) != 1 || p.Files[0].OldPath != "old note.md" || p.Files[0].NewPath != "new note.md" {
		t.Fatalf("plain paths: %#v", p.Files)
	}
	panicBody := "--- old.txt\n+++ new.txt\n@@ -1 +1 @@\n--- \n+++ \n"
	if _, err := Parse([]byte(panicBody)); err != nil {
		t.Fatal(err)
	}
}

func TestTestFileGroupingUsesPathPatterns(t *testing.T) {
	for _, tc := range []struct{ path, want string }{
		{"latest.md", "documents"}, {"pkg/attestation.go", "code"}, {"contest/main.go", "code"}, {"inspector.go", "code"},
		{"tests/pkg.go", "tests"}, {"pkg/value_test.go", "tests"}, {"src/foo.spec.ts", "tests"}, {"ui/__tests__/view.js", "tests"},
	} {
		if got := fileKind(File{NewPath: tc.path}); got != tc.want {
			t.Errorf("%s: got %s want %s", tc.path, got, tc.want)
		}
	}
}

func TestUnicodeWordTokens(t *testing.T) {
	left, right := lcsSpans("café 世界", "café 世界")
	if len(left) != len(right) || len(left) != 3 || left[1].Op != "" || left[2].Op != "" {
		t.Fatalf("unicode tokens: %#v %#v", left, right)
	}
	left, right = lcsSpans("café", "cafè")
	if len(left) != 1 || len(right) != 1 || left[0].Op != "change" || right[0].Op != "change" {
		t.Fatalf("accent change: %#v %#v", left, right)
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
