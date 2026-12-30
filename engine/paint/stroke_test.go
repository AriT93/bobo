package paint

import (
	"context"
	"errors"
	"image/color"
	"math"
	"testing"
)

func strokeSurface(t *testing.T, path *Path, style StrokeStyle) *Surface {
	t.Helper()
	outline, err := Stroke(context.Background(), path, style, Identity, 0)
	if err != nil {
		t.Fatal(err)
	}
	surface, err := NewSurface(32, 32, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if err := surface.Fill(context.Background(), outline, color.NRGBA{R: 255, A: 255}, NonZero, Identity); err != nil {
		t.Fatal(err)
	}
	return surface
}

func pixelAlpha(surface *Surface, x, y int) byte {
	return surface.Pixels()[(y*surface.Width()+x)*4+3]
}

func TestStrokeButtRectangle(t *testing.T) {
	line := NewPath(2)
	_ = line.MoveTo(4, 12)
	_ = line.LineTo(20, 12)
	surface := strokeSurface(t, line, StrokeStyle{Width: 6})
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			want := byte(0)
			if x >= 4 && x < 20 && y >= 9 && y < 15 {
				want = 255
			}
			if got := pixelAlpha(surface, x, y); math.Abs(float64(got)-float64(want)) > 2 {
				t.Fatalf("pixel (%d,%d): got %d, want %d", x, y, got, want)
			}
		}
	}
}

func TestStrokeRoundCap(t *testing.T) {
	line := NewPath(2)
	_ = line.MoveTo(8, 16)
	_ = line.LineTo(24, 16)
	surface := strokeSurface(t, line, StrokeStyle{Width: 8, Cap: RoundCap})
	for y := 0; y < 32; y++ {
		for x := 0; x < 8; x++ {
			coverage := 0.0
			for subrow := 0; subrow < 16; subrow++ {
				dy := float64(y) + (float64(subrow)+0.5)/16 - 16
				if math.Abs(dy) >= 4 {
					continue
				}
				left := 8 - math.Sqrt(16-dy*dy)
				coverage += math.Max(0, math.Min(float64(x+1), 8)-math.Max(float64(x), left)) / 16
			}
			want := byte(math.Round(coverage * 255))
			if got := pixelAlpha(surface, x, y); math.Abs(float64(got)-float64(want)) > 2 {
				t.Fatalf("pixel (%d,%d): got %d, want %d", x, y, got, want)
			}
		}
	}
}

func TestStrokeMiterRect(t *testing.T) {
	rect := NewPath(4)
	_ = rect.MoveTo(8, 8)
	_ = rect.LineTo(24, 8)
	_ = rect.LineTo(24, 24)
	_ = rect.LineTo(8, 24)
	_ = rect.Close()
	surface := strokeSurface(t, rect, StrokeStyle{Width: 4, Join: MiterJoin, MiterLimit: 4})
	reference := NewPath(8)
	_ = reference.MoveTo(6, 6)
	_ = reference.LineTo(26, 6)
	_ = reference.LineTo(26, 26)
	_ = reference.LineTo(6, 26)
	_ = reference.Close()
	_ = reference.MoveTo(10, 10)
	_ = reference.LineTo(10, 22)
	_ = reference.LineTo(22, 22)
	_ = reference.LineTo(22, 10)
	_ = reference.Close()
	expected, _ := NewSurface(32, 32, Limits{})
	if err := expected.Fill(context.Background(), reference, color.NRGBA{A: 255}, NonZero, Identity); err != nil {
		t.Fatal(err)
	}
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			if got, want := pixelAlpha(surface, x, y), pixelAlpha(expected, x, y); math.Abs(float64(got)-float64(want)) > 2 {
				t.Fatalf("pixel (%d,%d): got %d, want %d", x, y, got, want)
			}
		}
	}
}

func TestStrokeDashLimit(t *testing.T) {
	line := NewPath(2)
	_ = line.MoveTo(0, 0)
	_ = line.LineTo(100000, 0)
	_, err := Stroke(context.Background(), line, StrokeStyle{Width: 1, Dashes: []float64{0.001, 0.001}}, Identity, 64)
	if !errors.Is(err, ErrLimit) {
		t.Fatalf("got %v, want ErrLimit", err)
	}
}

func TestClosedDashAcrossStart(t *testing.T) {
	rect := NewPath(4)
	_ = rect.MoveTo(8, 8)
	_ = rect.LineTo(20, 8)
	_ = rect.LineTo(20, 20)
	_ = rect.LineTo(8, 20)
	_ = rect.Close()
	solid := strokeSurface(t, rect, StrokeStyle{Width: 4, Join: MiterJoin, MiterLimit: 4})
	dashed := strokeSurface(t, rect, StrokeStyle{Width: 4, Join: MiterJoin, MiterLimit: 4, Dashes: []float64{100, 1}})
	for index, want := range solid.Pixels() {
		if got := dashed.Pixels()[index]; got != want {
			t.Fatalf("byte %d: got %d, want %d", index, got, want)
		}
	}
}

