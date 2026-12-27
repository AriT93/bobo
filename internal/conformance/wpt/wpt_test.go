package wpt

import (
	"testing"

	"github.com/AriT93/bobo/internal/conformance"
)

func TestRun(t *testing.T) {
	reports, err := Run("testdata", conformance.Filter{}, "")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][2]int{
		"wpt-tree-construction/x-net-html":  {3, 4},
		"wpt-tree-construction/engine-html": {3, 4},
		"wpt-url-parse/whatwg":              {2, 3},
		"wpt-url-setters/whatwg":            {1, 1},
		"wpt-url-toascii/whatwg":            {2, 2},
	}
	if len(reports) != len(want) {
		t.Fatalf("got %d reports", len(reports))
	}
	for _, r := range reports {
		if got := [2]int{r.Passed(), len(r.Cases)}; got != want[r.Suite] {
			t.Errorf("%s: %v, want %v: %+v", r.Suite, got, want[r.Suite], r.Cases)
		}
	}
}

func TestRunOneAdapter(t *testing.T) {
	reports, err := Run("testdata", conformance.Filter{}, "whatwg")
	if err != nil || len(reports) != 3 {
		t.Fatalf("got %d reports, %v", len(reports), err)
	}
	if _, err := Run("testdata", conformance.Filter{}, "nope"); err == nil {
		t.Error("unknown adapter accepted")
	}
}
