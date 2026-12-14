package forge

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.turetzky.org/bobo/bobo/internal/docs"
)

type documentClient struct {
	pr       *PR
	commits  []Commit
	versions []Version
	diff     []byte
	diffErr  error
	rangeErr error
}

func (c documentClient) PR(context.Context, Ref) (*PR, error)               { return c.pr, nil }
func (c documentClient) Commits(context.Context, Ref) ([]Commit, error)     { return c.commits, nil }
func (c documentClient) FileCommits(context.Context, Ref) ([]Commit, error) { return c.commits, nil }
func (c documentClient) Versions(context.Context, Ref) ([]Version, error)   { return c.versions, nil }
func (c documentClient) Diff(context.Context, Ref) ([]byte, error)          { return c.diff, c.diffErr }
func (c documentClient) DiffRange(context.Context, Ref, string, string) ([]byte, error) {
	return c.diff, c.rangeErr
}
func (c documentClient) WebURL(r Ref) string {
	if r.Kind == KindCommit {
		return "https://" + r.Host + "/" + r.Owner + "/" + r.Repo + "/commit/" + r.SHA
	}
	seg := "pull"
	if r.Host == "git.example.org" {
		seg = "pulls"
	}
	return "https://" + r.Host + "/" + r.Owner + "/" + r.Repo + "/" + seg + "/" + itoa(r.Number)
}
func itoa(n int) string { return strconv.Itoa(n) }

func TestDocumentPROverviewAndCommitNavigation(t *testing.T) {
	// Keep the fake URL builder deterministic without involving HTTP.
	cm := []Commit{{SHA: "1111111111111111", Short: "1111111", Subject: "First change", Message: "First change\n\nDetails", Author: "Ari", Date: time.Now(), URL: "https://github.com/o/r/pull/4/commits/1111111"}, {SHA: "2222222222222222", Short: "2222222", Subject: "Second change", Message: "Second change", Author: "Bea", Date: time.Now(), URL: "https://github.com/o/r/pull/4/commits/2222222"}}
	client := documentClient{pr: &PR{Title: "Readable title", Body: "A plain explanation.", Author: "Bea", State: "closed", Base: Branch{Ref: "main"}, Head: Branch{Ref: "topic"}, Created: time.Now(), Updated: time.Now(), Additions: 2, Deletions: 1, ChangedFiles: 1}, commits: cm, versions: []Version{{Before: "aaaaaaaaaaaaaaaa", Time: time.Now(), Actor: "Ari"}}, diff: []byte("diff --git a/a.txt b/a.txt\nindex 1111111..2222222 100644\n--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-old\n+new\n")}
	page, ok, err := Document(context.Background(), "https://github.com/o/r/pull/4", Config{}, client)
	if err != nil || !ok {
		t.Fatalf("Document: %v %v", ok, err)
	}
	if len(page.Doc.Meta.Commits) != 2 || page.Doc.Meta.CommitIndex != -1 || len(page.Doc.Meta.Versions) != 1 {
		t.Fatalf("navigation metadata: %+v", page.Doc.Meta)
	}
	for _, s := range []string{"Readable title", "closed", "Ari", "main", "topic", "Second change", "changes since this version", "Read commit by commit"} {
		if !strings.Contains(page.HTML, s) {
			t.Errorf("overview missing %q", s)
		}
	}
	if strings.Contains(page.HTML, "<h2>Summary</h2>") || strings.Contains(page.HTML, "<h2>Files</h2>") || !strings.Contains(page.HTML, "<h2>documents</h2>") || strings.Contains(page.HTML, "<title>") || strings.Count(page.HTML, "<h1>Diff</h1>") != 1 {
		t.Fatalf("overview should use only the grouped diff summary: %s", page.HTML)
	}
	if !page.Doc.Meta.TitleInBody {
		t.Fatal("overview title should not be duplicated by the reader header")
	}
	commit, ok, err := Document(context.Background(), cm[1].URL, Config{}, client)
	if err != nil || !ok {
		t.Fatalf("commit: %v %v", ok, err)
	}
	if commit.Doc.Meta.CommitIndex != 1 || len(commit.Doc.Meta.Commits) != 2 || !strings.Contains(commit.HTML, "Commit 2/2 · 2222222 · Second change") || !strings.Contains(commit.HTML, "Second change") || !commit.Doc.Meta.TitleInBody || commit.Title != "Commit 2/2 · 2222222 · Second change" {
		t.Fatalf("commit page: %+v %s", commit.Doc.Meta, commit.HTML)
	}
}

