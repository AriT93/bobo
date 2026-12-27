package selector

import "testing"

func TestDependencies(t *testing.T) {
	for _, test := range []struct {
		src         string
		a, position Reach
	}{
		{".a", ReachSelf, 0},
		{".a .x", ReachBelow, 0},
		{".a > .x + .y", ReachBelow | ReachSiblings, ReachSelf},
		{".x.a ~ .y", ReachSiblings, ReachSelf},
		{".y :is(.a .x) b", ReachBelow, 0},
		{".y:not(.a)", ReachSelf, 0},
		{".y:has(.a)", ReachAll, 0},
		{".a:first-child i", ReachBelow, ReachBelow},
		{"b:nth-child(2 of .a)", ReachSelf | ReachSiblings, ReachSelf},
		{".a::before", ReachSelf, 0},
		{"::slotted(.a)", ReachSelf, 0},
		{":host(.a) b", ReachBelow, 0},
		{":host-context(.a)", ReachBelow | ReachSelf, 0},
	} {
		l, err := Parse(test.src)
		if err != nil {
			t.Fatal(test.src, err)
		}
		var d Dependencies
		d.Add(l, ReachSelf)
		if d.Classes["a"] != test.a || d.Position != test.position {
			t.Errorf("%s: .a reaches %b, position %b, want %b and %b", test.src, d.Classes["a"], d.Position, test.a, test.position)
		}
	}
}
