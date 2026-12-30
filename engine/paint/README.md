# `engine/paint`

`paint` is a pure Go path fill surface. It has no layout, text, image, or browser integration yet.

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

Path builders return errors and retain only successful commands. `MoveTo`, `LineTo`, `QuadTo`, `CubicTo`, and `Close` are supported. Open subpaths close implicitly when filled. `EvenOdd` is the other fill rule. `Affine{A,B,C,D,E,F}` maps `(x,y)` to `(A*x+C*y+E, B*x+D*y+F)`; use `Identity` for no transform. `PushClipRect`, `PushClipPath`, and `PopClip` manage intersecting clips. `Fill` uses source-over with a straight-alpha `color.NRGBA` input. Parts of one path that share an edge leave no gap; two fills are composited one over the other, as in browsers, so put shapes that must join into one path. A surface is not safe for concurrent mutation.

`Stroke` builds a bounded NonZero fill outline. `StrokeStyle` sets the user-space width, butt, round, or square caps, miter, round, or bevel joins, miter limit, dash list, and dash offset. The outline is transformed after the user-space pen is applied, so unequal scales turn round caps into ellipses. Closed subpaths join at their start. Dashes restart at each subpath and odd lists repeat. Negative dash entries or a zero total make a solid stroke. An optional final argument bounds output points; the default is 16,384. Fill the returned path with `Identity` because its points are already in device coordinates. Stroke checks cancellation and returns `ErrLimit` before unbounded dash output is allocated.

## Bounds and coverage

Zero-valued `Limits` fields use defaults: width and height at most 8192, 16,777,216 pixels, 16,384 path points, clip depth 32, 64 MiB of total path masks, and 500,000,000 cumulative work units. Bounds can be lowered per surface. A path also has its own point cap. Coordinates and affine results must be finite and within ±1,000,000; invalid or excessive values return errors. Curves have bounded subdivision. Work is charged for active edges, scanline sorting, span pixels, and row buffers. `RemainingWork` exposes the balance. Once spent, work is not refunded. Cancellation is checked during flattening and on each raster row; a canceled or limited fill can leave partial pixels.

Scanlines use 16 vertical sub-rows for paths up to 64 pixels high and 4 for larger paths, with exact horizontal span coverage. Axis-aligned rectangles use exact coverage in both directions. Path clips have 8-bit masks allocated only for their clipped bounds; rectangle clips store their intersections without masks. Explicit floating-point rounding keeps the same raster decisions on amd64 and arm64. Raw access through `Pixels` is writable; callers must preserve premultiplied channels if they edit it.

## Tests

`GOTOOLCHAIN=go1.27.5 go test ./engine/paint`

`GOTOOLCHAIN=go1.27.5 go test ./engine/paint -run '^$' -bench 'Benchmark(PageRectangles|GlyphPath|FullPage)$'`

`GOTOOLCHAIN=go1.27.5 go test ./engine/paint -run '^$' -fuzz FuzzSmallPaths -fuzztime=10s`

## Layout display list

`layout.View.DisplayList` returns a bounded, flat list of viewport-coordinate
background and solid border rectangles with straight-alpha sRGB colors. It
also contains push/pop rectangles for overflow clips and reserved text items.
The layout package shares CSS stacking order with hit testing; `paint` has no
dependency on layout and does not draw the list yet.

Text glyphs, images, border styles other than solid, border radii, shadows,
opacity compositing, and exact transformed shapes are still missing. Scroll
offsets and the physical rectangles of vertical writing modes are reflected in
the list. A future renderer can use `Fill` and `PushClipRect` and consume
`Pixels` as a premultiplied RGBA buffer.
