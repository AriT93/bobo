package layout

import "testing"

func TestOrthogonalBlockInHorizontalFlow(t *testing.T) {
	v, id := view(t, `<style>html,body{margin:0}#host{writing-mode:vertical-rl}#inner{width:20px;height:30px}</style><div id=host><div id=inner></div></div>`, Options{Width: 200, Height: 100})
	host, err := v.BoundingClientRect(id("host"))
	if err != nil {
		t.Fatal(err)
	}
	inner, err := v.BoundingClientRect(id("inner"))
	if err != nil {
		t.Fatal(err)
	}
	if host.W != 20 || host.H != 30 || inner.X != host.X || inner.Y != host.Y {
		t.Errorf("host=%+v inner=%+v, want 20x30 and aligned block start", host, inner)
	}
}

func TestOrthogonalBlockInVerticalFlow(t *testing.T) {
	v, id := view(t, `<style>html,body{writing-mode:vertical-lr;margin:0}#host{writing-mode:horizontal-tb}#inner{width:30px;height:20px}</style><div id=host><div id=inner></div></div>`, Options{Width: 200, Height: 100})
	host, err := v.BoundingClientRect(id("host"))
	if err != nil {
		t.Fatal(err)
	}
	inner, err := v.BoundingClientRect(id("inner"))
	if err != nil {
		t.Fatal(err)
	}
	if host.W != 30 || host.H != 20 || inner.X != host.X || inner.Y != host.Y {
		t.Errorf("host=%+v inner=%+v, want 30x20 and aligned block start", host, inner)
	}
}

func TestOrthogonalBlockUsesDefiniteHeight(t *testing.T) {
	v, id := view(t, `<style>html,body{margin:0}#parent{height:80px}#child{writing-mode:vertical-rl}#inner{width:20px;height:30px}</style><div id=parent><div id=child><div id=inner></div></div></div>`, Options{Width: 200, Height: 100})
	r, err := v.BoundingClientRect(id("child"))
	if err != nil {
		t.Fatal(err)
	}
	if r.W != 20 || r.H != 80 {
		t.Errorf("child=%+v, want 20x80", r)
	}
}

func TestOrthogonalBlockMarginsDoNotCollapseThrough(t *testing.T) {
	v, id := view(t, `<style>html,body{margin:0}#before{height:10px;margin-bottom:7px}#child{writing-mode:vertical-lr;margin-top:11px}#inner{width:20px;height:30px;margin-top:13px}</style><div id=before></div><div id=child><div id=inner></div></div>`, Options{Width: 200, Height: 100})
	before, _ := v.BoundingClientRect(id("before"))
	child, _ := v.BoundingClientRect(id("child"))
	inner, _ := v.BoundingClientRect(id("inner"))
	if child.Y-before.Bottom() != 11 || inner.Y-child.Y != 13 {
		t.Errorf("before=%+v child=%+v inner=%+v", before, child, inner)
	}
}

func TestOrthogonalAtomicAndItems(t *testing.T) {
	for _, tc := range []struct{ name, parent, child string }{
		{"inline-block", "", "display:inline-block"},
		{"float", "", "float:left"},
		{"flex item", "display:flex", ""},
		{"grid item", "display:grid;grid-template-columns:100px", ""},
		{"positioned", "position:relative", "position:absolute;left:0;top:0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, id := view(t, `<style>html,body{margin:0}#parent{`+tc.parent+`}#child{writing-mode:vertical-rl;`+tc.child+`}#inner{width:20px;height:30px}</style><div id=parent><div id=child><div id=inner></div></div></div>`, Options{Width: 200, Height: 100})
			r, err := v.BoundingClientRect(id("child"))
			if err != nil {
				t.Fatal(err)
			}
			wantW := 20.0
			if tc.name == "grid item" {
				wantW = 100
			}
			if r.W != wantW || r.H != 30 {
				t.Errorf("child=%+v, want %gx30", r, wantW)
			}
		})
	}
}

