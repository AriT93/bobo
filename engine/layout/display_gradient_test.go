package layout

import (
	"fmt"
	"strings"
	"testing"
)

// The positions and colors of the stops after the fix-up, in percent of the
// gradient line of 100px.
func TestGradientStops(t *testing.T) {
	for css, want := range map[string]string{
		"red, blue":                              "0 r, 100 b",
		"red 50%, lime, blue 20%":                "-50 r, 50 r, 50 g, 50 b",
		"red, lime, 60%, blue":                   "0 r, 30 g, 100 b~43",
		"red 20%, 10%, blue":                     "20 r, 20 b, 100 b",
		"red, 100%, blue":                        "0 r, 100 r, 100 b",
		"red 50%, blue 50%":                      "-50 r, 50 r, 50 b",
		"red -10px, blue 110px":                  "-10 r, 110 b",
		"red 0 30px, blue calc(10% + 25px) 100%": "0 r, 30 r, 35 b, 100 b",
	} {
		got := displayItems(t, `<style>div{width:100px;height:10px;background:linear-gradient(to right,`+css+`)}</style><div></div>`, DisplayImage)
		if len(got) != 1 || got[0].Gradient == nil {
			t.Errorf("%s: %+v", css, got)
			continue
		}
		g := got[0].Gradient
		var parts []string
		for i, st := range g.Stops {
			c := map[bool]string{true: "r"}[st.Color.R > 0] + map[bool]string{true: "g"}[st.Color.G > 0] + map[bool]string{true: "b"}[st.Color.B > 0]
			s := fmt.Sprintf("%.0f %s", (g.StopStart+st.Offset*(g.StopEnd-g.StopStart))*100, c)
			if g.Hints[i] > 0 {
				s += fmt.Sprintf("~%.0f", g.Hints[i]*100)
			}
			parts = append(parts, s)
		}
		if s := strings.Join(parts, ", "); s != want {
			t.Errorf("%s: %s, want %s", css, s, want)
		}
	}
}
