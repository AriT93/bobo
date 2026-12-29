package js

// The body is compiled at first use. Its only authorities are the realm
// intrinsics passed to the factory by the native entry point.
const fromAsyncFactory = `((define, apply, construct, set, asyncIteratorKey, iteratorKey, A, TE, toString, floor, min) => async function fromAsync(items, mapFn, thisArg) {
  if (mapFn !== undefined && typeof mapFn !== "function") throw new TE("mapFn must be callable");
  if (items === null || items === undefined) throw new TE("items must be iterable or array-like");
  const C = this;
  const make = (args) => construct(C, args);
  const closeAfterError = async (iterator, error, asyncIterator) => {
    let close;
    try { close = iterator.return; } catch (_) { throw error; }
    if (close !== null && close !== undefined && typeof close === "function") {
      try {
        let closed = apply(close, iterator, []);
        if (asyncIterator) closed = await closed;
        if ((typeof closed !== "object" && typeof closed !== "function") || closed === null) throw error;
      } catch (_) {}
    }
    throw error;
  };
  let result, index = 0;
  const append = async (value, awaitValue) => {
    if (awaitValue) value = await value;
    const mapped = mapFn === undefined ? value : await apply(mapFn, thisArg, [value, index]);
    define(result, toString(index++), { value: mapped, writable: true, enumerable: true, configurable: true });
  };
  const asyncMethod = items[asyncIteratorKey];
  if (asyncMethod !== null && asyncMethod !== undefined) {
    if (typeof asyncMethod !== "function") throw new TE("@@asyncIterator must be callable");
    const iterator = apply(asyncMethod, items, []);
    if ((typeof iterator !== "object" && typeof iterator !== "function") || iterator === null) throw new TE("iterator must be an object");
    result = make([]);
    const next = iterator.next;
    if (typeof next !== "function") throw new TE("next must be callable");
    for (;;) {
      const step = await apply(next, iterator, []);
      if ((typeof step !== "object" && typeof step !== "function") || step === null) throw new TE("iterator result must be an object");
      if (step.done) break;
      const value = step.value;
      try { await append(value, false); } catch (error) { return closeAfterError(iterator, error, true); }
    }
  } else {
    const syncMethod = items[iteratorKey];
    if (syncMethod !== null && syncMethod !== undefined) {
      if (typeof syncMethod !== "function") throw new TE("@@iterator must be callable");
      const iterator = apply(syncMethod, items, []);
      if ((typeof iterator !== "object" && typeof iterator !== "function") || iterator === null) throw new TE("iterator must be an object");
      result = make([]);
      const next = iterator.next;
      if (typeof next !== "function") throw new TE("next must be callable");
      for (;;) {
        const step = apply(next, iterator, []);
        if ((typeof step !== "object" && typeof step !== "function") || step === null) throw new TE("iterator result must be an object");
        if (step.done) break;
        const value = step.value;
        try { await append(value, true); } catch (error) { return closeAfterError(iterator, error, false); }
      }
    } else {
      const n = +items.length;
      const length = n !== n || n <= 0 ? 0 : min(floor(n), 9007199254740991);
      result = make([length]);
      for (let i = 0; i < length; i++) await append(items[i], true);
    }
  }
  if (!set(result, "length", index, result)) throw new TE("Unable to set result length");
  return result;
})`

func installFromAsync(rl *Realm) error {
	array, err := rl.Get(rl.Global(), "Array")
	if err != nil {
		return err
	}
	var helper Value
	var helperRaw raw
	var built bool
	get := func(path ...string) (Value, error) {
		v := rl.Global()
		var e error
		for _, key := range path {
			v, e = rl.Get(v, key)
			if e != nil {
				return Undefined, e
			}
		}
		return v, nil
	}
	define, err := get("Object", "defineProperty")
	if err != nil {
		return err
	}
	apply, err := get("Reflect", "apply")
	if err != nil {
		return err
	}
	construct, err := get("Reflect", "construct")
	if err != nil {
		return err
	}
	symbol, err := rl.Get(rl.Global(), "Symbol")
	if err != nil {
		return err
	}
	asyncIteratorKey, err := rl.Get(symbol, "asyncIterator")
	if err != nil {
		return err
	}
	iteratorKey, err := rl.Get(symbol, "iterator")
	if err != nil {
		return err
	}
	set, err := get("Reflect", "set")
	if err != nil {
		return err
	}
	primitives := make([]Value, 0, 11)
	primitives = append(primitives, define, apply, construct, set, asyncIteratorKey, iteratorKey, array)
	for _, key := range []string{"TypeError", "String"} {
		v, e := rl.Get(rl.Global(), key)
		if e != nil {
			return e
		}
		primitives = append(primitives, v)
	}
	for _, path := range [][]string{{"Math", "floor"}, {"Math", "min"}} {
		v, e := get(path...)
		if e != nil {
			return e
		}
		primitives = append(primitives, v)
	}
	fn, err := rl.NewFunction("fromAsync", 1, func(c *Call) (Value, error) {
		if !built {
			factory, e := rl.Eval("bobo:Array.fromAsync", fromAsyncFactory)
			if e != nil {
				return Undefined, e
			}
			args := make([]Value, len(primitives))
			for i := range args {
				args[i] = c.Kept(i)
			}
			helper, e = rl.Call(factory, Undefined, args...)
			if e != nil {
				return Undefined, e
			}
			helperRaw = rl.hold(rl.r.raw(helper))
			built = true
		}
		helper = rl.r.own(rl.r.dup(helperRaw))
		constructor := c.This()
		if !rl.Runtime().IsConstructor(constructor) {
			constructor = c.Kept(6)
		}
		args := []Value{c.Arg(0), c.Arg(1), c.Arg(2)}
		return rl.Call(helper, constructor, args...)
	}, primitives...)
	if err != nil {
		return err
	}
	return rl.Define(array, "fromAsync", fn, Configurable|Writable)
}