func TestDateTextScalesForOldDates(t *testing.T) {
	for _, tc := range []struct {
		delta  time.Duration
		prefix string
	}{{5 * time.Minute, "5 minutes ago ("}, {3 * time.Hour, "3 hours ago ("}, {12 * 24 * time.Hour, "12 days ago ("}, {90 * 24 * time.Hour, "2 months ago ("}, {2501 * 24 * time.Hour, "6 years ago ("}} {
		got := dateText(time.Now().Add(-tc.delta))
		if !strings.HasPrefix(got, tc.prefix) {
			t.Errorf("dateText(%s)=%q want prefix %q", tc.delta, got, tc.prefix)
		}
	}
}

func TestPRDescriptionDetailsAndRawHTML(t *testing.T) {
	got := sanitizePRMarkdown("Intro <p>plain &amp; safe</p>\n\n<details><summary>Release notes</summary>\n\n- One\n- Two <em>items</em>\n</details>")
	for _, want := range []string{"Intro plain &amp; safe", "### Release notes", "- Two items"} {
		if !strings.Contains(got, want) {
			t.Errorf("sanitized description missing %q: %q", want, got)
		}
	}
	if strings.Contains(got, "<details") || strings.Contains(got, "<summary") || strings.Contains(got, "<em>") {
		t.Fatalf("raw HTML remained: %q", got)
	}
}

func TestDocumentRendersPRDetailsDescription(t *testing.T) {
	client := documentClient{
		pr:   &PR{Title: "Renovate", Body: "<details><summary>Dependency updates</summary>\n\n- Updated package\n</details>\n\n<p>Plain text</p>", Author: "bot", State: "open", Base: Branch{Ref: "main"}, Head: Branch{Ref: "renovate"}},
		diff: []byte("diff --git a/a.txt b/a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-a\n+b\n"),
	}
	page, ok, err := Document(context.Background(), "https://github.com/o/r/pull/9", Config{}, client)
	if err != nil || !ok {
		t.Fatalf("Document: ok=%v err=%v", ok, err)
	}
	for _, want := range []string{"<h3>Dependency updates</h3>", "Updated package", "Plain text"} {
		if !strings.Contains(page.HTML, want) {
			t.Errorf("rendered PR description missing %q: %s", want, page.HTML)
		}
	}
	if strings.Contains(page.HTML, "&lt;details") || strings.Contains(page.HTML, "&lt;summary") {
		t.Fatalf("raw disclosure was rendered as code: %s", page.HTML)
	}
}

func TestCommitPathQueryShowsOnlyThatFile(t *testing.T) {
	diff := "diff --git a/a.txt b/a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-a\n+A\ndiff --git a/b.txt b/b.txt\n--- a/b.txt\n+++ b/b.txt\n@@ -1 +1 @@\n-b\n+B\n"
	c := documentClient{diff: []byte(diff)}
	p, ok, err := Document(context.Background(), "https://github.com/o/r/commit/0123456789abcdef?path=b.txt", Config{}, c)
	if err != nil || !ok {
		t.Fatalf("Document: ok=%v err=%v", ok, err)
	}
	if p.Doc.Diff == nil || len(p.Doc.Diff.Files) != 1 || p.Doc.Diff.Files[0].NewPath != "b.txt" || strings.Contains(p.HTML, "a.txt") || !strings.Contains(p.HTML, "b.txt") {
		t.Fatalf("path-filtered commit: files=%+v html=%s", p.Doc.Diff, p.HTML)
	}
}

