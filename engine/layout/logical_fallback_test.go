package layout

import "testing"

func TestVerticalGridFallbackPercentagePadding(t *testing.T) {
	v, id := view(t, `<style>html,body{margin:0}.grid{display:grid;writing-mode:vertical-rl;width:400px;height:200px;grid-template-columns:100px 300px;grid-template-rows:50px 150px}.item{width:0;height:0;padding:50%}</style><div class=grid><div id=item class=item></div></div>`, Options{Width: 800, Height: 600})
	if _, err := v.BoundingClientRect(id("item")); err != nil {
		t.Fatal(err)
	}
	if got := v.tree.boxes[id("item")].padding[top]; got != 50 {
		t.Fatalf("vertical grid item padding-top = %g, want 50", got)
	}
}

func TestVerticalGridFallbackIntrinsicWidth(t *testing.T) {
	for _, mode := range []string{"vertical-lr", "vertical-rl"} {
		for _, parentWidth := range []string{"min-content", "max-content"} {
			t.Run(mode+"/"+parentWidth, func(t *testing.T) {
				columns := "minmax(50px,100px)"
				if parentWidth == "min-content" {
					columns = "minmax(100px,200px)"
				}
				v, id := view(t, `<style>html,body{margin:0}.host{writing-mode:`+mode+`}.outer{width:`+parentWidth+`}.grid{display:grid;float:left;grid-template-columns:`+columns+`;grid-template-rows:minmax(50px,100px)}</style><div class=host><div class=outer><div id=grid class=grid></div></div></div>`, Options{Width: 800, Height: 600})
				r, err := v.BoundingClientRect(id("grid"))
				if err != nil {
					t.Fatal(err)
				}
				if r.W != 100 {
					t.Fatalf("grid width = %g, want 100", r.W)
				}
			})
		}
	}
}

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
