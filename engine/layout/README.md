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

A query does only the work that is needed and keeps the result. The view hears
of each change that the DOM API makes, through `dom.Info.Watchers`. For what is
not in the tree call `Node.Changed`: element states, values of controls, and
fields of nodes that were written directly.

The owner reports the rest:

| Change | Call |
|---|---|
| the size of an image arrived | `Invalidate` |
| a linked sheet that arrived, or a sheet edited in place | `SheetsChanged` |
| a rule put at the end of a sheet | `RuleAdded` |
| the CSSOM disabled flag of a sheet | `SetSheetDisabled` |
| viewport and pixel ratio | `SetViewport`, `SetDevicePixelRatio` |
| scroll positions | `ScrollTo`, `SetElementScroll` |

`change.go` finds what a change can affect. It only takes notes, so a script
that changes much and asks once pays once.

1. Styles. The selectors tell how far each class, id, attribute and position
   reaches: the element, what is below it, its siblings, or everything. Only
   those elements are matched again. Work goes on to the children when the
   element passes on another inherited value. A change of a state, and any
   change of the tree when a sheet has `:has()`, matches every element again.
2. Boxes. An element gets a new box when a property that layout reads has
   another value. The nearest block, flex, grid, table or cell box around it is filled
   again. Boxes in it that nothing changed are kept with their layout.
3. Layout. A box keeps its sizes by input, with the floats it added and how far
   up it looked for others. So a block is only laid out again when something in it
   changed, its containing block did, or a float now reaches it.
4. Places are found again for all boxes. This is a short walk.

`TestRandomChanges` makes random changes and compares the view with a new one.
Run it with `-change.runs 50000` after work on layout. Layout must not depend on
what the boxes went through before: the test finds that too.

The viewport, `SheetsChanged` with another list, a new root element, and quotes
that nest start from nothing.

## Plugging into engine/web

- Make one View per document, and drop it with the document.
- Give it the viewport, the page URL and a `Load` that reads sheets already
  fetched. `Load` must not block. Call `SheetsChanged` when a sheet arrives.
- Give it `Check`, so that a script's deadline stops a layout too.
- Call `Node.Changed` where the bindings or the input code change element state,
  and after the parser appends to a text node.
- With an object model for style sheets, give it `Sheets` instead of `Load`.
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
3. `block.go`, `inline.go`, `float.go`, `flex.go`, `grid.go`, `table.go` and
   `replaced.go` size boxes. Sizes are kept by input, so nested flex boxes, grids and
   tables are not measured again and again.
   Grid placement uses occupied intervals per row or column. Track sizing
   measures columns first, then rows at the resulting widths. The final
   layout keeps the used tracks and the areas of positioned children.
   `subgrid.go` maps child items to the parent's tracks for sizing and
   uses the parent's line positions for layout, adjusting for gaps and edges.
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
| grid line offsets from the explicit start | −10,000 to 10,000 |
| explicit grid tracks per axis and auto-placement spans | 10,000 |
| named grid area cells | 100,000 |
| table columns | 1000 |
| text of all style sheets | 32 MB |

Past the work limit a query returns `ErrTooMuchWork`, and keeps returning it
until the document changes. An error from `Check` is not kept.

## Speed

On an Apple M4, for the page of `BenchmarkLayout` (nested articles, lists and
tables):

| | 100 KB | 1 MB |
|---|---|---|
| first layout | 20 ms, 10 MB kept | 0.2 s, 62 MB kept |
| same query again | 45 ns | 45 ns |
| after a change of a class or a text | 0.2 ms | 5 ms |
| after a change of an element state | 8 ms | 90 ms |
| after a change of the font size of the body | 25 ms | 0.3 s |
| first `innerText` of the body after layout | 0.5 ms | 12 ms |
| `elementFromPoint` | 10 us | 0.1 ms |

Elements with the same rules and the same inherited values share a style.

## Tests

`go test ./engine/layout` covers geometry, text, queries and hostile pages.
`FuzzLayout` is the fuzz target. The WPT layout and `innerText` tests run with
the [conformance tool](../../docs/conformance.md).

## Gaps

- Subgrid supports either or both axes. Baseline sharing across subgrids
  is incomplete. Grid treats `masonry` as `none`. Grid lanes are missing.
- Some spanning track sizes, baseline groups and positioned item alignments
  differ from browsers.
- Multi-column and ruby use block layout.
- Vertical flex, grid and table content still uses the horizontal layout fallback.
- `Range.getClientRects` is not exposed; text fragments do not retain source offsets for partial ranges.
- No `::first-line` or `::first-letter`.
- Bidi is a simplified UAX 9: levels from character classes and `dir`, without
  embeddings, overrides or isolates, and without mirroring.
- `text-transform` has no language rules.
- Quirks mode percentage heights, `fieldset` and `legend`, and most percentage
  heights inside table cells are missing.
- Three-dimensional transforms keep their two-dimensional part.
- Many elements that break a long word with `overflow-wrap: anywhere` cost more
  than linear time, within the work limit.
