package notion

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const APIVersion = "2026-12-01"

type Client struct {
	Token   Token
	HTTP    *http.Client
	BaseURL string
}
type APIError struct {
	Status        int
	Code, Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("Notion HTTP %d: %s: %s", e.Status, e.Code, e.Message)
}
func New(token Token) *Client {
	return &Client{Token: token, HTTP: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, BaseURL: "https://api.notion.com"}
}
func (c *Client) Create(ctx context.Context, body []byte) (string, error) {
	base := c.BaseURL
	if base == "" {
		base = "https://api.notion.com"
	}
	client := c.HTTP
	if client == nil {
		client = New(c.Token).HTTP
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/pages", bytes.NewReader(body))
		if err != nil {
			return "", err
		}
		req.Header.Set("Authorization", "Bearer "+c.Token.Reveal())
		req.Header.Set("Notion-Version", APIVersion)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if (resp.StatusCode == 429 || resp.StatusCode == 529) && attempt < 3 {
			var api struct {
				Code string `json:"code"`
			}
			_ = json.Unmarshal(data, &api)
			if resp.StatusCode == 429 && api.Code == "public_api_request_blocked" {
				return "", &APIError{resp.StatusCode, api.Code, "request blocked"}
			}
			d := time.Second
			if n, e := time.ParseDuration(resp.Header.Get("Retry-After") + "s"); e == nil && resp.Header.Get("Retry-After") != "" {
				d = n
			}
			if d > 60*time.Second {
				d = 60 * time.Second
			}
			if d < 0 {
				d = 0
			}
			t := time.NewTimer(d)
			select {
			case <-ctx.Done():
				t.Stop()
				return "", ctx.Err()
			case <-t.C:
			}
			continue
		}
		var out struct {
			URL     string `json:"url"`
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(data, &out)
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			code, message := scrub(out.Code, c.Token.Reveal()), scrub(out.Message, c.Token.Reveal())
			if code == "object_not_found" {
				message += " (share the page or database with the connection)"
			}
			if code == "validation_error" {
				message += " (check title_property and url_property)"
			}
			return "", &APIError{resp.StatusCode, code, message}
		}
		if out.URL == "" {
			return "", errors.New("response from Notion has no page URL")
		}
		return out.URL, nil
	}
}

func scrub(s, token string) string {
	if token != "" {
		s = strings.ReplaceAll(s, token, "[redacted]")
	}
	return s
}
