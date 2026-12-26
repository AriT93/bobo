# engine/css

CSS for bobo-engine. Parsing and selectors are done. At-rules, properties, the
cascade, the user-agent sheet and the style engine are not started.

## Packages

| Package | Contents |
| --- | --- |
| `syntax` | CSS Syntax 3: tokenizer, parser, nesting, An+B, serialization, stylesheet decoding |
| `selector` | Selectors 4: parsing, specificity, serialization, matching, `:has()`, queries |
| `internal/csstest` | A small test DOM and a reader for WPT files |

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

## Known gaps

- `:visited` never matches, on purpose, and `:link` matches every link.
- `:has()` with `:host` as the anchor looks at the light children of the host.
  The element interface has no way down into a shadow tree.
- `:has-slotted`, class prefix selectors, the `||` combinator and
  `:nth-col()` do not parse.
- `:current`, `:past`, `:future` and `:active-view-transition` parse and never
  match. So do states on pseudo-elements other than `::part()`.
- `unicode-range` values arrive as ordinary tokens. `@font-face` must read them
  from `Declaration.Text`.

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

`csstest.Calls` pulls the literal arguments out of JavaScript test calls. The
selector tests use it for `test_valid_selector` and `test_invalid_selector`.
The same method fits the property tests: `css/*/parsing/*.html` has thousands of
`test_valid_value`, `test_invalid_value`, `test_computed_value` and
`test_shorthand_value` calls. Calls built from variables or template strings
come back as `csstest.Skip`.

Fuzz targets: `FuzzParse` in `syntax` and `FuzzSelector` in `selector`.

## Suggested design for the next steps

This is a proposal. None of it is built.

### Property table

- Put it in `engine/css/property`. Give each longhand a small integer ID, with a
  table of name, inheritance, initial value and grammar.
- Write the grammars in the value definition syntax of the specifications, such
  as `none | <length-percentage [0,inf]>`, and match them with one small engine.
  Add Go parsers for the hard types: colors, `calc()`, images, positions, grid
  lines. The same engine can serve `@property` and `@supports`.
- Take the longest match for `|`, and try unused options in order for `||` and
  `&&`. This avoids backtracking. Emit values in grammar order, which is also
  the order CSSOM wants. Names that are ambiguous in `||`, as in `animation` and
  `list-style`, need custom code.
- Represent a value as a flat list of typed items: keyword, number, dimension,
  string, URL, color, math tree, function with arguments, comma, slash. One
  generic pass can then make lengths, colors and URLs computed. Keep special
  cases, such as `font-size`, `font-weight`, `line-height` and border widths, in
  a per-property hook.
- Most shorthands fit a few patterns: four sides, a pair, or `||` of longhands.
  Only `font`, `background`, `mask`, `flex`, `grid*`, `animation`, `transition`,
  `border-radius`, `border-image` and `all` need custom code.

### Cascade

- Compile each style rule to a bound selector list and a list of longhand
  declarations. Keep a shorthand that contains `var()` as a pending value on
  each of its longhands.
- Sort matched blocks by origin and importance, shadow context, inline style,
  layer, specificity, scope distance and order. Add a block twice if it has
  both normal and important declarations, since layer and context order flip.
- Walk from the strongest block down and keep the first value for each longhand.
  For `revert` and `revert-layer`, search the weaker blocks again. The keyword
  can also come out of a `var()`, so make this lazy.
- Compute properties on demand with an "in progress" mark. This settles the
  order between `font-size`, `line-height`, `em` units and registered custom
  properties, and it finds cycles.
- Substitute `var()` on component values, with a limit on the total number of
  tokens. Exceeding it makes the declaration invalid at computed-value time.
- Share inherited values between parent and child until one changes, and store
  only the other values that are not initial. Do the same for custom properties.
- Inherit through the flat tree: assigned slot first, then parent, then host.

### Style engine

- Cache computed styles by element. On a change, drop the subtree of the
  element. `List.Features` tells whether siblings or, for `:has()`, the whole
  document must go too.
- Reuse a computed style when the parent style and the matched blocks are the
  same. Skip this when `attr()` or a container query took part.
