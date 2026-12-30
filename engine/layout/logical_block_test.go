package layout

import "testing"

func TestMarginCacheSeparatesAxes(t *testing.T) {
	v, id := view(t, `<style>html,body{writing-mode:vertical-lr;margin:0}#outer{margin-left:10px}#child{margin-top:3px}</style><div id=outer><div id=child></div></div>`, Options{Width: 200, Height: 100})
	if err := v.boxes(); err != nil {
		t.Fatal(err)
	}
	b := v.tree.boxes[id("outer")]
	l := v.newLayouter()
	for _, verticalFirst := range []bool{true, false} {
		b.hasTop = false
		if verticalFirst {
			if got := l.verticalStartMargin(b, 100).value(); got != 10 {
				t.Fatalf("vertical margin = %g, want 10", got)
			}
		}
		if got := l.topMargin(b, 100).value(); got != 3 {
			t.Fatalf("physical top margin = %g, want 3", got)
		}
		if !verticalFirst {
			if got := l.verticalStartMargin(b, 100).value(); got != 10 {
				t.Fatalf("vertical margin after physical margin = %g, want 10", got)
			}
		}
	}
}

func TestVerticalEmptyUsesUnlaidBorders(t *testing.T) {
	v, id := view(t, `<style>html,body{writing-mode:vertical-lr;margin:0}#child{border:1px solid}</style><div id=outer><div id=child></div></div>`, Options{Width: 200, Height: 100})
	if err := v.boxes(); err != nil {
		t.Fatal(err)
	}
	l := v.newLayouter()
	if l.verticalEmpty(v.tree.boxes[id("outer")], 100) {
		t.Fatal("unlaid child with a border was considered empty")
	}
}

func TestVerticalBlockGeometry(t *testing.T) {
	for _, tc := range []struct {
		mode                    string
		firstX, secondX, childY float64
	}{
		{"vertical-rl", 80, 60, 0},
		{"vertical-lr", 0, 20, 0},
		{"sideways-rl", 80, 60, 0},
		{"sideways-lr", 0, 20, 50},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			v, id := view(t, `<style>html,body{writing-mode:`+tc.mode+`;margin:0}#host{width:100px;height:80px}#a,#b{width:20px;height:30px}</style><div id=host><div id=a></div><div id=b></div></div>`, Options{Width: 200, Height: 100})
			host, err := v.BoundingClientRect(id("host"))
			if err != nil {
				t.Fatal(err)
			}
			for _, item := range []struct {
				id string
				x  float64
			}{{"a", tc.firstX}, {"b", tc.secondX}} {
				r, err := v.BoundingClientRect(id(item.id))
				if err != nil {
					t.Fatal(err)
				}
				if r.X-host.X != item.x || r.Y-host.Y != tc.childY || r.W != 20 || r.H != 30 {
					t.Errorf("%s: host=%+v child=%+v, want offset (%g,%g) size (20,30)", item.id, host, r, item.x, tc.childY)
				}
			}
		})
	}
}

