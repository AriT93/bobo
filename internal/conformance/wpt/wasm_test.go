package wpt

import (
	"slices"
	"testing"

	"github.com/AriT93/bobo/internal/conformance"
)

func TestWebAssembly(t *testing.T) {
	r, err := WebAssembly("testdata", conformance.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range r.Cases {
		got = append(got, map[bool]string{true: "+ ", false: "- "}[c.Pass]+c.ID)
	}
	const a, b = "wasm/jsapi/a.any.js", "wasm/jsapi/b.any.js"
	want := []string{"+ " + a, "+ " + a + ": same", "+ " + a + ": same (2)", "- " + a + ": fails", "+ " + a + ": compiles",
		"+ " + a + ": rejects", "- " + a + ": hangs", "- " + a + ": waits for the one before", "- " + b, "+ " + b + ": before"}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}
