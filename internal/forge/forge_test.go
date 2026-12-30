package forge

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAuthenticatedClientDetection(t *testing.T) {
	if Authenticated(newGitHub(gitHubEndpoints("github.com"), "secret", http.DefaultClient)) != true {
		t.Fatal("GitHub token was not detected")
	}
	if Authenticated(newGitHub(gitHubEndpoints("github.com"), "", http.DefaultClient)) {
		t.Fatal("anonymous GitHub client reported authenticated")
	}
	if !Authenticated(newForgejo("https://git.example.org/api/v1", "https://git.example.org", "secret", http.DefaultClient)) {
		t.Fatal("Forgejo token was not detected")
	}
}

// fakeRun replaces runCmd. A key is the command and its arguments joined by
// spaces. A value that starts with "!" makes the command fail. It returns
// the keys that ran, in order.
func fakeRun(t *testing.T, out map[string]string) *[]string {
	t.Helper()
	var calls []string
	orig := runCmd
	t.Cleanup(func() { runCmd = orig })
	runCmd = func(_ context.Context, name string, args ...string) ([]byte, error) {
		key := strings.Join(append([]string{name}, args...), " ")
		calls = append(calls, key)
		v, ok := out[key]
		if !ok {
			return nil, errors.New("not found: " + name)
		}
		if strings.HasPrefix(v, "!") {
			return nil, errors.New("exit status 1")
		}
		return []byte(v + "\n"), nil
	}
	return &calls
}

// clearTokenEnv unsets the token variables for the test.
func clearTokenEnv(t *testing.T) {
	t.Helper()
	for _, n := range []string{"GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "FORGEJO_TOKEN", "BOBO_TEST_TOKEN_ENV"} {
		t.Setenv(n, "")
	}
}

func resetTokenCommands(t *testing.T) {
	t.Helper()
	tokenCommands.Lock()
	oldValues, oldPending := tokenCommands.values, tokenCommands.pending
	tokenCommands.values = make(map[string]string)
	tokenCommands.pending = make(map[string]chan struct{})
	tokenCommands.Unlock()
	t.Cleanup(func() {
		tokenCommands.Lock()
		tokenCommands.values, tokenCommands.pending = oldValues, oldPending
		tokenCommands.Unlock()
	})
}

func TestGitHubTokenOrder(t *testing.T) {
	for _, tt := range []struct {
		name string
		host string
		env  map[string]string
		hc   HostConfig
		cmds map[string]string
		want string
		ran  []string
	}{
		{"github.com env", "github.com", map[string]string{"GITHUB_TOKEN": "t-gitub", "GH_TOKEN": "t-gh"}, HostConfig{}, nil, "t-gh", nil},
		{"github.com second env", "github.com", map[string]string{"GITHUB_TOKEN": "t-gitub"}, HostConfig{}, nil, "t-gitub", nil},
		{"github.com gh", "github.com", nil, HostConfig{}, map[string]string{"gh auth token --hostname github.com": "t-cli"}, "t-cli", []string{"gh auth token --hostname github.com"}},
		{"github.com anonymous", "github.com", nil, HostConfig{}, map[string]string{"gh auth token --hostname github.com": "!"}, "", []string{"gh auth token --hostname github.com"}},
		{"ghe enterprise env", "ghe.example.com", map[string]string{"GH_ENTERPRISE_TOKEN": "t-ent", "GH_TOKEN": "t-wrong"}, HostConfig{}, nil, "t-ent", nil},
		{"ghe token_env beats gh", "ghe.example.com", map[string]string{"BOBO_TEST_TOKEN_ENV": "t-cfg"}, HostConfig{TokenEnv: "BOBO_TEST_TOKEN_ENV"}, map[string]string{"gh auth token --hostname ghe.example.com": "t-cli"}, "t-cfg", nil},
		{"ghe token_command", "ghe.example.com", nil, HostConfig{TokenCommand: []string{"pass", "show", "ghe"}}, map[string]string{"pass show ghe": "t-pass"}, "t-pass", []string{"pass show ghe"}},
		{"ghe token_command fails", "ghe.example.com", nil, HostConfig{TokenCommand: []string{"pass", "show", "ghe"}}, map[string]string{"pass show ghe": "!"}, "", []string{"pass show ghe"}},
		{"ghe gh", "ghe.example.com", nil, HostConfig{}, map[string]string{"gh auth token --hostname ghe.example.com": "t-cli"}, "t-cli", []string{"gh auth token --hostname ghe.example.com"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resetTokenCommands(t)
			clearTokenEnv(t)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			calls := fakeRun(t, tt.cmds)
			tok, err := gitHubToken(context.Background(), tt.host, tt.hc)
			if tt.name == "ghe token_command fails" {
				if err == nil || strings.Contains(err.Error(), "t-") {
					t.Fatalf("err = %v; want a token_command error without output", err)
				}
				return
			}
			if err != nil || tok != tt.want {
				t.Errorf("token = %q, %v; want %q", tok, err, tt.want)
			}
			if strings.Join(*calls, "|") != strings.Join(tt.ran, "|") {
				t.Errorf("commands run = %v; want %v", *calls, tt.ran)
			}
		})
	}
}

