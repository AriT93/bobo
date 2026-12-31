package paint

import (
	"context"
	"errors"
	"image/color"
	"math"
	"math/rand"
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

func TestReviewFocalGradientAndFinite(t *testing.T) {
	s := surface(t, 10, 1)
	source := PaintSource{Gradient: true, Radial: true, X1: 5.5, Y1: .5, FX: 1.5, FY: .5, HasFocal: true, Radius: 4, Stops: []GradientStop{{0, color.NRGBA{R: 255, A: 255}}, {1, color.NRGBA{B: 255, A: 255}}}}
	if err := s.FillSource(context.Background(), rectangle(t, 0, 0, 10, 1), source, NonZero, Identity); err != nil {
		t.Fatal(err)
	}
	if got := pixel(s, 3, 0); got.B < 55 || got.B > 75 {
		t.Fatalf("focal quarter=%v", got)
	}
	source.FX = math.NaN()
	if err := s.FillSource(context.Background(), rectangle(t, 0, 0, 10, 1), source, NonZero, Identity); !errors.Is(err, ErrCoordinate) {
		t.Fatalf("nonfinite focal: %v", err)
	}
	for _, field := range []string{"FY", "InnerRadius"} {
		source.FX = 0
		switch field {
		case "FY":
			source.FY = math.Inf(1)
		case "InnerRadius":
			source.InnerRadius = math.NaN()
		}
		if err := s.FillSource(context.Background(), rectangle(t, 0, 0, 10, 1), source, NonZero, Identity); !errors.Is(err, ErrCoordinate) {
			t.Fatalf("nonfinite %s: %v", field, err)
		}
		source.FY = 0
		source.InnerRadius = 0
	}
	noSolution := PaintSource{Gradient: true, Radial: true, X1: 0, FX: 5, HasFocal: true, Radius: 1, Stops: []GradientStop{{0, color.NRGBA{R: 255, A: 255}}, {1, color.NRGBA{B: 255, A: 255}}}}
	u := surface(t, 10, 1)
	if err := u.FillSource(context.Background(), rectangle(t, 0, 0, 10, 1), noSolution, NonZero, Identity); err != nil {
		t.Fatal(err)
	}
	if a := pixel(u, 6, 0).A; a != 0 {
		t.Fatalf("no radial solution alpha=%d", a)
	}
}

func TestReviewMaskAccounting(t *testing.T) {
	s := surface(t, 20, 20)
	path := rectangle(t, 0, 0, 20, 20)
	for i := 0; i < 40; i++ {
		if err := s.PushClipPath(context.Background(), path, NonZero, Identity); err != nil {
			t.Fatal(err)
		}
		if err := s.PopClip(); err != nil {
			t.Fatal(err)
		}
		if s.workingMaskBytes != 0 {
			t.Fatalf("working mask bytes=%d", s.workingMaskBytes)
		}
	}
	bad := ClipPathShape{Path: path, Rule: FillRule(255)}
	if err := s.PushClip(context.Background(), []ClipPathShape{{Path: path, Rule: NonZero, Nested: [][]ClipPathShape{{bad}}}}); !errors.Is(err, ErrFillRule) {
		t.Fatalf("nested error: %v", err)
	}
	if s.workingMaskBytes != 0 {
		t.Fatalf("after error: %d", s.workingMaskBytes)
	}
}

func TestReviewManySmallClipShapes(t *testing.T) {
	s := surface(t, 1000, 1000)
	shapes := make([]ClipPathShape, 4096)
	unit := rectangle(t, 0, 0, 1, 1)
	for i := range shapes {
		x, y := float64(i%64)*999/63, float64(i/64)*999/63
		shapes[i] = ClipPathShape{Path: unit, Transform: Affine{A: 1, D: 1, E: x, F: y}}
	}
	if err := s.PushClip(context.Background(), shapes); err != nil {
		t.Fatal(err)
	}
	if s.workingMaskBytes != 0 {
		t.Fatalf("working mask bytes=%d", s.workingMaskBytes)
	}
	if err := s.PopClip(); err != nil {
		t.Fatal(err)
	}
	if s.maskBytes != 0 || s.workingMaskBytes != 0 {
		t.Fatalf("mask bytes=%d working=%d", s.maskBytes, s.workingMaskBytes)
	}
}

func TestReviewMaskFailureAccounting(t *testing.T) {
	path := rectangle(t, 0, 0, 20, 20)
	for _, tc := range []struct {
		name   string
		limits Limits
		shapes []ClipPathShape
		want   error
	}{
		{"result reservation", Limits{MaxMaskBytes: 1}, []ClipPathShape{{Path: path}}, ErrLimit},
		{"part reservation", Limits{MaxMaskBytes: 400}, []ClipPathShape{{Path: path}, {Path: path}}, ErrLimit},
		{"raster work", Limits{MaxWork: 450}, []ClipPathShape{{Path: path}}, ErrLimit},
		{"nested rule", Limits{}, []ClipPathShape{{Path: path, Nested: [][]ClipPathShape{{{Path: path, Rule: FillRule(255)}}}}}, ErrFillRule},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := NewSurface(20, 20, tc.limits)
			if err != nil {
				t.Fatal(err)
			}
			err = s.PushClip(context.Background(), tc.shapes)
			if !errors.Is(err, tc.want) {
				t.Fatalf("error=%v", err)
			}
			if s.workingMaskBytes != 0 || s.maskBytes != 0 {
				t.Fatalf("mask bytes=%d working=%d", s.maskBytes, s.workingMaskBytes)
			}
		})
	}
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

