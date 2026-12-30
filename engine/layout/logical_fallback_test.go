package layout

import "testing"

// Unsupported descendants keep the rectangles that the horizontal path can
// already produce until their vertical layout paths are implemented.
func TestWritingModesKeepRectangles(t *testing.T) {
	for _, mode := range []string{"horizontal-tb", "vertical-rl", "vertical-lr", "sideways-rl", "sideways-lr"} {
		t.Run(mode, func(t *testing.T) {
			v, id := view(t, `<style>html,body{writing-mode:`+mode+`;margin:0;font:10px/1 sans-serif}#host{position:relative;width:240px;height:100px}#text{margin:0}#float{float:left;width:15px;height:15px}#flex,#grid,#table,#different{width:20px;height:20px}#flex{display:flex}#grid{display:grid}#different{writing-mode:horizontal-tb}#absolute{position:absolute;width:10px;height:10px}</style><div id=host><p id=text>Some <a id=link>link text</a> <input id=control style="width:12px;height:12px"><img id=image width=12 height=12></p><div id=float>x</div><div id=flex><b>y</b></div><div id=grid><b>z</b></div><table id=table><tr><td>t</td></tr></table><div id=different>d</div><div id=absolute>a</div></div>`, Options{Width: 800, Height: 600, Measurer: fixed{}})
			for _, name := range []string{"text", "link", "control", "image", "float", "flex", "grid", "table", "different", "absolute"} {
				r, err := v.BoundingClientRect(id(name))
				if err != nil {
					t.Fatal(err)
				}
				if r.W <= 0 || r.H <= 0 {
					t.Errorf("%s has empty rectangle: %+v", name, r)
				}
			}
			p := id("text")
			if p.FirstChild == nil {
				t.Fatal("missing text node")
			}
			r, err := v.BoundingClientRect(p.FirstChild)
			if err != nil {
				t.Fatal(err)
			}
			if r.W <= 0 || r.H <= 0 {
				t.Errorf("text node has empty rectangle: %+v", r)
			}
			if mode == "horizontal-tb" {
				return
			}
			order := []string{"text", "float", "flex", "grid", "table", "different", "absolute"}
			for i := 1; i < len(order); i++ {
				prev, _ := v.BoundingClientRect(id(order[i-1]))
				cur, _ := v.BoundingClientRect(id(order[i]))
				if mode == "vertical-rl" || mode == "sideways-rl" {
					if cur.Right() > prev.X+0.01 {
						t.Errorf("%s overlaps %s: %+v %+v", order[i], order[i-1], cur, prev)
					}
				} else if cur.X < prev.Right()-0.01 {
					t.Errorf("%s overlaps %s: %+v %+v", order[i], order[i-1], cur, prev)
				}
			}
		})
	}
}
