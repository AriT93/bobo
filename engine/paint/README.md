# `engine/paint`

`paint` is a pure Go path fill surface. `paint/page` draws layout display lists,
including embedded Go-font glyph outlines and solid text decorations. It has no
browser integration.

## API

```go
s, err := paint.NewSurface(800, 600, paint.Limits{})
p := paint.NewPath(100)
_ = p.MoveTo(10, 10)
_ = p.LineTo(100, 10)
_ = p.LineTo(100, 100)
_ = p.Close()
err = s.Fill(ctx, p, color.NRGBA{R: 255, A: 128}, paint.NonZero, paint.Identity)
outline, err := paint.Stroke(ctx, p, paint.StrokeStyle{Width: 3, Cap: paint.RoundCap}, paint.Identity)
err = s.Fill(ctx, outline, color.NRGBA{R: 255, A: 128}, paint.NonZero, paint.Identity)
pixels := s.Pixels() // row-major, premultiplied RGBA; stride = width * 4
```

Path builders return errors and retain only successful commands. `MoveTo`, `LineTo`, `QuadTo`, `CubicTo`, and `Close` are supported. Open subpaths close implicitly when filled. `EvenOdd` is the other fill rule. `Affine{A,B,C,D,E,F}` maps `(x,y)` to `(A*x+C*y+E, B*x+D*y+F)`; use `Identity` for no transform. `PushClipRect`, `PushClipPath`, `PushClip`, and `PopClip` manage intersecting clips. `PushClip` unions its paths by maximum coverage, applying each path's own fill rule. `Fill` uses source-over with a straight-alpha `color.NRGBA` input. Parts of one path that share an edge leave no gap; two fills are composited one over the other, as in browsers, so put shapes that must join into one path. A surface is not safe for concurrent mutation.

`Stroke` builds a bounded NonZero fill outline. `StrokeStyle` sets the user-space width, butt, round, or square caps, miter, round, or bevel joins, miter limit, dash list, and dash offset. The outline is transformed after the user-space pen is applied, so unequal scales turn round caps into ellipses. Closed subpaths join at their start. Dashes restart at each subpath and odd lists repeat. Negative dash entries or a zero total make a solid stroke. An optional final argument bounds output points; the default is 16,384. Fill the returned path with `Identity` because its points are already in device coordinates. Stroke checks cancellation and returns `ErrLimit` before unbounded dash output is allocated.

`FillSource` accepts a straight-alpha sRGB solid or a linear, radial, or conic `PaintSource`. SVG gradients interpolate straight-alpha sRGB; CSS gradients set `Premultiplied` to interpolate premultiplied sRGB. Gradient source transforms map gradient coordinates into the path's user space. Pad, reflect, and repeat spread methods are supported. `Fill` remains the direct solid-color fast path.

`BlurPath` fills a path with its coverage blurred by a Gaussian of half the CSS
blur radius. A wide blur runs on a coarser grid, so its cost does not grow with
the radius; the result is within 2/255 of the exact profile. Shapes outside the
surface still reach into it. The page painter leaves shadows out when half of
the page's work is spent, or when one is too large.

`DrawImage` draws a premultiplied `image.RGBA` with floating-point source and
destination rectangles, an affine transform, and nearest or good sampling.
Good sampling uses bilinear reconstruction when enlarging and a box prefilter
when shrinking. Samples stay inside the source rectangle, composite source-over,
and honor fractional shape and mask coverage. `DrawImageTiled` repeats an image
across a bounded area in one operation, including subpixel tiles and transparent
gaps. Work for destination pixels and bounded source reads is reserved before
painting.

Solid-fill benchmark comparison, `go test ./engine/paint -run '^$' -bench 'Benchmark(PageRectangles|GlyphPath|FullPage)$' -benchtime=3x` (ns/op):

| Benchmark | Before | After |
| --- | ---: | ---: |
| PageRectangles | 2,742,790 | 2,715,765 |
| GlyphPath | 1,711,568 | 841,130 |
| FullPage | 248,782,185 | 241,858,855 |

