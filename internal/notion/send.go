package notion

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/url"

	"git.turetzky.org/bobo/bobo/internal/export"
)

// Send checks the current data source schema before posting the page.
// The note reports an omitted URL property even if page creation fails.
func (c *Client) Send(ctx context.Context, request export.NotionRequest, titleProp, urlProp string) (pageURL, note string, err error) {
	var schema struct {
		Properties map[string]struct {
			Type string `json:"type"`
		} `json:"properties"`
	}
	path := "/v1/data_sources/" + url.PathEscape(request.Parent["data_source_id"])
	if err := c.request(ctx, http.MethodGet, path, nil, &schema); err != nil {
		return "", "", fmt.Errorf("check Notion data source schema: %w", err)
	}
	if p, ok := schema.Properties[titleProp]; !ok || p.Type != "title" {
		return "", "", fmt.Errorf("notion data source needs a title property named %q (check [notion] title_prop)", scrub(titleProp, c.Token.Reveal()))
	}
	if urlProp != "" && schema.Properties[urlProp].Type != "url" {
		if urlProp != titleProp {
			request.Properties = maps.Clone(request.Properties)
			delete(request.Properties, urlProp)
		}
		note = fmt.Sprintf("Notion URL property %q is missing or has a different type. Omitted from the page request.", scrub(urlProp, c.Token.Reveal()))
	}
	body, err := request.JSON()
	if err != nil {
		return "", note, err
	}
	pageURL, err = c.Create(ctx, body)
	return pageURL, note, err
}
