package property_test

import (
	"math"
	"testing"

	"github.com/AriT93/bobo/engine/css/property"
	"github.com/AriT93/bobo/engine/css/syntax"
)

func TestSRGB(t *testing.T) {
	for in, want := range map[string][3]float64{
		"oklch(0.62796 0.25768 29.234)": {255, 0, 0},
		"oklab(1 0 0)":                  {255, 255, 255},
		"lab(54.29 80.8 69.89)":         {255, 0, 0},
		"color(srgb 0 0.5 1)":           {0, 127.5, 255},
		"rebeccapurple":                 {102, 51, 153},
		"color(display-p3 0 0 0)":       {0, 0, 0},
	} {
		d, ok := property.Lookup("color").Parse(syntax.ParseValues(in), property.Options{})
		if !ok {
			t.Errorf("%s did not parse", in)
			continue
		}
		r, g, b, _ := d[0].Value[0].Color.SRGB()
		for i, got := range []float64{r, g, b} {
			if math.Abs(got-want[i]) > 1 {
				t.Errorf("%s = %.1f %.1f %.1f, want %v", in, r, g, b, want)
				break
			}
		}
	}
}