func TestForgejoTokenOrder(t *testing.T) {
	resetTokenCommands(t)
	clearTokenEnv(t)
	calls := fakeRun(t, map[string]string{"pass show fj": "t-pass"})
	t.Setenv("FORGEJO_TOKEN", "t-env")
	t.Setenv("BOBO_TEST_TOKEN_ENV", "t-cfg")
	tok, _ := forgejoToken(context.Background(), "fj.example.org", HostConfig{TokenEnv: "BOBO_TEST_TOKEN_ENV", TokenCommand: []string{"pass", "show", "fj"}})
	if tok != "t-cfg" || len(*calls) != 0 {
		t.Errorf("token_env should win: %q, commands %v", tok, *calls)
	}
	tok, _ = configToken(context.Background(), "fj.example.org", HostConfig{TokenCommand: []string{"pass", "show", "fj"}})
	if tok != "t-pass" {
		t.Errorf("token_command = %q", tok)
	}
	tok, _ = forgejoToken(context.Background(), "fj.example.org", HostConfig{})
	if tok != "t-env" {
		t.Errorf("FORGEJO_TOKEN = %q", tok)
	}
	t.Setenv("FORGEJO_TOKEN", "")
	if tok, _ := forgejoToken(context.Background(), "fj.example.org", HostConfig{}); tok != "" {
		t.Errorf("anonymous = %q", tok)
	}
	if len(*calls) != 1 {
		t.Errorf("gh must never run for Forgejo: %v", *calls)
	}
}

func TestTokenCommandTimeout(t *testing.T) {
	resetTokenCommands(t)
	originalTimeout := tokenCommandTimeout
	tokenCommandTimeout = 20 * time.Millisecond
	t.Cleanup(func() { tokenCommandTimeout = originalTimeout })
	originalRun := runCmd
	t.Cleanup(func() { runCmd = originalRun })
	var calls int
	runCmd = func(ctx context.Context, _ string, _ ...string) ([]byte, error) {
		calls++
		<-ctx.Done()
		return nil, ctx.Err()
	}
	_, err := configToken(context.Background(), "slow.example.org", HostConfig{TokenCommand: []string{"sleep"}})
	const want = "token command timed out after 20ms: unlock 1Password or check token_command"
	if err == nil || err.Error() != want {
		t.Fatalf("configToken error = %v, want %q", err, want)
	}
	if calls != 1 {
		t.Fatalf("token command ran %d times, want 1", calls)
	}
}

func TestTokenCommandCachesSuccessfulTokenByHost(t *testing.T) {
	resetTokenCommands(t)
	var calls int
	originalRun := runCmd
	t.Cleanup(func() { runCmd = originalRun })
	runCmd = func(context.Context, string, ...string) ([]byte, error) {
		calls++
		return []byte("cached-token\n"), nil
	}
	hc := HostConfig{TokenCommand: []string{"op", "read", "token"}}
	for i := 0; i < 2; i++ {
		token, err := configToken(context.Background(), "vault.example.org", hc)
		if err != nil || token != "cached-token" {
			t.Fatalf("configToken = %q, %v", token, err)
		}
	}
	if calls != 1 {
		t.Fatalf("token command ran %d times, want 1", calls)
	}
}

