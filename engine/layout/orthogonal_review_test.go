package layout

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestOrthogonalGridTrackHeight(t *testing.T) {
	v, id := view(t, `<style>html,body{margin:0}.grid{display:grid;width:100px;height:50px;font:50px/1 sans-serif}.item{writing-mode:vertical-lr}</style><div class=grid><div id=item class=item>XX X</div></div>`, Options{Width: 800, Height: 600, Measurer: fixed{}})
	r, err := v.BoundingClientRect(id("item"))
	if err != nil {
		t.Fatal(err)
	}
	if r.W != 100 || r.H != 50 {
		t.Errorf("grid item=%+v, want 100x50", r)
	}
}

func TestVerticalFloatedGridAfterOtherGrids(t *testing.T) {
	const grid = `<div class=grid></div>`
	v, id := view(t, `<style>html,body{margin:0}.grid{display:grid;float:left;grid-template-columns:minmax(50px,100px);grid-template-rows:minmax(50px,100px)}</style>`+strings.Repeat(grid, 5)+`<div style="writing-mode:vertical-lr"><div id=target class=grid></div>`+strings.Repeat(grid, 4)+`</div>`, Options{Width: 800, Height: 600})
	r, err := v.BoundingClientRect(id("target"))
	if err != nil {
		t.Fatal(err)
	}
	if r.W != 100 {
		t.Errorf("floated grid=%+v, want width 100", r)
	}
}

func TestOrthogonalStretchUsesContainingBlock(t *testing.T) {
	v, id := view(t, `<style>html,body{margin:0}#parent{writing-mode:vertical-rl;width:50px;height:50px;border-top:5px solid;position:relative}#child{writing-mode:horizontal-tb;width:stretch;height:20px;margin:1px 3px 5px 7px}</style><div id=parent><div id=child>2</div></div>`, Options{Width: 800, Height: 600})
	r, err := v.BoundingClientRect(id("child"))
	if err != nil {
		t.Fatal(err)
	}
	if r.W > 50 {
		t.Errorf("stretch width=%g exceeds 50px containing block", r.W)
	}
}

func TestOrthogonalHorizontalChildUsesItsHeight(t *testing.T) {
	v, id := view(t, `<style>html,body{margin:0}#outer{writing-mode:vertical-lr}#inner{writing-mode:horizontal-tb;width:30px;height:40px}</style><div id=outer><div id=inner></div></div>`, Options{Width: 200, Height: 100})
	r, err := v.BoundingClientRect(id("outer"))
	if err != nil {
		t.Fatal(err)
	}
	if r.H != 40 {
		t.Errorf("outer inline height=%g, want child's 40px physical height", r.H)
	}
}

func TestOrthogonalHorizontalTextUsesLaidOutHeight(t *testing.T) {
	v, id := view(t, `<style>html,body{margin:0;font:10px/1 sans-serif}#outer{writing-mode:vertical-lr}#inner{writing-mode:horizontal-tb;width:50px}</style><div id=outer><div id=inner>AAAAAAAAAA</div></div>`, Options{Width: 200, Height: 100, Measurer: fixed{}})
	r, err := v.BoundingClientRect(id("outer"))
	if err != nil {
		t.Fatal(err)
	}
	if r.H != 10 {
		t.Errorf("outer inline height=%g, want laid out line height 10", r.H)
	}
}

func TestOrthogonalChildMaxHeight(t *testing.T) {
	v, id := view(t, `<style>html,body{margin:0;font:10px/1 sans-serif}#outer{writing-mode:vertical-lr}#inner{max-height:20px}</style><div id=outer><div id=inner>AAAAAAAAAAAAAAAAAAAA</div></div>`, Options{Width: 200, Height: 100, Measurer: fixed{}})
	r, err := v.BoundingClientRect(id("outer"))
	if err != nil {
		t.Fatal(err)
	}
	if r.H != 20 {
		t.Errorf("outer inline height=%g, want max-height 20", r.H)
	}
}

func TestOrthogonalChildPercentageHeight(t *testing.T) {
	v, id := view(t, `<style>html,body{margin:0}#outer{writing-mode:vertical-lr;height:80px}#inner{height:50%;width:10px}</style><div id=outer><div id=inner></div></div>`, Options{Width: 200, Height: 100})
	r, err := v.BoundingClientRect(id("inner"))
	if err != nil {
		t.Fatal(err)
	}
	if r.H != 40 {
		t.Errorf("percentage child height=%g, want 40", r.H)
	}
}