func TestOrthogonalIntrinsicBlockSize(t *testing.T) {
	for _, width := range []string{"min-content", "max-content"} {
		t.Run(width, func(t *testing.T) {
			v, id := view(t, `<style>html,body{margin:0}#parent{width:`+width+`}#child{writing-mode:vertical-rl}#inner{width:20px;height:30px}</style><div id=parent><div id=child><div id=inner></div></div>`, Options{Width: 200, Height: 100})
			r, err := v.BoundingClientRect(id("parent"))
			if err != nil {
				t.Fatal(err)
			}
			if r.W != 20 {
				t.Errorf("parent=%+v, want width 20", r)
			}
		})
	}
}

func TestOrthogonalTextIntrinsicBlockSize(t *testing.T) {
	for _, width := range []string{"min-content", "max-content"} {
		t.Run(width, func(t *testing.T) {
			v, id := view(t, `<style>html,body{margin:0;font:10px/1 sans-serif}#parent{width:`+width+`}#child{writing-mode:vertical-rl}</style><div id=parent><div id=child>AB</div></div>`, Options{Width: 200, Height: 100, Measurer: fixed{}})
			r, err := v.BoundingClientRect(id("parent"))
			if err != nil {
				t.Fatal(err)
			}
			if r.W != 10 {
				t.Errorf("parent=%+v, want width 10", r)
			}
		})
	}
}

func TestVerticalGridFloatAutoWidth(t *testing.T) {
	v, id := view(t, `<style>html,body{margin:0}#host{writing-mode:vertical-lr}#grid{display:grid;float:left;grid-template-columns:minmax(50px,100px);grid-template-rows:minmax(50px,100px)}</style><div id=host><div id=grid></div></div>`, Options{Width: 200, Height: 100})
	r, err := v.BoundingClientRect(id("grid"))
	if err != nil {
		t.Fatal(err)
	}
	if r.W != 100 || r.H != 100 {
		t.Errorf("grid=%+v, want 100x100", r)
	}
}

// Boxes out of the flow, floats and inline blocks shrink to their contents
// along the vertical inline axis.
func TestVerticalShrinkToFit(t *testing.T) {
	for _, parent := range []string{"horizontal-tb", "vertical-lr", "vertical-rl"} {
		for _, tc := range []struct {
			style, text string
			want        Rect
		}{
			{"position:absolute;top:10px;left:20px", "AAAA", Rect{20, 10, 10, 20}},
			{"position:absolute;top:10px;left:20px;padding:1px", "", Rect{20, 10, 2, 2}},
			{"position:absolute;bottom:10px;left:20px", "AAAA", Rect{20, 70, 10, 20}},
			{"position:absolute;top:80px;left:20px", "AAAA AAAA", Rect{20, 80, 20, 20}},
			{"position:absolute;top:10px;bottom:10px;left:20px", "AAAA", Rect{20, 10, 10, 80}},
			{"position:absolute;top:10px;left:20px;right:30px", "AAAA", Rect{20, 10, 150, 20}},
			{"float:left", "AAAA", Rect{-1, -1, 10, 20}},
			{"display:inline-block", "AAAA", Rect{-1, -1, 10, 20}},
		} {
			v, id := view(t, `<style>html,body{margin:0;font:10px/1 sans-serif}#p{position:relative;width:200px;height:100px;writing-mode:`+parent+`}#c{writing-mode:vertical-lr;`+tc.style+`}</style><div id=p><div id=c>`+tc.text+`</div></div>`, Options{Width: 800, Height: 600, Measurer: fixed{}})
			r, err := v.BoundingClientRect(id("c"))
			if err != nil {
				t.Fatal(err)
			}
			if tc.want.X < 0 {
				r.X, r.Y = -1, -1
			}
			if r != tc.want {
				t.Errorf("%s in %s: %+v, want %+v", tc.style, parent, r, tc.want)
			}
		}
	}
}