func TestInGHHosts(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hosts.yml")
	if err := os.WriteFile(path, []byte(`# gh config
github.com:
    user: someone
    oauth_token: not-printed
ghe.example.com:
    user: someone
    git_protocol: https
`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GH_CONFIG_DIR", dir)
	for host, want := range map[string]bool{
		"ghe.example.com": true,
		"github.com":      true,
		"git.example.org": false,
		"ghe.example":     false,
		"oauth_token":     false,
	} {
		if got := inGHHosts(host); got != want {
			t.Errorf("inGHHosts(%q) = %v; want %v", host, got, want)
		}
	}
	t.Setenv("GH_CONFIG_DIR", filepath.Join(dir, "missing"))
	if inGHHosts("ghe.example.com") {
		t.Error("missing hosts.yml must not match")
	}
}

func TestForTyped(t *testing.T) {
	clearTokenEnv(t)
	fakeRun(t, nil) // no real gh or token command runs
	t.Setenv("FORGEJO_TOKEN", "t-fj")
	t.Setenv("GH_ENTERPRISE_TOKEN", "t-ghe")
	cfg := Config{Hosts: map[string]HostConfig{
		"git.example.org": {Type: "forgejo"},
		"ghe.example.com": {Type: "github"},
		"github.com":      {Type: "github", TokenEnv: "BOBO_TEST_TOKEN_ENV"},
	}}
	ctx := context.Background()

	c, err := For(ctx, "git.example.org", cfg)
	if err != nil {
		t.Fatal(err)
	}
	fj, ok := c.(*forgejoClient)
	if !ok || fj.api != "https://git.example.org/api/v1" || fj.token != "t-fj" {
		t.Errorf("forgejo client = %#v", c)
	}

	c, err = For(ctx, "GHE.example.com", cfg)
	if err != nil {
		t.Fatal(err)
	}
	gh, ok := c.(*githubClient)
	if !ok || gh.ep.api != "https://ghe.example.com/api/v3" || gh.ep.graphql != "https://ghe.example.com/api/graphql" || gh.token != "t-ghe" {
		t.Errorf("ghe client = %#v", c)
	}

	c, err = For(ctx, "github.com", Config{})
	if err != nil {
		t.Fatal(err)
	}
	gh, ok = c.(*githubClient)
	if !ok || gh.ep.api != "https://api.github.com" || gh.ep.graphql != "https://api.github.com/graphql" {
		t.Errorf("github client = %#v", c)
	}
}

func TestForUnknownHost(t *testing.T) {
	clearTokenEnv(t)
	t.Setenv("GH_CONFIG_DIR", t.TempDir())
	// A closed local port: the probe fails at once, with no outside traffic.
	srv := httptest.NewServer(http.NotFoundHandler())
	host := strings.TrimPrefix(srv.URL, "http://")
	srv.Close()
	if _, err := For(context.Background(), host, Config{}); !errors.Is(err, ErrNotForge) {
		t.Errorf("err = %v; want ErrNotForge", err)
	}
	if _, err := For(context.Background(), "", Config{}); !errors.Is(err, ErrNotForge) {
		t.Errorf("empty host: %v", err)
	}
}

// forgetProbes empties the cache. The system may give a server the port of an
// earlier one, and with it that one's cached answer.
func forgetProbes() {
	probeResults.Lock()
	clear(probeResults.m)
	probeResults.Unlock()
}

func TestProbeForgejo(t *testing.T) {
	for _, tt := range []struct {
		name   string
		status int
		body   string
		want   bool
	}{
		{"forgejo", http.StatusOK, `{"version":"17.0.0"}`, true},
		{"not json", http.StatusOK, `<html>`, false},
		{"json without version", http.StatusOK, `{"name":"x"}`, false},
		{"json array", http.StatusOK, `[]`, false},
		{"not found", http.StatusNotFound, `{"version":"x"}`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var hits int
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits++
				if r.URL.Path != "/api/v1/version" {
					t.Errorf("probe path = %s", r.URL.Path)
				}
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()
			forgetProbes()
			if got := probeForgejo(context.Background(), srv.Client(), srv.URL, ""); got != tt.want {
				t.Errorf("probe = %v; want %v", got, tt.want)
			}
			if probeForgejo(context.Background(), srv.Client(), srv.URL, "") != tt.want || hits != 1 {
				t.Errorf("second probe must use the cache: hits = %d", hits)
			}
		})
	}
}

func TestProbeForgejoCanceled(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":"1"}`))
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if probeForgejo(ctx, srv.Client(), srv.URL, "") {
		t.Error("canceled probe must not succeed")
	}
	// Not cached: a live context gets the real answer.
	if !probeForgejo(context.Background(), srv.Client(), srv.URL, "") {
		t.Error("canceled probe was cached")
	}
}

func TestProbeForgejoUsesTokenOnVersion(t *testing.T) {
	var auth string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/version" {
			t.Errorf("path=%s", r.URL.Path)
		}
		auth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"version":"17.0.2+gitea-1.22.0"}`))
	}))
	defer srv.Close()
	if !probeForgejo(context.Background(), srv.Client(), srv.URL, "secret-token") {
		t.Fatal("authenticated version response was not recognized")
	}
	if auth != "token secret-token" {
		t.Fatalf("authorization=%q", auth)
	}
}

func TestProbeForgejoFallsBackToSwaggerAfterForbidden(t *testing.T) {
	var versionAuth, swaggerAuth string
	var versionHits, swaggerHits int
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/version":
			versionHits++
			versionAuth = r.Header.Get("Authorization")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"Only signed in user is allowed to call APIs."}`))
		case "/swagger.v1.json":
			swaggerHits++
			swaggerAuth = r.Header.Get("Authorization")
			_, _ = w.Write([]byte(`{"info":{"title":"Gitea API","version":"17.0.2+gitea-1.22.0"}}`))
		default:
			t.Errorf("unexpected probe path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	if !probeForgejo(context.Background(), srv.Client(), srv.URL, "secret-token") {
		t.Fatal("swagger Gitea identity was not recognized")
	}
	if versionAuth != "token secret-token" || swaggerAuth != "" || versionHits != 1 || swaggerHits != 1 {
		t.Fatalf("version auth %q swagger auth %q hits %d/%d", versionAuth, swaggerAuth, versionHits, swaggerHits)
	}
}

