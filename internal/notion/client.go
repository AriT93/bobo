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
	var out struct {
		URL string `json:"url"`
	}
	if err := c.request(ctx, http.MethodPost, "/v1/pages", body, &out); err != nil {
		return "", err
	}
	if out.URL == "" {
		return "", errors.New("response from Notion has no page URL")
	}
	return scrub(out.URL, c.Token.Reveal()), nil
}

func (c *Client) request(ctx context.Context, method, path string, body []byte, out any) error {
	base := c.BaseURL
	if base == "" {
		base = "https://api.notion.com"
	}
	client := c.HTTP
	if client == nil {
		client = New(c.Token).HTTP
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, base+path, bytes.NewReader(body))
		if err != nil {
			if safe := scrub(err.Error(), c.Token.Reveal()); safe != err.Error() {
				return errors.New(safe)
			}
			return err
		}
		req.Header.Set("Authorization", "Bearer "+c.Token.Reveal())
		req.Header.Set("Notion-Version", APIVersion)
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := client.Do(req)
		if err != nil {
			if safe := scrub(err.Error(), c.Token.Reveal()); safe != err.Error() {
				return errors.New(safe)
			}
			return err
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if (resp.StatusCode == 429 || resp.StatusCode == 529) && attempt < 3 {
			var api struct {
				Code string `json:"code"`
			}
			_ = json.Unmarshal(data, &api)
			if resp.StatusCode == 429 && api.Code == "public_api_request_blocked" {
				return &APIError{resp.StatusCode, api.Code, "request blocked"}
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
				return ctx.Err()
			case <-t.C:
			}
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			var failure struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			}
			_ = json.Unmarshal(data, &failure)
			code, message := scrub(failure.Code, c.Token.Reveal()), scrub(failure.Message, c.Token.Reveal())
			if code == "object_not_found" {
				message += " (share the page or database with the connection)"
			}
			if code == "validation_error" {
				message += " (check the data source and its configured properties)"
			}
			return &APIError{resp.StatusCode, code, message}
		}
		if err := json.Unmarshal(data, out); err != nil {
			return errors.New("invalid JSON response from Notion")
		}
		return nil
	}
}

func scrub(s, token string) string {
	if token != "" {
		s = strings.ReplaceAll(s, token, "[redacted]")
	}
	return s
}
