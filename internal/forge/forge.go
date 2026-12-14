package forge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"git.turetzky.org/bobo/bobo/internal/procenv"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// MaxDiff is the largest diff text a call returns: 20 MiB.
const MaxDiff = 20 << 20

var tokenCommandTimeout = 20 * time.Second

// Errors that callers can test with errors.Is. Each has a short message
// that is safe to show to the user.
var (
	// ErrGone means a commit SHA is no longer on the server. It was
	// force-pushed away and garbage-collected.
	ErrGone = errors.New("this version is no longer on the server")
	// ErrTooLarge means a diff is over MaxDiff.
	ErrTooLarge = errors.New("diff is over 20 MiB")
	// ErrRateLimit means the forge refused the request for rate reasons.
	ErrRateLimit = errors.New("rate limit reached")
	// ErrNoAccess means the repository or object is missing, or the token
	// may not read it.
	ErrNoAccess = errors.New("not found or no access")
	// ErrNotForge means the host is neither GitHub nor Forgejo.
	ErrNotForge = errors.New("not a GitHub or Forgejo host")
	// ErrNoRangeDiff means the forge cannot diff two arbitrary commits.
	// Forgejo's API has no compare diff, so changes since a force-pushed
	// version need a local checkout.
	ErrNoRangeDiff = errors.New("changes since this version need a local checkout")
	ErrBadRef      = errors.New("invalid compare ref")
)

// apiError is an error with a specific message. It matches one of the
// sentinel errors with errors.Is.
type apiError struct {
	kind error
	msg  string
}

func (e *apiError) Error() string { return e.msg }
func (e *apiError) Unwrap() error { return e.kind }

// PR is a pull request.
type PR struct {
	Title, Body string // Body is markdown
	Author      string
	State       string // open, closed or merged
	Draft       bool
	Base, Head  Branch
	Created     time.Time
	Updated     time.Time
	URL         string
	Labels      []string
	Additions   int
	Deletions   int
	// ChangedFiles counts the files in the diff.
	ChangedFiles int
	// CommitCount is the number of commits in the pull request. GitHub
	// lists at most 250 in Commits, so compare the two to detect a cut
	// list. It is 0 when the forge does not report it.
	CommitCount int
}

// Branch is one end of a pull request.
type Branch struct {
	Ref string
	SHA string
}

// Commit is one commit of a pull request.
type Commit struct {
	SHA     string
	Short   string
	Subject string // the first line of Message
	Message string
	Author  string
	Date    time.Time
	URL     string
	More    bool // FileCommits: the forge reports commits beyond the first page.
}

// Version is one force push to a pull request's head branch. Before and
// After are the head commits on either side of the push.
type Version struct {
	Before, After string
	Time          time.Time
	Actor         string
}

// Client reads one forge.
type Client interface {
	// PR returns a pull request. A commit inside a pull request has the
	// pull request's number too, so PR accepts that Ref as well.
	PR(ctx context.Context, r Ref) (*PR, error)
	// Commits returns the commits of a pull request, oldest first. GitHub
	// returns at most 250.
	Commits(ctx context.Context, r Ref) ([]Commit, error)
	// FileCommits returns the newest commits that touched a file. It reads
	// one page; More is set on the final returned commit when more exist.
	FileCommits(ctx context.Context, r Ref) ([]Commit, error)
	// Versions returns the force pushes to a pull request, oldest first.
	// It returns none, and no error, when there were none.
	Versions(ctx context.Context, r Ref) ([]Version, error)
	// Diff returns the unified git diff of a whole pull request, one
	// commit, or a compare.
	Diff(ctx context.Context, r Ref) ([]byte, error)
	// DiffRange returns the unified diff between two commits of the repo.
	// Forgejo returns ErrNoRangeDiff.
	DiffRange(ctx context.Context, r Ref, base, head string) ([]byte, error)
	// WebURL returns the web page for a Ref on the forge.
	WebURL(r Ref) string
}

// Authenticated reports whether API requests use a configured credential.
func Authenticated(c Client) bool {
	if v, ok := c.(interface{ CacheAuthenticated() bool }); ok {
		return v.CacheAuthenticated()
	}
	switch v := c.(type) {
	case *githubClient:
		return v.token != ""
	case *forgejoClient:
		return v.token != ""
	default:
		return false
	}
}

