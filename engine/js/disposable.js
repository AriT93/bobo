// Realm-wide explicit resource management objects. The closure captures every
// intrinsic before page code can replace it; WeakMaps hold the specification
// state so copying visible properties cannot forge a stack.
(() => {
  const O = Object, W = WeakMap, P = Promise, S = Symbol;
  const define = O.defineProperty, freeze = O.freeze;
  const weakHas = Function.prototype.call.bind(W.prototype.has);
  const weakGet = Function.prototype.call.bind(W.prototype.get);
  const weakSet = Function.prototype.call.bind(W.prototype.set);
  const apply = Reflect.apply;
  const invoke = (fn, receiver, args) => apply(fn, receiver, args);
  const construct = Reflect.construct;
  const set = Reflect.set;
  const TypeErrorIntrinsic = TypeError;
  const ReferenceErrorIntrinsic = ReferenceError;
  const get = Reflect.get;
  const push = Function.prototype.call.bind(Array.prototype.push);
  const pop = Function.prototype.call.bind(Array.prototype.pop);
  const resolve = P.resolve.bind(P);
  const reject = P.reject.bind(P);
  const then = Function.prototype.call.bind(P.prototype.then);
  const dispose = S.dispose || S('dispose');
  const asyncDispose = S.asyncDispose || S('asyncDispose');
  if (!S.dispose) define(S, 'dispose', {value: dispose});
  if (!S.asyncDispose) define(S, 'asyncDispose', {value: asyncDispose});
  define(globalThis, '__boboMakeBuiltin', {value(fn, name, length) {
    const target = (...args) => undefined;
    const builtin = new Proxy(target, {apply(_target, receiver, args) { return apply(fn, receiver, args); }});
    define(builtin, 'name', {value: name, configurable: true});
    define(builtin, 'length', {value: length, configurable: true});
    return builtin;
  }, configurable: true});
  function SuppressedError(error, suppressedValue, message) {
    if (!new.target) typeError('SuppressedError requires new');
    const e = construct(Error, message === undefined ? [] : [message], new.target);
    define(e, 'name', {value: 'SuppressedError', writable: true, configurable: true});
    define(e, 'error', {value: error, writable: true, configurable: true});
    define(e, 'suppressed', {value: suppressedValue, writable: true, configurable: true});
    return e;
  }
  SuppressedError.prototype = Object.create(Error.prototype, {
    constructor: {value: SuppressedError, writable: true, configurable: true}
  });
  define(globalThis, 'SuppressedError', {value: new Proxy(SuppressedError, {}), writable: true, configurable: true});
  const ds = new W, ads = new W;
  const typeError = message => { throw new TypeErrorIntrinsic(message); };
  const referenceError = message => { throw new ReferenceErrorIntrinsic(message); };
  const NativeSuppressedError = globalThis.SuppressedError;
  const state = (map, self, name) => {
    if ((typeof self !== 'object' && typeof self !== 'function') || self === null || !weakHas(map, self)) typeError('Invalid ' + name + ' receiver');
    return weakGet(map, self);
  };
  const isDisposed = (map, self, name) => state(map, self, name).state !== 'pending';
  const add = (map, self, record, name) => {
    const s = state(map, self, name);
    if (s.state !== 'pending') referenceError(name + ' is already disposed');
    push(s.records, record);
  };
  const suppressed = (error, prior) => {
    if (typeof NativeSuppressedError === 'function') return new NativeSuppressedError(error, prior, 'An error was suppressed during disposal');
    const e = new Error('An error was suppressed during disposal');
    define(e, 'error', {value: error, configurable: true, writable: true});
    define(e, 'suppressed', {value: prior, configurable: true, writable: true});
    return e;
  };
  const runSync = s => {
    let error;
    while (s.records.length) {
      const r = pop(s.records);
      try { invoke(r.fn, r.receiver, r.args || []); }
      catch (e) { error = error === undefined ? e : suppressed(e, error); }
    }
    s.state = 'disposed';
    if (error !== undefined) throw error;
  };
  function DisposableStack() {
    if (!new.target) typeError('DisposableStack requires new');
    const proto = new.target.prototype;
    if (proto === null || (typeof proto !== 'object' && typeof proto !== 'function')) Object.setPrototypeOf(this, DisposableStack.prototype);
    ds.set(this, {state: 'pending', records: []});
  }
  function AsyncDisposableStack() {
    if (!new.target) typeError('AsyncDisposableStack requires new');
    const proto = new.target.prototype;
    if (proto === null || (typeof proto !== 'object' && typeof proto !== 'function')) Object.setPrototypeOf(this, AsyncDisposableStack.prototype);
    ads.set(this, {state: 'pending', records: [], promise: undefined});
  }
  const method = (proto, key, fn, length) => {
    const target = (...args) => undefined;
    const builtin = new Proxy(target, {apply(_target, receiver, args) { return apply(fn, receiver, args); }});
    define(builtin, 'name', {value: fn.name, configurable: true});
    define(builtin, 'length', {value: length, configurable: true});
    define(proto, key, {value: builtin, writable: true, configurable: true});
  };
  const disposedGetter = (map, name) => {
    const target = () => false;
    return new Proxy(target, {
      apply(_target, receiver) { return isDisposed(map, receiver, name); },
      get(target, key, receiver) { return key === 'name' ? 'disposed' : get(target, key, receiver); }
    });
  };
  method(DisposableStack.prototype, 'use', function use(value) {
    const s = state(ds, this, 'DisposableStack');
    if (s.state !== 'pending') referenceError('DisposableStack is already disposed');
    if (value === null || value === undefined) return value;
    const fn = value[dispose];
    if (typeof fn !== 'function') typeError('Resource is not disposable');
    push(s.records, {fn, receiver: value}); return value;
  }, 1);
  method(DisposableStack.prototype, 'adopt', function adopt(value, onDispose) {
    if (typeof onDispose !== 'function') typeError('onDispose must be callable');
    add(ds, this, {fn: onDispose, receiver: undefined, args: [value]}, 'DisposableStack'); return value;
  }, 2);
  method(DisposableStack.prototype, 'defer', function defer(onDispose) {
    if (typeof onDispose !== 'function') typeError('onDispose must be callable');
    add(ds, this, {fn: onDispose, receiver: undefined}, 'DisposableStack');
  }, 1);
  method(DisposableStack.prototype, 'dispose', function disposeStack() {
    const s = state(ds, this, 'DisposableStack');
    if (s.state !== 'pending') return;
    s.state = 'disposing'; runSync(s);
  }, 0);
  method(DisposableStack.prototype, 'move', function move() {
    const s = state(ds, this, 'DisposableStack');
    if (s.state !== 'pending') referenceError('DisposableStack is already disposed');
    const moved = new DisposableStack();
    state(ds, moved, 'DisposableStack').records = s.records;
    s.records = []; s.state = 'disposed';
    return moved;
  }, 0);
  const disposed = disposedGetter(ds, 'DisposableStack');
  define(DisposableStack.prototype, 'disposed', {get: disposed, configurable: true});
  define(disposed, 'name', {value: 'disposed', configurable: true});
  define(DisposableStack.prototype, dispose, {value: DisposableStack.prototype.dispose, writable: true, configurable: true});
  if (typeof globalThis.Iterator === 'function') {
    const iteratorPrototype = globalThis.Iterator.prototype;
    method(iteratorPrototype, dispose, function disposeIterator() {
      const close = this.return;
      if (close === null || close === undefined) return undefined;
      if (typeof close !== 'function') typeError('return must be callable');
      const result = invoke(close, this, []);
      if ((typeof result !== 'object' && typeof result !== 'function') || result === null) typeError('iterator return result must be an object');
      return undefined;
    }, 0);
    define(iteratorPrototype[dispose], 'name', {value: '[Symbol.dispose]', configurable: true});
  }
  method(AsyncDisposableStack.prototype, 'use', function use(value) {
    const s = state(ads, this, 'AsyncDisposableStack');
    if (s.state !== 'pending') referenceError('AsyncDisposableStack is already disposed');
    if (value === null || value === undefined) {
      push(s.records, {empty: true});
      return value;
    }
    let fn = value[asyncDispose], async = true;
    if (fn == null) { fn = value[dispose]; async = false; }
    if (typeof fn !== 'function') typeError('Resource is not disposable');
    push(s.records, {fn, receiver: value, async}); return value;
  }, 1);
  method(AsyncDisposableStack.prototype, 'adopt', function adopt(value, onDispose) {
    if (typeof onDispose !== 'function') typeError('onDispose must be callable');
    add(ads, this, {fn: onDispose, receiver: undefined, args: [value], async: true}, 'AsyncDisposableStack'); return value;
  }, 2);
  method(AsyncDisposableStack.prototype, 'defer', function defer(onDispose) {
    if (typeof onDispose !== 'function') typeError('onDispose must be callable');
    add(ads, this, {fn: onDispose, receiver: undefined, async: true}, 'AsyncDisposableStack');
  }, 1);
  method(AsyncDisposableStack.prototype, 'disposeAsync', function disposeAsync() {
    let s;
    try { s = state(ads, this, 'AsyncDisposableStack'); }
    catch (error) { return reject(error); }
    if (s.promise) return s.promise;
    if (s.state !== 'pending') return resolve(undefined);
    s.state = 'disposing';
    if (!s.records.length) {
      s.state = 'disposed';
      s.promise = resolve(undefined);
      return s.promise;
    }
    let error;
    const step = () => {
      if (!s.records.length) { s.state = 'disposed'; if (error !== undefined) throw error; return; }
      const r = pop(s.records);
      if (r.empty) return resolve().then(step);
      let result;
      try { result = invoke(r.fn, r.receiver, r.args || []); }
      catch (e) { error = error === undefined ? e : suppressed(e, error); return step(); }
      return then(resolve(result), () => step(), e => { error = error === undefined ? e : suppressed(e, error); return step(); });
    };
    try { s.promise = resolve(step()); }
    catch (e) { s.promise = reject(e); }
    return s.promise;
  }, 0);
  method(AsyncDisposableStack.prototype, 'move', function move() {
    const s = state(ads, this, 'AsyncDisposableStack');
    if (s.state !== 'pending') referenceError('AsyncDisposableStack is already disposed');
    const moved = new AsyncDisposableStack();
    state(ads, moved, 'AsyncDisposableStack').records = s.records;
    s.records = []; s.state = 'disposed';
    return moved;
  }, 0);
  const asyncDisposed = disposedGetter(ads, 'AsyncDisposableStack');
  define(AsyncDisposableStack.prototype, 'disposed', {get: asyncDisposed, configurable: true});
  define(asyncDisposed, 'name', {value: 'disposed', configurable: true});
  define(AsyncDisposableStack.prototype, asyncDispose, {value: AsyncDisposableStack.prototype.disposeAsync, writable: true, configurable: true});
  try {
    const asyncIteratorPrototype = Object.getPrototypeOf(Object.getPrototypeOf((async function* () {})()));
    method(asyncIteratorPrototype, asyncDispose, function asyncDisposeIterator() {
      const close = this.return;
      if (close === null || close === undefined) return resolve(undefined);
      if (typeof close !== 'function') return reject(new TypeErrorIntrinsic('return must be callable'));
      return then(resolve(invoke(close, this, [])), result => {
        if ((typeof result !== 'object' && typeof result !== 'function') || result === null) throw new TypeErrorIntrinsic('iterator return result must be an object');
        return undefined;
      });
    }, 0);
    define(asyncIteratorPrototype[asyncDispose], 'name', {value: '[Symbol.asyncDispose]', configurable: true});
  } catch (_) {}
  const setFn = (fn, name, length) => {
    define(fn, 'name', {value: name, configurable: true});
    define(fn, 'length', {value: length, configurable: true});
    return fn;
  };
  for (const [proto, name] of [[DisposableStack.prototype, 'DisposableStack'], [AsyncDisposableStack.prototype, 'AsyncDisposableStack']]) {
    define(proto, 'constructor', {value: name === 'DisposableStack' ? DisposableStack : AsyncDisposableStack, writable: true, configurable: true});
    define(proto, S.toStringTag, {value: name, configurable: true});
  }
  for (const [fn, name, length] of [[DisposableStack, 'DisposableStack', 0], [AsyncDisposableStack, 'AsyncDisposableStack', 0], [DisposableStack.prototype.use, 'use', 1], [DisposableStack.prototype.adopt, 'adopt', 2], [DisposableStack.prototype.defer, 'defer', 1], [DisposableStack.prototype.dispose, 'dispose', 0], [DisposableStack.prototype.move, 'move', 0], [AsyncDisposableStack.prototype.use, 'use', 1], [AsyncDisposableStack.prototype.adopt, 'adopt', 2], [AsyncDisposableStack.prototype.defer, 'defer', 1], [AsyncDisposableStack.prototype.disposeAsync, 'disposeAsync', 0], [AsyncDisposableStack.prototype.move, 'move', 0]]) setFn(fn, name, length);
  define(DisposableStack, 'prototype', {value: DisposableStack.prototype, writable: false});
  define(AsyncDisposableStack, 'prototype', {value: AsyncDisposableStack.prototype, writable: false});
  const DisposableStackBuiltin = new Proxy(DisposableStack, {});
  const AsyncDisposableStackBuiltin = new Proxy(AsyncDisposableStack, {});
  define(DisposableStack.prototype, 'constructor', {value: DisposableStackBuiltin, writable: true, configurable: true});
  define(AsyncDisposableStack.prototype, 'constructor', {value: AsyncDisposableStackBuiltin, writable: true, configurable: true});
  define(globalThis, 'DisposableStack', {value: DisposableStackBuiltin, writable: true, configurable: true});
  define(globalThis, 'AsyncDisposableStack', {value: AsyncDisposableStackBuiltin, writable: true, configurable: true});
  const fromAsync = async function fromAsync(items, mapFn, thisArg) {
    if (mapFn !== undefined && typeof mapFn !== 'function') throw new TypeErrorIntrinsic('mapFn must be callable');
    const C = this, max = 9007199254740991, maxArrayLength = 4294967295;
    let result, index = 0;
    const append = async (value, awaitInput) => {
      if (awaitInput) value = await value;
      const mapped = mapFn === undefined ? value : await invoke(mapFn, thisArg, [value, index]);
      define(result, String(index++), {value: mapped, writable: true, enumerable: true, configurable: true});
    };
    if (items === null || items === undefined) throw new TypeErrorIntrinsic('items must be iterable or array-like');
    const asyncMethod = items[S.asyncIterator];
    if (asyncMethod != null) {
      if (typeof asyncMethod !== 'function') throw new TypeErrorIntrinsic('@@asyncIterator must be callable');
      const iterator = invoke(asyncMethod, items, []);
      if ((typeof iterator !== 'object' && typeof iterator !== 'function') || iterator === null) throw new TypeErrorIntrinsic('iterator must be an object');
      let constructable = false;
      try { construct(function () {}, [], C); constructable = true; } catch (_) {}
      result = constructable ? new C() : new Array();
      let done = false;
      try {
        while (true) {
          const next = iterator.next;
          if (typeof next !== 'function') throw new TypeErrorIntrinsic('next must be callable');
          const step = await invoke(next, iterator, []);
          if ((typeof step !== 'object' && typeof step !== 'function') || step === null) throw new TypeErrorIntrinsic('iterator result must be an object');
          if (step.done) { done = true; break; }
          await append(step.value, false);
        }
      } catch (error) {
        if (!done) {
          const close = iterator.return;
          if (close != null) {
            if (typeof close !== 'function') throw new TypeErrorIntrinsic('return must be callable');
            try {
              const closed = await invoke(close, iterator, []);
              if ((typeof closed !== 'object' && typeof closed !== 'function') || closed === null) throw new TypeErrorIntrinsic('iterator return result must be an object');
            } catch (_) {}
          }
        }
        throw error;
      }
    } else {
      const syncMethod = items[S.iterator];
      if (syncMethod != null) {
        if (typeof syncMethod !== 'function') throw new TypeErrorIntrinsic('@@iterator must be callable');
        const iterator = invoke(syncMethod, items, []);
        if ((typeof iterator !== 'object' && typeof iterator !== 'function') || iterator === null) throw new TypeErrorIntrinsic('iterator must be an object');
        let constructable = false;
        try { construct(function () {}, [], C); constructable = true; } catch (_) {}
        result = constructable ? new C() : new Array();
        let done = false;
        try {
          while (true) {
            const next = iterator.next;
            if (typeof next !== 'function') throw new TypeErrorIntrinsic('next must be callable');
            const step = invoke(next, iterator, []);
            if ((typeof step !== 'object' && typeof step !== 'function') || step === null) throw new TypeErrorIntrinsic('iterator result must be an object');
            if (step.done) { done = true; break; }
            await append(step.value, true);
          }
        } catch (error) {
          if (!done) {
            const close = iterator.return;
            if (close != null) {
              if (typeof close !== 'function') throw new TypeErrorIntrinsic('return must be callable');
              const closed = invoke(close, iterator, []);
              if ((typeof closed !== 'object' && typeof closed !== 'function') || closed === null) throw new TypeErrorIntrinsic('iterator return result must be an object');
              await closed;
            }
          }
          throw error;
        }
      } else {
        const length = +items.length;
        if (length > max) throw new RangeError('array-like length exceeds maximum safe integer');
        const count = Number.isNaN(length) || length <= 0 ? 0 : Math.floor(length);
        let constructable = false;
        try { construct(function () {}, [], C); constructable = true; } catch (_) {}
        if (!constructable && count > maxArrayLength) throw new RangeError('array-like length exceeds array limit');
        result = constructable ? new C(count) : new Array(count);
        for (let i = 0; i < count; i++) await append(items[i], true);
      }
    }
    if (!set(result, 'length', index)) throw new TypeErrorIntrinsic('could not set length');
    return result;
  };
  define(fromAsync, 'length', {value: 1, configurable: true});
  Object.setPrototypeOf(fromAsync, Function.prototype);
  define(Array, 'fromAsync', {value: fromAsync, writable: true, configurable: true});
})();
