# engine/layout

Answers questions about how a `dom.Document` is rendered: computed and resolved
style, visibility, rendered text, boxes, geometry and hit testing. It lays the
page out and does not paint.

## Use

```go
v := layout.NewView(doc, layout.Options{
	Width: 800, Height: 600, URL: pageURL,
	Load:  load, // text of linked and imported sheets
	Check: ctx.Err,
})
r, err := v.BoundingClientRect(el)
```

| Question | Method |
|---|---|
| computed style | `Style`, `PseudoStyle` |
| `getComputedStyle` values | `ResolvedValue` |
| is it rendered, `checkVisibility` | `Rendered`, `CheckVisibility` |
| `innerText`, `outerText` | `InnerText` |
| `getClientRects`, `getBoundingClientRect` | `ClientRects`, `BoundingClientRect` |
| border, padding and content boxes | `BoxModel` |
| `offsetParent`, `offsetTop` and the rest | `OffsetParent`, `OffsetRect` |
| `clientWidth` and the rest | `ClientRect` |
| `scrollWidth`, `scrollHeight` | `ScrollSize` |
| `elementFromPoint` | `ElementFromPoint`, `ElementsFromPoint` |
| intersection with the viewport | `Intersection` |

A View belongs to one goroutine, as its document does.

## Changes

A query does only the work that is needed and keeps the result. The view
compares `Document.Version` on each query. That counts changes of children,
attributes, shadow roots and character data made through the DOM API.

The owner reports the rest:

| Change | Call |
|---|---|
| hover, focus, checkedness and other element states, control values, image sizes that arrived, fields of nodes written directly (the parser does this with text) | `Invalidate` |
| a linked sheet that arrived, or a sheet edited in place | `SheetsChanged` |
| the CSSOM disabled flag of a sheet | `SetSheetDisabled` |
| viewport and pixel ratio | `SetViewport`, `SetDevicePixelRatio` |
| scroll positions | `ScrollTo`, `SetElementScroll` |

There is no incremental layout. Any change restyles and lays out the whole
document. Scrolling only places the boxes again.

## Plugging into engine/web

- Make one View per document, and drop it with the document.
- Give it the viewport, the page URL and a `Load` that reads sheets already
  fetched. `Load` must not block. Call `SheetsChanged` when a sheet arrives.
- Give it `Check`, so that a script's deadline stops a layout too.
- Call `Invalidate` where the bindings or the input code change element state,
  and after the parser appends to a text node.
- Return the methods above from `getComputedStyle`, `innerText`, the CSSOM View
  members and `elementFromPoint`. Read `scrollX` and the like from `Scroll` and
  `ElementScroll`.
- Retarget the results of hit testing to the caller's tree. The view returns
  elements in shadow trees as they are.
- Turn errors into what the binding can report. An empty rectangle is a
  reasonable answer for `ErrTooMuchWork`.

## Design

1. `engine/css/style` computes styles. `css.go` reads the values layout uses.
2. `tree.go` builds the box tree, with anonymous boxes, pseudo-elements,
   markers, slots and `display: contents`.
3. `block.go`, `inline.go`, `float.go`, `flex.go`, `table.go` and
   `replaced.go` size boxes. Sizes of formatting roots are kept by input, so
   nested flex boxes and tables are not measured again and again.
4. `place.go` gives positions, lays out positioned boxes, and applies
   transforms, sticky offsets and clips.
5. The query files read the result. Comments name the section of the
   specification an algorithm follows.

Text is measured through the `Measurer` interface. The default reads the Go
fonts from `golang.org/x/image` with `go-text/typesetting` and adds up glyph
advances. It does not shape or kern. The Go fonts have no ligatures and cover no
complex script, so shaping would not change their widths much. No system font is
read, so results are the same everywhere. Line break opportunities come from
the UAX 14 segmenter of `go-text`.

## Limits

| Limit | Value |
|---|---|
| depth at which elements stop being rendered (`MaxDepth`) | 600 |
| work of one layout (`Options.MaxWork`) | 20 million steps |
| lengths and coordinates | clamped to 10 million pixels |
| table columns | 1000 |
| text of all style sheets | 32 MB |

Past the work limit a query returns `ErrTooMuchWork`, and keeps returning it
until the document changes. An error from `Check` is not kept.

## Speed

On an Apple M4, for the page of `BenchmarkLayout` (nested articles, lists and
tables):

| | 100 KB | 1 MB |
|---|---|---|
| first layout | 58 ms, 26 MB kept | 0.64 s, 230 MB kept |
| same query again | 40 ns | 40 ns |
| after an attribute change | 60 to 85 ms | 0.6 s |
| first `innerText` of the body after layout | 0.5 ms | 12 ms |
| `elementFromPoint` | 10 us | 0.1 ms |

About half the time and memory of a first layout is in the style engine.

## Tests

`go test ./engine/layout` covers geometry, text, queries and hostile pages.
`FuzzLayout` is the fuzz target. The WPT layout and `innerText` tests run with
the [conformance tool](../../docs/conformance.md).

## Gaps

- Grid is laid out as block layout. So are multi-column and ruby.
- Vertical writing modes are laid out horizontally.
- No `::first-line` or `::first-letter`.
- Bidi is a simplified UAX 9: levels from character classes and `dir`, without
  embeddings, overrides or isolates, and without mirroring.
- `text-transform` has no language rules.
- Quirks mode percentage heights, `fieldset` and `legend`, and most percentage
  heights inside table cells are missing.
- Three-dimensional transforms keep their two-dimensional part.
- Constructed and adopted style sheets, and rules changed through CSSOM, are
  not supported.
- Many elements that break a long word with `overflow-wrap: anywhere` cost more
  than linear time, within the work limit.
