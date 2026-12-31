package layout

import "testing"

func TestDisplayOpacityGroupAndOutlineOrder(t *testing.T) {
	v, _ := view(t, `<style>html,body{margin:0}#a{opacity:.5;width:20px;height:20px;background:red;outline:2px solid blue}#b{position:absolute;z-index:-1;width:10px;height:10px;background:green}#c{width:10px;height:10px;background:yellow}</style><div id=a><div id=b></div><div id=c></div></div>`, Options{Width: 60, Height: 40})
	list, err := v.DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	var sequence []DisplayKind
	for _, item := range list {
		if item.Kind == DisplayPushGroup && item.Opacity != .5 {
			t.Errorf("opacity = %v", item.Opacity)
		}
		if item.Kind == DisplayPushGroup || item.Kind == DisplayPopGroup || item.Kind == DisplayBorder || item.Kind == DisplayBackground && item.Color.A != 0 && item.Rect.W < 60 {
			sequence = append(sequence, item.Kind)
		}
	}
	want := []DisplayKind{DisplayPushGroup, DisplayBackground, DisplayBackground, DisplayBackground, DisplayBorder, DisplayPopGroup}
	if len(sequence) != len(want) {
		t.Fatalf("sequence %v, want %v", sequence, want)
	}
	for i := range want {
		if sequence[i] != want[i] {
			t.Fatalf("sequence %v, want %v", sequence, want)
		}
	}
}

func TestZeroOpacityStillHits(t *testing.T) {
	v, el := view(t, `<style>html,body{margin:0}#a{opacity:0;width:20px;height:20px;background:red}</style><div id=a></div>`, Options{Width: 60, Height: 40})
	list, err := v.DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	groups := 0
	for _, item := range list {
		if item.Kind == DisplayPushGroup {
			groups++
			if item.Opacity != 0 {
				t.Fatalf("opacity %v", item.Opacity)
			}
		}
	}
	if groups != 1 {
		t.Fatalf("groups %d", groups)
	}
	hit, err := v.ElementFromPoint(5, 5)
	if err != nil {
		t.Fatal(err)
	}
	if hit != el("a") {
		t.Fatalf("hit %v", hit)
	}
}

func TestGroupClipEscapeIsBalanced(t *testing.T) {
	v, _ := view(t, `<style>html,body{margin:0}#outer{overflow:hidden;width:20px;height:20px}#group{opacity:.5;width:20px;height:20px;background:red}#fixed{position:fixed;left:30px;top:0;width:5px;height:5px;background:blue}</style><div id=outer><div id=group><div id=fixed></div></div></div>`, Options{Width: 60, Height: 40})
	list, err := v.DisplayList()
	if err != nil {
		t.Fatal(err)
	}
	depth, group, blue := 0, false, false
	for _, it := range list {
		switch it.Kind {
		case DisplayPushClip:
			depth++
		case DisplayPopClip:
			depth--
		case DisplayPushGroup:
			group = true
		case DisplayPopGroup:
			if !group {
				t.Fatal("unmatched group")
			}
			group = false
		case DisplayBackground:
			if it.Color.B == 255 && it.Color.R == 0 {
				blue = true
				if !group || depth != 0 {
					t.Fatalf("fixed child clip depth %d, group %v", depth, group)
				}
			}
		}
		if depth < 0 {
			t.Fatal("clip underflow")
		}
	}
	if !blue || group || depth != 0 {
		t.Fatalf("blue=%v group=%v depth=%d", blue, group, depth)
	}
}

// Outlines are over the content of their layer, and under positioned boxes
// that are above it.
func TestDisplayOutlineLayers(t *testing.T) {
	const style = `<style>html,body{margin:0}div{height:9px}.o{outline:1px solid red}.r{position:relative}</style>`
	bg := func(n string) string { return `style="background:#0000` + n + `"` }
	for name, tc := range map[string]struct{ html, want string }{
		"over the content":     {`<div class=o ` + bg("01") + `><p ` + bg("02") + `>x</div>`, "1 2 o"},
		"under a dialog":       {`<div class=o ` + bg("01") + `></div><div class=r ` + bg("02") + `></div>`, "1 o 2"},
		"negative stays below": {`<div class=o ` + bg("01") + `></div><div class=r style="z-index:-1;background:#000002"></div>`, "2 1 o"},
		"two layers":           {`<div class="o r" ` + bg("01") + `></div><div class="o r" ` + bg("02") + `></div>`, "1 o 2 o"},
		"opacity":              {`<div class=o style="opacity:.5;background:#000001"></div><div class=r ` + bg("02") + `></div>`, "( 1 o ) 2"},
	} {
		v, _ := view(t, style+tc.html, Options{Width: 100, Height: 80})
		list, err := v.DisplayList()
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, item := range list {
			switch item.Kind {
			case DisplayBackground:
				got += string(rune('0'+item.Color.B)) + " "
			case DisplayBorder:
				got += "o "
			case DisplayPushGroup:
				got += "( "
			case DisplayPopGroup:
				got += ") "
			}
		}
		if got != tc.want+" " {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}
