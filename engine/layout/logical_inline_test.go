package layout

import "testing"

func TestVerticalTextLinesStackOnBlockAxis(t *testing.T) {
	for _, tc := range []struct {
		mode          string
		first, second float64
	}{
		{"vertical-rl", 90, 80}, {"vertical-lr", 0, 10},
		{"sideways-rl", 90, 80}, {"sideways-lr", 0, 10},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			v, id := view(t, `<style>html,body{writing-mode:`+tc.mode+`;margin:0;font:10px/1 sans-serif}#host{width:100px;height:40px}#p{height:40px}</style><div id=host><div id=p><span id=a>ab</span><br><span id=b>cd</span></div></div>`, Options{Width: 200, Height: 100, Measurer: fixed{}})
			host, _ := v.BoundingClientRect(id("host"))
			p, _ := v.BoundingClientRect(id("p"))
			a, _ := v.BoundingClientRect(id("a"))
			b, _ := v.BoundingClientRect(id("b"))
			lineBox := v.tree.boxes[id("p")]
			if p.W != 20 || p.H != 40 || a.X-host.X != tc.first || b.X-host.X != tc.second || a.Y != b.Y || a.H != 10 || b.H != 10 {
				t.Errorf("host=%+v p=%+v first=%+v second=%+v", host, p, a, b)
			}
			if !lineBox.hasBase || lineBox.firstBase == lineBox.lastBase || (tc.first > tc.second) != (lineBox.firstBase > lineBox.lastBase) {
				t.Errorf("first and last baselines: %g, %g", lineBox.firstBase, lineBox.lastBase)
			}
		})
	}
}

func TestVerticalTextOrientationAdvances(t *testing.T) {
	v, id := view(t, `<style>html,body{writing-mode:vertical-lr;margin:0;font:10px/1 sans-serif}#host{height:100px}#upright{text-orientation:upright}#sideways{text-orientation:sideways}</style><div id=host><span id=latin>AB</span><span id=cjk>漢字</span><span id=upright>AB</span><span id=sideways>漢字</span></div>`, Options{Width: 200, Height: 100, Measurer: fixed{}})
	for _, tc := range []struct {
		id string
		h  float64
	}{{"latin", 10}, {"cjk", 20}, {"upright", 20}, {"sideways", 10}} {
		r, err := v.BoundingClientRect(id(tc.id))
		if err != nil {
			t.Fatal(err)
		}
		if r.H != tc.h || r.W != 10 {
			t.Errorf("%s = %+v, want 10x%g", tc.id, r, tc.h)
		}
	}
}

func TestVerticalInlineGeometry(t *testing.T) {
	for _, mode := range []string{"vertical-rl", "vertical-lr", "sideways-rl", "sideways-lr"} {
		t.Run(mode, func(t *testing.T) {
			v, id := view(t, `<style>html,body{writing-mode:`+mode+`;margin:0;font:10px/1 sans-serif}#host{height:70px;text-align:center;text-indent:5px}#link{margin-top:2px;padding-top:3px;padding-bottom:4px}#ib{display:inline-block;width:12px;height:8px}#img{width:9px;height:7px}</style><div id=host><a id=link>ab</a><span id=ib>x</span><img id=img><br><span id=tail>cd</span></div>`, Options{Width: 200, Height: 100, Measurer: fixed{}})
			host, _ := v.BoundingClientRect(id("host"))
			link, _ := v.ClientRects(id("link"))
			ib, _ := v.BoundingClientRect(id("ib"))
			img, _ := v.BoundingClientRect(id("img"))
			tail, _ := v.BoundingClientRect(id("tail"))
			w, h, _ := v.ScrollSize(id("host"))
			content, _ := v.InnerText(id("host"))
			if len(link) == 0 || link[0].W <= 0 || link[0].H <= 0 || ib.W <= 0 || ib.H <= 0 || img.W <= 0 || img.H <= 0 || tail.W <= 0 || tail.H <= 0 || host.W <= 0 {
				t.Fatal("empty inline rectangle")
			}
			if link[0].H != 17 || ib.H != 8 || img.H != 7 || w != host.W || h != host.H {
				t.Errorf("vertical sizes: host=%+v link=%+v inline-block=%+v image=%+v scroll=%g,%g", host, link, ib, img, w, h)
			}
			if content != "abx\ncd" {
				t.Errorf("vertical text = %q", content)
			}
			if mode == "vertical-rl" || mode == "sideways-rl" {
				if tail.X >= link[0].X {
					t.Errorf("second line did not stack left: link=%+v tail=%+v", link, tail)
				}
			} else if tail.X <= link[0].X {
				t.Errorf("second line did not stack right: link=%+v tail=%+v", link, tail)
			}
			if got, _ := v.ElementFromPoint(link[0].X+link[0].W/2, link[0].Y+link[0].H/2); got != id("link") {
				t.Errorf("hit link: %v", got)
			}
		})
	}
}

func TestVerticalInlineAnywhereBreak(t *testing.T) {
	v, id := view(t, `<style>html,body{writing-mode:vertical-lr;margin:0;font:10px/1 sans-serif}#host{height:10px;overflow-wrap:anywhere}</style><div id=host><span id=text>ABCD</span></div>`, Options{Width: 100, Height: 100, Measurer: fixed{}})
	host, _ := v.BoundingClientRect(id("host"))
	lines, _ := v.ClientRects(id("text"))
	if host.W != 20 || len(lines) != 2 || lines[0].X != host.X || lines[1].X != host.X+10 || lines[0].H != 10 || lines[1].H != 10 {
		t.Errorf("host=%+v text lines=%+v", host, lines)
	}
}

func TestVerticalInlineAlignmentAndIndent(t *testing.T) {
	v, id := view(t, `<style>html,body{writing-mode:vertical-lr;margin:0;font:10px/1 sans-serif}div{height:50px}#indented{text-indent:5px}#center{text-align:center}</style><div id=start><span id=a>ab</span></div><div id=indented><span id=b>ab</span></div><div id=center><span id=c>ab</span></div>`, Options{Width: 100, Height: 100, Measurer: fixed{}})
	a, _ := v.BoundingClientRect(id("a"))
	b, _ := v.BoundingClientRect(id("b"))
	c, _ := v.BoundingClientRect(id("c"))
	if b.Y-a.Y != 5 || c.Y-a.Y != 20 {
		t.Errorf("start=%+v indent=%+v center=%+v", a, b, c)
	}
}
