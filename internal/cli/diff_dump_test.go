package cli

import (
	"bytes"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/docs"
	"git.turetzky.org/bobo/bobo/internal/reader"
)

func TestDiffDumpJSON(t *testing.T) {
	body := []byte("diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -2,1 +2,2 @@ func f\n-old\n+new\n+extra\n")
	html, info, err := docs.Load(docs.Diff, body, &url.URL{Scheme: "file", Path: "a.diff"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := reader.ParseDocument(html, "file:///a.diff", "", info)
	if err != nil {
		t.Fatal(err)
	}
	res := p.Render(reader.Reader, 80, false)
	var out bytes.Buffer
	if err := writeJSONOpts(&out, "a.diff", "file:///a.diff", res, 0, false, 200, true, "", ""); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["doc_type"] != "diff" {
		t.Fatalf("doc_type: %#v", got["doc_type"])
	}
	d, ok := got["diff"].(map[string]any)
	if !ok {
		t.Fatalf("diff object missing: %s", out.String())
	}
	files := d["files"].([]any)
	file := files[0].(map[string]any)
	if file["old_path"] != "a.go" || file["added"] != float64(2) || file["deleted"] != float64(1) {
		t.Fatalf("file fields: %#v", file)
	}
	if !strings.Contains(out.String(), "old_start") || !strings.Contains(out.String(), "@@ -2,1 +2,2 @@ func f") {
		t.Fatalf("hunk range/header missing: %s", out.String())
	}
	if strings.Contains(out.String(), "bobo-diff-") {
		t.Fatalf("internal diff target leaked in JSON: %s", out.String())
	}
	plain := plainDump(res, true)
	if strings.Contains(plain, "bobo-diff-") {
		t.Fatalf("internal diff target leaked in plain dump: %s", plain)
	}
}

func TestForgePRDumpJSON(t *testing.T) {
	body := []byte("diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1 +1 @@\n-x\n+y\n")
	h, info, err := docs.Load(docs.Diff, body, &url.URL{Scheme: "https", Host: "github.com", Path: "/o/r/pull/3"})
	if err != nil {
		t.Fatal(err)
	}
	info.Meta = docs.Meta{Title: "A PR", CommitIndex: -1, PR: &docs.PRMeta{Title: "A PR", State: "open", Author: "Ari", Base: "main", Head: "topic", Commits: []docs.CommitNav{{URL: "https://github.com/o/r/pull/3/commits/a", Label: "abc change"}}}}
	p, err := reader.ParseDocument(h, "https://github.com/o/r/pull/3", "A PR", info)
	if err != nil {
		t.Fatal(err)
	}
	res := p.Render(reader.Reader, 80, false)
	page := &browser.Page{URL: "https://github.com/o/r/pull/3", Doc: info, HTTPStatus: 200, Settled: true}
	var out bytes.Buffer
	if err := (dumpOpts{}).writeJSON(&out, page.URL, page, res, "", ""); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["doc_type"] != "diff" {
		t.Fatalf("doc_type: %v", got)
	}
	pr, ok := got["pr"].(map[string]any)
	if !ok || pr["title"] != "A PR" || pr["state"] != "open" {
		t.Fatalf("pr: %#v", got["pr"])
	}
}