// HostConfig is one [forge."HOST"] table.
type HostConfig struct {
	Type         string   // "github" or "forgejo"; empty to detect
	TokenEnv     string   // environment variable with the token
	TokenCommand []string // command whose standard output is the token
}

// Config holds the configured forge hosts, keyed by host name.
type Config struct {
	Hosts map[string]HostConfig
}

// httpClient is shared by all clients.
var httpClient = &http.Client{Timeout: 60 * time.Second}

// runCmd runs a command and returns its standard output. It is a variable
// so tests can replace gh and token commands. Errors never include the
// output, so a token cannot leak through them.
var runCmd = func(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = procenv.WithoutNotionToken(os.Environ())
	return cmd.Output()
}

// For returns the client for host. The host is GitHub when it is
// github.com, when [forge] says github, or when gh knows it as a GitHub
// Enterprise host. Otherwise bobo probes the host for a Forgejo API, once
// per process. It returns ErrNotForge when the probe fails.
func For(ctx context.Context, host string, cfg Config) (Client, error) {
	host = strings.ToLower(host)
	if host == "" {
		return nil, ErrNotForge
	}
	hc, configured := configuredHost(cfg, host)
	kind := hc.Type
	var fjToken string
	fjTokenResolved := false
	if kind == "" {
		switch {
		case host == "github.com", inGHHosts(host):
			kind = "github"
		default:
			if configured {
				var err error
				fjToken, err = forgejoToken(ctx, host, hc)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", host, err)
				}
			}
			fjTokenResolved = true
			if probeForgejo(ctx, httpClient, "https://"+host, fjToken) {
				kind = "forgejo"
			} else {
				return nil, &apiError{ErrNotForge, host + " is not a GitHub or Forgejo host"}
			}
		}
	}
	switch kind {
	case "github":
		tok, err := gitHubToken(ctx, host, hc)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", host, err)
		}
		return newGitHub(gitHubEndpoints(host), tok, httpClient), nil
	case "forgejo":
		if !fjTokenResolved {
			var err error
			fjToken, err = forgejoToken(ctx, host, hc)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", host, err)
			}
		}
		return newForgejo("https://"+host+"/api/v1", "https://"+host, fjToken, httpClient), nil
	}
	return nil, fmt.Errorf("%s: unknown forge type %q", host, hc.Type)
}

// IsGitHub reports whether host is configured or discoverable as GitHub/GHE.
func IsGitHub(ctx context.Context, host string, cfg Config) bool {
	host = strings.ToLower(host)
	hc, configured := configuredHost(cfg, host)
	if configured {
		if hc.Type != "" {
			return hc.Type == "github"
		}
	}
	if host == "github.com" || inGHHosts(host) {
		return true
	}
	tok := ""
	if configured {
		tok, _ = forgejoToken(ctx, host, hc)
	}
	return !probeForgejo(ctx, httpClient, "https://"+host, tok)
}

func configuredHost(cfg Config, host string) (HostConfig, bool) {
	for name, hc := range cfg.Hosts {
		if strings.EqualFold(name, host) {
			return hc, true
		}
	}
	return HostConfig{}, false
}

// gitHubToken finds a GitHub token. The order is the environment, then
// the host's token_env and token_command, then gh auth token.
func gitHubToken(ctx context.Context, host string, hc HostConfig) (string, error) {
	envs := []string{"GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"}
	if host == "github.com" {
		envs = []string{"GH_TOKEN", "GITHUB_TOKEN"}
	}
	if t := firstEnv(envs...); t != "" {
		return t, nil
	}
	if t, err := configToken(ctx, host, hc); t != "" || err != nil {
		return t, err
	}
	if out, err := runCmd(ctx, "gh", "auth", "token", "--hostname", host); err == nil {
		return strings.TrimSpace(string(out)), nil
	}
	return "", nil
}

// forgejoToken finds a Forgejo token: the host's token_env and
// token_command, then FORGEJO_TOKEN.
func forgejoToken(ctx context.Context, host string, hc HostConfig) (string, error) {
	if t, err := configToken(ctx, host, hc); t != "" || err != nil {
		return t, err
	}
	return firstEnv("FORGEJO_TOKEN"), nil
}

func firstEnv(names ...string) string {
	for _, n := range names {
		if v := strings.TrimSpace(os.Getenv(n)); v != "" {
			return v
		}
	}
	return ""
}

