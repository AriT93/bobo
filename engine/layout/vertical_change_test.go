package layout

import (
	"reflect"
	"testing"
)

func TestVerticalFloatChangeRecomputesCollapsedMargins(t *testing.T) {
	html := `<style>html{writing-mode:vertical-lr}` + changeSheet + `</style><div id=parent><table class=ee data-x=1>\t</table><div id=child class="y x l"><ul><button><div><p class="aa nn"><button class="z m"></button></p></div></button><li><span>one</span> </li></ul></div></div>`
	opts := Options{Width: 200, Height: 100, Measurer: fixed{}}
	v, id := view(t, html, opts)
	parent, child := id("parent"), id("child")
	if _, err := v.ClientRects(child); err != nil {
		t.Fatal(err)
	}
	parent.SetAttribute("class", "z")
	fresh := NewView(v.Document(), opts)
	for _, n := range []struct{ name, id string }{{"parent", "parent"}, {"child", "child"}} {
		el := id(n.id)
		got, err := v.ClientRects(el)
		if err != nil {
			t.Fatal(err)
		}
		want, err := fresh.ClientRects(el)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s rects = %v, want %v", n.name, got, want)
		}
	}
}
