package forge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	ghJSON        = "application/vnd.github+json"
	ghDiff        = "application/vnd.github.diff"
	ghPageSize    = 100
	ghCommitCap   = 250 // GitHub lists at most 250 commits for a pull request
	ghHintNoToken = "sign in with gh auth login"
)

// errNotPR means a call needs a pull request number.
var errNotPR = errors.New("not a pull request")

// gitHubEP holds the base URLs of one GitHub host.
type gitHubEP struct {
	api, graphql, web string
}

// gitHubEndpoints returns the endpoints for github.com or a GitHub
// Enterprise host.
func gitHubEndpoints(host string) gitHubEP {
	if host == "github.com" {
		return gitHubEP{"https://api.github.com", "https://api.github.com/graphql", "https://github.com"}
	}
	base := "https://" + host
	return gitHubEP{base + "/api/v3", base + "/api/graphql", base}
}

// githubClient reads GitHub or GitHub Enterprise over REST and GraphQL.
type githubClient struct {
	ep    gitHubEP
	token string
	hc    *http.Client
}

func (c *githubClient) CacheAuthenticated() bool { return c.token != "" }

func newGitHub(ep gitHubEP, token string, hc *http.Client) *githubClient {
	return &githubClient{ep: ep, token: token, hc: hc}
}

// header returns the request headers. The token goes only here.
func (c *githubClient) header(accept string) http.Header {
	h := http.Header{}
	h.Set("Accept", accept)
	h.Set("X-GitHub-Api-Version", "2022-11-28")
	h.Set("User-Agent", "bobo")
	if c.token != "" {
		h.Set("Authorization", "Bearer "+c.token)
	}
	return h
}

// repoPath returns /repos/OWNER/REPO.
func repoPath(r Ref) string {
	return "/repos/" + url.PathEscape(r.Owner) + "/" + url.PathEscape(r.Repo)
}

// do sends a GET to u and checks the status. With sha set, a 404 or 422
// means the commit is gone when the repository still exists.
func (c *githubClient) do(ctx context.Context, r Ref, u, accept string, sha bool) (reply, error) {
	rep, err := fetch(ctx, c.hc, http.MethodGet, u, c.header(accept), nil)
	if err != nil {
		return reply{}, err
	}
	if rep.status/100 == 2 {
		return rep, nil
	}
	if sha && (rep.status == http.StatusNotFound || rep.status == http.StatusUnprocessableEntity) {
		if _, err := c.do(ctx, r, c.ep.api+repoPath(r), ghJSON, false); err != nil {
			return reply{}, err
		}
		return reply{}, ErrGone
	}
	return reply{}, statusErr(rep, "GitHub", ghHintNoToken, c.token != "")
}

// PR returns a pull request.
func (c *githubClient) PR(ctx context.Context, r Ref) (*PR, error) {
	if r.Number == 0 {
		return nil, errNotPR
	}
	rep, err := c.do(ctx, r, c.ep.api+repoPath(r)+"/pulls/"+strconv.Itoa(r.Number), ghJSON, false)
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
		Commits      int `json:"commits"`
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
		CommitCount: g.Commits,
	}
	for _, l := range g.Labels {
		pr.Labels = append(pr.Labels, l.Name)
	}
	return pr, nil
}

type ghRef struct {
	Ref string `json:"ref"`
	SHA string `json:"sha"`
}

func (g ghRef) branch() Branch { return Branch(g) }

// Commits returns the commits of a pull request, oldest first, at most 250.
func (c *githubClient) Commits(ctx context.Context, r Ref) ([]Commit, error) {
	if r.Number == 0 {
		return nil, errNotPR
	}
	var out []Commit
	for page := 1; len(out) < ghCommitCap; page++ {
		u := fmt.Sprintf("%s%s/pulls/%d/commits?per_page=%d&page=%d", c.ep.api, repoPath(r), r.Number, ghPageSize, page)
		rep, err := c.do(ctx, r, u, ghJSON, false)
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
		for _, it := range items {
			out = append(out, newCommit(it.SHA, it.HTMLURL, it.Commit.Message, it.Commit.Author.Name, it.Commit.Author.Date))
		}
		if len(items) < ghPageSize {
			break
		}
	}
	if len(out) > ghCommitCap {
		out = out[:ghCommitCap]
	}
	return out, nil
}

