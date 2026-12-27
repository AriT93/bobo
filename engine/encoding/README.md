# engine/encoding

The [WHATWG Encoding Standard](https://encoding.spec.whatwg.org/) and HTML's
encoding sniffing algorithm. Nothing uses the decoders in the browser yet;
`engine/url` uses the encoders for queries (`ParseWithEncoding`).

| Use | Call |
|---|---|
| label to encoding | `Lookup` |
| byte order mark | `BOMSniff`, `Decode` |
| pick a document's encoding | `Sniff`, then restart on a later `<meta>` if tentative |
| TextDecoder | `NewTextDecoder`, `Decoder.Decode(dst, src, stream)` |
| TextEncoder | `EncodeUTF8`, `EncodeInto` |
| forms and URLs | `Encoding.NewEncoder`, `Encode`, `EncodeRune` |

The decoders and encoders are written from the standard. The index tables are
read from `golang.org/x/text/encoding` on first use and corrected: C1 controls
in the single-byte indexes, and private use and GB18030-2005 and -2022 mappings
in gb18030. `TestIndexes` compares each one with a digest of the standard's
file. The label table is our own, as the one in x/text is older.

## Known gaps

- `Sniff` has no user override, no step for the encoding of a same-origin parent
  document and no default by locale. The caller can set `Default`.
- The caller takes the charset parameter out of the Content-Type.
- "Changing the encoding while parsing" belongs to the parser and is not here.
  `MetaCharset` is there for it.
- Decoders write UTF-8. There is no `io.Reader` adapter, and a JavaScript
  TextDecoder has to convert to UTF-16.
- A fatal error carries no byte offset.
- Of WPT `encoding/`, the conformance suites read the data only. Tests that
  compute expectations in script, the encode and decode error pages, the
  stream classes and `idlharness` do not run.
