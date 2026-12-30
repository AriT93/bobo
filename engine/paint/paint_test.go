package paint

import (
	"context"
	"errors"
	"image/color"
	"math"
	"strings"
	"testing"
)

func rectangle(t testing.TB, x0, y0, x1, y1 float64) *Path {
	t.Helper()
	p := NewPath(16)
	for _, err := range []error{p.MoveTo(x0, y0), p.LineTo(x1, y0), p.LineTo(x1, y1), p.LineTo(x0, y1), p.Close()} {
		if err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func surface(t testing.TB, w, h int) *Surface {
	t.Helper()
	s, err := NewSurface(w, h, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func pixel(s *Surface, x, y int) color.RGBA {
	i := (y*s.Width() + x) * 4
	p := s.Pixels()
	return color.RGBA{p[i], p[i+1], p[i+2], p[i+3]}
}

func alphaPicture(s *Surface) string {
	var b strings.Builder
	for y := 0; y < s.Height(); y++ {
		for x := 0; x < s.Width(); x++ {
			switch a := pixel(s, x, y).A; a {
			case 0:
				b.WriteByte('.')
			case 255:
				b.WriteByte('#')
			default:
				b.WriteByte('+')
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func TestCoverageAndSourceOver(t *testing.T) {
	s := surface(t, 3, 1)
	if err := s.Fill(context.Background(), rectangle(t, 0.5, 0, 1.5, 1), color.NRGBA{255, 0, 0, 128}, NonZero, Identity); err != nil {
		t.Fatal(err)
	}
	for _, x := range []int{0, 1} {
		if got := pixel(s, x, 0); got != (color.RGBA{64, 0, 0, 64}) {
			t.Fatalf("pixel %d = %v", x, got)
		}
	}
	if got := pixel(s, 2, 0); got != (color.RGBA{}) {
		t.Fatal(got)
	}
	if err := s.Fill(context.Background(), rectangle(t, 0, 0, 1, 1), color.NRGBA{0, 0, 255, 255}, NonZero, Identity); err != nil {
		t.Fatal(err)
	}
	if got := pixel(s, 0, 0); got != (color.RGBA{0, 0, 255, 255}) {
		t.Fatal(got)
	}
}

func TestStarRules(t *testing.T) {
	p := NewPath(16)
	// A pentagram has winding number two at its center.
	for i, n := range []int{0, 2, 4, 1, 3} {
		a := -math.Pi/2 + float64(n)*2*math.Pi/5
		x, y := 5+4*math.Cos(a), 5+4*math.Sin(a)
		var err error
		if i == 0 {
			err = p.MoveTo(x, y)
		} else {
			err = p.LineTo(x, y)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		rule FillRule
		want uint8
	}{{NonZero, 255}, {EvenOdd, 0}} {
		s := surface(t, 10, 10)
		if err := s.Fill(context.Background(), p, color.NRGBA{255, 0, 0, 255}, tc.rule, Identity); err != nil {
			t.Fatal(err)
		}
		if got := pixel(s, 5, 5).A; got != tc.want {
			t.Fatalf("rule %v center alpha = %d, want %d", tc.rule, got, tc.want)
		}
	}
}

func TestSharedEdgesAndTransform(t *testing.T) {
	s := surface(t, 4, 2)
	for _, x := range []float64{0, 2} {
		if err := s.Fill(context.Background(), rectangle(t, 0, 0, 2, 2), color.NRGBA{255, 40, 0, 255}, NonZero, Affine{A: 1, D: 1, E: x}); err != nil {
			t.Fatal(err)
		}
	}
	for y := 0; y < 2; y++ {
		for x := 0; x < 4; x++ {
			if got := pixel(s, x, y); got != (color.RGBA{255, 40, 0, 255}) {
				t.Fatalf("(%d,%d) = %v", x, y, got)
			}
		}
	}
}

func TestQuadraticAndCubic(t *testing.T) {
	p := NewPath(8)
	for _, err := range []error{
		p.MoveTo(0, 0), p.QuadTo(1, 0, 2, 0),
		p.CubicTo(2, 1, 2, 2, 2, 3), p.LineTo(0, 3), p.Close(),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	s := surface(t, 4, 4)
	if err := s.Fill(context.Background(), p, color.NRGBA{255, 255, 255, 255}, NonZero, Identity); err != nil {
		t.Fatal(err)
	}
	if got, want := alphaPicture(s), "##..\n##..\n##..\n....\n"; got != want {
		t.Fatalf("got:\n%s want:\n%s", got, want)
	}
}

func TestLongShallowCurveKeepsItsBulge(t *testing.T) {
	p := NewPath(8)
	for _, err := range []error{p.MoveTo(0, 5), p.QuadTo(500, 15, 1000, 5), p.LineTo(1000, 15), p.LineTo(0, 15), p.Close()} {
		if err != nil {
			t.Fatal(err)
		}
	}
	s := surface(t, 1000, 16)
	if err := s.Fill(context.Background(), p, color.NRGBA{A: 255}, NonZero, Identity); err != nil {
		t.Fatal(err)
	}
	if got := pixel(s, 500, 7).A; got != 0 {
		t.Fatalf("above curve: %d", got)
	}
	if got := pixel(s, 500, 12).A; got != 255 {
		t.Fatalf("below curve: %d", got)
	}
}

func TestFractionalClipCoverage(t *testing.T) {
	s := surface(t, 1, 1)
	if err := s.PushClipRect(context.Background(), 0, 0, 0.5, 1); err != nil {
		t.Fatal(err)
	}
	if err := s.Fill(context.Background(), rectangle(t, 0, 0, 1, 1), color.NRGBA{R: 255, A: 255}, NonZero, Identity); err != nil {
		t.Fatal(err)
	}
	if got := pixel(s, 0, 0); got != (color.RGBA{128, 0, 0, 128}) {
		t.Fatal(got)
	}
}

func TestClipStack(t *testing.T) {
	s := surface(t, 4, 4)
	if err := s.PushClipRect(context.Background(), 1, 1, 4, 4); err != nil {
		t.Fatal(err)
	}
	if err := s.PushClipPath(context.Background(), rectangle(t, 0, 0, 3, 3), NonZero, Identity); err != nil {
		t.Fatal(err)
	}
	if err := s.Fill(context.Background(), rectangle(t, 0, 0, 4, 4), color.NRGBA{0, 255, 0, 255}, NonZero, Identity); err != nil {
		t.Fatal(err)
	}
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			want := uint8(0)
			if x >= 1 && x < 3 && y >= 1 && y < 3 {
				want = 255
			}
			if got := pixel(s, x, y).A; got != want {
				t.Fatalf("(%d,%d) = %d, want %d", x, y, got, want)
			}
		}
	}
	if err := s.PopClip(); err != nil {
		t.Fatal(err)
	}
	if err := s.PopClip(); err != nil {
		t.Fatal(err)
	}
	if err := s.PopClip(); !errors.Is(err, ErrClipUnderflow) {
		t.Fatal(err)
	}
	if got, want := alphaPicture(s), "....\n.##.\n.##.\n....\n"; got != want {
		t.Fatalf("got:\n%s want:\n%s", got, want)
	}
}

func TestLimitsAndCancellation(t *testing.T) {
	if _, err := NewSurface(1000000, 1, Limits{}); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
	p := NewPath(2)
	if err := p.MoveTo(0, 0); err != nil {
		t.Fatal(err)
	}
	if err := p.LineTo(1, 0); err != nil {
		t.Fatal(err)
	}
	if err := p.LineTo(1, 1); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
	if err := NewPath(2).MoveTo(math.NaN(), 1); !errors.Is(err, ErrCoordinate) {
		t.Fatal(err)
	}
	s, err := NewSurface(10, 10, Limits{MaxWork: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Fill(context.Background(), rectangle(t, 0, 0, 10, 10), color.NRGBA{255, 0, 0, 255}, NonZero, Identity); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
	s = surface(t, 10, 10)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.Fill(ctx, rectangle(t, 0, 0, 10, 10), color.NRGBA{255, 0, 0, 255}, NonZero, Identity); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := s.Fill(context.Background(), rectangle(t, 0, 0, 1, 1), color.NRGBA{255, 0, 0, 255}, NonZero, Affine{A: math.Inf(1), D: 1}); !errors.Is(err, ErrCoordinate) {
		t.Fatal(err)
	}
	if err := s.PushClipRect(context.Background(), 0, 0, 1e30, 1); !errors.Is(err, ErrCoordinate) {
		t.Fatal(err)
	}
}

func FuzzSmallPaths(f *testing.F) {
	f.Add([]byte{0, 8, 1, 8, 8, 8, 8, 1})
	f.Add([]byte{255, 0, 9, 9, 2, 4, 7, 3})
	f.Fuzz(func(t *testing.T, data []byte) {
		s, err := NewSurface(8, 8, Limits{MaxPoints: 8, MaxClipDepth: 2, MaxWork: 50000})
		if err != nil {
			t.Fatal(err)
		}
		p := NewPath(8)
		if err := p.MoveTo(0, 0); err != nil {
			t.Fatal(err)
		}
		for i := 0; i+2 < len(data) && i < 21; i += 3 {
			x, y := float64(data[i+1])/16-4, float64(data[i+2])/16-4
			switch data[i] % 3 {
			case 0:
				err = p.LineTo(x, y)
			case 1:
				err = p.QuadTo(x, y, y, x)
			case 2:
				err = p.CubicTo(x, y, y, x, x, y)
			}
			if err != nil {
				break
			}
		}
		_ = s.PushClipPath(context.Background(), p, EvenOdd, Identity)
		_ = s.Fill(context.Background(), p, color.NRGBA{200, 100, 30, 200}, NonZero, Identity)
		for i := 0; i < len(s.Pixels()); i += 4 {
			pix := s.Pixels()
			if pix[i] > pix[i+3] || pix[i+1] > pix[i+3] || pix[i+2] > pix[i+3] {
				t.Fatalf("nonpremultiplied pixel at %d: %v", i, pix[i:i+4])
			}
		}
	})
}

func BenchmarkPageRectangles(b *testing.B) {
	paths := make([]*Path, 0, 40)
	for y := 0; y < 10; y++ {
		for x := 0; x < 4; x++ {
			paths = append(paths, rectangle(b, float64(x*200), float64(y*100), float64((x+1)*200), float64((y+1)*100)))
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s := surface(b, 800, 1000)
		for _, p := range paths {
			if err := s.Fill(context.Background(), p, color.NRGBA{40, 70, 100, 255}, NonZero, Identity); err != nil {
				b.Fatal(err)
			}
		}
	}
}

func BenchmarkGlyphPath(b *testing.B) {
	p := NewPath(16)
	for _, err := range []error{
		p.MoveTo(20, 160), p.CubicTo(-20, 160, -20, 20, 80, 20),
		p.QuadTo(180, 20, 140, 160), p.LineTo(110, 160),
		p.QuadTo(140, 50, 80, 50), p.CubicTo(10, 50, 10, 130, 50, 130), p.Close(),
	} {
		if err != nil {
			b.Fatal(err)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s := surface(b, 160, 180)
		if err := s.Fill(context.Background(), p, color.NRGBA{0, 0, 0, 255}, NonZero, Identity); err != nil {
			b.Fatal(err)
		}
	}
}
