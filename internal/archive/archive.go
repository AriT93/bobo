// Package archive looks up snapshots in the Wayback Machine.
package archive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const timestampLayout = "20060102150405"

var ErrNoSnapshot = errors.New("no archived copy")

// Client uses archive.org by default. Tests can supply a base URL.
type Client struct {
	BaseURL string
	Version string
}

var httpClient = &http.Client{
	Timeout: 5 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// Eligible reports whether a URL can be sent to the availability API.
func Eligible(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && isWebURL(u) && !strings.EqualFold(u.Hostname(), "web.archive.org")
}

func isWebURL(u *url.URL) bool {
	return (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
}

// Closest returns the closest available snapshot and its UTC timestamp.
// Pass an empty timestamp for the latest snapshot.
func (c Client) Closest(ctx context.Context, target, ts string) (snapURL, timestamp string, err error) {
	if !Eligible(target) {
		return "", "", ErrNoSnapshot
	}
	base := c.BaseURL
	if base == "" {
		base = "https://archive.org"
	}
	endpoint, err := url.Parse(strings.TrimRight(base, "/") + "/wayback/available")
	if err != nil {
		return "", "", err
	}
	query := url.Values{"url": {target}}
	if ts != "" {
		query.Set("timestamp", ts)
	}
	endpoint.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return "", "", err
	}
	version := c.Version
	if version == "" {
		version = "dev"
	}
	req.Header.Set("User-Agent", "bobo/"+version)
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		//lint:ignore ST1005 Wayback is a proper name.
		return "", "", fmt.Errorf("Wayback availability: HTTP %d", resp.StatusCode)
	}
	const maxResponse = 64 << 10
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return "", "", err
	}
	if len(body) > maxResponse {
		//lint:ignore ST1005 Wayback is a proper name.
		return "", "", errors.New("Wayback availability response too large")
	}
	var result struct {
		Snapshots struct {
			Closest struct {
				Available bool   `json:"available"`
				URL       string `json:"url"`
				Timestamp string `json:"timestamp"`
			} `json:"closest"`
		} `json:"archived_snapshots"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", "", fmt.Errorf("decode Wayback availability: %w", err)
	}
	snapshot := result.Snapshots.Closest
	if !snapshot.Available {
		return "", "", ErrNoSnapshot
	}
	if _, err := time.Parse(timestampLayout, snapshot.Timestamp); err != nil {
		return "", "", fmt.Errorf("invalid Wayback timestamp: %w", err)
	}
	replay, err := url.Parse(snapshot.URL)
	if err != nil || !isWebURL(replay) {
		return "", "", errors.New("invalid replay URL from Wayback")
	}
	switch {
	case strings.EqualFold(replay.Host, "web.archive.org"):
		replay.Scheme = "https"
	case c.BaseURL != "" && replay.Host == endpoint.Host && replay.Scheme == endpoint.Scheme:
	default:
		return "", "", errors.New("invalid replay URL from Wayback")
	}
	prefix := "/web/" + snapshot.Timestamp
	path := replay.EscapedPath()
	if suffix, ok := strings.CutPrefix(path, prefix+"/"); ok && suffix != "" {
		replay.RawPath = prefix + "id_/" + suffix
		replay.Path, _ = url.PathUnescape(replay.RawPath)
	} else if suffix, ok := strings.CutPrefix(path, prefix+"id_/"); !ok || suffix == "" {
		return "", "", errors.New("invalid replay path from Wayback")
	}
	return replay.String(), snapshot.Timestamp, nil
}