// configToken reads the token from the host's token_env or token_command.
func configToken(ctx context.Context, host string, hc HostConfig) (string, error) {
	if hc.TokenEnv != "" {
		if t := strings.TrimSpace(os.Getenv(hc.TokenEnv)); t != "" {
			return t, nil
		}
	}
	if len(hc.TokenCommand) > 0 {
		return configuredTokenCommand(ctx, host, hc.TokenCommand)
	}
	return "", nil
}

var tokenCommands = struct {
	sync.Mutex
	values  map[string]string
	pending map[string]chan struct{}
}{values: make(map[string]string), pending: make(map[string]chan struct{})}

func configuredTokenCommand(ctx context.Context, host string, command []string) (string, error) {
	for {
		tokenCommands.Lock()
		if token, ok := tokenCommands.values[host]; ok {
			tokenCommands.Unlock()
			return token, nil
		}
		if wait, ok := tokenCommands.pending[host]; ok {
			tokenCommands.Unlock()
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return "", errors.New("token_command failed")
			}
		}
		wait := make(chan struct{})
		tokenCommands.pending[host] = wait
		tokenCommands.Unlock()

		cmdCtx, cancel := context.WithTimeout(ctx, tokenCommandTimeout)
		out, err := runCmd(cmdCtx, command[0], command[1:]...)
		cancel()

		tokenCommands.Lock()
		delete(tokenCommands.pending, host)
		token := strings.TrimSpace(string(out))
		if err == nil && token != "" {
			tokenCommands.values[host] = token
		}
		close(wait)
		tokenCommands.Unlock()

		if err != nil {
			if cmdCtx.Err() == context.DeadlineExceeded && ctx.Err() == nil {
				return "", fmt.Errorf("token command timed out after 20s: unlock 1Password or check token_command")
			}
			return "", errors.New("token_command failed")
		}
		return token, nil
	}
}

// ghHostsFile is the path of gh's hosts.yml. It is a variable so tests can
// point it at a temporary file.
var ghHostsFile = func() string {
	if d := os.Getenv("GH_CONFIG_DIR"); d != "" {
		return filepath.Join(d, "hosts.yml")
	}
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" && filepath.IsAbs(d) {
		return filepath.Join(d, "gh", "hosts.yml")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "gh", "hosts.yml")
}

// inGHHosts reports whether gh's hosts.yml lists host. Its top-level keys
// are host names.
func inGHHosts(host string) bool {
	path := ghHostsFile()
	if path == "" {
		return false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(b), "\n") {
		if line == "" || line[0] == ' ' || line[0] == '\t' || line[0] == '#' {
			continue
		}
		key, ok := strings.CutSuffix(strings.TrimRight(line, " \r"), ":")
		if ok && strings.EqualFold(strings.Trim(key, `"'`), host) {
			return true
		}
	}
	return false
}

// probeResults caches the Forgejo probe per host for the process.
var probeResults = struct {
	sync.Mutex
	m map[string]bool
}{m: map[string]bool{}}

// probeForgejo reports whether base answers GET /api/v1/version with JSON
// that has a "version" key. The result is cached per base. A failed probe
// with a canceled parent context is not cached.

func probeForgejo(ctx context.Context, hc *http.Client, base, token string) bool {
	cacheKey := base
	if token != "" {
		cacheKey += "|authenticated"
	}
	probeResults.Lock()
	ok, known := probeResults.m[cacheKey]
	probeResults.Unlock()
	if known {
		return ok
	}
	parent := ctx
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	headers := http.Header{"Accept": {"application/json"}}
	if token != "" {
		headers.Set("Authorization", "token "+token)
	}
	r, err := fetch(ctx, hc, http.MethodGet, base+"/api/v1/version", headers, nil)
	if err != nil && parent.Err() != nil {
		return false
	}
	ok = false
	if err == nil && r.status == http.StatusOK {
		var v map[string]json.RawMessage
		ok = json.Unmarshal(r.body, &v) == nil && v["version"] != nil
	} else if err == nil && (r.status == http.StatusUnauthorized || r.status == http.StatusForbidden) {
		swagger, e := fetch(ctx, hc, http.MethodGet, base+"/swagger.v1.json", http.Header{"Accept": {"application/json"}}, nil)
		if e == nil && swagger.status == http.StatusOK {
			var spec struct {
				Info struct {
					Title   string `json:"title"`
					Version string `json:"version"`
				} `json:"info"`
			}
			if json.Unmarshal(swagger.body, &spec) == nil {
				description := strings.ToLower(spec.Info.Title + " " + spec.Info.Version)
				ok = strings.Contains(description, "gitea") || strings.Contains(description, "forgejo")
			}
		}
	}
	probeResults.Lock()
	probeResults.m[cacheKey] = ok
	probeResults.Unlock()
	return ok
}