These short runs vary substantially with host load. `Fill` still uses the solid raster path; repeat with a longer `-benchtime` on an idle host before drawing conclusions from the small sample.

`PushGroup(opacity)` and `PopGroup` isolate child drawing on a premultiplied
layer, then composite the result once. `PushGroup` accepts an optional
`ImageRect` bound in viewport coordinates. The page painter supplies the union
of the group's painted bounds. Layers use at most 64 MiB in total, have a
maximum depth of 1000, and charge allocation and compositing to the surface
work budget.

## Bounds and coverage

Zero-valued `Limits` fields use defaults: width and height at most 8192, 16,777,216 pixels, 16,384 path points, clip depth 32, 64 MiB of total path masks, and 500,000,000 cumulative work units. Bounds can be lowered per surface. A path also has its own point cap. Coordinates and affine results must be finite and within ±1,000,000; invalid or excessive values return errors. Curves have bounded subdivision. Work is charged for active edges, scanline sorting, span pixels, and row buffers. `RemainingWork` exposes the balance. Once spent, work is not refunded. Cancellation is checked during flattening and on each raster row; a canceled or limited fill can leave partial pixels.

Scanlines use 16 vertical sub-rows for paths up to 64 pixels high and 4 for larger paths, with exact horizontal span coverage. Axis-aligned rectangles use exact coverage in both directions. Path clips have 8-bit masks allocated only for their clipped bounds; rectangle clips store their intersections without masks. Explicit floating-point rounding keeps the same raster decisions on amd64 and arm64. Raw access through `Pixels` is writable; callers must preserve premultiplied channels if they edit it.

## Tests

`GOTOOLCHAIN=go1.27.5 go test ./engine/paint`

`GOTOOLCHAIN=go1.27.5 go test ./engine/paint -run '^$' -bench 'Benchmark(PageRectangles|GlyphPath|FullPage)$'`

`GOTOOLCHAIN=go1.27.5 go test ./engine/paint -run '^$' -fuzz FuzzSmallPaths -fuzztime=10s`

## Layout display list

`layout.View.DisplayList` returns a bounded, flat list of viewport-coordinate
backgrounds and one styled border command per box with straight-alpha sRGB
colors. Border commands carry four widths, styles, and colors plus four
elliptical radii. Background colors and images carry the radii of their clip
boxes. Transformed boxes retain local geometry and share one affine map per
placement port; text glyph outlines are already mapped to viewport coordinates.
It contains push/pop shapes for intersecting overflow clips, push/pop
opacity groups for stacking contexts, glyph outlines for placed
text runs, and solid decoration rectangles. Glyph outlines are built only when
a display list is requested. The layout package shares CSS stacking order with
hit testing; `paint` has no dependency on layout. `paint/page` imports both:

```go
list, err := view.DisplayList()
surface, err := paint.NewSurface(800, 600, paint.Limits{})
err = page.Draw(ctx, surface, list) // white canvas, then display order
```

Background gradients share image positioning, sizing, repeating, origin, and
clipping. Repeated gradients render one tile and use `DrawImageTiled`; other
gradients fill their destination directly. Box shadows paint outside the border
box or inside the padding box; text shadows paint before their text runs.
The page painter fills solid borders as rounded rings and also handles double,
groove, ridge, inset, outset, dashed, dotted, and outline styles. Outlines
paint at the end of their stacking context. It snaps the border box and widths
to pixels after positive axis-aligned scales and translations. Rotations,
skews, and reflections use unsnapped transformed paths. Missing glyphs
use an outline of their advance. Scroll offsets and the physical rectangles of
vertical writing modes are reflected in the list. `Pixels` is a premultiplied
RGBA buffer.

For a quick local preview, run `go run ./internal/tools/paintpage -width 800
-height 600 -output page.png input.html`. The developer tool reads one HTML
file, does not load network resources, and does not execute scripts.
