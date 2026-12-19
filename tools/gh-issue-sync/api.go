package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type api struct {
	name             string
	origin           *url.URL
	prefix           string
	repo             string
	auth             string
	client           *http.Client
	github           bool
	rateLimitedUntil time.Time
}

var repoPattern = regexp.MustCompile(`^[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+$`)

func newAPI(name, host, repo, token string) (*api, error) {
	if !strings.Contains(host, "://") {
		host = "https://" + host
	}
	origin, err := url.Parse(host)
	if err != nil || origin.Hostname() == "" || origin.User != nil || origin.RawQuery != "" ||
		origin.ForceQuery || origin.Fragment != "" || (origin.EscapedPath() != "" && origin.EscapedPath() != "/") {
		return nil, fmt.Errorf("%s: invalid API host", name)
	}
	ip := net.ParseIP(origin.Hostname())
	loopback := origin.Hostname() == "localhost" || ip.IsLoopback()
	if origin.Scheme != "https" && !(origin.Scheme == "http" && loopback) {
		return nil, fmt.Errorf("%s: API host requires HTTPS outside loopback", name)
	}
	owner, repository, _ := strings.Cut(repo, "/")
	if !repoPattern.MatchString(repo) || owner == "." || owner == ".." || repository == "." || repository == ".." {
		return nil, fmt.Errorf("%s: invalid owner/repo", name)
	}
	a := &api{
		name: name, origin: origin, repo: "/repos/" + repo, github: name == "GitHub",
		client: &http.Client{
			Timeout:       30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	if a.github {
		a.auth = "Bearer " + token
	} else {
		a.prefix = "/api/v1"
		a.auth = "token " + token
	}
	return a, nil
}

func (a *api) request(ctx context.Context, method, path string, query url.Values, input, output any) (http.Header, error) {
	endpoint := *a.origin
	endpoint.Path = a.prefix + path
	endpoint.RawQuery = query.Encode()
	var payload []byte
	if input != nil {
		var err error
		payload, err = json.Marshal(input)
		if err != nil {
			return nil, fmt.Errorf("%s %s: cannot encode request", a.name, method)
		}
	}

	for attempt := 0; ; attempt++ {
		if a.github {
			if err := a.waitForRateLimit(ctx); err != nil {
				return nil, err
			}
		}
		req, err := http.NewRequestWithContext(ctx, method, endpoint.String(), bytes.NewReader(payload))
		if err != nil {
			return nil, fmt.Errorf("%s %s: cannot build request", a.name, method)
		}
		req.Header.Set("Authorization", a.auth)
		req.Header.Set("Accept", "application/json")
		if a.github {
			req.Header.Set("Accept", "application/vnd.github+json")
			req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
		}
		if input != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		resp, err := a.client.Do(req)
		if err != nil {
			// A transport error can include server-controlled or credential text.
			return nil, fmt.Errorf("%s %s: request failed", a.name, method)
		}
		rateLimited := a.github && a.recordRateLimit(resp)
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			resp.Body.Close()
			if rateLimited && attempt == 0 {
				continue
			}
			return nil, fmt.Errorf("%s %s: HTTP %d", a.name, method, resp.StatusCode)
		}

		if output == nil {
			_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<20))
		} else {
			err = json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(output)
		}
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("%s %s: cannot read response", a.name, method)
		}
		return resp.Header, nil
	}
}

func (a *api) waitForRateLimit(ctx context.Context) error {
	wait := time.Until(a.rateLimitedUntil)
	if wait <= 0 {
		return nil
	}
	if wait > time.Minute {
		return fmt.Errorf("GitHub rate-limited until %s", a.rateLimitedUntil.UTC().Format(time.RFC3339))
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (a *api) recordRateLimit(resp *http.Response) bool {
	now := time.Now()
	retryAfter := resp.Header.Get("Retry-After")
	exhausted := resp.Header.Get("X-RateLimit-Remaining") == "0"
	limited := resp.StatusCode == http.StatusTooManyRequests ||
		(resp.StatusCode == http.StatusForbidden && (retryAfter != "" || exhausted))

	var until time.Time
	if seconds, err := strconv.ParseInt(retryAfter, 10, 32); err == nil && seconds >= 0 {
		until = now.Add(time.Duration(seconds) * time.Second)
	} else if date, err := http.ParseTime(retryAfter); err == nil {
		until = date
	}
	if exhausted {
		if reset, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			if date := time.Unix(reset, 0); date.After(until) {
				until = date
			}
		}
	}
	if until.IsZero() && (exhausted || limited) {
		until = now.Add(time.Minute)
	}
	a.rateLimitedUntil = until
	return limited
}

var nextLink = regexp.MustCompile(`<([^>]+)>\s*;\s*rel="next"`)

func list[T any](ctx context.Context, a *api, path string, query url.Values) ([]T, error) {
	if query == nil {
		query = make(url.Values)
	}
	pageParam := "limit"
	if a.github {
		pageParam = "per_page"
	}
	const pageSize = 50
	query.Set(pageParam, strconv.Itoa(pageSize))

	var all []T
	for page := 1; ; {
		query.Set("page", strconv.Itoa(page))
		var batch []T
		headers, err := a.request(ctx, http.MethodGet, path, query, nil, &batch)
		if err != nil {
			return nil, err
		}
		all = append(all, batch...)
		links := strings.Join(headers.Values("Link"), ",")
		match := nextLink.FindStringSubmatch(links)
		if match == nil {
			// Forgejo endpoints can omit Link. A full page warrants checking the next.
			if a.github || links != "" || len(batch) < pageSize {
				return all, nil
			}
			page++
			continue
		}
		// Reuse our own endpoint and query so a server-provided URL never receives a token.
		next, err := url.Parse(match[1])
		if err != nil {
			return nil, fmt.Errorf("%s: invalid pagination link", a.name)
		}
		number, err := strconv.Atoi(next.Query().Get("page"))
		if err != nil || number <= page {
			return nil, fmt.Errorf("%s: invalid next page", a.name)
		}
		page = number
	}
}
