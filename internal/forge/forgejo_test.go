package forge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// newTestForgejo serves h as a Forgejo API and returns a client for it.
// h gets the request path, with the query in r.URL.
func newTestForgejo(t *testing.T, token string, routes map[string]http.HandlerFunc) *forgejoClient {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, ok := routes[r.URL.Path]
		if !ok {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.RequestURI())
			http.NotFound(w, r)
			return
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	return newForgejo(srv.URL+"/api/v1", srv.URL, token, srv.Client())
}

func TestForgejoPR(t *testing.T) {
	var sawAuth string
	c := newTestForgejo(t, "tok", map[string]http.HandlerFunc{
		"/api/v1/repos/o/r/pulls/7": func(w http.ResponseWriter, r *http.Request) {
			sawAuth = r.Header.Get("Authorization")
			writeJSON(map[string]any{
				"title": "Fix", "body": "Body", "html_url": "https://git.example.org/o/r/pulls/7",
				"state": "open", "merged": false, "draft": true,
				"user":       map[string]any{"login": "ada"},
				"base":       map[string]any{"ref": "main", "sha": "aaa"},
				"head":       map[string]any{"ref": "fix", "sha": "bbb"},
				"created_at": ghTestTime, "updated_at": ghTestTime,
				"labels":    []map[string]any{{"name": "docs"}},
				"additions": 1, "deletions": 0, "changed_files": 1,
			})(w, r)
		},
	})
	pr, err := c.PR(context.Background(), mustRef(t, "https://git.example.org/o/r/pulls/7"))
	if err != nil {
		t.Fatal(err)
	}
	if sawAuth != "token tok" {
		t.Errorf("Authorization = %q", sawAuth)
	}
	if pr.Title != "Fix" || pr.State != "open" || !pr.Draft || pr.Author != "ada" || pr.Head.Ref != "fix" || pr.Base.SHA != "aaa" {
		t.Errorf("pr = %+v", pr)
	}
	if strings.Join(pr.Labels, ",") != "docs" || pr.ChangedFiles != 1 || pr.CommitCount != 0 {
		t.Errorf("counts = %+v", pr)
	}
}

func TestForgejoPRMerged(t *testing.T) {
	c := newTestForgejo(t, "", map[string]http.HandlerFunc{
		"/api/v1/repos/o/r/pulls/7": writeJSON(map[string]any{"state": "closed", "merged": true}),
	})
	pr, err := c.PR(context.Background(), mustRef(t, "https://git.example.org/o/r/pulls/7"))
	if err != nil || pr.State != "merged" {
		t.Errorf("pr = %+v, %v", pr, err)
	}
}

func TestForgejoFileCommits(t *testing.T) {
	sawAuth := false
	c := newTestForgejo(t, "tok", map[string]http.HandlerFunc{"/api/v1/repos/o/r/commits": func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization") == "token tok"
		q := r.URL.Query()
		if q.Get("sha") != "v1.2" || q.Get("path") != "docs/a.md" || q.Get("limit") != "50" {
			t.Errorf("query=%v", q)
		}
		w.Header().Set("Link", "</api/v1/repos/o/r/commits?page=2>; rel=\"next\"")
		writeJSON([]map[string]any{{"sha": "abcdef0123456789", "html_url": "https://git.example.org/o/r/commit/abcdef0123456789", "commit": map[string]any{"message": "Docs", "author": map[string]any{"name": "Bea", "date": ghTestTime}}}})(w, r)
	}})
	cs, err := c.FileCommits(context.Background(), Ref{Host: "git.example.org", Owner: "o", Repo: "r", Kind: KindFile, Ref: "v1.2", Path: "docs/a.md"})
	if err != nil || len(cs) != 1 || cs[0].Subject != "Docs" || cs[0].Author != "Bea" || !cs[0].More || !sawAuth {
		t.Fatalf("commits=%+v auth=%v err=%v", cs, sawAuth, err)
	}
}

