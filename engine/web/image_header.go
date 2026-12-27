package web

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"strconv"
	"strings"
)

const maxImageBytes = 4 << 20

// Read configurations only. In particular, never allocate from a dimension
// or a chunk length in the file.
func imageHeader(b []byte, mime string) (int, int) {
	if len(b) > maxImageBytes {
		return 0, 0
	}
	var w, h int
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		if !bytes.HasSuffix(b, []byte("IEND\xaeB\x60\x82")) {
			return 0, 0
		}
		c, err := png.DecodeConfig(bytes.NewReader(b))
		if err == nil {
			w, h = c.Width, c.Height
		}
	case bytes.HasPrefix(b, []byte("\xff\xd8")):
		if !bytes.Contains(b, []byte("\xff\xd9")) {
			return 0, 0
		}
		c, err := jpeg.DecodeConfig(bytes.NewReader(b))
		if err == nil {
			w, h = c.Width, c.Height
		}
	case bytes.HasPrefix(b, []byte("GIF")):
		if b[len(b)-1] != 0x3b {
			return 0, 0
		}
		c, err := gif.DecodeConfig(bytes.NewReader(b))
		if err == nil {
			w, h = c.Width, c.Height
		}
	case bytes.HasPrefix(b, []byte("BM")):
		w, h = bitmapHeader(b)
	case bytes.HasPrefix(b, []byte("RIFF")):
		w, h = webpHeader(b)
	case bytes.HasPrefix(b, []byte{0, 0, 1, 0}):
		w, h = iconHeader(b)
	case strings.EqualFold(strings.TrimSpace(strings.SplitN(mime, ";", 2)[0]), "image/svg+xml"):
		w, h = svgHeader(b)
	}
	if w <= 0 || h <= 0 || w > 65535 || h > 65535 || int64(w)*int64(h) > 100000000 {
		return 0, 0
	}
	return w, h
}

func bitmapHeader(b []byte) (int, int) {
	if len(b) < 26 {
		return 0, 0
	}
	le := binary.LittleEndian
	size, offset, header := le.Uint32(b[2:]), le.Uint32(b[10:]), le.Uint32(b[14:])
	if size > uint32(len(b)) || offset >= size || offset < 14 || header > offset-14 {
		return 0, 0
	}
	if header == 12 {
		if le.Uint16(b[22:]) != 1 {
			return 0, 0
		}
		return int(le.Uint16(b[18:])), int(le.Uint16(b[20:]))
	}
	if header < 40 || len(b) < 54 || le.Uint16(b[26:]) != 1 {
		return 0, 0
	}
	h := int(int32(le.Uint32(b[22:])))
	return int(int32(le.Uint32(b[18:]))), max(h, -h)
}

func iconHeader(b []byte) (int, int) {
	if len(b) < 22 {
		return 0, 0
	}
	le := binary.LittleEndian
	count := int(le.Uint16(b[4:]))
	if count == 0 || 6+16*count > len(b) {
		return 0, 0
	}
	var w, h int
	budget := len(b)
	for i := range count {
		entry := b[6+i*16:]
		size, offset := le.Uint32(entry[8:]), le.Uint32(entry[12:])
		if offset < uint32(6+16*count) || offset > uint32(len(b)) || size > uint32(len(b))-offset || size < 40 {
			continue
		}
		x, y := int(entry[0]), int(entry[1])
		if x == 0 {
			x = 256
		}
		if y == 0 {
			y = 256
		}
		data := b[offset : offset+size]
		if bytes.HasPrefix(data, []byte("\x89PNG")) {
			budget -= len(data)
			if budget < 0 {
				return 0, 0
			}
			pw, ph := imageHeader(data, "")
			if pw != x || ph != y {
				continue
			}
		} else if le.Uint32(data) < 40 || le.Uint32(data) > size || le.Uint32(data[4:]) != uint32(x) || le.Uint32(data[8:]) != uint32(y*2) || le.Uint16(data[12:]) != 1 {
			continue
		}
		if x*y > w*h {
			w, h = x, y
		}
	}
	return w, h
}

func webpHeader(b []byte) (int, int) {
	le := binary.LittleEndian
	if len(b) < 25 || string(b[8:12]) != "WEBP" || le.Uint32(b[4:]) != uint32(len(b)-8) {
		return 0, 0
	}
	size := le.Uint32(b[16:])
	if size > uint32(len(b)-20) {
		return 0, 0
	}
	switch string(b[12:16]) {
	case "VP8 ":
		if size >= 10 && b[20]&1 == 0 && bytes.Equal(b[23:26], []byte{157, 1, 42}) {
			return int(le.Uint16(b[26:]) & 16383), int(le.Uint16(b[28:]) & 16383)
		}
	case "VP8L":
		if size >= 5 && b[20] == 47 {
			bits := le.Uint32(b[21:])
			return int(bits&16383) + 1, int(bits>>14&16383) + 1
		}
	case "VP8X":
		if size == 10 && len(b) > 38 {
			return int(le.Uint32(b[24:])&0xffffff) + 1, int(le.Uint32(b[26:])>>8) + 1
		}
	}
	return 0, 0
}

func svgHeader(b []byte) (int, int) {
	d := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))))
	var w, h, vw, vh float64
	depth := 0
	root := false
	for {
		t, err := d.Token()
		if err != nil {
			if err != io.EOF || !root || depth != 0 {
				return 0, 0
			}
			break
		}
		switch t := t.(type) {
		case xml.Directive:
			return 0, 0
		case xml.StartElement:
			depth++
			if depth > 64 || len(t.Attr) > 256 {
				return 0, 0
			}
			if depth != 1 {
				continue
			}
			if root || t.Name.Local != "svg" || t.Name.Space != "" && t.Name.Space != "http://www.w3.org/2000/svg" {
				return 0, 0
			}
			root = true
			for _, a := range t.Attr {
				if a.Name.Space != "" {
					continue
				}
				switch a.Name.Local {
				case "width":
					w = svgLength(a.Value)
				case "height":
					h = svgLength(a.Value)
				case "viewBox":
					fields := strings.Fields(strings.ReplaceAll(a.Value, ",", " "))
					if len(fields) == 4 {
						vw = svgLength(fields[2])
						vh = svgLength(fields[3])
					}
				}
			}
		case xml.EndElement:
			depth--
		case xml.CharData:
			if depth == 0 && len(bytes.TrimSpace(t)) != 0 {
				return 0, 0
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
		w = 300
	}
	if h == 0 {
		h = 150
	}
	return int(math.Round(w)), int(math.Round(h))
}

func svgLength(s string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(s), "px"), 64)
	if err != nil || v <= 0 || math.IsInf(v, 0) || math.IsNaN(v) {
		return 0
	}
	return v
}
