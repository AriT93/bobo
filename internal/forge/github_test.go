package forge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var ghTestTime = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

// newTestGitHub serves h as a GitHub API and returns a client for it.
func newTestGitHub(t *testing.T, token string, h http.HandlerFunc) *githubClient {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return newGitHub(gitHubEP{api: srv.URL, graphql: srv.URL + "/graphql", web: srv.URL}, token, srv.Client())
}

// route serves each "METHOD PATH" key, and 404 for anything else. A key
// with "diff" in it matches only when the Accept header asks for a diff.
func route(t *testing.T, routes map[string]func(w http.ResponseWriter, r *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + r.URL.Path
		if strings.Contains(r.Header.Get("Accept"), "diff") {
			key += " diff"
		}
		h, ok := routes[key]
		if !ok {
			t.Errorf("unexpected request %s (Accept %q)", key, r.Header.Get("Accept"))
			http.NotFound(w, r)
			return
		}
		h(w, r)
	}
}

func writeJSON(v any) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(v)
	}
}

func writeText(s string) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, s)
	}
}

func status(code int, hdr ...string) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		for i := 0; i+1 < len(hdr); i += 2 {
			w.Header().Set(hdr[i], hdr[i+1])
		}
		w.WriteHeader(code)
		_, _ = io.WriteString(w, `{"message":"x"}`)
	}
}

func mustRef(t *testing.T, raw string) Ref {
	t.Helper()
	r, ok := ParseURL(raw)
	if !ok {
		t.Fatalf("ParseURL(%q) failed", raw)
	}
	return r
}

func TestGitHubPR(t *testing.T) {
	var sawAuth, sawAccept string
	c := newTestGitHub(t, "tok", route(t, map[string]func(http.ResponseWriter, *http.Request){
		"GET /repos/o/r/pulls/12": func(w http.ResponseWriter, r *http.Request) {
			sawAuth, sawAccept = r.Header.Get("Authorization"), r.Header.Get("Accept")
			writeJSON(map[string]any{
				"title": "Add x", "body": "Some **markdown**", "html_url": "https://github.com/o/r/pull/12",
				"state": "closed", "merged": true, "draft": false,
				"user":       map[string]any{"login": "ada"},
				"base":       map[string]any{"ref": "main", "sha": "aaa"},
				"head":       map[string]any{"ref": "feat", "sha": "bbb"},
				"created_at": ghTestTime, "updated_at": ghTestTime.Add(time.Hour),
				"labels":    []map[string]any{{"name": "bug"}, {"name": "ui"}},
				"additions": 7, "deletions": 2, "changed_files": 3, "commits": 4,
			})(w, r)
		},
	}))
	pr, err := c.PR(context.Background(), mustRef(t, "https://github.com/o/r/pull/12"))
	if err != nil {
		t.Fatal(err)
	}
	if sawAuth != "Bearer tok" || sawAccept != ghJSON {
		t.Errorf("headers: Authorization %q, Accept %q", sawAuth, sawAccept)
	}
	if pr.Title != "Add x" || pr.Body != "Some **markdown**" || pr.Author != "ada" || pr.State != "merged" || pr.Draft {
		t.Errorf("pr = %+v", pr)
	}
	if pr.Base != (Branch{"main", "aaa"}) || pr.Head != (Branch{"feat", "bbb"}) {
		t.Errorf("branches = %+v %+v", pr.Base, pr.Head)
	}
	if strings.Join(pr.Labels, ",") != "bug,ui" || pr.Additions != 7 || pr.Deletions != 2 || pr.ChangedFiles != 3 || pr.CommitCount != 4 {
		t.Errorf("counts = %+v", pr)
	}
	if !pr.Created.Equal(ghTestTime) || pr.URL != "https://github.com/o/r/pull/12" {
		t.Errorf("times/url = %v %q", pr.Created, pr.URL)
	}
}

func TestGitHubPRStateAndAnonymous(t *testing.T) {
	c := newTestGitHub(t, "", route(t, map[string]func(http.ResponseWriter, *http.Request){
		"GET /repos/o/r/pulls/1": func(w http.ResponseWriter, r *http.Request) {
			if a := r.Header.Get("Authorization"); a != "" {
				t.Errorf("anonymous request sent Authorization %q", a)
			}
			writeJSON(map[string]any{"state": "open", "draft": true})(w, r)
		},
	}))
	pr, err := c.PR(context.Background(), mustRef(t, "https://github.com/o/r/pull/1"))
	if err != nil || pr.State != "open" || !pr.Draft {
		t.Errorf("pr = %+v, %v", pr, err)
	}
}