func FuzzStroke(f *testing.F) {
	f.Add(int16(3), int16(4), int16(18), int16(12), int16(20), int16(22), uint8(3), uint8(0))
	f.Fuzz(func(t *testing.T, x1, y1, x2, y2, x3, y3 int16, width, options uint8) {
		path := NewPath(3)
		a := point{float64(x1%24 + 4), float64(y1%24 + 4)}
		b := point{float64(x2%24 + 4), float64(y2%24 + 4)}
		c := point{float64(x3%24 + 4), float64(y3%24 + 4)}
		_ = path.MoveTo(a.x, a.y)
		_ = path.LineTo(b.x, b.y)
		_ = path.LineTo(c.x, c.y)
		w := float64(width%8 + 1)
		style := StrokeStyle{Width: w, Cap: LineCap(options % 3), Join: LineJoin(options / 3 % 3), MiterLimit: float64(options/9%4 + 1)}
		outline, err := Stroke(context.Background(), path, style, Identity, 1024)
		if err != nil {
			if !errors.Is(err, ErrLimit) {
				t.Fatal(err)
			}
			return
		}
		if outline.PointCount() > 1024 {
			t.Fatal("point limit exceeded")
		}
		for _, command := range outline.Commands() {
			for _, value := range command.Points {
				if math.IsNaN(value) || math.IsInf(value, 0) {
					t.Fatal("nonfinite point")
				}
			}
		}
		surface, err := NewSurface(32, 32, Limits{})
		if err != nil {
			t.Fatal(err)
		}
		if err := surface.Fill(context.Background(), outline, color.NRGBA{A: 255}, NonZero, Identity); err != nil {
			t.Fatal(err)
		}
		for y := 0; y < 32; y++ {
			for x := 0; x < 32; x++ {
				p := point{float64(x) + 0.5, float64(y) + 0.5}
				bound := w / 2 * math.Max(math.Sqrt2, style.MiterLimit)
				if math.Min(deviation(p, a, b), deviation(p, b, c))-math.Sqrt2/2 > bound && pixelAlpha(surface, x, y) != 0 {
					t.Fatalf("distant pixel (%d,%d) filled", x, y)
				}
			}
		}
	})
}

// strokePath returns the path through the points.
func strokePath(t *testing.T, closed bool, xy ...float64) *Path {
	t.Helper()
	path := NewPath(100)
	err := path.MoveTo(xy[0], xy[1])
	for i := 2; err == nil && i < len(xy); i += 2 {
		err = path.LineTo(xy[i], xy[i+1])
	}
	if err == nil && closed {
		err = path.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestStrokeCorners(t *testing.T) {
	triangle := []float64{20, 20, 80, 20, 50, 80}
	for _, c := range []struct {
		name   string
		path   *Path
		style  StrokeStyle
		x, y   int
		filled bool
	}{
		{"a closed path that names its start again has a corner there", strokePath(t, true, append(triangle, 20, 20)...), StrokeStyle{Width: 12}, 14, 15, true},
		{"the same without the last point", strokePath(t, true, triangle...), StrokeStyle{Width: 12}, 14, 15, true},
		{"a turn back has no miter", strokePath(t, false, 20, 50, 80, 50, 50, 50), StrokeStyle{Width: 14}, 82, 50, false},
		{"a turn back has a round join", strokePath(t, false, 20, 50, 80, 50, 50, 50), StrokeStyle{Width: 14, Join: RoundJoin}, 82, 50, true},
		{"a dash of length zero is a dot", strokePath(t, false, 10, 50, 95, 50), StrokeStyle{Width: 10, Cap: RoundCap, Dashes: []float64{0, 16}}, 10, 50, true},
		{"the next dot", strokePath(t, false, 10, 50, 95, 50), StrokeStyle{Width: 10, Cap: RoundCap, Dashes: []float64{0, 16}}, 26, 50, true},
		{"between the dots", strokePath(t, false, 10, 50, 95, 50), StrokeStyle{Width: 10, Cap: RoundCap, Dashes: []float64{0, 16}}, 18, 50, false},
		{"a dot of a closed path", strokePath(t, true, triangle...), StrokeStyle{Width: 10, Cap: RoundCap, Dashes: []float64{0, 1000}}, 20, 20, true},
		{"a square dot follows the line", strokePath(t, false, 50, 50, 90, 90), StrokeStyle{Width: 20, Cap: SquareCap, Dashes: []float64{0, 500}}, 50, 38, true},
	} {
		surface, err := NewSurface(100, 100, Limits{})
		if err != nil {
			t.Fatal(err)
		}
		outline, err := Stroke(context.Background(), c.path, c.style, Identity, 0)
		if err == nil {
			err = surface.Fill(context.Background(), outline, color.NRGBA{A: 255}, NonZero, Identity)
		}
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got := surface.Pixels()[(c.y*100+c.x)*4+3]; (got > 128) != c.filled {
			t.Errorf("%s: alpha %d at %d,%d", c.name, got, c.x, c.y)
		}
	}
}

// Round joins of a large curve stay far below the default limit.
func TestStrokeRoundCurveSize(t *testing.T) {
	path := NewPath(10)
	if err := path.MoveTo(100, 500); err != nil {
		t.Fatal(err)
	}
	if err := path.CubicTo(100, 0, 900, 1000, 900, 500); err != nil {
		t.Fatal(err)
	}
	outline, err := Stroke(context.Background(), path, StrokeStyle{Width: 60, Join: RoundJoin, Cap: RoundCap}, Identity, 0)
	if err != nil {
		t.Fatal(err)
	}
	if n := outline.PointCount(); n > 4000 {
		t.Errorf("%d points", n)
	}
}
