package wpt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseReferencesAndFuzzy(t *testing.T) {
	links, f, err := parseReferences([]byte(`<link rel="match" href="a.html"><link rel="mismatch" href="b.html"><meta name="fuzzy" content="[a.html] maxDifference=1-2; totalPixels=3-4">`))
	if err != nil || len(links) != 2 || !links[1].mismatch || f.minDiff != 1 || f.maxDiff != 2 || f.minTotal != 3 || f.maxTotal != 4 {
		t.Fatalf("links=%+v fuzzy=%+v err=%v", links, f, err)
	}
	_, short, err := parseReferences([]byte(`<meta name="fuzzy" content="0-30;0-5000">`))
	if err != nil || short.maxDiff != 30 || short.maxTotal != 5000 {
		t.Fatalf("short fuzzy=%+v err=%v", short, err)
	}
}

func TestComparePixels(t *testing.T) {
	a, b := []byte{0, 0, 0, 255, 255, 255, 255, 255}, []byte{0, 0, 0, 255, 254, 255, 255, 255}
	if ok, _, _ := comparePixels(a, b, fuzzyRange{}); ok {
		t.Fatal("exact comparison accepted a changed pixel")
	}
	if ok, _, _ := comparePixels(a, b, fuzzyRange{maxDiff: 1, maxTotal: 1}); !ok {
		t.Fatal("fuzzy edge was rejected")
	}
	if ok, _, _ := comparePixels(a, []byte{255, 255, 255, 255, 255, 255, 255, 255}, fuzzyRange{maxDiff: 0, maxTotal: 2}); ok {
		t.Fatal("large mismatch accepted")
	}
}

func TestReftestTreeChainBlankUnsupportedAndWrongPage(t *testing.T) {
	dir := t.TempDir()
	put := func(name, body string) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	put("css/css-grid/test.html", `<link rel="match" href="ref.html"><style>body{margin:0;background:red}</style>`)
	put("css/css-grid/ref.html", `<link rel="match" href="ref2.html"><style>body{margin:0;background:red}</style>`)
	put("css/css-grid/ref2.html", `<style>body{margin:0;background:red}</style>`)
	put("css/css-grid/wrong.html", `<link rel="match" href="ref2.html"><style>body{margin:0;background:blue}</style>`)
	put("css/css-grid/mismatch.html", `<link rel="mismatch" href="ref2.html"><style>body{margin:0;background:blue}</style>`)
	put("css/css-grid/blank.html", `<link rel="match" href="white.html">`)
	put("css/css-grid/white.html", `<style>body{margin:0;background:white}</style>`)
	put("css/css-grid/unsupported.html", `<link rel="match" href="ref2.html"><img src="x.png">`)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if c := runReftest(root, dir, "css/css-grid/test.html"); !c.Pass {
		t.Fatalf("chain: %+v", c)
	}
	if c := runReftest(root, dir, "css/css-grid/wrong.html"); c.Pass || !strings.Contains(c.Detail, "no match") {
		t.Fatalf("wrong page: %+v", c)
	}
	if c := runReftest(root, dir, "css/css-grid/mismatch.html"); !c.Pass {
		t.Fatalf("mismatch-only test: %+v", c)
	}
	if c := runReftest(root, dir, "css/css-grid/blank.html"); c.Pass || !strings.Contains(c.Detail, "blank") {
		t.Fatalf("blank rule: %+v", c)
	}
	if c := runReftest(root, dir, "css/css-grid/unsupported.html"); c.Pass || !strings.Contains(c.Detail, "unsupported") {
		t.Fatalf("unsupported rule: %+v", c)
	}
}
