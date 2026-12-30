package layout

import (
	"math"
	"testing"
)

func TestDisplayTextPages(t *testing.T) {
	for _, tc := range []struct {
		name, html          string
		glyphs, decorations int
		red                 uint8
	}{
		{"plain", `<style>body{font:20px/1 sans-serif;color:#123456}</style>Hello`, 5, 0, 0x12},
		{"collapse and transform", `<style>body{font:20px/1 sans-serif;text-transform:uppercase;color:red}</style>a   b`, 2, 0, 255},
		{"decorated child", `<style>body{font:20px/1 sans-serif;text-decoration:underline overline line-through;text-decoration-color:#a00000;text-decoration-thickness:2px}</style><span>ab</span>`, 2, 3, 0},
		{"vertical", `<style>html,body{writing-mode:vertical-rl;margin:0;font:20px/1 sans-serif}</style><span>AB</span>`, 2, 0, 0},
		{"missing glyph", `<style>body{font:20px/1 sans-serif}</style>漢`, 1, 0, 0},
		{"atomic stops decoration", `<style>body{font:20px/1 sans-serif;text-decoration:underline}span{display:inline-block}</style><span>AB</span>`, 2, 0, 0},
		{"transparent", `<style>body{font:20px/1 sans-serif;color:transparent}</style>AB`, 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, _ := view(t, tc.html, Options{Width: 100, Height: 80})
			items, err := v.DisplayList()
			if err != nil {
				t.Fatal(err)
			}
			var glyphs, decorations int
			for _, it := range items {
				if it.Kind == DisplayText {
					glyphs += len(it.Glyphs)
					if it.FontSize != 20 {
						t.Fatalf("font size %v", it.FontSize)
					}
					if tc.red != 0 && it.Color.R != tc.red {
						t.Fatalf("color %v", it.Color)
					}
					if math.IsNaN(it.Baseline) || it.Baseline <= 0 {
						t.Fatalf("baseline %v", it.Baseline)
					}
					if tc.name != "vertical" {
						want := it.Rect.Y + NewMeasurer().Metrics(Font{Size: 20}).Ascent
						if math.Abs(it.Baseline-want) > 0.01 {
							t.Fatalf("baseline %v, want %v", it.Baseline, want)
						}
					}
					if tc.name == "missing glyph" && !it.Glyphs[0].Missing {
						t.Fatal("missing glyph lacks fallback")
					}
				}
				if it.Kind == DisplayDecoration {
					decorations++
					if it.Rect.H != 2 || it.Color.R != 0xa0 {
						t.Fatalf("decoration %v", it)
					}
				}
			}
			if glyphs != tc.glyphs || decorations != tc.decorations {
				t.Fatalf("glyphs %d decorations %d, want %d %d", glyphs, decorations, tc.glyphs, tc.decorations)
			}
		})
	}
}

// Queries before the first display list keep no text, and later changes do.
func TestDisplayTextAfterQueries(t *testing.T) {
	v, id := view(t, `<div id=a>one two</div>`, Options{Width: 300, Height: 100})
	if _, err := v.BoundingClientRect(id("a")); err != nil {
		t.Fatal(err)
	}
	if b := v.tree.of(id("a").FirstChild); len(b) != 1 || len(b[0].textRuns) != 0 {
		t.Fatal("text is kept without a display list")
	}
	count := func() (n int) {
		list, err := v.DisplayList()
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range list {
			n += len(it.Glyphs)
		}
		return
	}
	if n := count(); n != 6 {
		t.Fatalf("%d glyphs, want 6", n)
	}
	id("a").FirstChild.ReplaceData(0, 7, "three")
	if n := count(); n != 5 {
		t.Fatalf("%d glyphs after a change, want 5", n)
	}
}