func TestForgejoCommitsPaginate(t *testing.T) {
	item := func(i int) map[string]any {
		return map[string]any{
			"sha":      fmt.Sprintf("%040d", i),
			"html_url": "https://git.example.org/o/r/commit/x",
			"commit": map[string]any{
				"message": fmt.Sprintf("Commit %d\nbody", i),
				"author":  map[string]any{"name": "ada", "date": ghTestTime},
			},
		}
	}
	var pages []string
	c := newTestForgejo(t, "", map[string]http.HandlerFunc{
		"/api/v1/repos/o/r/pulls/7/commits": func(w http.ResponseWriter, r *http.Request) {
			p := r.URL.Query().Get("page")
			pages = append(pages, p+":"+r.URL.Query().Get("limit"))
			var items []map[string]any
			switch p {
			case "1":
				for i := range 50 {
					items = append(items, item(i))
				}
			case "2":
				items = append(items, item(50), item(51), item(52))
			}
			writeJSON(items)(w, r)
		},
	})
	cs, err := c.Commits(context.Background(), mustRef(t, "https://git.example.org/o/r/pulls/7"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 53 || strings.Join(pages, " ") != "1:50 2:50 3:50" {
		t.Errorf("got %d commits, requests %v", len(cs), pages)
	}
	if cs[52].Subject != "Commit 52" || cs[52].Short != "0000000" || cs[52].Message != "Commit 52\nbody" {
		t.Errorf("last commit = %+v", cs[52])
	}
}

func TestForgejoVersions(t *testing.T) {
	pull := func(body string, login string) map[string]any {
		return map[string]any{
			"type": "pull_push", "body": body, "created_at": ghTestTime,
			"user": map[string]any{"login": login},
		}
	}
	c := newTestForgejo(t, "", map[string]http.HandlerFunc{
		"/api/v1/repos/o/r/issues/7/timeline": func(w http.ResponseWriter, r *http.Request) {
			var items []map[string]any
			if r.URL.Query().Get("page") == "1" {
				items = []map[string]any{
					{"type": "comment", "body": "hi", "created_at": ghTestTime, "user": map[string]any{"login": "x"}},
					pull(`{"is_force_push":true,"commit_ids":["old0","old1"]}`, "ada"),
					pull(`{"is_force_push":false,"commit_ids":["old1","old2"]}`, "ada"),
					pull(`not json`, "ada"),
					pull(`{"is_force_push":true,"commit_ids":["only-one"]}`, "ada"),
				}
			}
			writeJSON(items)(w, r)
		},
	})
	vs, err := c.Versions(context.Background(), mustRef(t, "https://git.example.org/o/r/pulls/7"))
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 1 || vs[0].Before != "old0" || vs[0].After != "old1" || vs[0].Actor != "ada" {
		t.Errorf("versions = %+v", vs)
	}
}

func TestForgejoVersionsNone(t *testing.T) {
	c := newTestForgejo(t, "", map[string]http.HandlerFunc{
		"/api/v1/repos/o/r/issues/7/timeline": writeJSON([]any{}),
	})
	vs, err := c.Versions(context.Background(), mustRef(t, "https://git.example.org/o/r/pulls/7"))
	if err != nil || len(vs) != 0 {
		t.Errorf("versions = %v, %v", vs, err)
	}
}

func TestForgejoDiff(t *testing.T) {
	c := newTestForgejo(t, "", map[string]http.HandlerFunc{
		"/api/v1/repos/o/r/pulls/7.diff":             writeText("pr diff"),
		"/api/v1/repos/o/r/git/commits/abcdef1.diff": writeText("commit diff"),
		"/api/v1/repos/o/r/compare/a...feat/x":       writeJSON(map[string]any{"commits": []map[string]any{{"sha": "n2"}, {"sha": "n1"}}}),
		"/api/v1/repos/o/r/git/commits/n1.patch":     writeText("[1]"),
		"/api/v1/repos/o/r/git/commits/n2.patch":     writeText("[2]"),
		"/api/v1/repos/o/r/compare/a..b":             writeJSON(map[string]any{"commits": []map[string]any{}}),
	})
	ctx := context.Background()
	for raw, want := range map[string]string{
		"https://git.example.org/o/r/pulls/7":            "pr diff",
		"https://git.example.org/o/r/pulls/7/files":      "pr diff",
		"https://git.example.org/o/r/commit/abcdef1":     "commit diff",
		"https://git.example.org/o/r/compare/a...feat/x": "[1][2]",
		"https://git.example.org/o/r/compare/a..b":       "",
	} {
		got, err := c.Diff(ctx, mustRef(t, raw))
		if err != nil || string(got) != want {
			t.Errorf("Diff(%s) = %q, %v; want %q", raw, got, err, want)
		}
	}
	if _, err := c.DiffRange(ctx, mustRef(t, "https://git.example.org/o/r/pulls/7"), "a", "b"); !errors.Is(err, ErrNoRangeDiff) {
		t.Errorf("DiffRange err = %v, want ErrNoRangeDiff", err)
	}
}

func TestForgejoCompareRefPathEscapingAndRejection(t *testing.T) {
	var uri string
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		uri = r.RequestURI
		_, _ = io.WriteString(w, `{"commits":[]}`)
	}))
	defer srv.Close()
	c := newForgejo(srv.URL+"/api/v1", srv.URL, "secret", srv.Client())
	if _, err := c.Diff(context.Background(), Ref{Kind: KindCompare, Owner: "o", Repo: "r", Base: "main", Head: "feature/topic", ThreeDot: true}); err != nil {
		t.Fatal(err)
	}
	if uri != "/api/v1/repos/o/r/compare/main...feature%2Ftopic" {
		t.Fatalf("request URI=%q", uri)
	}
	if _, err := c.Diff(context.Background(), Ref{Kind: KindCompare, Owner: "o", Repo: "r", Base: "main", Head: "../../user"}); !errors.Is(err, ErrBadRef) {
		t.Fatalf("unsafe ref error=%v", err)
	}
	if hits != 1 {
		t.Fatalf("unsafe compare made a request; hits=%d", hits)
	}
}

