# engine/css

CSS for bobo-engine: parsing, selectors, at-rules, properties, the cascade, the
user agent sheet and a style engine that computes styles on demand. There is no
layout and no script.

## Packages

| Package | Contents |
| --- | --- |
| `syntax` | CSS Syntax 3: tokenizer, parser, nesting, An+B, serialization, stylesheet decoding |
| `selector` | Selectors 4: parsing, specificity, serialization, matching, `:has()`, queries |
| `sheet` | At-rules, media and supports conditions, `@import` requests, compiled declarations |
| `property` | Property table, value grammars, shorthands, `calc()`, colors, units |
| `style` | Cascade, `var()`, computed values, user agent sheet, the engine |
| `internal/csstest` | A small test DOM and a reader for WPT files |

## Using the engine

```go
e := style.New(style.Options{})
s := sheet.Parse(css, sheet.Options{})
sheet.LoadImports(s, base, sheet.Options{}, fetch) // only if it has @import
e.AddSheet(s, style.Author, nil, media)            // nil: the document tree
c := e.Style(element)
c.Get("display")        // as getComputedStyle
c.Keyword("visibility") // without serializing
e.PseudoStyle(element, "::before").Get("content")
```

Add sheets in document order. `host` is the shadow host for a sheet inside a
shadow tree. Style attributes and presentational hints are read from the
elements.

After a change to the tree, an attribute or an element state call `Invalidate`,
and every style is computed again when asked for. To keep more, ask
`Dependencies` what the change can reach, `Restyle` those elements from the top
down, and `Forget` those that left the tree. `engine/layout` does this.
`AddSheet`, `ClearSheets` and `SetEnvironment` invalidate by themselves.

Elements that match the same rules, carry the same declarations and inherit the
same values share one `Computed`.

An engine is not safe for concurrent use. A compiled `sheet.Sheet` can be shared
by those that do not change it.

`Sheet.ParseRule` and `SetSelectors` are for the object model. After a rule was
put at the end of a sheet, `AddRules` updates the index and tells which elements
it can matter to. After any other change
call `ClearSheets` and add the sheets again.

Computed values do no layout. Percentages, `auto` and grid tracks stay as they
are. `Color.SRGB` gives any computed color in sRGB.

## What the DOM must provide

`selector.Element` in `selector/element.go` is the contract. The points that are
easy to get wrong:

- One comparable value per element. Elements are map keys.
- Return a plain `nil`, never a nil pointer inside the interface.
- `ParentElement` is nil at the top of a shadow tree. `ShadowHost` then gives
  the host. It must work for every element in the tree, not only the top one.
- `AssignedSlot` must return the slot for closed shadow roots too.
- `Attr` and `EachAttr` take and give namespace URIs. Use "" for none.
- `States` returns dynamic states. `AttrStates` derives the ones that follow
  from markup. It ignores user changes, custom validity and radio groups.
- Optional interfaces: `Rooter` (tells the document element from a detached
  one), `Directioner` (needed for `dir=auto`), `CustomStater` (`:state()`).

Call `Matcher.Reset` after any DOM or state change. A `Matcher` is not safe for
concurrent use. Parsed selectors are immutable and can be shared.

## Decisions to keep

- The parser reports no errors for a sheet. It recovers as the specification
  says. Nesting stops at `syntax.MaxDepth` for values and half of that for
  rules. Code that walks values may recurse because of this limit.
- Rule blocks are already split into declarations and nested rules, in source
  order. The parser does not know which at-rules or properties exist. Dropping
  unknown ones is the job of the next layer.
- `Declaration.Text` is the source text. Custom properties serialize from it.
  Check them with `syntax.ValidDeclarationValue`, which the parser does not do.
- `@charset` rules are dropped. `syntax.Decode` handles the encoding.
- `&` stays unresolved after parsing. Call `List.Bind` with the parent rule's
  bound list. Use the bound list to match and the unbound one for
  `selectorText`. Unbound `&` matches the scoping root with specificity zero.
- Parse nested rules with `selector.Nested`, and rules directly in `@scope`
  with `selector.Scoped`. The matcher does not check that an element is inside
  the scope. The cascade must do that.
- `Matcher.Host` is the host of the shadow tree a sheet belongs to. Set it, and
  `Scope`, before matching rules from that sheet.
- `Complex.Pseudo` names the pseudo-element a selector styles. `Matches` and
  the query methods ignore such selectors. `MatchesComplex` does not, so the
  caller must compare `Pseudo`.
- `Complex.Key` gives a rule bucket. Keys are lowercase, so look up lowercase
  names and let the matcher check case. Host, slotted and part selectors have
  their own buckets because their subject is outside the sheet's tree.
- `Enter` and `MayMatch` are the ancestor filter. It has false positives only.
- Matching time is polynomial. After `memoAfter` steps in one call, results are
  remembered. `:has()` runs forward from its anchor and tests each compound
  about once per element until `Reset`.
- `SerializeIdent` escapes the non-ASCII code points that stopped being name
  characters in 2023. CSSOM does not, but then the output would not parse.

## Limits on hostile input

- One `var()` result holds at most 65536 tokens and 2 MiB, one element 1048576
  substituted tokens, and a chain of custom properties 256 links. Over a limit,
  or in a cycle, the value is invalid at computed time.