func TestOrthogonalFormattingRootIncludesFloat(t *testing.T) {
	v, id := view(t, `<style>html,body{margin:0}#outer{display:flow-root;writing-mode:vertical-lr}#inner{float:left;width:20px;height:30px}</style><div id=outer><div id=inner></div></div>`, Options{Width: 200, Height: 100})
	r, err := v.BoundingClientRect(id("outer"))
	if err != nil {
		t.Fatal(err)
	}
	if r.H != 30 {
		t.Errorf("formatting root inline height=%g, want float height 30", r.H)
	}
}

func TestOrthogonalDefiniteHeightInGrid(t *testing.T) {
	v, id := view(t, `<style>html,body{margin:0}#parent{display:grid;grid-template-columns:50px}#child{writing-mode:vertical-lr;height:40px}</style><div id=parent><div id=child>ABCD</div></div>`, Options{Width: 200, Height: 100, Measurer: fixed{}})
	r, err := v.BoundingClientRect(id("child"))
	if err != nil {
		t.Fatal(err)
	}
	if r.H != 40 {
		t.Errorf("definite height=%g, want 40", r.H)
	}
}

func TestOrthogonalAutoMeasurementIgnoresHeightConstraints(t *testing.T) {
	v, id := view(t, `<style>html,body{margin:0;font:10px/1 sans-serif}#child{writing-mode:vertical-lr;height:40px;max-height:20px}</style><div id=child>AAAAAAAAAAAAAAAAAAAA</div>`, Options{Width: 200, Height: 50, Measurer: fixed{}})
	if err := v.boxes(); err != nil {
		t.Fatal(err)
	}
	b := v.tree.boxes[id("child")]
	l := v.newLayouter()
	l.layout(b, input{200, none, none, none, true}, newFloats(), 0, 0, true)
	if b.h != 100 {
		t.Errorf("content-height probe=%g, want 100 despite CSS height bounds", b.h)
	}
}

func TestOrthogonalInlineConstraint(t *testing.T) {
	for _, tc := range []struct {
		name, parent string
		want         float64
	}{
		{"viewport", "", 50},
		{"max-height", "max-height:30px", 30},
		{"min-over-max", "min-height:40px;max-height:30px", 40},
		{"scrollport", "height:25px;overflow:auto", 25},
		{"min-content-floor", "", 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			content := strings.Repeat("A ", 20)
			if tc.name == "min-content-floor" {
				content = strings.Repeat("A", 20)
			}
			v, id := view(t, `<style>html,body{margin:0;font:10px/1 sans-serif}#parent{`+tc.parent+`}#child{writing-mode:vertical-lr}</style><div id=parent><div id=child>`+content+`</div></div>`, Options{Width: 200, Height: 50, Measurer: fixed{}})
			r, err := v.BoundingClientRect(id("child"))
			if err != nil {
				t.Fatal(err)
			}
			if r.H != tc.want {
				t.Errorf("inline height=%g, want %g", r.H, tc.want)
			}
		})
	}
}

func TestAlternatingOrthogonalDepth(t *testing.T) {
	for _, variant := range []string{"blocks", "inline-block", "flex"} {
		for _, depth := range []int{30, 60, 200} {
			t.Run(variant+"/"+strconv.Itoa(depth), func(t *testing.T) {
				var s strings.Builder
				s.WriteString(`<style>html,body{margin:0} .v{writing-mode:vertical-lr} .h{writing-mode:horizontal-tb} .ib{display:inline-block} .fx{display:flex}</style>`)
				for i := 0; i < depth; i++ {
					class := "v"
					if i%2 == 1 {
						class = "h"
					}
					if i > 0 && i%7 == 0 {
						if variant == "inline-block" {
							class += " ib"
						}
						if variant == "flex" {
							class += " fx"
						}
					}
					if i == 0 {
						s.WriteString(`<div id=outer class="` + class + `">`)
					} else {
						s.WriteString(`<div class="` + class + `">`)
					}
				}
				s.WriteString("text")
				for i := 0; i < depth; i++ {
					s.WriteString(`</div>`)
				}
				v, id := view(t, s.String(), Options{Width: 200, Height: 100})
				start := time.Now()
				if _, err := v.BoundingClientRect(id("outer")); err != nil {
					t.Fatal(err)
				}
				elapsed := time.Since(start)
				t.Logf("%s depth %d: %s", variant, depth, elapsed)
				if elapsed > 5*time.Second {
					t.Errorf("depth %d took %s", depth, elapsed)
				}
			})
		}
	}
}