func TestGitHubCommitsPaginate(t *testing.T) {
	page := func(n, count int) []map[string]any {
		var out []map[string]any
		for i := range count {
			out = append(out, map[string]any{
				"sha":      fmt.Sprintf("%040d", n*1000+i),
				"html_url": "https://github.com/o/r/commit/x",
				"commit": map[string]any{
					"message": fmt.Sprintf("Commit %d\n\nbody", n*1000+i),
					"author":  map[string]any{"name": "ada", "date": ghTestTime},
				},
			})
		}
		return out
	}
	var calls []string
	c := newTestGitHub(t, "", func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.RequestURI())
		switch r.URL.Query().Get("page") {
		case "1":
			writeJSON(page(1, 100))(w, r)
		case "2":
			writeJSON(page(2, 30))(w, r)
		default:
			t.Errorf("requested page %s after a short page", r.URL.Query().Get("page"))
			writeJSON([]any{})(w, r)
		}
	})
	cs, err := c.Commits(context.Background(), mustRef(t, "https://github.com/o/r/pull/9"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 130 || len(calls) != 2 {
		t.Fatalf("got %d commits in %d requests: %v", len(cs), len(calls), calls)
	}
	if calls[0] != "/repos/o/r/pulls/9/commits?per_page=100&page=1" {
		t.Errorf("first request = %s", calls[0])
	}
	if cs[0].Subject != "Commit 1000" || cs[0].Short != "0000000" || cs[0].Author != "ada" || !cs[0].Date.Equal(ghTestTime) {
		t.Errorf("first commit = %+v", cs[0])
	}
	if cs[0].Message != "Commit 1000\n\nbody" {
		t.Errorf("message = %q", cs[0].Message)
	}
}

func TestGitHubCommitsCapAt250(t *testing.T) {
	var pages int
	c := newTestGitHub(t, "", func(w http.ResponseWriter, r *http.Request) {
		pages++
		var items []map[string]any
		for i := range 100 {
			items = append(items, map[string]any{"sha": fmt.Sprintf("%040d", pages*100+i), "commit": map[string]any{"message": "m"}})
		}
		writeJSON(items)(w, r)
	})
	cs, err := c.Commits(context.Background(), mustRef(t, "https://github.com/o/r/pull/9"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 250 || pages != 3 {
		t.Errorf("got %d commits over %d pages; want 250 over 3", len(cs), pages)
	}
}

func TestGitHubFileCommits(t *testing.T) {
	c := newTestGitHub(t, "tok", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/o/r/commits" || r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("request %s %s auth=%q", r.Method, r.URL.RequestURI(), r.Header.Get("Authorization"))
		}
		q := r.URL.Query()
		if q.Get("sha") != "feature/topic" || q.Get("path") != "src/main.go" || q.Get("per_page") != "100" {
			t.Errorf("query=%v", q)
		}
		w.Header().Set("Link", "<https://api.github.com/repos/o/r/commits?page=2>; rel=\"next\"")
		writeJSON([]map[string]any{{"sha": "1234567890123456", "html_url": "https://github.com/o/r/commit/1234567890123456", "commit": map[string]any{"message": "Fix file\n\nDetails", "author": map[string]any{"name": "Ada", "date": ghTestTime}}}})(w, r)
	})
	cs, err := c.FileCommits(context.Background(), Ref{Host: "github.com", Owner: "o", Repo: "r", Kind: KindFile, Ref: "feature/topic", Path: "src/main.go"})
	if err != nil || len(cs) != 1 || cs[0].Subject != "Fix file" || cs[0].Author != "Ada" || !cs[0].More {
		t.Fatalf("commits=%+v err=%v", cs, err)
	}
}

func TestGitHubVersions(t *testing.T) {
	var body map[string]any
	c := newTestGitHub(t, "tok", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/graphql" || r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("graphql request %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = io.WriteString(w, `{"data":{"repository":{"pullRequest":{"timelineItems":{"nodes":[
			{},
			{"createdAt":"2026-03-05T10:00:00Z","actor":{"login":"ada"},"beforeCommit":{"oid":"old1"},"afterCommit":{"oid":"new1"}},
			{"createdAt":"2026-03-04T10:00:00Z","actor":null,"beforeCommit":{"oid":"old0"},"afterCommit":{"oid":"old1"}}
		]}}}}}`)
	})
	vs, err := c.Versions(context.Background(), mustRef(t, "https://github.com/o/r/pull/9"))
	if err != nil {
		t.Fatal(err)
	}
	vars, _ := body["variables"].(map[string]any)
	if vars["owner"] != "o" || vars["name"] != "r" || vars["number"] != float64(9) {
		t.Errorf("variables = %v", vars)
	}
	if q, _ := body["query"].(string); !strings.Contains(q, "HEAD_REF_FORCE_PUSHED_EVENT") {
		t.Errorf("query = %q", q)
	}
	if len(vs) != 2 || vs[0] != (Version{Before: "old0", After: "old1", Time: vs[0].Time}) || vs[1].Before != "old1" || vs[1].After != "new1" || vs[1].Actor != "ada" {
		t.Errorf("versions = %+v", vs)
	}
	if vs[0].Time.After(vs[1].Time) {
		t.Errorf("versions not oldest first: %+v", vs)
	}
}

