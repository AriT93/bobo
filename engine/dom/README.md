# engine/dom

A mutable tree after the [DOM Standard](https://dom.spec.whatwg.org/): nodes and
attributes, shadow roots and template contents, live collections, mutation
observers, ranges, node iterators, tree walkers and events. `engine/html` builds
it. It does not import `engine/js`.

```go
doc := dom.NewDocument()
root, _ := doc.CreateElement("html")
err := doc.AppendChild(root) // validity checks fail with a dom.Exception
```

## Design

- One `Node` struct for every kind of node, with the usual parent, child and
  sibling links. Fields are exported for reading and for the parser. Change a
  tree only through methods, or live views and records go wrong.
- A tree and its views belong to one goroutine.
- No method recurses into the tree. Deep trees made by scripts are safe.
- `Root` is cached along the path. A document remembers whether it ever had
  ranges, iterators or observers, so that trees without them are not searched on
  every change. Long attribute lists are indexed.
- Views of descendants are rebuilt on use after any change in the document.
  `ChildNodes` and `Children` only after a change of their own node.
- Ranges, iterators and the items of collections are held weakly. A removed
  subtree is collectable once observers have delivered their records.
- `Wrapper` is the slot for the binding's object. `OnAttach` and `OnDetach` run
  for the node that was inserted or removed, not for its descendants.
- Offsets in character data count UTF-16 units.
- The host delivers mutation records. `MutationObserver.Pending` says which
  observers have records, in order; call `Deliver` from a microtask.

## Garbage collection

Nodes, views, events, observers and records have `TraceJS`, which takes a
`Trace`, an alias that matches the one of `engine/js`.

| Object | Reports |
|---|---|
| node, attribute | group: the root of its tree, through shadow roots and template contents. Keeps its document, listeners and observers |
| `NodeList`, `HTMLCollection` | the tree of its root |
| `Range` | the trees of both ends |
| `NodeIterator`, `TreeWalker` | the trees of the root and the current node |
| `Event` | the trees of its target and path |
| `MutationObserver`, `MutationRecord` | the trees named in records |

An observer does not keep the nodes it watches. A binding must hold a script's
callbacks and filters in Refs that the node, observer, iterator or walker owns,
since a Go func cannot be traced.

## Tests

`go test ./engine/dom` checks the algorithms, tracing, and trees 100,000 levels
deep. `FuzzTree` changes a tree at random and compares links, cached roots,
ranges and live collections with a plain walk. It does not reach shadow roots or
template contents.

## Differences from the standard

- Only HTML documents. `CreateElement` lowercases, and there are no XML
  documents, so `CreateCDATASection` does not refuse.
- Names are checked by the older XML name rules.
- A kind is not a `nodeType`. Use `NodeType` for that number.
- A string cannot hold half a surrogate pair. Splitting one gives U+FFFD.
- A filter that calls its own iterator gets `Reject`, not `InvalidStateError`.
- `Observe` reports empty options as `InvalidStateError`, not a `TypeError`,
  and cannot tell `attributes: false` from an absent `attributes`.
- `AdoptNode` of an attribute takes it off its element. Template contents keep
  the template's document, not a separate inert one.

## Gaps

- `Range` has boundaries, `Collapse`, `SelectNode`, `SelectNodeContents`,
  `CloneRange` and `String`. It lacks `SetStartBefore` and the like, the
  comparisons, `DeleteContents`, `ExtractContents`, `CloneContents`,
  `InsertNode` and `SurroundContents`.
- No `StaticRange` or selection.
- No `querySelector` (see `engine/css/selector`), and no `Element.closest` or
  `matches`. `GetElementById` walks the tree.
- No custom elements: no reactions, `is`, or upgrades.
- No manual slot assignment, `slotchange` or `assignedNodes`.
- Events have no window at the end of the path, no `relatedTarget`, touch
  lists, activation behavior, abort signals or timestamps.
- A node is about 420 bytes. Moving rarely used fields aside would save much.
- With ranges in the document, some changes count siblings. Moving a subtree
  that has children under a very deep node walks the whole path.
- Tracing walks one step for each shadow root or template around a node.
- Nothing here is checked against the WPT DOM tests, which need the bindings.
