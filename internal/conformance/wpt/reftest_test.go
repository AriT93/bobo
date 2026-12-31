package wpt

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AriT93/bobo/engine/html"
	"github.com/AriT93/bobo/engine/layout"
)

func TestParseReferencesAndFuzzy(t *testing.T) {
	links, f, err := parseReferences([]byte(`<link rel="match" href="a.html"><link rel="mismatch" href="b.html"><meta name="fuzzy" content="[a.html] maxDifference=1-2; totalPixels=3-4">`))
	a := f.forRef("a.html")
	if err != nil || len(links) != 2 || !links[1].mismatch || a.minDiff != 1 || a.maxDiff != 2 || a.minTotal != 3 || a.maxTotal != 4 {
		t.Fatalf("links=%+v fuzzy=%+v err=%v", links, f, err)
	}
	_, short, err := parseReferences([]byte(`<meta name="fuzzy" content="0-30;0-5000">`))
	if err != nil || short.maxDiff != 30 || short.maxTotal != 5000 {
		t.Fatalf("short fuzzy=%+v err=%v", short, err)
	}
}

func TestFuzzyFormsAndReferenceOverride(t *testing.T) {
	cases := []struct {
		content                              string
		minDiff, maxDiff, minTotal, maxTotal int
	}{
		{"15;300", 15, 15, 300, 300},
		{"maxDifference=10-15; totalPixels=200-300", 10, 15, 200, 300},
		{" 10 - 15 ; 200 - 300 ", 10, 15, 200, 300},
	}
	for _, tc := range cases {
		_, f, err := parseReferences([]byte(`<meta name="fuzzy" content="` + tc.content + `">`))
		if err != nil || f.minDiff != tc.minDiff || f.maxDiff != tc.maxDiff || f.minTotal != tc.minTotal || f.maxTotal != tc.maxTotal {
			t.Errorf("%q: %+v, %v", tc.content, f, err)
		}
	}
	_, f, err := parseReferences([]byte(`<meta name=fuzzy content="0;0"><meta name=fuzzy content="ref.html:1-5;2-8">`))
	if err != nil || f.minDiff != 0 || f.maxDiff != 0 {
		t.Errorf("general fuzzy lost: %+v, %v", f, err)
	}
	if got := f.forRef("ref.html"); got.minDiff != 1 || got.maxDiff != 5 || got.minTotal != 2 || got.maxTotal != 8 {
		t.Errorf("reference override: %+v", got)
	}
}

