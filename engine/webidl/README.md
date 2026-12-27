# engine/webidl

A Web IDL parser and a generator of Go bindings for [engine/js](../js).

```
go run ./engine/webidl/webidlgen -package binding -o binding.go \
    -types example.org/dom/api -types-o api.go a.idl b.idl
```

Partials, mixins and typedefs may come from any of the files. The result is two
packages:

| Package | Holds | Imports |
| --- | --- | --- |
| types (`-types-o`) | a Go interface for each interface, callback and set of static members, structs for dictionaries, string types for enumerations, constants | `idl` |
| bindings (`-o`) | the classes, conversions and `Install` | `js`, `bind`, `idl`, types |

A DOM implements the types package and never sees JavaScript. `idl` has the few
types they share. `bind` has the run-time part of the bindings: conversions,
overload resolution, callbacks, collections and DOMException.

`testdata/zoo` is an invented API with every feature: `zoo.idl`, its Go
implementation `zoo.go` and the generated packages. `zoo_test.go` drives it from
scripts. Run `go generate ./engine/webidl` after a change of the generator.

## What the host implements

- Every object has `IDLName`, the name of its most derived interface. It selects
  the class of the wrapper. Objects must be pointers.
- `attribute long x` gives `X() int32` and `SetX(int32) error`. A getter cannot
  fail, unless it returns a promise.
- `undefined f(long a)` gives `F(a int32) error`. Overloads are `F`, `F2`, `F3`
  in the order of the IDL.
- Constructors and static members are in `<Name>Statics`, as `New`, `New2` and so
  on. The host puts a value for each interface in `bind.Host.Statics`, and the
  `bind.Host` in `Realm.Data`. Without it a constructor throws.
- A member that an interface declares again with another signature gets the name
  of the interface before it, as in `BigZooNamedItem`.
- Optional arguments without a default are `idl.Optional`. Nullable values are
  nil: pointers for simple types. Unions are `any` and hold the Go type of the
  member. `any` holds nil, `idl.Undefined`, bool, float64, string or an
  `idl.Opaque`, which stands for an object.
- Indexed access needs `Length`. Named access needs `SupportedNames` and
  `SupportsName`. Unnamed getters, setters and deleters are `Index`, `SetIndex`,
  `Named`, `SetNamed` and `DeleteNamed`.
- `iterable<K, V>` needs `Pairs`. Maplike and setlike need `MapEntries` or
  `SetEntries`, which return an ordered `idl.Map` or `idl.Set`. The methods for
  scripts work on it directly, unless the IDL declares them.
- Errors: `idl.NewDOMException`, `idl.TypeErrorf` and `idl.Error`. The error of a
  callback is the script's exception and may be returned as it is.
- An object that keeps others alive implements `TraceJS(idl.Trace)`. The README
  of `engine/js` has the rules.

## Ownership

Callbacks, objects and `any` values that a method or setter receives belong to
the object it was called on. They live as long as its wrapper, and as long as Go
holds them. So a listener may close over its target without a leak. Two
callbacks for the same function and the same owner are equal in Go, which is
what `removeEventListener` needs. Those given to a constructor belong to the new
object.

Two cases have no owner. Values given to static methods and values from the
result of a callback or promise are roots until Go drops them. Do not store them
in an object that a script reaches: a cycle through them is never freed. The same
holds for a promise that a method returned, until it is settled or dropped. A
promise from an attribute belongs to its object.

## Extended attributes

`SameObject`, `PutForwards`, `Replaceable`, `LegacyUnforgeable`,
`LegacyNullToEmptyString`, `Clamp`, `EnforceRange`, `Exposed`, `Global`,
`LegacyOverrideBuiltIns`, `LegacyUnenumerableNamedProperties` and
`LegacyTreatNonObjectAsNull` work as the standard says. `NewObject` only leaves
a comment in the Go interface. `CEReactions` calls `bind.Host.Reactions` before
and after the member. `Exposed` compares with `Realm.Exposure`, and
`SecureContext` with `Realm.Secure`. `HTMLConstructor`, `LegacyFactoryFunction`,
`Unscopable` and `LegacyLenientThis` work too.

`Reflect` and its relatives from the HTML Standard (`ReflectURL`,
`ReflectSetter`, `ReflectNonNegative`, `ReflectPositive`,
`ReflectPositiveWithFallback`, `ReflectDefault`, `ReflectRange`) write the whole
attribute, so the Go type needs no method for it. These are our own:

- `ReflectEnum=("a", "b")` limits a reflected string to these values.
  `EnumMissing` and `EnumInvalid` give the values for no and for a wrong
  attribute.
- `EventHandler` writes an `on...` attribute.
- `Throws` gives the getter an error result.

## Unsupported

The generator stops with the file and line for all of these:

- namespaces, async iterables, constructor callbacks, inherited attributes and
  stringifier operations with a name
- the types `bigint`, `symbol`, `ObservableArray` and `async_sequence`
- every other extended attribute, such as `LegacyLenientSetter`
- indexed or named properties on a `Global` interface, and indexed deleters
- overloads with different extended attributes
- a nullable `FrozenArray` attribute
- two IDL names that give the same Go name

It also stops at IDL that the standard forbids, such as overloads that no single
argument tells apart, overloads in more than one definition, and a dictionary
that contains itself. The last rule bounds the recursion of the converters:
without such a dictionary a type has a fixed depth, whatever the script passes.

It checks the syntax of what it writes. The Go compiler checks the types.

## Known differences

- `AllowShared` and `AllowResizable` are not supported, so shared and resizable
  buffers throw.
- A buffer is copied, in both directions. Methods that write into the caller's
  buffer need another way.
- A callback interface with constants has a `prototype` property.
- The iterator prototype has no global, but its `next` checks the receiver's
  class as the standard asks.
- An enumeration attribute that is nullable throws for unknown values.
- Callbacks run in the realm in which they were converted, not in that of the
  function. There is no incumbent realm.
- DOMException has a `stack`, and cannot be serialized.
