package export

import (
	"encoding/json"
	"net/url"
	"strings"
	"unicode/utf8"

	"git.turetzky.org/bobo/bobo/internal/reader"
)

type NotionRequest struct {
	Parent          map[string]string `json:"parent"`
	Properties      map[string]any    `json:"properties"`
	Markdown        string            `json:"markdown"`
	MarkdownVersion string            `json:"markdown_version"`
}

func Notion(res *reader.Result, sourceURL, dataSource, titleProp, urlProp string, maxBytes int) NotionRequest {
	if titleProp == "" {
		titleProp = "Name"
	}
	if urlProp == "" {
		urlProp = "URL"
	}
	title := res.Title
	if utf8.RuneCountInString(title) > 2000 {
		rs := []rune(title)
		title = string(rs[:2000])
	}
	props := map[string]any{titleProp: map[string]any{"title": []any{map[string]any{"text": map[string]string{"content": title}}}}}
	u := sourceURL
	parsed, e := url.Parse(u)
	if urlProp != "" && e == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != "" && len(u) <= 2000 {
		props[urlProp] = map[string]any{"url": u}
	}
	body := strings.Join(res.MarkdownLines(), "\n")
	if maxBytes > 0 && len(body) > maxBytes {
		cut := body[:maxBytes]
		if i := strings.LastIndex(cut, "\n"); i >= 0 {
			cut = cut[:i]
		}
		body = cut + "\n\n[Content truncated by bobo]"
	}
	return NotionRequest{map[string]string{"data_source_id": dataSource}, props, body, "v2"}
}
func (r NotionRequest) JSON() ([]byte, error) { return json.MarshalIndent(r, "", "  ") }