func TestForgejoGoneSHA(t *testing.T) {
	c := newTestForgejo(t, "", map[string]http.HandlerFunc{
		"/api/v1/repos/o/r/git/commits/abcdef1.diff":    status(404),
		"/api/v1/repos/o/r":                             writeJSON(map[string]any{"name": "r"}),
		"/api/v1/repos/o/nope/git/commits/abcdef1.diff": status(404),
		"/api/v1/repos/o/nope":                          status(404),
	})
	ctx := context.Background()
	if _, err := c.Diff(ctx, mustRef(t, "https://git.example.org/o/r/commit/abcdef1")); !errors.Is(err, ErrGone) {
		t.Errorf("gone: %v", err)
	}
	c2 := newTestForgejo(t, "", map[string]http.HandlerFunc{
		"/api/v1/repos/o/nope/git/commits/abcdef1.diff": status(404),
		"/api/v1/repos/o/nope":                          status(404),
	})
	if _, err := c2.Diff(ctx, mustRef(t, "https://git.example.org/o/nope/commit/abcdef1")); !errors.Is(err, ErrNoAccess) {
		t.Errorf("missing repo: %v", err)
	}
}

func TestForgejoErrors(t *testing.T) {
	c := newTestForgejo(t, "", map[string]http.HandlerFunc{
		"/api/v1/repos/o/r/pulls/1": status(429),
		"/api/v1/repos/o/r/pulls/2": status(404),
	})
	ctx := context.Background()
	_, err := c.PR(ctx, mustRef(t, "https://git.example.org/o/r/pulls/1"))
	if !errors.Is(err, ErrRateLimit) || err.Error() != "Forgejo rate limit; "+fjHint {
		t.Errorf("rate limit: %v", err)
	}
	_, err = c.PR(ctx, mustRef(t, "https://git.example.org/o/r/pulls/2"))
	if !errors.Is(err, ErrNoAccess) || err.Error() != "not found or no access; "+fjHint {
		t.Errorf("not found: %v", err)
	}
	if _, err := c.PR(ctx, Ref{Kind: KindCompare}); !errors.Is(err, errNotPR) {
		t.Errorf("no number: %v", err)
	}
}

func TestForgejoPRNoTokenSent(t *testing.T) {
	c := newTestForgejo(t, "", map[string]http.HandlerFunc{
		"/api/v1/repos/o/r/pulls/1": func(w http.ResponseWriter, r *http.Request) {
			if a := r.Header.Get("Authorization"); a != "" {
				t.Errorf("anonymous request sent %q", a)
			}
			_, _ = io.WriteString(w, `{}`)
		},
	})
	if _, err := c.PR(context.Background(), mustRef(t, "https://git.example.org/o/r/pulls/1")); err != nil {
		t.Error(err)
	}
}
