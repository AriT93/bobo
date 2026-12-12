package forge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	fjHint     = "add a token with token_env or FORGEJO_TOKEN"
	fjPageSize = 50
	fjMaxPages = 100
	fjText     = "text/plain"
)

// forgejoClient reads a Forgejo or Gitea host over its v1 API.
type forgejoClient struct {
	api   string // https://HOST/api/v1
	web   string // https://HOST
	token string
	hc    *http.Client
}

func (c *forgejoClient) CacheAuthenticated() bool { return c.token != "" }

func newForgejo(api, web, token string, hc *http.Client) *forgejoClient {
	return &forgejoClient{api: api, web: web, token: token, hc: hc}
}

// header returns the request headers. The token goes only here.
func (c *forgejoClient) header(accept string) http.Header {
	h := http.Header{}
	h.Set("Accept", accept)
	h.Set("User-Agent", "bobo")
	if c.token != "" {
		h.Set("Authorization", "token "+c.token)
	}
	return h
}

// do sends a GET to u and checks the status. With sha set, a 404 or 422
// means the commit is gone when the repository still exists.
func (c *forgejoClient) do(ctx context.Context, r Ref, u, accept string, sha bool) (reply, error) {
	rep, err := fetch(ctx, c.hc, http.MethodGet, u, c.header(accept), nil)
	if err != nil {
		return reply{}, err
	}
	if rep.status/100 == 2 {
		return rep, nil
	}
	if sha && (rep.status == http.StatusNotFound || rep.status == http.StatusUnprocessableEntity) {
		if _, err := c.do(ctx, r, c.api+repoPath(r), "application/json", false); err != nil {
			return reply{}, err
		}
		return reply{}, ErrGone
	}
	return reply{}, statusErr(rep, "Forgejo", fjHint, c.token != "")
}

// PR returns a pull request.
func (c *forgejoClient) PR(ctx context.Context, r Ref) (*PR, error) {
	if r.Number == 0 {
		return nil, errNotPR
	}
	rep, err := c.do(ctx, r, c.api+repoPath(r)+"/pulls/"+strconv.Itoa(r.Number), "application/json", false)
	if err != nil {
		return nil, err
	}
	var g struct {
		Title   string `json:"title"`
		Body    string `json:"body"`
		HTMLURL string `json:"html_url"`
		State   string `json:"state"`
		Merged  bool   `json:"merged"`
		Draft   bool   `json:"draft"`
		User    struct {
			Login string `json:"login"`
		} `json:"user"`
		Base      ghRef     `json:"base"`
		Head      ghRef     `json:"head"`
		CreatedAt time.Time `json:"created_at"`
		UpdatedAt time.Time `json:"updated_at"`
		Labels    []struct {
			Name string `json:"name"`
		} `json:"labels"`
		Additions    int `json:"additions"`
		Deletions    int `json:"deletions"`
		ChangedFiles int `json:"changed_files"`
	}
	if err := decodeJSON(rep, &g); err != nil {
		return nil, err
	}
	state := g.State
	if g.Merged {
		state = "merged"
	}
	pr := &PR{
		Title: g.Title, Body: g.Body, Author: g.User.Login, State: state, Draft: g.Draft,
		Base: g.Base.branch(), Head: g.Head.branch(),
		Created: g.CreatedAt, Updated: g.UpdatedAt, URL: g.HTMLURL,
		Additions: g.Additions, Deletions: g.Deletions, ChangedFiles: g.ChangedFiles,
	}
	for _, l := range g.Labels {
		pr.Labels = append(pr.Labels, l.Name)
	}
	return pr, nil
}

// Commits returns the commits of a pull request, oldest first. It reads
// every page.
func (c *forgejoClient) Commits(ctx context.Context, r Ref) ([]Commit, error) {
	if r.Number == 0 {
		return nil, errNotPR
	}
	var out []Commit
	for page := 1; page <= fjMaxPages; page++ {
		u := fmt.Sprintf("%s%s/pulls/%d/commits?limit=%d&page=%d", c.api, repoPath(r), r.Number, fjPageSize, page)
		rep, err := c.do(ctx, r, u, "application/json", false)
		if err != nil {
			return nil, err
		}
		var items []struct {
			SHA     string `json:"sha"`
			HTMLURL string `json:"html_url"`
			Commit  struct {
				Message string `json:"message"`
				Author  struct {
					Name string    `json:"name"`
					Date time.Time `json:"date"`
				} `json:"author"`
			} `json:"commit"`
		}
		if err := decodeJSON(rep, &items); err != nil {
			return nil, err
		}
		if len(items) == 0 {
			break
		}
		for _, it := range items {
			out = append(out, newCommit(it.SHA, it.HTMLURL, it.Commit.Message, it.Commit.Author.Name, it.Commit.Author.Date))
		}
	}
	return out, nil
}