func TestGradientFillSources(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source PaintSource
		want   color.RGBA
	}{
		{"linear midpoint", PaintSource{Gradient: true, X2: 1, Stops: []GradientStop{{0, color.NRGBA{R: 255, A: 255}}, {1, color.NRGBA{B: 255, A: 255}}}}, color.RGBA{128, 0, 128, 255}},
		{"straight alpha midpoint", PaintSource{Gradient: true, X2: 1, Stops: []GradientStop{{0, color.NRGBA{R: 255, A: 0}}, {1, color.NRGBA{B: 255, A: 255}}}}, color.RGBA{64, 0, 64, 128}},
		{"repeat", PaintSource{Gradient: true, X2: 1, Spread: Repeat, Stops: []GradientStop{{0, color.NRGBA{R: 255, A: 255}}, {1, color.NRGBA{B: 255, A: 255}}}}, color.RGBA{128, 0, 128, 255}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := surface(t, 2, 1)
			if err := s.FillSource(context.Background(), rectangle(t, 0, 0, 2, 1), tc.source, NonZero, Identity); err != nil {
				t.Fatal(err)
			}
			if got := pixel(s, 0, 0); got != tc.want {
				t.Fatalf("pixel=%v want=%v", got, tc.want)
			}
		})
	}
}