// reply is an HTTP response with its body read in full.
type reply struct {
	status int
	header http.Header
	body   []byte
}

// fetch sends one request and reads the body, up to MaxDiff bytes.
// Error messages never include headers, so they never include a token.
func fetch(ctx context.Context, hc *http.Client, method, u string, hdr http.Header, body []byte) (reply, error) {
	req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(body))
	if err != nil {
		return reply{}, err
	}
	req.Header = hdr
	resp, err := hc.Do(req)
	if err != nil {
		return reply{}, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, MaxDiff+1))
	if err != nil {
		return reply{}, err
	}
	if len(b) > MaxDiff {
		return reply{}, &apiError{ErrTooLarge, fmt.Sprintf("diff is over %d MiB", MaxDiff>>20)}
	}
	return reply{status: resp.StatusCode, header: resp.Header, body: b}, nil
}

// statusErr turns a failed status into an error. hint tells the user how
// to fix a missing token. authed reports whether a token was sent.
func statusErr(r reply, name, hint string, authed bool) error {
	bodyText := strings.ToLower(string(r.body))
	rateHint := strings.Contains(bodyText, "rate limit") || strings.Contains(bodyText, "rate-limit") || r.header.Get("Retry-After") != ""
	rate := r.status == http.StatusTooManyRequests ||
		(r.status == http.StatusForbidden && (r.header.Get("X-RateLimit-Remaining") == "0" || rateHint))
	switch {
	case rate && authed:
		return &apiError{ErrRateLimit, name + " rate limit; try again later"}
	case rate:
		return &apiError{ErrRateLimit, name + " rate limit; " + hint}
	case r.status == http.StatusUnauthorized, r.status == http.StatusForbidden, r.status == http.StatusNotFound:
		msg := "not found or no access"
		if !authed {
			msg += "; " + hint
		}
		return &apiError{ErrNoAccess, msg}
	}
	return fmt.Errorf("%s returned HTTP %d", name, r.status)
}

// decodeJSON decodes a JSON reply body into v.
func decodeJSON(r reply, v any) error {
	if err := json.Unmarshal(r.body, v); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

// webURL builds the web page for r on a forge at base. prSeg is "pull" for
// GitHub and "pulls" for Forgejo.
func webURL(base, prSeg string, r Ref) string {
	repo := base + "/" + url.PathEscape(r.Owner) + "/" + url.PathEscape(r.Repo)
	switch r.Kind {
	case KindCommit:
		if r.Number > 0 {
			return fmt.Sprintf("%s/%s/%d/commits/%s", repo, prSeg, r.Number, r.SHA)
		}
		return repo + "/commit/" + r.SHA
	case KindCompare:
		return repo + "/compare/" + compareSpec(r.Base, r.Head, r.ThreeDot)
	}
	if r.Number > 0 {
		return fmt.Sprintf("%s/%s/%d", repo, prSeg, r.Number)
	}
	return repo
}

// compareSpec returns "A..B" or "A...B" for a compare, escaped for a URL
// path. Slashes in branch names stay as they are.
func compareSpec(base, head string, three bool) string {
	if validateCompareRefs(base, head) != nil {
		return ""
	}
	sep := ".."
	if three {
		sep = "..."
	}
	return url.PathEscape(base) + sep + url.PathEscape(head)
}

func validateCompareRefs(base, head string) error {
	if !validGitRef(base) || !validGitRef(head) {
		return ErrBadRef
	}
	return nil
}
func validGitRef(ref string) bool {
	if ref == "" || strings.HasPrefix(ref, "/") || strings.HasSuffix(ref, "/") || strings.Contains(ref, "//") || strings.Contains(ref, "..") || strings.Contains(ref, "@{") {
		return false
	}
	for _, seg := range strings.Split(ref, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, ".") || strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, ".lock") {
			return false
		}
	}
	for _, r := range ref {
		if r <= 0x20 || r == 0x7f || strings.ContainsRune("~^:?*[\\#%;", r) {
			return false
		}
	}
	return true
}