func TestWaitClassOnlyOnRootElement(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<html><body><div class="reftest-wait"></div></body></html>`), html.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if waitForReftestClass(doc) {
		t.Fatal("descendant class delayed the page")
	}
}

func TestUnsupportedComputedStyle(t *testing.T) {
	// text-transform affects text content, not the unsupported geometry transform.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "test.html"), []byte(`<style>div { text-transform: uppercase }</style><div>x</div>`), 0644); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, err := pagePixels(root, dir, "test.html"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "style.css"), []byte(`div { transform: rotate(9deg) }`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "test.html"), []byte(`<link rel="stylesheet" href="style.css"><div>x</div>`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := pagePixels(root, dir, "test.html"); err == nil || !strings.Contains(err.Error(), "unsupported: transform") {
		t.Fatalf("external computed transform: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "test.html"), []byte(`<style>div{opacity:1;transform:none;border-radius:0}</style><div>x</div>`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := pagePixels(root, dir, "test.html"); err != nil {
		t.Fatalf("initial-equivalent styles: %v", err)
	}
}

func TestRoundedBordersAndPicturesEligible(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<style>div{border:3px dashed red;border-radius:12px}</style><div><picture><img src="x.png"></picture></div>`), html.Options{})
	if err != nil {
		t.Fatal(err)
	}
	v := layout.NewView(doc, layout.Options{Width: 100, Height: 80})
	if got := unsupportedFeature(doc, v); got != "" {
		t.Fatalf("unsupported: %s", got)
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

func TestReferenceLinkRules(t *testing.T) {
	for _, tc := range []struct {
		name  string
		links []refLink
		same  []bool
		want  bool
	}{
		{"one of two matches", []refLink{{href: "a"}, {href: "b"}}, []bool{false, true}, true},
		{"neither match", []refLink{{href: "a"}, {href: "b"}}, []bool{false, false}, false},
		{"all mismatches differ", []refLink{{href: "a", mismatch: true}, {href: "b", mismatch: true}}, []bool{false, false}, true},
		{"one mismatch same", []refLink{{href: "a", mismatch: true}, {href: "b", mismatch: true}}, []bool{false, true}, false},
		{"mixed", []refLink{{href: "a"}, {href: "b", mismatch: true}}, []bool{true, false}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := linksPass(tc.links, tc.same); got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

func TestAhemShapesOnlyForAhem(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<div style="font:20px Ahem">pÉX</div><div style="font:20px serif">normal</div>`), html.Options{})
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	v := layoutView(root, "test.html", doc)
	list, err := v.DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	var ahem, normal *layout.DisplayItem
	for i := range list {
		if list[i].Kind == layout.DisplayText {
			if list[i].Ahem {
				ahem = &list[i]
			} else {
				normal = &list[i]
			}
		}
	}
	if ahem == nil || normal == nil || len(ahem.Glyphs) != 3 {
		t.Fatalf("Ahem=%+v normal=%+v", ahem, normal)
	}
	for i, want := range [][2]float64{{ahem.Baseline, ahem.Baseline + 4}, {ahem.Baseline - 16, ahem.Baseline}, {ahem.Baseline - 16, ahem.Baseline + 4}} {
		lo, hi := 1e9, -1e9
		for _, c := range ahem.Glyphs[i].Commands {
			lo = min(lo, c.Points[1])
			hi = max(hi, c.Points[1])
		}
		if lo != want[0] || hi != want[1] {
			t.Errorf("glyph %d: y=%v..%v want %v", i, lo, hi, want)
		}
	}
}

func TestReferenceCacheIsBounded(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 5; i++ {
		name := filepath.Join(dir, fmt.Sprintf("%d.html", i))
		if err := os.WriteFile(name, []byte(`<style>body{background:red}</style>`), 0644); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	r := &reftestRunner{root: root, dir: dir}
	for i := 0; i < 5; i++ {
		if _, err := r.pixels(fmt.Sprintf("%d.html", i), true); err != nil {
			t.Fatal(err)
		}
	}
	if len(r.refs) != 4 || len(r.order) != 4 {
		t.Fatalf("cache: %d entries, %d order", len(r.refs), len(r.order))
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
	put("css/css-grid/blue.html", `<style>body{margin:0;background:blue}</style>`)
	put("css/css-grid/chained-mismatch-ref.html", `<link rel="mismatch" href="blue.html"><style>body{margin:0;background:red}</style>`)
	put("css/css-grid/chained-mismatch.html", `<link rel="match" href="chained-mismatch-ref.html"><style>body{margin:0;background:red}</style>`)
	put("css/css-grid/cycle-ref.html", `<link rel="match" href="cycle.html"><style>body{margin:0;background:red}</style>`)
	put("css/css-grid/cycle.html", `<link rel="match" href="cycle-ref.html"><style>body{margin:0;background:red}</style>`)
	put("css/css-grid/wrong.html", `<link rel="match" href="ref2.html"><style>body{margin:0;background:blue}</style>`)
	put("css/css-grid/mismatch.html", `<link rel="mismatch" href="ref2.html"><style>body{margin:0;background:blue}</style>`)
	put("css/css-grid/blank.html", `<link rel="match" href="white.html">`)
	put("css/css-grid/white.html", `<style>body{margin:0;background:white}</style>`)
	put("css/css-grid/intentionally-invisible.html", `<link rel="match" href="white.html"><span style="color:white">text that paints white</span>`)
	put("css/css-grid/unsupported.html", `<link rel="match" href="ref2.html"><div style="transform:translateX(1px)">x</div>`)
	put("css/css-grid/wait.html", `<html class="reftest-wait"><head><link rel="match" href="ref2.html"><script>document.documentElement.addEventListener("TestRendered",()=>{document.body.style.background="red";document.documentElement.classList.remove("reftest-wait")})</script></head><body style="margin:0"></body></html>`)
	put("css/css-grid/raf.html", `<link rel="match" href="ref2.html"><style>body{margin:0}</style><script>requestAnimationFrame(()=>requestAnimationFrame(()=>document.body.style.background="red"))</script>`)
	put("css/css-grid/unused-animation.html", `<link rel="match" href="ref2.html"><style>body{margin:0;background:red}@keyframes unused{to{opacity:0}}</style>`)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if c := runReftest(root, dir, "css/css-grid/test.html"); !c.Pass {
		t.Fatalf("chain: %+v", c)
	}
	if c := runReftest(root, dir, "css/css-grid/chained-mismatch.html"); !c.Pass {
		t.Fatalf("mixed chain: %+v", c)
	}
	if c := runReftest(root, dir, "css/css-grid/cycle.html"); !c.Pass {
		t.Fatalf("cycle: %+v", c)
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
	if c := runReftest(root, dir, "css/css-grid/intentionally-invisible.html"); !c.Pass {
		t.Fatalf("blank reference: %+v", c)
	}
	if c := runReftest(root, dir, "css/css-grid/unsupported.html"); c.Pass || !strings.Contains(c.Detail, "unsupported") {
		t.Fatalf("unsupported rule: %+v", c)
	}
	for _, name := range []string{"wait.html", "raf.html", "unused-animation.html"} {
		if c := runReftest(root, dir, "css/css-grid/"+name); !c.Pass {
			t.Fatalf("%s: %+v", name, c)
		}
	}
}