// FileCommits returns the newest commits touching a file. It reads the first
// page of 100 and marks the last result when GitHub reports a next page.
func (c *githubClient) FileCommits(ctx context.Context, r Ref) ([]Commit, error) {
	if r.Path == "" {
		return nil, fmt.Errorf("file path is required")
	}
	q := url.Values{"sha": {r.Ref}, "path": {r.Path}, "per_page": {"100"}}
	rep, err := c.do(ctx, r, c.ep.api+repoPath(r)+"/commits?"+q.Encode(), ghJSON, false)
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

// newCommit builds a Commit. The subject is the first line of the message.
func newCommit(sha, webURL, message, author string, date time.Time) Commit {
	subject, _, _ := strings.Cut(message, "\n")
	subject = strings.TrimSpace(subject)
	short := sha
	if len(short) > 7 {
		short = short[:7]
	}
	return Commit{SHA: sha, Short: short, Subject: subject, Message: message, Author: author, Date: date, URL: webURL}
}

// ghForcePushQuery reads the force pushes of a pull request. The first 100
// are returned.
const ghForcePushQuery = `query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) {
      timelineItems(itemTypes: [HEAD_REF_FORCE_PUSHED_EVENT], first: 100) {
        nodes {
          ... on HeadRefForcePushedEvent {
            createdAt
            actor { login }
            beforeCommit { oid }
            afterCommit { oid }
          }
        }
      }
    }
  }
}`

// Versions returns the force pushes to a pull request, oldest first.
func (c *githubClient) Versions(ctx context.Context, r Ref) ([]Version, error) {
	if r.Number == 0 {
		return nil, errNotPR
	}
	body, err := json.Marshal(map[string]any{
		"query": ghForcePushQuery,
		"variables": map[string]any{
			"owner": r.Owner, "name": r.Repo, "number": r.Number,
		},
	})
	if err != nil {
		return nil, err
	}
	h := c.header(ghJSON)
	h.Set("Content-Type", "application/json")
	rep, err := fetch(ctx, c.hc, http.MethodPost, c.ep.graphql, h, body)
	if err != nil {
		return nil, err
	}
	if rep.status/100 != 2 {
		return nil, statusErr(rep, "GitHub", ghHintNoToken, c.token != "")
	}
	var g struct {
		Data struct {
			Repository *struct {
				PullRequest *struct {
					TimelineItems struct {
						Nodes []struct {
							CreatedAt time.Time `json:"createdAt"`
							Actor     *struct {
								Login string `json:"login"`
							} `json:"actor"`
							Before *struct {
								OID string `json:"oid"`
							} `json:"beforeCommit"`
							After *struct {
								OID string `json:"oid"`
							} `json:"afterCommit"`
						} `json:"nodes"`
					} `json:"timelineItems"`
				} `json:"pullRequest"`
			} `json:"repository"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := decodeJSON(rep, &g); err != nil {
		return nil, err
	}
	if len(g.Errors) > 0 {
		return nil, fmt.Errorf("GitHub: %s", g.Errors[0].Message)
	}
	if g.Data.Repository == nil || g.Data.Repository.PullRequest == nil {
		return nil, ErrNoAccess
	}
	var out []Version
	for _, n := range g.Data.Repository.PullRequest.TimelineItems.Nodes {
		// Other event types come back as empty objects.
		if n.Before == nil || n.After == nil {
			continue
		}
		v := Version{Before: n.Before.OID, After: n.After.OID, Time: n.CreatedAt}
		if n.Actor != nil {
			v.Actor = n.Actor.Login
		}
		out = append(out, v)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	return out, nil
}

// Diff returns the diff of a pull request, one commit, or a compare.
func (c *githubClient) Diff(ctx context.Context, r Ref) ([]byte, error) {
	var u string
	sha := false
	switch r.Kind {
	case KindCompare:
		if err := validateCompareRefs(r.Base, r.Head); err != nil {
			return nil, err
		}
		u = c.ep.api + repoPath(r) + "/compare/" + compareSpec(r.Base, r.Head, r.ThreeDot)
	case KindCommit:
		u, sha = c.ep.api+repoPath(r)+"/commits/"+r.SHA, true
	default:
		if r.Number == 0 {
			return nil, errNotPR
		}
		u = c.ep.api + repoPath(r) + "/pulls/" + strconv.Itoa(r.Number)
	}
	rep, err := c.do(ctx, r, u, ghDiff, sha)
	if err != nil {
		return nil, err
	}
	return rep.body, nil
}

// DiffRange returns the diff between two commits of the repository.
func (c *githubClient) DiffRange(ctx context.Context, r Ref, base, head string) ([]byte, error) {
	if err := validateCompareRefs(base, head); err != nil {
		return nil, err
	}
	u := c.ep.api + repoPath(r) + "/compare/" + compareSpec(base, head, false)
	rep, err := c.do(ctx, r, u, ghDiff, true)
	if err != nil {
		return nil, err
	}
	return rep.body, nil
}

// WebURL returns the web page for r.
func (c *githubClient) WebURL(r Ref) string {
	return webURL(c.ep.web, "pull", r)
}
