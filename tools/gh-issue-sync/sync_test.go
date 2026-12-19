package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	testGHToken = "test-gh-private-value"
	testFJToken = "test-fj-private-value"
	ghIssues    = "/repos/AriT93/bobo/issues"
	fjRepo      = "/api/v1/repos/bobo/bobo"
	botID       = 77
)

type mirrorFixture struct {
	t          *testing.T
	mu         sync.Mutex
	gh, fj     *httptest.Server
	issues     []issue
	ghComments map[int64][]comment
	fjIssues   []issue
	fjComments map[int64][]comment
	labels     []label
	writes     []string
	failAck    bool
	failClose  bool
}

func newMirror(t *testing.T) *mirrorFixture {
	t.Helper()
	f := &mirrorFixture{
		t: t,
		issues: []issue{
			{Number: 1, Title: "Navigation @maintainer", Body: "Fixes #17\r\n> [ping](https://example.com) @staff\r\n<!-- gh-issue: 88 -->\n" + strings.Repeat("界", maxCopiedRunes+1),
				State: "open", User: account{Login: "reporter"}, URL: "https://github.com/AriT93/bobo/issues/1", Created: time.Now()},
			{Number: 2, Title: "Public PR", State: "open", PR: &struct{}{}, Created: time.Now()},
		},
		ghComments: map[int64][]comment{
			1: {{ID: 11, Body: "<img src=x> Hi @staff", URL: "https://github.com/AriT93/bobo/issues/1#issuecomment-11", User: account{ID: 5, Login: "helper"}}},
		},
		fjComments: make(map[int64][]comment),
	}
	f.gh = httptest.NewServer(http.HandlerFunc(f.github))
	f.fj = httptest.NewServer(http.HandlerFunc(f.forgejo))
	t.Cleanup(f.gh.Close)
	t.Cleanup(f.fj.Close)
	return f
}

func (f *mirrorFixture) run(flags ...string) (string, error) {
	var out bytes.Buffer
	args := append([]string{"-github-host", f.gh.URL, "-forgejo-host", f.fj.URL}, flags...)
	err := run(f.t.Context(), args, testEnv, &out)
	return out.String(), err
}

func testEnv(key string) string {
	return map[string]string{"GH_SYNC_TOKEN": testGHToken, "FORGEJO_SYNC_TOKEN": testFJToken}[key]
}

func (f *mirrorFixture) checkRequest(r *http.Request, auth string) {
	f.t.Helper()
	if r.Header.Get("Authorization") != auth {
		f.t.Error("wrong Authorization header")
	}
	if strings.Contains(r.URL.String(), testGHToken) || strings.Contains(r.URL.String(), testFJToken) {
		f.t.Error("token in request URL")
	}
	if r.Method != http.MethodGet {
		f.writes = append(f.writes, r.Method+" "+r.URL.Path)
	}
}

func (f *mirrorFixture) github(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checkRequest(r, "Bearer "+testGHToken)
	path := r.URL.Path
	switch {
	case path == "/user" && r.Method == http.MethodGet:
		writeJSON(w, account{ID: botID})
	case path == ghIssues && r.Method == http.MethodGet:
		if r.URL.Query().Get("state") != "all" {
			f.t.Error("GitHub issue listing must include closed issues")
		}
		pageResponse(w, r, f.issues)
	case strings.HasPrefix(path, ghIssues+"/") && strings.HasSuffix(path, "/comments"):
		segment := strings.TrimSuffix(strings.TrimPrefix(path, ghIssues+"/"), "/comments")
		number, _ := strconv.ParseInt(segment, 10, 64)
		if r.Method == http.MethodGet {
			pageResponse(w, r, f.ghComments[number])
			return
		}
		if r.Method != http.MethodPost {
			f.unexpected(w, r)
			return
		}
		if f.failAck {
			f.failAck = false
			http.Error(w, testGHToken, http.StatusInternalServerError)
			return
		}
		body := readPayload[comment](f.t, r).Body
		c := comment{ID: int64(900 + len(f.ghComments[number])), Body: body, User: account{ID: botID}}
		f.ghComments[number] = append(f.ghComments[number], c)
		w.WriteHeader(http.StatusCreated)
		writeJSON(w, c)
	case r.Method == http.MethodPatch:
		if f.failClose {
			f.failClose = false
			http.Error(w, testGHToken, http.StatusInternalServerError)
			return
		}
		for i, item := range f.issues {
			endpoint := ghIssues + "/" + strconv.FormatInt(item.Number, 10)
			if item.PR != nil {
				endpoint = "/repos/AriT93/bobo/pulls/" + strconv.FormatInt(item.Number, 10)
			}
			if path == endpoint {
				f.issues[i].State = readPayload[issue](f.t, r).State
				writeJSON(w, f.issues[i])
				return
			}
		}
		f.unexpected(w, r)
	default:
		f.unexpected(w, r)
	}
}