func TestForDoesNotSendGlobalForgejoTokenToUnlistedHost(t *testing.T) {
	t.Setenv("FORGEJO_TOKEN", "test-secret")
	t.Setenv("GH_ENTERPRISE_TOKEN", "gh-secret")
	var apiAuth, probeAuth string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/version":
			probeAuth = r.Header.Get("Authorization")
			_, _ = w.Write([]byte(`{"version":"17.0.2"}`))
		case "/api/v1/repos/o/r/pulls/1":
			apiAuth = r.Header.Get("Authorization")
			_, _ = w.Write([]byte(`{"title":"private PR"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := httpClient
	httpClient = srv.Client()
	defer func() { httpClient = old }()
	c, err := For(context.Background(), strings.TrimPrefix(srv.URL, "https://"), Config{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.PR(context.Background(), Ref{Host: strings.TrimPrefix(srv.URL, "https://"), Owner: "o", Repo: "r", Kind: KindPR, Number: 1}); err != nil {
		t.Fatal(err)
	}
	if apiAuth != "" || probeAuth != "" {
		t.Fatalf("unlisted host received Authorization probe=%q api=%q", probeAuth, apiAuth)
	}
}

func TestForUsesConfiguredForgejoTokenAfterSwaggerFallback(t *testing.T) {
	t.Setenv("FORGEJO_TOKEN", "test-secret")
	var versionAuth, apiAuth string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/version":
			versionAuth = r.Header.Get("Authorization")
			w.WriteHeader(http.StatusForbidden)
		case "/swagger.v1.json":
			_, _ = w.Write([]byte(`{"info":{"title":"Gitea API","version":"17.0.2+gitea-1.22.0"}}`))
		case "/api/v1/repos/o/r/pulls/1":
			apiAuth = r.Header.Get("Authorization")
			_, _ = w.Write([]byte(`{"title":"private PR"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := httpClient
	httpClient = srv.Client()
	defer func() { httpClient = old }()
	host := strings.TrimPrefix(srv.URL, "https://")
	c, err := For(context.Background(), host, Config{Hosts: map[string]HostConfig{host: {}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.PR(context.Background(), Ref{Host: host, Owner: "o", Repo: "r", Kind: KindPR, Number: 1}); err != nil {
		t.Fatal(err)
	}
	if versionAuth != "token test-secret" || apiAuth != "token test-secret" {
		t.Fatalf("auth headers probe=%q api=%q", versionAuth, apiAuth)
	}
}

func TestStatusErr(t *testing.T) {
	for _, tt := range []struct {
		name   string
		r      reply
		authed bool
		kind   error
		msg    string
	}{
		{"rate limit anonymous", reply{status: 403, header: http.Header{"X-Ratelimit-Remaining": {"0"}}}, false, ErrRateLimit, "GitHub rate limit; sign in with gh auth login"},
		{"rate limit signed in", reply{status: 429}, true, ErrRateLimit, "GitHub rate limit; try again later"},
		{"forbidden is no access", reply{status: 403, header: http.Header{}}, true, ErrNoAccess, "not found or no access"},
		{"secondary rate limit body", reply{status: 403, body: []byte(`{"message":"You have exceeded a secondary rate limit."}`)}, true, ErrRateLimit, "GitHub rate limit; try again later"},
		{"retry after", reply{status: 403, header: http.Header{"Retry-After": {"30"}}}, false, ErrRateLimit, "GitHub rate limit; sign in with gh auth login"},
		{"not found anonymous", reply{status: 404}, false, ErrNoAccess, "not found or no access; sign in with gh auth login"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := statusErr(tt.r, "GitHub", "sign in with gh auth login", tt.authed)
			if !errors.Is(err, tt.kind) || err.Error() != tt.msg {
				t.Errorf("err = %v; want %v with %q", err, tt.kind, tt.msg)
			}
		})
	}
	if err := statusErr(reply{status: 500}, "Forgejo", "", false); errors.Is(err, ErrNoAccess) || err == nil {
		t.Errorf("500 = %v", err)
	}
}

func TestCompareRefValidationAndEscaping(t *testing.T) {
	for _, bad := range []string{".", "..", "main/../admin", "main/./feature", "/leading", "trailing/", "double//slash", "bad ref", "x?y", "x#y", "x\\y"} {
		if validGitRef(bad) {
			t.Errorf("accepted unsafe ref %q", bad)
		}
	}
	if !validGitRef("feature/topic-v2") {
		t.Fatal("rejected ordinary slash branch")
	}
	if got := compareSpec("main", "feature/topic-v2", true); got != "main...feature%2Ftopic-v2" {
		t.Fatalf("compareSpec = %q", got)
	}
	if !errors.Is(validateCompareRefs("main", "../../user"), ErrBadRef) {
		t.Fatal("unsafe compare was not rejected")
	}
}

func TestWebURL(t *testing.T) {
	c := newGitHub(gitHubEndpoints("github.com"), "", httpClient)
	for _, tt := range []struct {
		raw, want string
	}{
		{"https://github.com/o/r/pull/3/files", "https://github.com/o/r/pull/3"},
		{"https://github.com/o/r/pull/3/commits/abcdef1", "https://github.com/o/r/pull/3/commits/abcdef1"},
		{"https://github.com/o/r/commit/abcdef1", "https://github.com/o/r/commit/abcdef1"},
		{"https://github.com/o/r/compare/a...feat/x", "https://github.com/o/r/compare/a...feat%2Fx"},
		{"https://github.com/o/r/compare/a..b", "https://github.com/o/r/compare/a..b"},
	} {
		r, ok := ParseURL(tt.raw)
		if !ok {
			t.Fatalf("ParseURL(%q) failed", tt.raw)
		}
		if got := c.WebURL(r); got != tt.want {
			t.Errorf("WebURL = %q; want %q", got, tt.want)
		}
	}
	fj := newForgejo("https://git.example.org/api/v1", "https://git.example.org", "", httpClient)
	r, _ := ParseURL("https://git.example.org/o/r/pulls/3/commits/abcdef1")
	if got := fj.WebURL(r); got != "https://git.example.org/o/r/pulls/3/commits/abcdef1" {
		t.Errorf("forgejo WebURL = %q", got)
	}
}

func TestNewCommit(t *testing.T) {
	c := newCommit("0123456789abcdef", "u", "Fix the thing\r\n\nLong body", "Ada", ghTestTime)
	if c.Short != "0123456" || c.Subject != "Fix the thing" || c.Message != "Fix the thing\r\n\nLong body" {
		t.Errorf("commit = %+v", c)
	}
}
