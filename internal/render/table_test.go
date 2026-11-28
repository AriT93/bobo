package render

import (
	"net/url"
	"strings"
	"testing"

	"github.com/mattn/go-runewidth"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func TestTableAlignedWithHeaderRule(t *testing.T) {
	d := Render(parse(t, `<table><tr><th>A</th><th>Bee</th><th>C</th></tr><tr><td>1</td><td>22</td><td>333</td></tr><tr><td>x</td><td>yy</td><td>z</td></tr></table>`), Options{Width: 40})
	rule := strings.Join([]string{"─", "───", "───"}, "─┼─")
	want := "A │ Bee │ C\n" + rule + "\n1 │ 22  │ 333\nx │ yy  │ z"
	if got := strings.Join(d.Plain, "\n"); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestTableCellsAlignByDisplayWidth(t *testing.T) {
	d := Render(parse(t, `<table><tr><th>名前</th><th>X</th></tr><tr><td>abcdef</td><td>漢字</td></tr><tr><td>😀</td><td>ok</td></tr></table>`), Options{Width: 40})
	var cols []int
	for _, l := range d.Plain {
		if !strings.Contains(l, "│") {
			continue
		}
		cols = append(cols, runewidth.StringWidth(l[:strings.Index(l, "│")]))
	}
	if len(cols) != 3 {
		t.Fatalf("expected 3 rows with a column rule, got lines %q", d.Plain)
	}
	for _, c := range cols[1:] {
		if c != cols[0] {
			t.Fatalf("separator columns differ: %v in %q", cols, d.Plain)
		}
	}
}

func TestTableTooWideFallsBack(t *testing.T) {
	cells := strings.Repeat("<td>c</td>", 12)
	d := Render(parse(t, `<table><tr>`+cells+`</tr></table>`), Options{Width: 20})
	for _, l := range d.Plain {
		if strings.Contains(l, "─") || strings.Contains(l, " │ ") {
			t.Fatalf("aligned form used for over-wide table: %q", d.Plain)
		}
		if runewidth.StringWidth(l) > 20 {
			t.Fatalf("line wider than 20: %q", l)
		}
	}
	if got := strings.Count(strings.Join(d.Plain, ""), "c"); got != 12 {
		t.Fatalf("got %d cells in %q", got, d.Plain)
	}
}

func TestTableCellsTruncateWithEllipsis(t *testing.T) {
	long := strings.Repeat("a", 25)
	d := Render(parse(t, `<table><tr><td>`+long+`</td><td>bbbbb</td><td>c</td></tr></table>`), Options{Width: 30})
	want := strings.Repeat("a", 17) + "…" + " │ bbbbb │ c"
	if len(d.Plain) != 1 || d.Plain[0] != want {
		t.Fatalf("got %q; want %q", d.Plain, want)
	}
	if w := runewidth.StringWidth(d.Plain[0]); w > 30 {
		t.Fatalf("line width %d > 30", w)
	}
}

func TestTableCellLinksKeepMarkers(t *testing.T) {
	base, _ := url.Parse("https://ex.test/")
	d := Render(parse(t, `<table><tr><th>Name</th><th>Go</th></tr><tr><td>A</td><td><a href="/x">Go</a></td></tr></table>`), Options{Width: 40, Base: base})
	if len(d.Links) != 1 || d.Links[0].URL != "https://ex.test/x" || d.Links[0].Line != 2 {
		t.Fatalf("links: %#v", d.Links)
	}
	if !strings.HasSuffix(d.Plain[2], "Go[1]") {
		t.Fatalf("row %q lacks marker", d.Plain[2])
	}
}

func TestTableKeepFilterLimitsLinks(t *testing.T) {
	d := Render(parse(t, `<p><a href="/a">Out</a></p><table><tr><td><a href="/b">In</a></td></tr></table>`), Options{
		Width: 40,
		Keep:  func(n *html.Node) bool { return n.DataAtom == atom.Table },
	})
	if got := strings.Join(d.Plain, "\n"); got != "In[2]" {
		t.Fatalf("got %q", got)
	}
	if len(d.Links) != 1 || d.Links[0].URL != "/b" || d.Links[0].N != 2 {
		t.Fatalf("links: %#v", d.Links)
	}
}

func TestTableOrgExport(t *testing.T) {
	d := Render(parse(t, `<table><tr><th>Name</th><th>Value</th></tr><tr><td>A</td><td>B|C</td></tr></table>`), Options{Width: 40, Org: true})
	want := "| Name | Value     |\n|------+-----------|\n| A    | B\\vert{}C |"
	if got := strings.Join(d.Plain, "\n"); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestTableOrgExportLink(t *testing.T) {
	d := Render(parse(t, `<table><tr><td><a href="https://e.x/a">Go</a></td></tr></table>`), Options{Width: 40, Org: true})
	if got := strings.Join(d.Plain, "\n"); got != "| [[https://e.x/a][Go]] |" {
		t.Fatalf("got %q", got)
	}
}