// FileCommits returns the newest commits touching a file. It reads one
// Forgejo page of 50 and marks the last result when a next page is linked.
func (c *forgejoClient) FileCommits(ctx context.Context, r Ref) ([]Commit, error) {
	if r.Path == "" {
		return nil, fmt.Errorf("file path is required")
	}
	q := url.Values{"sha": {r.Ref}, "path": {r.Path}, "limit": {strconv.Itoa(fjPageSize)}}
	rep, err := c.do(ctx, r, c.api+repoPath(r)+"/commits?"+q.Encode(), "application/json", false)
	if err != nil {
		return nil, err
	}
	var items []struct {
		SHA     string `json:"sha"`
		HTMLURL string `json:"html_url"`
		Commit  struct {
			Message string `json:"message"`
			Author  struct {
				Name string    `json:"name"`
				Date time.Time `json:"date"`
			} `json:"author"`
		} `json:"commit"`
	}
	if err := decodeJSON(rep, &items); err != nil {
		return nil, err
	}
	out := make([]Commit, 0, len(items))
	for _, item := range items {
		out = append(out, newCommit(item.SHA, item.HTMLURL, item.Commit.Message, item.Commit.Author.Name, item.Commit.Author.Date))
	}
	if len(out) > 0 && strings.Contains(rep.header.Get("Link"), `rel="next"`) {
		out[len(out)-1].More = true
	}
	return out, nil
}

// Versions returns the force pushes to a pull request, oldest first. Forgejo
// records them as pull_push events on the issue timeline.
func (c *forgejoClient) Versions(ctx context.Context, r Ref) ([]Version, error) {
	if r.Number == 0 {
		return nil, errNotPR
	}
	var out []Version
	for page := 1; page <= fjMaxPages; page++ {
		u := fmt.Sprintf("%s%s/issues/%d/timeline?limit=%d&page=%d", c.api, repoPath(r), r.Number, fjPageSize, page)
		rep, err := c.do(ctx, r, u, "application/json", false)
		if err != nil {
			return nil, err
		}
		var items []struct {
			Type      string    `json:"type"`
			Body      string    `json:"body"`
			CreatedAt time.Time `json:"created_at"`
			User      struct {
				Login string `json:"login"`
			} `json:"user"`
		}
		if err := decodeJSON(rep, &items); err != nil {
			return nil, err
		}
		if len(items) == 0 {
			break
		}
		for _, it := range items {
			if it.Type != "pull_push" {
				continue
			}
			var push struct {
				IsForcePush bool     `json:"is_force_push"`
				CommitIDs   []string `json:"commit_ids"`
			}
			if json.Unmarshal([]byte(it.Body), &push) != nil || !push.IsForcePush || len(push.CommitIDs) != 2 {
				continue
			}
			out = append(out, Version{
				Before: push.CommitIDs[0], After: push.CommitIDs[1],
				Time: it.CreatedAt, Actor: it.User.Login,
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	return out, nil
}

// Diff returns the diff of a pull request or one commit. A compare has no
// diff endpoint on Forgejo, so it is built from the diffs of its commits.
func (c *forgejoClient) Diff(ctx context.Context, r Ref) ([]byte, error) {
	switch r.Kind {
	case KindCompare:
		if err := validateCompareRefs(r.Base, r.Head); err != nil {
			return nil, err
		}
		return c.compareDiff(ctx, r, compareSpec(r.Base, r.Head, r.ThreeDot))
	case KindCommit:
		rep, err := c.do(ctx, r, c.api+repoPath(r)+"/git/commits/"+r.SHA+".diff", fjText, true)
		if err != nil {
			return nil, err
		}
		return rep.body, nil
	}
	if r.Number == 0 {
		return nil, errNotPR
	}
	rep, err := c.do(ctx, r, c.api+repoPath(r)+"/pulls/"+strconv.Itoa(r.Number)+".diff", fjText, false)
	if err != nil {
		return nil, err
	}
	return rep.body, nil
}

// DiffRange returns the diff between two commits. It is built from the
// commits that head has and base does not, so it is only right when base
// is an ancestor of head.
//
// Forgejo's API has no diff between two commits (the web compare .diff
// needs a browser login). Joining per-commit diffs is wrong when head does
// not descend from base, which is the force-push case, so this refuses.
func (c *forgejoClient) DiffRange(_ context.Context, _ Ref, _, _ string) ([]byte, error) {
	return nil, ErrNoRangeDiff
}

// compareDiff returns the commits of a compare as format-patch text,
// oldest first, so the diff view shows them commit by commit with their
// messages. It is not one combined diff: Forgejo's API has none. Forgejo
// lists the commits newest first.
func (c *forgejoClient) compareDiff(ctx context.Context, r Ref, spec string) ([]byte, error) {
	rep, err := c.do(ctx, r, c.api+repoPath(r)+"/compare/"+spec, "application/json", false)
	if err != nil {
		return nil, err
	}
	var cmp struct {
		Commits []struct {
			SHA string `json:"sha"`
		} `json:"commits"`
	}
	if err := decodeJSON(rep, &cmp); err != nil {
		return nil, err
	}
	var out []byte
	for i := len(cmp.Commits) - 1; i >= 0; i-- {
		d, err := c.do(ctx, r, c.api+repoPath(r)+"/git/commits/"+cmp.Commits[i].SHA+".patch", fjText, true)
		if err != nil {
			return nil, err
		}
		if len(out)+len(d.body) > MaxDiff {
			return nil, &apiError{ErrTooLarge, fmt.Sprintf("diff is over %d MiB", MaxDiff>>20)}
		}
		out = append(out, d.body...)
	}
	return out, nil
}

// WebURL returns the web page for r.
func (c *forgejoClient) WebURL(r Ref) string {
	return webURL(c.web, "pulls", r)
}