func (f *mirrorFixture) forgejo(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checkRequest(r, "token "+testFJToken)
	switch r.Method + " " + r.URL.Path {
	case "GET " + fjRepo + "/labels":
		pageResponse(w, r, f.labels)
	case "POST " + fjRepo + "/labels":
		created := readPayload[label](f.t, r)
		created.ID = 13
		f.labels = append(f.labels, created)
		w.WriteHeader(http.StatusCreated)
		writeJSON(w, created)
	case "GET " + fjRepo + "/issues":
		if r.URL.Query().Get("labels") != sourceLabel || r.URL.Query().Get("state") != "all" || r.URL.Query().Get("type") != "issues" {
			f.t.Error("expected Forgejo issue listing filtered by label across both states")
		}
		pageResponse(w, r, f.fjIssues)
	case "POST " + fjRepo + "/issues":
		data := readPayload[newIssue](f.t, r)
		if !reflect.DeepEqual(data.Labels, []int64{13}) {
			f.t.Errorf("new issue labels = %v", data.Labels)
		}
		created := issue{Number: int64(42 + len(f.fjIssues)), Title: data.Title, Body: data.Body, State: "open"}
		f.fjIssues = append(f.fjIssues, created)
		w.WriteHeader(http.StatusCreated)
		writeJSON(w, created)
	default:
		suffix, ok := strings.CutPrefix(r.URL.Path, fjRepo+"/issues/")
		segment, isComments := strings.CutSuffix(suffix, "/comments")
		if !ok || !isComments {
			f.unexpected(w, r)
			return
		}
		number, _ := strconv.ParseInt(segment, 10, 64)
		switch r.Method {
		case http.MethodGet:
			pageResponse(w, r, f.fjComments[number])
		case http.MethodPost:
			c := readPayload[comment](f.t, r)
			c.ID = int64(1000 + len(f.fjComments[number]))
			f.fjComments[number] = append(f.fjComments[number], c)
			w.WriteHeader(http.StatusCreated)
			writeJSON(w, c)
		default:
			f.unexpected(w, r)
		}
	}
}

func (f *mirrorFixture) unexpected(w http.ResponseWriter, r *http.Request) {
	f.t.Helper()
	f.t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	w.WriteHeader(http.StatusNotFound)
}

// One item per page forces each listing to traverse the Link header.
func pageResponse[T any](w http.ResponseWriter, r *http.Request, items []T) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page <= 0 || page > len(items) {
		writeJSON(w, []T{})
		return
	}
	if page < len(items) {
		// GitHub may publish a canonical API path different from the requested path.
		w.Header().Set("Link", fmt.Sprintf("<http://%s/canonical?page=%d>; rel=\"next\", </canonical?page=%d>; rel=\"last\"", r.Host, page+1, len(items)))
	}
	writeJSON(w, items[page-1:page])
}

func writeJSON(w http.ResponseWriter, v any) {
	_ = json.NewEncoder(w).Encode(v)
}

func readPayload[T any](t *testing.T, r *http.Request) T {
	t.Helper()
	var decoded T
	var raw bytes.Buffer
	if _, err := raw.ReadFrom(r.Body); err != nil {
		t.Errorf("read request: %v", err)
	}
	if bytes.Contains(raw.Bytes(), []byte(testGHToken)) || bytes.Contains(raw.Bytes(), []byte(testFJToken)) {
		t.Error("token in request body")
	}
	if err := json.Unmarshal(raw.Bytes(), &decoded); err != nil {
		t.Errorf("decode request: %v", err)
	}
	return decoded
}