func TestGitHubVersionsNone(t *testing.T) {
	c := newTestGitHub(t, "", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"data":{"repository":{"pullRequest":{"timelineItems":{"nodes":[]}}}}}`)
	})
	vs, err := c.Versions(context.Background(), mustRef(t, "https://github.com/o/r/pull/9"))
	if err != nil || len(vs) != 0 {
		t.Errorf("versions = %v, %v; want none and no error", vs, err)
	}
}

func TestGitHubVersionsGraphQLError(t *testing.T) {
	c := newTestGitHub(t, "", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"data":null,"errors":[{"message":"Could not resolve to a Repository"}]}`)
	})
	if _, err := c.Versions(context.Background(), mustRef(t, "https://github.com/o/r/pull/9")); err == nil || !strings.Contains(err.Error(), "Could not resolve") {
		t.Errorf("err = %v", err)
	}
}

func TestGitHubDiff(t *testing.T) {
	const diff = "diff --git a/x b/x\n+new\n"
	c := newTestGitHub(t, "", route(t, map[string]func(http.ResponseWriter, *http.Request){
		"GET /repos/o/r/pulls/12 diff":              writeText(diff),
		"GET /repos/o/r/commits/abcdef1 diff":       writeText(diff),
		"GET /repos/o/r/compare/main...feat/x diff": writeText(diff),
		"GET /repos/o/r/compare/a..b diff":          writeText(diff),
	}))
	ctx := context.Background()
	for _, raw := range []string{
		"https://github.com/o/r/pull/12/files",
		"https://github.com/o/r/commit/abcdef1.diff",
		"https://github.com/o/r/compare/main...feat/x",
		"https://github.com/o/r/compare/a..b",
	} {
		got, err := c.Diff(ctx, mustRef(t, raw))
		if err != nil || string(got) != diff {
			t.Errorf("Diff(%s) = %q, %v", raw, got, err)
		}
	}
	// A commit inside a pull request uses the commit endpoint.
	c2 := newTestGitHub(t, "", route(t, map[string]func(http.ResponseWriter, *http.Request){
		"GET /repos/o/r/commits/abcdef1 diff": writeText(diff),
	}))
	if got, err := c2.Diff(ctx, mustRef(t, "https://github.com/o/r/pull/12/commits/abcdef1")); err != nil || string(got) != diff {
		t.Errorf("commit in PR = %q, %v", got, err)
	}
}

func TestGitHubDiffRange(t *testing.T) {
	c := newTestGitHub(t, "", route(t, map[string]func(http.ResponseWriter, *http.Request){
		"GET /repos/o/r/compare/aaa..bbb diff": writeText("range"),
	}))
	got, err := c.DiffRange(context.Background(), mustRef(t, "https://github.com/o/r/pull/9"), "aaa", "bbb")
	if err != nil || string(got) != "range" {
		t.Errorf("DiffRange = %q, %v", got, err)
	}
}

func TestGitHubCompareRefPathEscapingAndRejection(t *testing.T) {
	var uri string
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		uri = r.RequestURI
		_, _ = io.WriteString(w, "range")
	}))
	defer srv.Close()
	c := newGitHub(gitHubEP{api: srv.URL}, "secret", srv.Client())
	if _, err := c.Diff(context.Background(), Ref{Kind: KindCompare, Owner: "o", Repo: "r", Base: "main", Head: "feature/topic", ThreeDot: true}); err != nil {
		t.Fatal(err)
	}
	if uri != "/repos/o/r/compare/main...feature%2Ftopic" {
		t.Fatalf("request URI=%q", uri)
	}
	if _, err := c.Diff(context.Background(), Ref{Kind: KindCompare, Owner: "o", Repo: "r", Base: "main", Head: "../../user"}); !errors.Is(err, ErrBadRef) {
		t.Fatalf("unsafe ref error=%v", err)
	}
	if hits != 1 {
		t.Fatalf("unsafe compare made a request; hits=%d", hits)
	}
}