- Grammar matching backtracks within a step budget that grows with the length of
  the value. A value holds at most 20000 tokens.
- Math functions nest 32 deep and hold 512 terms. `color-mix()` nests 16 deep.
- `@import` goes 8 deep, with 64 requests and 16 MiB in all.
- A sheet set indexes at most 524288 selectors.

`var()` in a shorthand is parsed again for each element it applies to, so a long
value there costs time on every match.

## Missing

Properties:

- `mask*`, `offset*`, `anchor-*`, `position-area`, scroll snap, scroll margin
  and padding, scroll and view timelines, `view-transition-*`, `ruby-*`,
  `hanging-punctuation`, `initial-letter`, `text-box*`, `math-*`,
  `field-sizing`, `zoom` and most SVG properties are not in the table. Unknown
  properties are dropped.
- `display-outside: newline` and other rarely used forms.

Values:

- Relative colors (`from`), `contrast-color()`, `device-cmyk()`.
- `palette-mix()`, `shape()`, `symbols()` in `list-style`, `filter()` as an
  image, `light-dark()` of images.
- `attr()` outside `content`, `if()`, `sibling-index()`, typed arithmetic.
- `ex`, `ch`, `cap`, `ic` and `lh` for `normal` are fixed ratios of the font
  size. The font size does not shrink for `monospace`.
- Serialization differs from browsers in some corners. Scale percentages and
  default gradient arguments are kept as written.

Computed values:

- `content` keeps `attr()` and `counter()`. Layout evaluates them.
- Counters, list numbering and text decoration propagation are not computed.
- `text-align: match-parent` stays as written.

Cascade and rules:

- No animations or transitions, so `@keyframes` is stored and not applied, and
  `@starting-style` is dropped.
- `@font-face` descriptors are kept as text. `unicode-range` is not parsed.
- `@page` and `@counter-style` are kept for the object model and do nothing.
- `@font-feature-values`, `@font-palette-values`, `@position-try` and
  `@view-transition` are dropped.
- Container queries match only through the `Options.Container` hook. Nothing
  here evaluates their conditions.
- `::part()` through `exportparts` is not forwarded.
- An `@scope` without a start is scoped to the root of the tree, not to the
  parent of its `style` element.
- `CSS.supports` with two arguments has no own function.
- Without `details` slots, text directly inside a closed `details` is not
  hidden by the user agent sheet. The consumer must skip it.

Selectors:

- `:visited` never matches, on purpose, and `:link` matches every link.
- `:has()` with `:host` as the anchor looks at the light children of the host.
  The element interface has no way down into a shadow tree.
- `:has-slotted`, class prefix selectors, the `||` combinator and
  `:nth-col()` do not parse.
- `:current`, `:past`, `:future` and `:active-view-transition` parse and never
  match. So do states on pseudo-elements other than `::part()`.

User agent sheet and hints (`style/ua.css`, `style/quirks.css`, `style/ua.go`),
compared with the Rendering section of the HTML standard. Left out:

- `br` and `wbr` line breaking (`display-outside`). Generated content stands in.
- `li { text-align: match-parent }`, which computes to itself here.
- `th` centring only when the parent has the initial `text-align`. It is always
  centred.
- The quirks margin rules, which depend on text siblings.
- The `body` `link`, `vlink` and `alink` colors and the margins set by a
  containing `iframe` or `frame`.
- Base appearance `select`, `::picker`, `:autofill` and `:host summary` rules.
- The ISO-8859-8 bidi rules.

Kept although the standard does not have them: a gray table border color, which
cells inherit, as browsers do.

## Tests

Plain `go test ./engine/css/...` needs no network. Three variables turn on more:

| Variable | Points to |
| --- | --- |
| `BOBO_WPT_DIR` | a web-platform-tests checkout |
| `BOBO_CSS_PARSING_TESTS_DIR` | a css-parsing-tests checkout |
| `BOBO_CSS_BENCH_FILE` | a large stylesheet, for the benchmarks |

Keep all three outside the repository. For example, under `~/.cache/bobo-css`:

```
git clone --depth 1 --filter=blob:none --no-checkout https://github.com/web-platform-tests/wpt.git wpt
git -C wpt sparse-checkout set --cone css dom/nodes html/rendering
git -C wpt checkout
git clone --depth 1 https://github.com/CourtBouillon/css-parsing-tests
curl -o bootstrap.css https://cdn.jsdelivr.net/npm/bootstrap@5.3.3/dist/css/bootstrap.css
```

`csstest.Calls` pulls the literal arguments out of JavaScript test calls. Calls
built from variables or template strings are skipped. Two tests count results
per spec directory, and fail below a floor:

| Test | WPT calls | Passed | Failed | Skipped |
| --- | --- | --- | --- | --- |
| `property.TestWPTParsing` | valid, invalid and shorthand values | 5137 | 602 | 1287 |
| `style.TestWPTComputed` | computed values | 2117 | 814 | 528 |

Set `BOBO_CSS_VERBOSE` to a directory name, such as `css-color`, and run with
`-v` to list its failures. Many computed failures need layout. The shorthand
calls only check that the value parses.

Fuzz targets: `FuzzParse` in `syntax`, `FuzzSelector` in `selector` and
`FuzzStyle` in `style`.
