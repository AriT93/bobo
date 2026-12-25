package images

import (
	"bytes"
	"encoding/xml"
	"math"
	"strconv"
	"strings"
)

// SVGSize derives a bounded viewport in CSS pixels from the root element.
func SVGSize(data []byte) (int, int, bool) {
	if len(data) > MaxBytes || !bytes.Contains(data, []byte("svg")) {
		return 0, 0, false
	}
	d := xml.NewDecoder(bytes.NewReader(data))
	for {
		token, err := d.Token()
		if err != nil {
			return 0, 0, false
		}
		root, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		if root.Name.Local != "svg" {
			return 0, 0, false
		}
		var w, h, vw, vh float64
		for _, a := range root.Attr {
			switch a.Name.Local {
			case "width":
				w = length(a.Value)
			case "height":
				h = length(a.Value)
			case "viewBox":
				fields := strings.Fields(strings.ReplaceAll(a.Value, ",", " "))
				if len(fields) == 4 {
					vw = length(fields[2])
					vh = length(fields[3])
				}
			}
		}
		if vw > 0 && vh > 0 {
			switch {
			case w == 0 && h == 0:
				w, h = vw, vh
			case w == 0:
				w = h * vw / vh
			case h == 0:
				h = w * vh / vw
			}
		}
		if w == 0 {
			w = 1024
		}
		if h == 0 {
			h = 1024
		}
		scale := min(1, 4096/max(w, h), math.Sqrt(MaxPixels/(w*h)))
		return max(1, int(w*scale)), max(1, int(h*scale)), true
	}
}

func length(s string) float64 {
	n, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(s), "px"), 64)
	if err != nil || n <= 0 || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0
	}
	return n
}