func TestVerticalInlineAutoMarginsAndBlockCollapse(t *testing.T) {
	v, id := view(t, `<style>html,body{writing-mode:vertical-lr;margin:0}#host{width:100px;height:80px}#a{width:10px;height:20px;margin-block-end:7px;margin-inline:auto}#b{width:15px;height:20px;margin-block-start:12px}</style><div id=host><div id=a></div><div id=b></div></div>`, Options{Width: 200, Height: 100})
	host, err := v.BoundingClientRect(id("host"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := v.BoundingClientRect(id("a"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := v.BoundingClientRect(id("b"))
	if err != nil {
		t.Fatal(err)
	}
	if a.X-host.X != 0 || a.Y-host.Y != 30 || b.X-a.Right() != 12 || b.Y-host.Y != 0 {
		t.Errorf("host=%+v a=%+v b=%+v", host, a, b)
	}
}

func TestVerticalAutomaticBlockSizeAndLogicalEdges(t *testing.T) {
	v, id := view(t, `<style>html,body{writing-mode:vertical-lr;margin:0}#host{height:80px}#a{width:20px;height:20px;margin-block-end:7px;padding-block-start:10%;border-right:2px solid}#b{width:30px;height:20px;margin-block-start:12px;min-block-size:35px}</style><div id=host><div id=a></div><div id=b></div></div>`, Options{Width: 200, Height: 100})
	host, err := v.BoundingClientRect(id("host"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := v.BoundingClientRect(id("a"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := v.BoundingClientRect(id("b"))
	if err != nil {
		t.Fatal(err)
	}
	if a.W != 30 || b.W != 35 || b.X-a.Right() != 12 || host.W != 77 || host.H != 80 {
		t.Errorf("host=%+v a=%+v b=%+v", host, a, b)
	}
}

func TestVerticalEmptyBlockCollapsesThrough(t *testing.T) {
	v, id := view(t, `<style>html,body{writing-mode:vertical-lr;margin:0}#host{width:100px;height:80px}#a,#b{width:10px;height:10px}#a{margin-right:5px}#empty{margin-left:8px;margin-right:11px}#b{margin-left:7px}</style><div id=host><div id=a></div><div id=empty></div><div id=b></div></div>`, Options{Width: 200, Height: 100})
	a, err := v.BoundingClientRect(id("a"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := v.BoundingClientRect(id("b"))
	if err != nil {
		t.Fatal(err)
	}
	if b.X-a.Right() != 11 {
		t.Errorf("collapsed gap = %g, want 11", b.X-a.Right())
	}
}

func TestVerticalParentStartMarginCollapses(t *testing.T) {
	v, id := view(t, `<style>html,body{writing-mode:vertical-lr;margin:0}#host{width:100px;height:80px;border-left:1px solid}#wrap{margin-left:5px}#child{width:10px;height:10px;margin-left:8px}</style><div id=host><div id=wrap><div id=child></div></div></div>`, Options{Width: 200, Height: 100})
	host, err := v.BoundingClientRect(id("host"))
	if err != nil {
		t.Fatal(err)
	}
	child, err := v.BoundingClientRect(id("child"))
	if err != nil {
		t.Fatal(err)
	}
	if child.X-host.X != 9 {
		t.Errorf("child offset = %g, want 9", child.X-host.X)
	}
}

func TestVerticalMinBlockSizeWinsOverMax(t *testing.T) {
	v, id := view(t, `<style>html,body{writing-mode:vertical-lr;margin:0}#host{width:100px;height:80px}#child{block-size:10px;max-block-size:15px;min-block-size:25px;inline-size:20px}</style><div id=host><div id=child></div></div>`, Options{Width: 200, Height: 100})
	r, err := v.BoundingClientRect(id("child"))
	if err != nil {
		t.Fatal(err)
	}
	if r.W != 25 || r.H != 20 {
		t.Errorf("child = %+v, want 25×20", r)
	}
}

func TestSidewaysInlineStartAtBottom(t *testing.T) {
	for _, mode := range []string{"sideways-lr", "vertical-rl;direction:rtl"} {
		t.Run(mode, func(t *testing.T) {
			v, id := view(t, `<style>html,body{writing-mode:`+mode+`;margin:0}#host{width:100px;height:80px}#child{width:10px;height:20px}</style><div id=host><div id=child></div></div>`, Options{Width: 200, Height: 100})
			host, err := v.BoundingClientRect(id("host"))
			if err != nil {
				t.Fatal(err)
			}
			child, err := v.BoundingClientRect(id("child"))
			if err != nil {
				t.Fatal(err)
			}
			if child.Y-host.Y != 60 {
				t.Errorf("child Y offset = %g, want 60", child.Y-host.Y)
			}
		})
	}
}

func TestVerticalStretchBlockSize(t *testing.T) {
	v, id := view(t, `<style>html,body{writing-mode:vertical-lr;margin:0}#host{width:50px;height:80px}#child{width:stretch;height:20px;margin-left:7px;margin-right:3px}</style><div id=host><div id=child></div></div>`, Options{Width: 200, Height: 100})
	r, err := v.BoundingClientRect(id("child"))
	if err != nil {
		t.Fatal(err)
	}
	if r.W != 40 {
		t.Errorf("stretched block width = %g, want 40", r.W)
	}
}

func TestVerticalIntrinsicBlockMinimum(t *testing.T) {
	v, id := view(t, `<style>html,body{writing-mode:vertical-lr;margin:0}#host{width:100px;height:80px}#child{width:10px;min-block-size:min-content;height:20px}#grandchild{width:25px;height:10px}</style><div id=host><div id=child><div id=grandchild></div></div></div>`, Options{Width: 200, Height: 100})
	r, err := v.BoundingClientRect(id("child"))
	if err != nil {
		t.Fatal(err)
	}
	if r.W != 25 {
		t.Errorf("minimum block width = %g, want 25", r.W)
	}
}
