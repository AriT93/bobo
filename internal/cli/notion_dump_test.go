package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"

	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/export"
	"git.turetzky.org/bobo/bobo/internal/notion"
	"git.turetzky.org/bobo/bobo/internal/reader"
)

func TestWriteNotionURLJSON(t *testing.T) {
	var out bytes.Buffer
	if err := writeNotionURL(&out, "https://notion.so/page", true); err != nil {
		t.Fatal(err)
	}
	var got map[string]string
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["notion_url"] != "https://notion.so/page" {
		t.Fatalf("output %s", out.String())
	}
}

func TestNotionConfigAndDryRun(t *testing.T) {
	resetUI(t)
	t.Setenv("BOBO_NOTION_DATA_SOURCE", "")
	t.Setenv("BOBO_NOTION_TITLE_PROP", "")
	t.Setenv("BOBO_NOTION_URL_PROP", "")
	path := writeConfig(t, `[notion]
data_source = "configured-source"
title_prop = "Heading"
url_prop = ""
token_command = ["missing-notion-test-command", "literal argument"]
`)
	opts, err := parseOptions([]string{"-config", path, "-dump", "-notion", "-dry-run", "https://example.org/"})
	if err != nil {
		t.Fatal(err)
	}
	cfg := opts.cfg.notionSettings(notion.Token{})
	if cfg.DataSource != "configured-source" || cfg.TitleProp != "Heading" || cfg.URLProp != "" ||
		!slices.Equal(cfg.TokenCommand, []string{"missing-notion-test-command", "literal argument"}) || opts.warm != nil {
		t.Fatalf("Notion configuration = %#v, warm = %v", cfg, opts.warm != nil)
	}
	t.Setenv("BOBO_NOTION_DATA_SOURCE", "env-source")
	t.Setenv("BOBO_NOTION_TITLE_PROP", "Title")
	t.Setenv("BOBO_NOTION_URL_PROP", "Link")
	opts, err = parseOptions([]string{"-config", path, "-dump", "-notion", "-dry-run", "https://example.org/"})
	if err != nil {
		t.Fatal(err)
	}
	const secret = "local-dry-run-test-token"
	opts.dump.notionSettings = opts.cfg.notionSettings(notion.NewToken(secret))
	const pageURL = "https://example.org/"
	parsed, err := reader.Parse(`<p>See the <a href="/next">next page</a>.</p><pre><code class="language-go">fmt.Println(1)
</code></pre><p>After.</p>`, pageURL, "Example")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	page := &browser.Page{URL: pageURL}
	res := parsed.Render(reader.Page, 80, false)
	env := dumpIO{out: &out, errw: io.Discard, ctx: context.Background()}
	if err := writeDumpOutput(&env, pageURL, page, parsed, res, dumpSnapshot{}, "", opts.dump, true, false); err != nil {
		t.Fatal(err)
	}
	var req export.NotionRequest
	if err := json.Unmarshal(out.Bytes(), &req); err != nil {
		t.Fatal(err)
	}
	const md = "See the [next page](https://example.org/next).\n\n```go\nfmt.Println(1)\n```\nAfter."
	if req.Markdown != md || req.Parent["data_source_id"] != "env-source" || len(req.Properties) != 2 ||
		req.Properties["Title"] == nil || req.Properties["Link"] == nil || strings.Contains(out.String(), secret) {
		t.Fatalf("unexpected dry-run request %q", out.String())
	}
	opts.dump.notionSettings.Token = notion.Token{}
	out.Reset()
	if err := writeDumpOutput(&env, pageURL, page, parsed, res, dumpSnapshot{}, "", opts.dump, false, false); err != nil {
		t.Fatalf("dry run tried to load the token: %v", err)
	}
}