func TestCSSGradientPremultipliedAndConic(t *testing.T) {
	s, err := NewSurface(2, 1, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	source := PaintSource{Gradient: true, Premultiplied: true, X2: 2, Stops: []GradientStop{{0, color.NRGBA{R: 255, A: 0}}, {1, color.NRGBA{B: 255, A: 255}}}}
	if err := s.FillSource(context.Background(), rectangle(t, 0, 0, 2, 1), source, NonZero, Identity); err != nil {
		t.Fatal(err)
	}
	// At 25%, blue has 25% opacity; premultiplication leaves no red.
	if p := s.Pixels(); p[0] != 0 || p[2] < 63 || p[2] > 65 {
		t.Fatalf("premultiplied first sample: %v", p[:4])
	}
	s2, _ := NewSurface(3, 3, Limits{})
	conic := PaintSource{Gradient: true, Conic: true, X1: 1.5, Y1: 1.5, Stops: []GradientStop{{0, color.NRGBA{R: 255, A: 255}}, {1, color.NRGBA{B: 255, A: 255}}}}
	if err := s2.FillSource(context.Background(), rectangle(t, 0, 0, 3, 3), conic, NonZero, Identity); err != nil {
		t.Fatal(err)
	}
	if p := s2.Pixels(); p[4] == p[28] && p[6] == p[30] {
		t.Fatalf("conic samples equal: %v", p)
	}
}

func TestPushClipPathsUnionsOwnRules(t *testing.T) {
	s := surface(t, 4, 1)
	left := rectangle(t, 0, 0, 2, 1)
	right := NewPath(5)
	for _, err := range []error{right.MoveTo(1, 0), right.LineTo(3, 0), right.LineTo(3, 1), right.LineTo(1, 1), right.Close()} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := s.PushClip(context.Background(), []ClipPathShape{{Path: left, Rule: NonZero}, {Path: right, Rule: EvenOdd}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Fill(context.Background(), rectangle(t, 0, 0, 4, 1), color.NRGBA{R: 255, A: 255}, NonZero, Identity); err != nil {
		t.Fatal(err)
	}
	if err := s.PopClip(); err != nil {
		t.Fatal(err)
	}
	for x := 0; x < 3; x++ {
		if got := pixel(s, x, 0).A; got != 255 {
			t.Errorf("union alpha at x=%d is %d", x, got)
		}
	}
	if got := pixel(s, 3, 0).A; got != 0 {
		t.Fatalf("outside union alpha=%d", got)
	}
}

func TestDegenerateGradientUsesLastStop(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source PaintSource
	}{
		{"zero radius", PaintSource{Gradient: true, Radial: true, Radius: 0, Stops: []GradientStop{{0, color.NRGBA{R: 255, A: 255}}, {1, color.NRGBA{B: 255, A: 255}}}}},
		{"zero length", PaintSource{Gradient: true, X1: 1, Y1: 1, X2: 1, Y2: 1, Stops: []GradientStop{{0, color.NRGBA{R: 255, A: 255}}, {1, color.NRGBA{B: 255, A: 255}}}}},
		{"one stop", PaintSource{Gradient: true, Stops: []GradientStop{{.5, color.NRGBA{G: 255, A: 255}}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := surface(t, 1, 1)
			if err := s.FillSource(context.Background(), rectangle(t, 0, 0, 1, 1), tc.source, NonZero, Identity); err != nil {
				t.Fatal(err)
			}
			got := pixel(s, 0, 0)
			if got != (color.RGBA{0, 0, 255, 255}) && tc.name != "one stop" {
				t.Fatalf("pixel=%v", got)
			}
			if tc.name == "one stop" && got != (color.RGBA{0, 255, 0, 255}) {
				t.Fatalf("pixel=%v", got)
			}
		})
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
		rule     FillRule
		min, max uint8
	}{{NonZero, 255, 255}, {EvenOdd, 0, 16}} {
		s := surface(t, 10, 10)
		if err := s.Fill(context.Background(), p, color.NRGBA{255, 0, 0, 255}, tc.rule, Identity); err != nil {
			t.Fatal(err)
		}
		if got := pixel(s, 5, 5).A; got < tc.min || got > tc.max {
			t.Fatalf("rule %v center alpha = %d, want [%d,%d]", tc.rule, got, tc.min, tc.max)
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

func TestExactRectangleCoverage(t *testing.T) {
	s := surface(t, 1, 1)
	if err := s.Fill(context.Background(), rectangle(t, 0.1, 0.2, 0.9, 0.8), color.NRGBA{R: 255, A: 255}, NonZero, Identity); err != nil {
		t.Fatal(err)
	}
	if got := pixel(s, 0, 0).A; got != 122 {
		t.Fatalf("rectangle alpha = %d, want 122", got)
	}
}

// Parts of one path that share an edge at a fraction of a pixel leave no gap.
func TestFractionalSharedEdges(t *testing.T) {
	red := color.NRGBA{R: 255, A: 255}
	for name, parts := range map[string][][]point{
		"rectangles": {{{0, 0}, {1.375, 0}, {1.375, 3}, {0, 3}}, {{1.375, 0}, {3, 0}, {3, 3}, {1.375, 3}}},
		"triangles":  {{{0, 0}, {3, 0}, {0, 3}}, {{3, 0}, {3, 3}, {0, 3}}},
	} {
		path := NewPath(8)
		for _, part := range parts {
			for i, v := range part {
				add := path.LineTo
				if i == 0 {
					add = path.MoveTo
				}
				if err := add(v.x, v.y); err != nil {
					t.Fatal(err)
				}
			}
			if err := path.Close(); err != nil {
				t.Fatal(err)
			}
		}
		s := surface(t, 3, 3)
		if err := s.Fill(context.Background(), path, red, NonZero, Identity); err != nil {
			t.Fatal(err)
		}
		for i := 3; i < len(s.Pixels()); i += 4 {
			if s.Pixels()[i] != 255 {
				t.Errorf("%s: alpha %d at pixel %d", name, s.Pixels()[i], i/4)
			}
		}
	}
	// Two fills are composited, as in browsers: half over half is three quarters.
	s := surface(t, 1, 1)
	for range 2 {
		if err := s.Fill(context.Background(), rectangle(t, 0, 0, 0.5, 1), red, NonZero, Identity); err != nil {
			t.Fatal(err)
		}
	}
	if got := pixel(s, 0, 0).A; got < 190 || got > 193 {
		t.Errorf("alpha of two half fills: %d", got)
	}
}

func TestGlyphCoverageLevels(t *testing.T) {
	p := NewPath(5)
	for _, err := range []error{p.MoveTo(1, 30), p.CubicTo(-2, -5, 35, -3, 31, 30), p.LineTo(1, 30), p.Close()} {
		if err != nil {
			t.Fatal(err)
		}
	}
	s := surface(t, 32, 32)
	if err := s.Fill(context.Background(), p, color.NRGBA{A: 255}, NonZero, Identity); err != nil {
		t.Fatal(err)
	}
	levels := make(map[uint8]bool)
	for i := 3; i < len(s.Pixels()); i += 4 {
		a := s.Pixels()[i]
		if a > 0 && a < 255 {
			levels[a] = true
		}
	}
	if len(levels) <= 16 {
		t.Fatalf("only %d partial coverage levels", len(levels))
	}
}

func TestNestedRectanglesHaveNoMasks(t *testing.T) {
	s, err := NewSurface(10, 10, Limits{MaxClipDepth: 100, MaxMaskBytes: 1})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		if err := s.PushClipRect(context.Background(), 0.1, 0.1, 9.9, 9.9); err != nil {
			t.Fatalf("push %d: %v", i, err)
		}
	}
	if s.maskBytes != 0 {
		t.Fatalf("rectangle clips allocated %d mask bytes", s.maskBytes)
	}
	if err := s.PopClip(); err != nil {
		t.Fatal(err)
	}
	if err := s.PushClipPath(context.Background(), rectangle(t, 1, 1, 3, 3), NonZero, Identity); !errors.Is(err, ErrLimit) {
		t.Fatalf("path clip with one mask byte allowed: %v", err)
	}
}

func TestPathMaskWithinFractionalRect(t *testing.T) {
	s, err := NewSurface(100, 100, Limits{MaxMaskBytes: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PushClipRect(context.Background(), 0, 0, 0.5, 1); err != nil {
		t.Fatal(err)
	}
	if err := s.PushClipPath(context.Background(), rectangle(t, 0, 0, 100, 100), NonZero, Identity); err != nil {
		t.Fatal(err)
	}
	if s.maskBytes != 1 {
		t.Fatalf("mask bytes = %d, want 1", s.maskBytes)
	}
	if err := s.Fill(context.Background(), rectangle(t, 0, 0, 100, 100), color.NRGBA{R: 255, A: 255}, NonZero, Identity); err != nil {
		t.Fatal(err)
	}
	if got := pixel(s, 0, 0).A; got != 128 {
		t.Fatalf("fractional rectangle counted twice: alpha = %d", got)
	}
	if err := s.PopClip(); err != nil {
		t.Fatal(err)
	}
	if s.maskBytes != 0 {
		t.Fatalf("mask bytes after pop = %d", s.maskBytes)
	}
}

func TestFillWorkRestrictedByClip(t *testing.T) {
	s, err := NewSurface(1000, 1000, Limits{MaxWork: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PushClipRect(context.Background(), 0, 0, 1, 1); err != nil {
		t.Fatal(err)
	}
	if err := s.Fill(context.Background(), rectangle(t, 0, 0, 1000, 1000), color.NRGBA{A: 255}, NonZero, Identity); err != nil {
		t.Fatal(err)
	}
	if spent := int64(1000) - s.RemainingWork(); spent > 100 {
		t.Fatalf("clipped fill work = %d", spent)
	}
}

func TestPageWork(t *testing.T) {
	glyphs, rects := pageScene(t)
	s := surface(t, 1280, 800)
	if err := paintPage(s, glyphs, rects); err != nil {
		t.Fatal(err)
	}
	if spent := 500_000_000 - s.RemainingWork(); spent >= 50_000_000 {
		t.Fatalf("page work = %d, want under 50 million", spent)
	} else {
		t.Logf("page work = %d", spent)
	}
}

func TestCoverageAgainstSlowReference(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	for trial := 0; trial < 12; trial++ {
		p := NewPath(8)
		for i := 0; i < 5; i++ {
			x, y := rng.Float64()*8, rng.Float64()*8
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
		rule := FillRule(trial % 2)
		s := surface(t, 8, 8)
		if err := s.Fill(context.Background(), p, color.NRGBA{A: 255}, rule, Identity); err != nil {
			t.Fatal(err)
		}
		refSurface := surface(t, 8, 8)
		edges, err := refSurface.flatten(context.Background(), p, Identity)
		if err != nil {
			t.Fatal(err)
		}
		for y := 0; y < 8; y++ {
			for x := 0; x < 8; x++ {
				covered := 0
				for sy := 0; sy < 64; sy++ {
					for sx := 0; sx < 64; sx++ {
						if inside(float64(x)+(float64(sx)+0.5)/64, float64(y)+(float64(sy)+0.5)/64, edges, rule) {
							covered++
						}
					}
				}
				want := uint8((covered*255 + 2048) / 4096)
				got := pixel(s, x, y).A
				if delta := math.Abs(float64(got) - float64(want)); delta > 8 {
					t.Fatalf("trial %d (%d,%d): got %d, reference %d", trial, x, y, got, want)
				}
			}
		}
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

func pageScene(t testing.TB) ([]*Path, []*Path) {
	t.Helper()
	glyphs := make([]*Path, 3000)
	for i := range glyphs {
		cx := float64(8 + (i%100)*12)
		cy := float64(12 + (i/100)*24)
		p := NewPath(64)
		for ring := 0; ring < 2; ring++ {
			for j := 0; j < 30; j++ {
				angle := float64(j) * 2 * math.Pi / 30
				radius := 4.0
				if ring == 1 {
					radius = 2
					angle = -angle
				}
				x, y := cx+radius*math.Cos(angle), cy+radius*math.Sin(angle)
				var err error
				if j == 0 {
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
		}
		glyphs[i] = p
	}
	rects := make([]*Path, 200)
	for i := range rects {
		y := float64(i * 4)
		rects[i] = rectangle(t, 0, y, 1280, y+2)
	}
	return glyphs, rects
}

func paintPage(s *Surface, glyphs, rects []*Path) error {
	ctx := context.Background()
	for _, p := range rects {
		if err := s.Fill(ctx, p, color.NRGBA{R: 32, G: 32, B: 32, A: 255}, NonZero, Identity); err != nil {
			return err
		}
	}
	for _, p := range glyphs {
		if err := s.Fill(ctx, p, color.NRGBA{R: 240, G: 240, B: 240, A: 255}, NonZero, Identity); err != nil {
			return err
		}
	}
	return nil
}

func BenchmarkFullPage(b *testing.B) {
	glyphs, rects := pageScene(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s, err := NewSurface(1280, 800, Limits{MaxWork: 2_000_000_000})
		if err != nil {
			b.Fatal(err)
		}
		if err := paintPage(s, glyphs, rects); err != nil {
			b.Fatal(err)
		}
	}
}

// inside is the slow and exact answer that the coverage is compared with.
func inside(x, y float64, edges []edge, rule FillRule) bool {
	winding := 0
	for _, e := range edges {
		up := e.a.y <= y && y < e.b.y
		down := e.b.y <= y && y < e.a.y
		if !up && !down {
			continue
		}
		crossX := e.a.x + float64((y-e.a.y)*(e.b.x-e.a.x))/(e.b.y-e.a.y)
		if crossX > x {
			if up {
				winding++
			} else {
				winding--
			}
		}
	}
	if rule == EvenOdd {
		return winding&1 != 0
	}
	return winding != 0
}
