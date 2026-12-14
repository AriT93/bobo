package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"git.turetzky.org/bobo/bobo/internal/docs"
	"git.turetzky.org/bobo/bobo/internal/reader"
)

const dumpFixture = `<html><head><title>Docs</title></head><body>
<nav><a href="/home">Home</a></nav>
<main><h2>Install</h2><p>Run <a href="/dl">the installer</a>.</p>
<p>Skip <a href="/skip">this</a>.</p></main>
</body></html>`

func fixtureParsed(t *testing.T) *reader.Parsed {
	t.Helper()
	p, err := reader.Parse(dumpFixture, "https://example.org/", "Docs")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDiffJSONKeepsLineAndWordCounts(t *testing.T) {
	docs.SetDiffProse(true)
	body := []byte("diff --git a/note.md b/note.md\n--- a/note.md\n+++ b/note.md\n@@ -1 +1 @@\n-old words\n+new words\n")
	htmlDoc, info, err := docs.Load(docs.Diff, body, &url.URL{Path: "note.diff"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := reader.ParseDocument(htmlDoc, "file:///note.diff", info.Meta.Title, info)
	if err != nil {
		t.Fatal(err)
	}
	res, err := renderDump(p, reader.Reader, 80, dumpOpts{})
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := writeJSONOpts(&b, "u", "u", res, 0, false, 0, false, "", ""); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	file := got["diff"].(map[string]any)["files"].([]any)[0].(map[string]any)
	if file["added"] != float64(1) || file["deleted"] != float64(1) || file["added_words"] != float64(2) || file["deleted_words"] != float64(2) {
		t.Fatalf("diff file json: %#v", file)
	}
}

func TestDiffJSONMarkdownKeepsFileLinksAboveTen(t *testing.T) {
	docs.SetDiffProse(true)
	var body strings.Builder
	for i := 0; i < 12; i++ {
		fmt.Fprintf(&body, "diff --git a/note-%02d.md b/note-%02d.md\n--- a/note-%02d.md\n+++ b/note-%02d.md\n@@ -1 +1 @@\n-old\n+new\n", i, i, i, i)
	}
	htmlDoc, info, err := docs.Load(docs.Diff, []byte(body.String()), &url.URL{Path: "many.diff"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := reader.ParseDocument(htmlDoc, "file:///many.diff", info.Meta.Title, info)
	if err != nil {
		t.Fatal(err)
	}
	res, err := renderDump(p, reader.Reader, 120, dumpOpts{})
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := writeJSONOpts(&b, "u", "u", res, 0, false, 0, false, "", ""); err != nil {
		t.Fatal(err)
	}
	var got dumpJSON
	if err := json.Unmarshal(b.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Diff.Files) != 12 {
		t.Fatalf("JSON contains %d files", len(got.Diff.Files))
	}
	if !strings.Contains(got.Markdown, "note-10.md") || strings.Contains(got.Markdown, "note-1.md0") {
		t.Fatalf("link refs corrupted: %s", got.Markdown)
	}
}

func TestLinksOnlyPlain(t *testing.T) {
	res, err := renderDump(fixtureParsed(t), reader.Page, 80, dumpOpts{linksOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := writeLinksOnly(&b, res); err != nil {
		t.Fatal(err)
	}
	want := "1 https://example.org/home Home\n2 https://example.org/dl the installer\n3 https://example.org/skip this\n"
	if b.String() != want {
		t.Errorf("got %q, want %q", b.String(), want)
	}
}

func TestLinksOnlyJSONOmitsText(t *testing.T) {
	res, err := renderDump(fixtureParsed(t), reader.Page, 80, dumpOpts{linksOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := writeJSONOpts(&b, "u", "u", res, time.Second, true, 0, false, "", ""); err != nil {
		t.Fatal(err)
	}
	var got dumpJSON
	if err := json.Unmarshal(b.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Text != "" || len(got.Links) != 3 {
		t.Errorf("text=%q links=%d", got.Text, len(got.Links))
	}
}

func TestSelectJSONKeepsFullNumbers(t *testing.T) {
	sel, err := reader.CompileSelector("main h2, main h2 + p")
	if err != nil {
		t.Fatal(err)
	}
	res, err := renderDump(fixtureParsed(t), reader.Reader, 80, dumpOpts{sel: &sel})
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := writeJSONOpts(&b, "u", "u", res, 0, false, 0, false, "", ""); err != nil {
		t.Fatal(err)
	}
	var got dumpJSON
	if err := json.Unmarshal(b.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Mode != "page" {
		t.Errorf("mode = %q", got.Mode)
	}
	if !strings.Contains(got.Text, "Install") || strings.Contains(got.Text, "Skip") || strings.Contains(got.Text, "Home") {
		t.Errorf("text = %q", got.Text)
	}
	if len(got.Links) != 1 || got.Links[0].N != 2 || got.Links[0].URL != "https://example.org/dl" {
		t.Errorf("links = %+v", got.Links)
	}
}

func TestSelectAndLinksOnlyCombine(t *testing.T) {
	sel, _ := reader.CompileSelector("main h2 + p")
	res, err := renderDump(fixtureParsed(t), reader.Page, 80, dumpOpts{sel: &sel, linksOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	_ = writeLinksOnly(&b, res)
	if want := "2 https://example.org/dl the installer\n"; b.String() != want {
		t.Errorf("got %q, want %q", b.String(), want)
	}
}

func TestSelectNoMatchExits4(t *testing.T) {
	sel, _ := reader.CompileSelector(".missing")
	_, err := renderDump(fixtureParsed(t), reader.Page, 80, dumpOpts{sel: &sel})
	var ce cliError
	if !errors.As(err, &ce) || ce.code != 4 || exitCode(err) != 4 {
		t.Fatalf("err = %v", err)
	}
}

func TestSelectFlagUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{"-select", "h2", "https://example.org"},
		{"-links-only", "https://example.org"},
		{"-dump", "-select", "h2 >", "https://example.org"},
		{"-dump", "-select", "", "https://example.org"},
		{"-dump", "-select", "h2", "-format", "org", "https://example.org"},
	} {
		err := runTest(args)
		if exitCode(err) != 2 {
			t.Errorf("runTest(%v) = %v (exit %d), want exit 2", args, err, exitCode(err))
		}
	}
}