func TestFileHistoryDocumentNavigation(t *testing.T) {
	c := documentClient{}
	commits := []Commit{{SHA: "aaaaaaaa1111", Short: "aaaaaaa", Subject: "Newer", Author: "Bea", Date: time.Now()}, {SHA: "bbbbbbbb2222", Short: "bbbbbbb", Subject: "Older", Author: "Ari", Date: time.Now(), More: true}}
	p := FileHistoryDocument("https://github.com/o/r/blob/main/docs/a.md#bobo-history", Ref{Host: "github.com", Owner: "o", Repo: "r", Ref: "main", Path: "docs/a.md"}, commits, c)
	if len(p.Doc.Meta.Commits) != 2 || !strings.Contains(p.HTML, "Newer") || !strings.Contains(p.HTML, "Older") || !strings.Contains(p.HTML, "more history is available") {
		t.Fatalf("history page: %+v %s", p.Doc.Meta, p.HTML)
	}
	if !strings.Contains(p.Doc.Meta.Commits[0].URL, "path=docs%2Fa.md") || !strings.Contains(p.Doc.Meta.Commits[0].Label, "Older") {
		t.Fatalf("oldest-first navigation: %+v", p.Doc.Meta.Commits)
	}
}

func TestDocumentForgejoSinceVersionURL(t *testing.T) {
	c := documentClient{pr: &PR{Title: "PR"}, diff: []byte("diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1 +1 @@\n-x\n+y\n"), versions: []Version{{Before: "deadbeef"}}}
	p, _, e := Document(context.Background(), "https://git.example.org/o/r/pulls/7", Config{}, c)
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(p.Doc.Meta.Versions[0].URL, "/pulls/7/files?bobo-since=deadbeef") {
		t.Fatalf("version URL: %s", p.Doc.Meta.Versions[0].URL)
	}
}

func TestDocumentUsesLocalRangeDiffForPRVersionWhenAvailable(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is missing")
	}
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	run := func(args ...string) string {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", dir}, args...)...)
		b, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, b)
		}
		return strings.TrimSpace(string(b))
	}
	run("init", "-q")
	run("config", "user.name", "Test")
	run("config", "user.email", "test@example.org")
	run("config", "commit.gpgsign", "false")
	commit := func(body, msg string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		run("add", "--", "a.txt")
		run("commit", "-m", msg)
		return run("rev-parse", "HEAD")
	}
	base := commit("base\n", "base")
	old := commit("old\n", "old version")
	run("checkout", "--detach", base)
	head := commit("new\n", "new version")
	client := documentClient{pr: &PR{Title: "Local", Base: Branch{Ref: "main", SHA: base}, Head: Branch{Ref: "topic", SHA: head}}, versions: []Version{{Before: old}}, rangeErr: ErrNoRangeDiff}
	raw := "https://git.example.org/o/r/pulls/1/files?bobo-since=" + old
	page, ok, err := Document(context.Background(), raw, Config{}, client)
	if err != nil || !ok {
		t.Fatalf("Document: ok=%v err=%v", ok, err)
	}
	if page.Doc.Kind != docs.Markdown || page.Title != "PR changes since version" || !strings.Contains(page.Doc.Source, "new") {
		t.Fatalf("expected local range-diff page: title=%q kind=%s source=%q", page.Title, page.Doc.Kind, page.Doc.Source)
	}
}

func TestDocumentSurfacesForgeErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		client documentClient
		target string
		want   error
	}{{"gone", documentClient{diffErr: ErrGone}, "https://github.com/o/r/commit/abcdef1", ErrGone}, {"rate", documentClient{diffErr: ErrRateLimit}, "https://github.com/o/r/commit/abcdef1", ErrRateLimit}, {"no access", documentClient{pr: &PR{}, diffErr: ErrNoAccess}, "https://github.com/o/r/pull/1", ErrNoAccess}, {"no range", documentClient{pr: &PR{}, rangeErr: ErrNoRangeDiff}, "https://git.example.org/o/r/pulls/1/files?bobo-since=abcdef1", ErrNoRangeDiff}} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := Document(context.Background(), tc.target, Config{}, tc.client)
			if !errors.Is(err, tc.want) {
				t.Fatalf("error=%v want %v", err, tc.want)
			}
		})
	}
}
