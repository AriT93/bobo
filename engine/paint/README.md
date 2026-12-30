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
pixels := s.Pixels() // row-major, premultiplied RGBA; stride = width * 4
```

Path builders return errors and retain only successful commands. `MoveTo`, `LineTo`, `QuadTo`, `CubicTo`, and `Close` are supported. Open subpaths close implicitly when filled. `EvenOdd` is the other fill rule. `Affine{A,B,C,D,E,F}` maps `(x,y)` to `(A*x+C*y+E, B*x+D*y+F)`; use `Identity` for no transform. `PushClipRect`, `PushClipPath`, and `PopClip` manage intersecting coverage masks. `Fill` uses source-over with a straight-alpha `color.NRGBA` input. A surface is not safe for concurrent mutation.

## Bounds and coverage

Zero-valued `Limits` fields use defaults: width and height at most 8192, 16,777,216 pixels, 16,384 path points, clip depth 32, and 500,000,000 cumulative work units. Bounds can be lowered per surface. A path also has its own point cap. Coordinates and affine results must be finite and within ±1,000,000; invalid or excessive values return errors. Curves have bounded subdivision, and raster work is charged before each affected region. `RemainingWork` exposes the balance. Once spent, work is not refunded. Cancellation is checked during flattening and on each raster row; a canceled fill can leave partial pixels.

Coverage uses a fixed 4×4 sample grid per pixel. Masks and fill coverage use the same samples. This gives deterministic output across CPU architectures, with 1/16-pixel coverage resolution. Raw access through `Pixels` is writable; callers must preserve premultiplied channels if they edit it.

## Tests

`GOTOOLCHAIN=go1.27.5 go test ./engine/paint`

`GOTOOLCHAIN=go1.27.5 go test ./engine/paint -run '^$' -bench 'Benchmark(PageRectangles|GlyphPath)$'`

`GOTOOLCHAIN=go1.27.5 go test ./engine/paint -run '^$' -fuzz FuzzSmallPaths -fuzztime=10s`

## Step A2

Layout or display-list code should create paths in local coordinates, pass its transform to `Fill` or `PushClipPath`, and handle returned limit or cancellation errors. It can consume `Pixels` directly as a premultiplied RGBA buffer. This package does not cache paths or manage paint order.
