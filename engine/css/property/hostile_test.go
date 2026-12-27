package property_test

import (
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/css/property"
	"github.com/AriT93/bobo/engine/css/syntax"
)

// Long and ambiguous values must be rejected or read quickly.
func TestHostileValues(t *testing.T) {
	for name, value := range map[string]string{
		"content":       strings.Repeat(`"a" `, 5000) + "/",
		"transform":     strings.Repeat("scale(1) ", 3000) + "x",
		"font-family":   strings.Repeat("a ", 5000) + ",",
		"box-shadow":    strings.Repeat("1px 1px, ", 3000) + "nope",
		"width":         strings.Repeat("calc(", 400) + "1px" + strings.Repeat(")", 400),
		"height":        "calc(" + strings.Repeat("1px + ", 20000) + "1px)",
		"background":    strings.Repeat("url(a) ", 4000),
		"grid-template": strings.Repeat(`[a] "b" 1px `, 2000) + "!",
		"color":         strings.Repeat("color-mix(red, ", 300) + "red" + strings.Repeat(")", 300),
		"cursor":        strings.Repeat("url(a) 1 1, ", 3000),
	} {
		// A busy machine can slow any run, so the best of several counts.
		var d time.Duration
		for range 5 {
			start := time.Now()
			property.Lookup(name).Parse(syntax.ParseValues(value), property.Options{})
			if d = time.Since(start); d <= 2*time.Second {
				break
			}
		}
		if d > 2*time.Second {
			t.Errorf("%s took %s", name, d)
		}
		t.Log(name, d)
	}
}
