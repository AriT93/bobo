package layout

import "testing"

func TestMovedLightSlotRecomputesStyle(t *testing.T) {
	v, id := view(t, `<style>slot{display:grid}</style><div id=host><slot id=moved>x</slot></div>`, Options{Width: 200, Height: 100, Measurer: fixed{}})
	host, moved := id("host"), id("moved")
	root, err := host.AttachShadow("open")
	if err != nil {
		t.Fatal(err)
	}
	slot, err := v.Document().CreateElement("slot")
	if err != nil {
		t.Fatal(err)
	}
	if err := root.AppendChild(slot); err != nil {
		t.Fatal(err)
	}
	if err := slot.AppendChild(moved); err != nil {
		t.Fatal(err)
	}
	if _, err := v.ClientRects(moved); err != nil {
		t.Fatal(err)
	}
	dest, err := v.Document().CreateElement("tr")
	if err != nil {
		t.Fatal(err)
	}
	if err := host.AppendChild(dest); err != nil {
		t.Fatal(err)
	}
	if err := dest.AppendChild(moved); err != nil {
		t.Fatal(err)
	}
	got, err := v.ResolvedValue(moved, "", "display")
	if err != nil {
		t.Fatal(err)
	}
	if got != "grid" {
		t.Fatalf("moved slot display = %q, want grid", got)
	}
}