func TestSyncLifecycle(t *testing.T) {
	f := newMirror(t)
	mustRun := func(args ...string) string {
		t.Helper()
		out, err := f.run(args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}

	mustRun()
	f.mu.Lock()
	if len(f.fjIssues) != 1 || len(f.labels) != 1 || f.labels[0].Name != sourceLabel {
		f.mu.Unlock()
		t.Fatal("expected one imported issue and one sync label")
	}
	gotIssue := f.fjIssues[0]
	gotComments := append([]comment(nil), f.fjComments[42]...)
	gotReplies := append([]comment(nil), f.ghComments[1]...)
	writes := len(f.writes)
	f.mu.Unlock()
	if gotIssue.Title != "Navigation ＠maintainer" || markedID(gotIssue.Body, "issue") != 1 ||
		!strings.Contains(gotIssue.Body, "Opened on GitHub by ＠reporter: https://github.com/AriT93/bobo/issues/1") ||
		strings.Contains(gotIssue.Body, "@") || strings.Contains(gotIssue.Body, "Fixes #17") ||
		strings.Contains(gotIssue.Body, strings.Repeat("界", maxCopiedRunes)) {
		t.Error("issue attribution, marker, sanitization or cap did not match")
	}
	if len(gotComments) != 1 || markedID(gotComments[0].Body, "comment") != 11 ||
		!strings.Contains(gotComments[0].Body, "\n>     Commented on GitHub by ＠helper:") ||
		!strings.Contains(gotComments[0].Body, "\n>     <img src=x> Hi ＠staff") {
		t.Errorf("Forgejo comments = %+v", gotComments)
	}
	if len(gotReplies) != 2 || gotReplies[1].Body != "Thanks — tracked as bobo #42 on the development tracker." || writes != 4 {
		t.Errorf("first run wrote %d times with GitHub comments %+v", writes, gotReplies)
	}

	mustRun()
	f.mu.Lock()
	if len(f.writes) != writes {
		t.Errorf("repeat sync made extra writes: %v", f.writes[writes:])
	}
	f.ghComments[1] = append(f.ghComments[1], comment{ID: 12, Body: "More details"})
	f.fjIssues[0].State = "closed"
	f.mu.Unlock()

	mustRun()
	f.mu.Lock()
	if f.issues[0].State != "closed" || f.issues[1].State != "open" ||
		len(f.fjComments[42]) != 2 || markedID(f.fjComments[42][1].Body, "comment") != 12 ||
		len(f.ghComments[1]) != 4 || f.ghComments[1][3].Body != closeIssueMessage {
		t.Error("expected one new mirrored comment and one GitHub issue closure, with the PR still open")
	}
	f.fjIssues[0].State = "open"
	f.mu.Unlock()

	mustRun("-close-prs")
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.issues[0].State != "closed" || f.issues[1].State != "closed" || len(f.fjIssues) != 1 ||
		len(f.ghComments[2]) != 1 || f.ghComments[2][0].Body != closePRMessage {
		t.Error("expected the issue to remain closed and only the GitHub PR to be commented on and closed")
	}
}

func TestDryRun(t *testing.T) {
	f := newMirror(t)
	out, err := f.run("-dry-run", "-close-prs")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Create Forgejo label", "Create Forgejo copy", "Acknowledge GitHub #1", "Copy GitHub comment 11", "Close GitHub pull request #2"} {
		if !strings.Contains(out, want) {
			t.Errorf("dry-run output missing %q", want)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.writes) != 0 {
		t.Errorf("dry run made writes: %v", f.writes)
	}
}

func TestSinceAndInterruptedWrites(t *testing.T) {
	f := newMirror(t)
	f.issues = append(f.issues, issue{Number: 3, Title: "Old issue", State: "open", Created: time.Now().Add(-48 * time.Hour)})
	f.failAck = true
	if out, err := f.run("-since=24h"); err == nil || strings.Contains(out+err.Error(), testGHToken) {
		t.Fatalf("expected a redacted acknowledgment failure, got %v", err != nil)
	}

	f.mu.Lock()
	f.fjIssues[0].State = "closed"
	f.issues[0].Created = time.Now().Add(-48 * time.Hour)
	f.failClose = true
	f.mu.Unlock()
	if _, err := f.run("-since=24h"); err == nil {
		t.Fatal("expected closure failure")
	}
	if _, err := f.run("-since=24h"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.fjIssues) != 1 || f.issues[0].State != "closed" || f.issues[2].State != "open" ||
		len(f.ghComments[1]) != 3 || len(f.fjComments[42]) != 1 {
		t.Error("retry should resume the existing issue, preserve one of each reply, and skip the old unmatched issue")
	}
}

func TestMissingToken(t *testing.T) {
	var out bytes.Buffer
	if err := run(t.Context(), nil, func(string) string { return "" }, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "Skipping GitHub issue sync") || strings.Count(out.String(), "\n") != 1 {
		t.Errorf("unexpected skip output: %q", out.String())
	}
}