func TestGitHubGoneSHA(t *testing.T) {
	c := newTestGitHub(t, "", route(t, map[string]func(http.ResponseWriter, *http.Request){
		"GET /repos/o/r/commits/abcdef1 diff":   status(422),
		"GET /repos/o/r/compare/gone..bbb diff": status(422),
		"GET /repos/o/r":                        writeJSON(map[string]any{"name": "r"}),
	}))
	ctx := context.Background()
	_, err := c.Diff(ctx, mustRef(t, "https://github.com/o/r/commit/abcdef1"))
	if !errors.Is(err, ErrGone) {
		t.Errorf("gone commit: err = %v; want ErrGone", err)
	}
	// The repository is missing too: that is no access, not a gone commit.
	c2 := newTestGitHub(t, "", route(t, map[string]func(http.ResponseWriter, *http.Request){
		"GET /repos/o/nope/commits/abcdef1 diff": status(404),
		"GET /repos/o/nope":                      status(404),
	}))
	_, err = c2.Diff(ctx, mustRef(t, "https://github.com/o/nope/commit/abcdef1"))
	if !errors.Is(err, ErrNoAccess) {
		t.Errorf("missing repo: err = %v; want ErrNoAccess", err)
	}
	// A range with a missing SHA is gone too.
	_, err = c.DiffRange(ctx, mustRef(t, "https://github.com/o/r/pull/9"), "gone", "bbb")
	if !errors.Is(err, ErrGone) {
		t.Errorf("range with a gone SHA: err = %v; want ErrGone", err)
	}
}

func TestGitHubErrors(t *testing.T) {
	ctx := context.Background()
	for _, tt := range []struct {
		name  string
		token string
		code  int
		hdr   []string
		kind  error
		msg   string
	}{
		{"rate limit anonymous", "", 403, []string{"X-RateLimit-Remaining", "0"}, ErrRateLimit, "GitHub rate limit; sign in with gh auth login"},
		{"rate limit signed in", "secret-tok", 429, nil, ErrRateLimit, "GitHub rate limit; try again later"},
		{"not found anonymous", "", 404, nil, ErrNoAccess, "not found or no access; sign in with gh auth login"},
		{"unauthorized signed in", "secret-tok", 401, nil, ErrNoAccess, "not found or no access"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := newTestGitHub(t, tt.token, func(w http.ResponseWriter, r *http.Request) {
				status(tt.code, tt.hdr...)(w, r)
			})
			_, err := c.PR(ctx, mustRef(t, "https://github.com/o/r/pull/1"))
			if !errors.Is(err, tt.kind) || err.Error() != tt.msg {
				t.Errorf("err = %v; want %v %q", err, tt.kind, tt.msg)
			}
			if tt.token != "" && strings.Contains(err.Error(), tt.token) {
				t.Errorf("error leaks the token: %v", err)
			}
		})
	}
}

func TestGitHubDiffTooLarge(t *testing.T) {
	c := newTestGitHub(t, "", func(w http.ResponseWriter, r *http.Request) {
		chunk := strings.Repeat("+x\n", 1<<20)
		for i := 0; i < 21; i++ {
			_, _ = io.WriteString(w, chunk)
		}
	})
	_, err := c.Diff(context.Background(), mustRef(t, "https://github.com/o/r/pull/1"))
	if !errors.Is(err, ErrTooLarge) {
		t.Errorf("err = %v; want ErrTooLarge", err)
	}
}

func TestGitHubCanceled(t *testing.T) {
	c := newTestGitHub(t, "", writeJSON(map[string]any{}))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.PR(ctx, mustRef(t, "https://github.com/o/r/pull/1")); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v; want context.Canceled", err)
	}
}

func TestGitHubNeedsNumber(t *testing.T) {
	c := newTestGitHub(t, "", writeJSON(nil))
	ctx := context.Background()
	if _, err := c.PR(ctx, Ref{Kind: KindCompare, Base: "a", Head: "b"}); !errors.Is(err, errNotPR) {
		t.Errorf("PR without a number: %v", err)
	}
	if _, err := c.Commits(ctx, Ref{Kind: KindCommit, SHA: "abcdef1"}); !errors.Is(err, errNotPR) {
		t.Errorf("Commits without a number: %v", err)
	}
	if _, err := c.Versions(ctx, Ref{Kind: KindCommit, SHA: "abcdef1"}); !errors.Is(err, errNotPR) {
		t.Errorf("Versions without a number: %v", err)
	}
}
