# engine/html

The [HTML Standard's parser](https://html.spec.whatwg.org/multipage/parsing.html)
and fragment serializer, building `engine/dom` trees.

```go
doc, err := html.Parse(r, html.Options{Scripting: true}) // UTF-8
doc, enc, err := html.ParseBytes(data, sniff, opts)      // sniffs the encoding
f, err := html.ParseFragment(r, element, opts)          // innerHTML
err = html.Serialize(w, node, html.SerializeOptions{})   // innerHTML, getHTML
```

## Parsing with scripts

```go
p := html.NewParser(opts)
status, err := p.Feed(chunk) // and p.Finish() at the end of input
for status == html.Paused {
	script := p.Script() // run it; p.Write is document.write
	status, err = p.Resume()
}
```

The parser stops after each parser-inserted script end tag. The text of nodes
being built is in the tree whenever `Feed`, `Finish` or `Resume` returns.
`Parse`, `ParseFragment` and `ParseBytes` run no scripts.

## Design

The tokenizer is written from the standard and keeps only unconsumed input. The
tree builder started from `golang.org/x/net/html` (see `LICENSE`). Any input,
cut into any chunks, gives the same tree.

## Limits

Hostile input takes time and memory in proportion to its size.

- At 512 open elements a new node is a sibling of the current one, not its
  child, as in Chrome. The oldest entries of the stack of open elements are then
  forgotten, tables and templates last. Balanced markup ends up as usual, but
  content between the end tags of such a deep tree can land higher than in a
  browser. Template contents can still nest, as each is its own tree.
- The list of active formatting elements holds 64 entries. The oldest go first.
- Reopening and cloning formatting elements may cost 100,000 elements and
  attributes plus two for each byte of input. Past that they are not reopened,
  and clones lose their attributes.

The standard has none of these three.

## Differences from the standard

- The limits above.
- `selectedcontent` is filled when parsing ends, not as options arrive.
- `document.write` is only possible while the parser is paused.
- A `<meta>` that changes a guessed encoding makes `ParseBytes` parse again.
  The streaming API expects decoded UTF-8 and cannot.

## Serializing

As the standard warns, some trees do not read back the same: `plaintext`,
misnested links and forms, unclosed comment-like text in scripts, or a line feed
at the start of `pre` and `textarea`.

## Tests

`go test ./engine/html` needs no downloads. It checks deep and hostile input,
timing and chunked against whole input. `FuzzParse` does the last with random
bytes.

The WPT tree construction tests run in the
[conformance scoreboard](../../docs/conformance.md): 1973 of 1973 pass, against
1864 for x/net/html, each also one byte at a time. The tokenizer tests of
html5lib-tests run when `BOBO_HTML5LIB_DIR` names a checkout. CI has none.

## Speed

`BenchmarkParse` on 1 MiB of ordinary markup, Apple M4:

| Parser | Time | Allocated |
|---|---|---|
| engine/html | 22 ms | 58 MB |
| x/net/html | 17 ms | 15 MB |

Most of the difference is the size of `dom.Node`.

## Gaps

- Custom elements are upgraded by a hook after creation, not constructed by the
  parser.
- No parse errors are reported.
- No XML parser here. `engine/web` has one.
