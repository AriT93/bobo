package forge

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

type documentClient struct {
	pr       *PR
	commits  []Commit
	versions []Version
	diff     []byte
	diffErr  error
	rangeErr error
}

func (c documentClient) PR(context.Context, Ref) (*PR, error)             { return c.pr, nil }
func (c documentClient) Commits(context.Context, Ref) ([]Commit, error)   { return c.commits, nil }
func (c documentClient) Versions(context.Context, Ref) ([]Version, error) { return c.versions, nil }
func (c documentClient) Diff(context.Context, Ref) ([]byte, error)        { return c.diff, c.diffErr }
func (c documentClient) DiffRange(context.Context, Ref, string, string) ([]byte, error) {
	return c.diff, c.rangeErr
}
func (c documentClient) WebURL(r Ref) string {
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
	commit, ok, err := Document(context.Background(), cm[1].URL, Config{}, client)
	if err != nil || !ok {
		t.Fatalf("commit: %v %v", ok, err)
	}
	if commit.Doc.Meta.CommitIndex != 1 || len(commit.Doc.Meta.Commits) != 2 || !strings.Contains(commit.HTML, "Commit 2/2 · 2222222 · Second change") || !strings.Contains(commit.HTML, "Second change") {
		t.Fatalf("commit page: %+v %s", commit.Doc.Meta, commit.HTML)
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
