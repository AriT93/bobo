package webidl_test

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"

	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/webidl/bind"
	"github.com/AriT93/bobo/engine/webidl/testdata/zoo"
	"github.com/AriT93/bobo/engine/webidl/testdata/zoo/binding"
)

// page is a runtime whose global object is a zoo.World.
type page struct {
	*js.Runtime
	t         *testing.T
	rl        *js.Realm
	world     *zoo.World
	reactions reactions
	panics    int
}

type reactions struct{ depth, runs int }

func (r *reactions) Push() { r.depth++ }
func (r *reactions) Pop()  { r.depth--; r.runs++ }

const helpers = `
const { is } = Object, json = JSON.stringify;
function same(got, want) { if (!is(got, want)) throw new Error('got ' + String(got) + ', want ' + String(want)) }
function eq(got, want) { same(json(got), json(want)) }
function fails(f, name, text = '') {
  try { f() } catch (e) {
    if (e.name != name || !e.message.includes(text)) throw new Error('got ' + e.name + ': ' + e.message + ', want ' + name)
    return e
  }
  throw new Error('no ' + name + ' from ' + f)
}
`

func newPage(t *testing.T, exposure string, opt js.Options) *page {
	t.Helper()
	p := &page{t: t, world: zoo.NewWorld()}
	opt.OnPanic = func(any, []byte) { p.panics++ }
	r, err := js.New(opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	p.Runtime = r
	err = r.Do(context.Background(), func() error {
		p.rl, err = p.realm(exposure, p.world)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (p *page) realm(exposure string, world *zoo.World) (*js.Realm, error) {
	rl, err := p.NewRealm()
	if err != nil {
		return nil, err
	}
	rl.Exposure = exposure
	rl.Data = &bind.Host{Reactions: &p.reactions, Statics: map[string]any{"Animal": &zoo.AnimalStatics{}, "Dog": zoo.DogStatics{}}}
	if err := rl.SetGlobal(binding.Classes["World"], world); err != nil {
		return nil, err
	}
	if err := binding.Install(rl); err != nil {
		return nil, err
	}
	_, err = rl.Eval("helpers.js", helpers)
	return rl, err
}

// run runs a script. A module of its own keeps its names apart.
func (p *page) run(src string) {
	p.t.Helper()
	err := p.Do(context.Background(), func() error {
		if _, err := p.rl.Eval("test.js", "{"+src+"\n}"); err != nil {
			return err
		}
		return p.Checkpoint()
	})
	var e *js.Exception
	if errors.As(err, &e) {
		p.t.Fatalf("%v\n%s", e, e.Stack)
	} else if err != nil {
		p.t.Fatal(err)
	}
}

func (p *page) stats() (s js.Stats) {
	p.t.Helper()
	if err := p.Do(context.Background(), func() error { p.Collect(); s = p.Stats(); return nil }); err != nil {
		p.t.Fatal(err)
	}
	return s
}

func TestInterfaces(t *testing.T) {
	p := newPage(t, "Window", js.Options{})
	p.run(`
let a = new Animal('rex', { name: 'n', tags: ['x', 'y'] });
same(Object.getPrototypeOf(a), Animal.prototype);
same(Object.prototype.toString.call(a), '[object Animal]');
same(String(a), 'animal rex');
same(a.name, 'rex'); a.name = 5; same(a.name, '5');
same(a.parent, null); same(a.age, 3);
a.label = null; same(a.label, ''); a.label = 'null'; same(a.label, 'null');
a.name = null; same(a.name, 'null');
let set = Object.getOwnPropertyDescriptor(Animal.prototype, 'name').set;
set.call(a); same(a.name, 'undefined'); fails(() => set.call({}, 1), 'TypeError');
same(set.name, 'set name'); same(set.length, 1);
(function () { 'use strict'; fails(() => { a.parent = 1 }, 'TypeError') })();
// Inheritance, constructors and new.target.
let d = new Dog; same(d instanceof Animal, true); same(d.name, 'dog');
same(Object.getPrototypeOf(Dog), Animal); same(Dog.length, 0); same(Animal.length, 1);
class Pup extends Dog { get extra() { return 1 } }
let pup = new Pup; same(pup.extra, 1); same(pup.speak(), 'woof'); same(pup.constructor, Pup);
fails(() => Dog(), 'TypeError'); fails(() => new Tags, 'TypeError', 'Illegal constructor');
fails(() => new Animal, 'TypeError', '1 argument');
same(new Animal({ name: 'z' }).name, 'from z'); // the overload with a dictionary
// Constants.
same(Animal.LEGS, 4); same(a.LEGS, 4); same(Animal.HUGE, 4294967295); same(Animal.RATIO, -0.5); same(Animal.ALIVE, true);
Animal.LEGS = 5; same(Animal.LEGS, 4); same(Filter.REJECT, 2);
// Static members, mixins, partials and exposure.
same(Animal.count, 2); same(Animal.parse('p').name, 'p'); same(Animal.parse.call(null, 'p').name, 'p'); same('parse' in a, false);
same(a.legs, 4); same('windowOnly' in a, true); same('workerOnly' in a, false);
let desc = Object.getOwnPropertyDescriptor(Animal.prototype, 'run');
same(desc.enumerable && desc.writable && desc.configurable, true); same(desc.value.length, 1);
// SameObject, PutForwards, Replaceable, LegacyUnforgeable, NewObject.
same(a.tags, a.tags); a.tags.foo = 1; same(a.tags.foo, 1);
a.style = 'p q'; same(a.style.value, 'p q'); same(a.style.length, 2);
Object.defineProperty(a, 'style', { value: 1 }); 
let r = new Animal('r'); r.age = 'old'; same(r.age, 'old'); same(delete r.age, true); same(r.age, 3);
let u = Object.getOwnPropertyDescriptor(a, 'trusted'); same(u.configurable, false); same(u.set, undefined);
same(u.get, Object.getOwnPropertyDescriptor(d, 'trusted').get); same('trusted' in Animal.prototype, false);
same(a.clone() === a.clone(), false); same(a.clone(1).name, 'undefined true');
// Enumerations.
a.mood = 'happy'; a.mood = 'angry'; same(a.mood, 'happy'); a.mood = ''; same(a.mood, '');
// Frozen arrays change identity only with their contents.
let traits = d.traits; eq(traits, ['a', 'b']); same(Object.isFrozen(traits), true); same(d.traits, traits);
d.append(new Animal('kid')); same(d.traits === traits, false); eq(d.traits, ['a', 'b', 'kid']);
// Any and callbacks come back as they were.
let o = {}; a.data = o; same(a.data, o); a.data = a; same(a.data, a); a.data = undefined; same(a.data, undefined); a.data = null; same(a.data, null);
let s = Symbol(); a.data = s; same(a.data, s); a.data = 12n; same(a.data, 12n); a.data = 'x'; same(a.data, 'x');
let f = () => 'sad'; a.chooser = f; same(a.chooser, f); a.chooser = null; same(a.chooser, null);
fails(() => { a.chooser = 1 }, 'TypeError', 'not a function');
a.onfeed = 1; same(a.onfeed, null); a.onfeed = o; same(a.onfeed, o); a.feed('x'); a.onfeed = f; a.feed('x');
// The global object.
same(self, globalThis); same(Object.getPrototypeOf(globalThis), World.prototype); same(l('5'), 5); same(l.call(undefined, 6), 6);
`)
	if p.reactions.depth != 0 || p.reactions.runs != 5 {
		t.Errorf("reactions %+v", p.reactions)
	}
	w := newPage(t, "Worker", js.Options{})
	w.run(`same(typeof Filter, 'undefined'); let a = new Animal('x'); same('windowOnly' in a, false); same('workerOnly' in a, true)`)
}

func TestConversions(t *testing.T) {
	p := newPage(t, "Window", js.Options{})
	p.run(`
same(b(200), -56); same(b(-129), 127); same(o(-1), 255); same(o('0x10'), 16); same(s(32768), -32768); same(us(65537), 1);
same(l(2 ** 32 + 5), 5); same(l(NaN), 0); same(l(Infinity), 0); same(l(-1.9), -1); same(l(2 ** 53 * 3), 0); same(ul(-1), 4294967295);
same(ll(2 ** 63), -(2 ** 63)); same(ll(-(2 ** 63) - 2048), 2 ** 63 - 2048); same(ull(-1), 2 ** 64); same(l(null), 0); same(l(undefined), 0);
same(Object.is(l(-0), 0), true);
fails(() => l(Symbol()), 'TypeError'); fails(() => l(1n), 'TypeError'); fails(() => l(), 'TypeError', '1 argument');
same(l({ valueOf() { return 7 } }), 7);
same(cll(1e300), 2 ** 53 - 1); same(cll(-Infinity), 1 - 2 ** 53); same(cll(2.5), 2); same(cll(NaN), 0);
same(ell(2 ** 53 - 1), 2 ** 53 - 1); fails(() => ell(2 ** 53), 'TypeError', 'range'); fails(() => ell(-1), 'TypeError'); fails(() => ell(NaN), 'TypeError'); same(ell(-0.5), 0);
same(f(1.1), Math.fround(1.1)); fails(() => f(NaN), 'TypeError'); fails(() => f(1e300), 'TypeError'); same(uf(1e300), Infinity);
same(d(1.1), 1.1); fails(() => d(Infinity), 'TypeError', 'finite'); same(ud(NaN), NaN); same(ud(-0), -0);
same(bool('false'), true); same(bool(''), false);
same(str('\ud800x\u{1f600}\0'), '\ud800x\u{1f600}\0'); same(usv('\ud800x\u{1f600}'), '\ufffdx\u{1f600}'); same(str(null), 'null');
same(bytes('\xff\0a'), '\xff\0a'); fails(() => bytes('\u0100'), 'TypeError', 'byte'); fails(() => str(Symbol()), 'TypeError');
same(nl(null), null); same(nl(undefined), null); same(nl('3'), 3);
let x = {}; same(obj(x), x); fails(() => obj(1), 'TypeError'); same(anything(x), x);
same(mood('sad'), 'sad'); fails(() => mood('Sad'), 'TypeError', 'Mood');
// Sequences.
let set = new Set([1, x, 's', null, undefined]); let list = seq(set); same(list.length, 5); same(list[1], x); same(list[4], undefined);
same(Array.isArray(list), true); fails(() => seq('ab'), 'TypeError', 'iterable'); fails(() => seq({}), 'TypeError', 'iterable'); fails(() => seq(), 'TypeError');
eq(deep([[1, '2'], new Set([3]), []]), [[1, 2], [3], []]); same(deep(null), null);
fails(() => seq({ [Symbol.iterator]() { return 1 } }), 'TypeError'); fails(() => seq({ [Symbol.iterator]() { return { next() { return 1 } } } }), 'TypeError');
fails(() => seq({ [Symbol.iterator]() { throw new RangeError('it') } }), 'RangeError', 'it');
// Records take own enumerable properties in order.
let proto = { p: 1 }; let ob = Object.create(proto, { hidden: { value: 1 } }); ob.b = '1'; ob.a = 2; ob[0] = 3;
eq(rec(ob), { 0: 3, b: 1, a: 2 }); fails(() => rec(1), 'TypeError'); fails(() => rec({ [Symbol()]: 1 }), 'TypeError');
eq(Object.keys(rec(new Proxy({ k: 1 }, {}))), ['k']);
// Dictionaries: defaults, order of access, inheritance, errors.
let got = options({ name: 'n' });
eq(got, { id: 7, mood: 'sad', tags: [], either: 'x', loud: false, name: 'n', nested: { deep: 3 }, weight: null });
let order = []; options(new Proxy({ name: 1 }, { get(t, k) { order.push(k); return t[k] } }));
eq(order, ['id', 'extra', 'mood', 'onfeed', 'tags', 'either', 'friend', 'limit', 'loud', 'name', 'nested', 'weight']);
fails(() => options({}), 'TypeError', "required member 'name'"); fails(() => options(1), 'TypeError', 'dictionary'); fails(() => options(null), 'TypeError', 'name');
fails(() => options({ name: 1, mood: 'x' }), 'TypeError', "member 'mood'"); fails(() => options({ name: 1, limit: -1 }), 'TypeError', 'range');
let an = new Dog, cb = () => {}; got = options({ name: 1, friend: an, extra: cb, onfeed: cb, either: 1.5, nested: { deep: '4' }, weight: 2 });
same(got.friend, an); same(got.extra, cb); same(got.onfeed, cb); same(got.either, 1); same(got.nested.deep, 4); same(got.weight, 2);
// Unions.
same(either(an), an); same(either(1), '1'); same(either({ toString() { return 's' } }), 's');
same(which(an), 'animal dog'); same(which(cb), 'listener'); same(which(['a', 1]), '[]string [a 1]'); same(which({ a: 1 }), '[]idl.Pair[string,int32] [{a 1}]');
same(which(1.5), 'float64 1.5'); same(which(true), 'bool true'); same(which('t'), 'string t'); same(which(null), '<nil> <nil>'); same(which(5n), 'string 5');
same(which(undefined), '<nil> <nil>');
same(maybe(undefined), 'idl.Undefined'); same(maybe(null), '<nil>'); same(maybe(1), 'int32'); fails(() => maybe(), 'TypeError');
same(config(), 'api.Nested'); same(config(null), 'api.Nested'); same(config({}), 'api.Nested'); same(config(1), 'string');
let n = 0; same(which({ get [Symbol.iterator]() { n++; return [].values }, length: 0 }), '[]string []'); same(n, 1);
// Only attributes take any value for a LegacyTreatNonObjectAsNull callback.
handle(null); handle(undefined); handle(cb); fails(() => handle(1), 'TypeError', 'function'); fails(() => handle({}), 'TypeError', 'function');
marks.add(-0); same(Object.is([...marks][0], 0), true); same(marks.has(-0), true); marks.add(NaN); marks.add(NaN); same(marks.size, 2);
// Optional arguments and their defaults.
same(defaults(), '<nil> +Inf sad 1 {0 false}'); same(defaults(undefined, undefined, undefined, undefined, undefined), '<nil> +Inf sad 1 {0 false}');
same(defaults('s', 1, null, 'z', 0), 's 1 none z {0 true}');
// Buffers.
let bytes8 = new Uint8Array([1, 2, 3, 4]).subarray(1, 3); let back = buffer(bytes8); same(back instanceof Uint8Array, true); eq([...back], [2, 3]);
same(buffer(new ArrayBuffer(3)).byteLength, 3); same(buffer(new DataView(new ArrayBuffer(8), 2, 3)).byteLength, 3);
same(buffer(new Float64Array([1.5]))[0], 1.5); fails(() => buffer({}), 'TypeError', 'ArrayBuffer');
for (let b of [new SharedArrayBuffer(8), new ArrayBuffer(8, { maxByteLength: 16 })])
  for (let v of [b, new Uint8Array(b), new DataView(b)]) fails(() => buffer(v), 'TypeError');
same(bufferOrText(new Uint8Array([7]).buffer), 'ArrayBuffer[7]'); same(bufferOrText(new Uint8Array([7])), '7');
same(new Animal('a').run(1000), undefined);
fails(() => an.append({}), 'TypeError', 'Animal'); fails(() => an.append(Object.create(an)), 'TypeError'); fails(() => an.append(an.tags), 'TypeError');
`)
	p.run("globalThis.a = new Animal('a'); a.run(1000)")
	p.run("fails(() => a.run(1, 40000), 'TypeError', 'parameter 2')")
}

func TestOverloads(t *testing.T) {
	p := newPage(t, "Window", js.Options{})
	p.run(`
let d = new Dog;
same(d.speak(), 'woof'); same(d.speak(2), 'long 2'); same(d.speak('x'), 'string x 1'); same(d.speak('x', 3), 'string x 3');
same(d.speak(5, 6), 'string 5 6'); same(d.speak(d), 'animal dog 0'); same(d.speak(d, 1, 2, 3), 'animal dog 3');
same(d.speak([1, 2]), 'list [1 2]'); same(d.speak(() => {}), 'listener'); same(d.speak({ deep: 1 }, 0), 'options 1 false');
same(d.speak(null, true), 'options 3 true'); same(d.speak('x', undefined), 'string x 1'); same(d.speak(true), 'string true 1');
same(d.speak({}), 'string [object Object] 1');
let calls = 0; d.speak({ get [Symbol.iterator]() { calls++; return Array.prototype.values }, length: 0 }); same(calls, 1);
// Arguments before the one that decides are converted first, and once.
let log = [], arg = (n, x) => ({ toString() { log.push(n); return n }, get [Symbol.iterator]() { log.push('iterator'); return x } });
same(pair(arg('a'), arg('b', [].values)), 'a list []'); same(log.join(), 'a,iterator');
same(pair('x', 1), 'x number 1'); same(pair('x', d), 'x animal dog'); fails(() => pair(Symbol(), arg('b')), 'TypeError'); same(log.length, 2);
fails(() => pair('x', { [Symbol.iterator]: 1 }), 'TypeError', 'Symbol.iterator');
same(skip(undefined, d), 'animal dog, 1st {0 false}'); same(skip('2', d), 'animal dog, 1st {2 true}'); same(skip(1), 'boolean {1 true} {false false}');
// Undefined selects an optional argument, but not a variadic one.
same(mark(undefined), 'animal'); same(mark(1), 'numbers 1'); same(mark(), 'numbers 0'); same(mark(1, undefined === 1), 'numbers 2');
`)
}

func TestExceptions(t *testing.T) {
	p := newPage(t, "Window", js.Options{})
	p.run(`
let a = new Animal('a');
let e = fails(() => a.fail('NotFoundError'), 'NotFoundError', 'failed');
same(e instanceof DOMException, true); same(e instanceof Error, true); same(e.code, 8); same(e.stack.includes('test.js'), true);
same(Object.prototype.toString.call(e), '[object DOMException]'); same(String(e), 'NotFoundError: failed'); same(DOMException.NOT_FOUND_ERR, 8);
fails(() => a.fail('type'), 'TypeError', 'bad type'); fails(() => a.fail('range'), 'RangeError'); fails(() => a.fail('plain'), 'Error', 'plain');
fails(() => a.append(a), 'HierarchyRequestError'); fails(() => Animal.parse(''), 'SyntaxError'); fails(() => a.crash(), 'Error', 'internal');
let m = new DOMException('msg', 'DataCloneError'); same(m.code, 25); same(m.name, 'DataCloneError'); same(exception(m), m); same(new DOMException().name, 'Error');
fails(() => exception(new Error), 'TypeError');
// The error of a callback passes through unchanged.
let mine = { mine: 1 }; try { choose(() => { throw mine }); throw 1 } catch (x) { same(x, mine) }
fails(() => choose(() => 'odd'), 'TypeError', 'Mood'); same(choose((m) => m[1]), 'sad');
// Host code does not use what scripts can change.
let id = Object.getPrototypeOf(DOMException.prototype);
Error = TypeError = Promise = Array = Object = undefined; globalThis.DOMException = null;
Array_ = [].constructor; Array_.prototype[Symbol.iterator] = null; Array_.prototype.push = null; Function_ = (() => {}).constructor; Function_.prototype.call = null;
try { a.fail('AbortError') } catch (x) { same(x.name, 'AbortError') }
try { a.fail('type') } catch (x) { same(x.name, 'TypeError') }
same(rec({ a: 1 }).a, 1); same(options({ name: 'x' }).name, 'x'); same(anything(1), 1);
let it = headers.entries(); same(it.next().done, true);
`)
	if p.panics != 1 {
		t.Error("panics reported:", p.panics)
	}
}

func TestCallbacks(t *testing.T) {
	p := newPage(t, "Window", js.Options{})
	p.run(`
let a = new Animal('a'), log = [];
let f = function (animal, note, ...rest) { log.push(this === a, animal === a, note, ...rest) };
a.addListener('x', f); a.addListener('x', f); a.addListener('x', null); a.feed('x'); eq(log, [true, true, 'x', 1, 'two', null]);
a.addListener('', f); a.feed(''); eq(log.splice(6), [true, true, undefined, 1, 'two', null]);
a.removeListener('x', f); a.feed('x'); same(log.length, 6);
// In a constructor there is no object yet that could own the callback.
let b = new Animal({ name: 'b', onfeed: f, extra: f }); same(b.data, f); b.feed('feed'); same(log.length, 12);
b.removeListener('feed', f); b.feed('feed'); same(log.length, 12);
// Callback interfaces.
same(filter({ acceptAnimal(x) { return x.name == 'filtered' && this.k }, k: 9 }), 9); same(filter(function (x) { return this === globalThis ? 1 : 2 }), 1);
fails(() => filter(1), 'TypeError', 'object'); fails(() => filter({}), 'TypeError', 'acceptAnimal');
let n = 0; filter({ get acceptAnimal() { n++; return () => 1 } }); same(n, 1);
fails(() => filter({ get acceptAnimal() { throw new RangeError } }), 'RangeError');
// Callbacks that change the list, re-enter or remove themselves.
a.addListener('y', function g() { a.removeListener('y', g); a.addListener('y', f); a.feed('z') }); a.feed('y'); a.feed('y');
`)
}

func TestPromises(t *testing.T) {
	p := newPage(t, "Window", js.Options{})
	p.run(`
globalThis.log = [];
let note = (k) => [(v) => log.push(k + ' ' + v), (e) => log.push(k + ' error ' + (e && e.name || e))];
later(Promise.resolve(1)).then(...note('a')); later(5).then(...note('b')); later(Promise.reject('no')).then(...note('c'));
later({ then(r) { r(7) } }).then(...note('d')); later(Promise.resolve(Symbol())).then(...note('e'));
failLater(true, 1).then(...note('f')); failLater().then(...note('g')); failLater.call(1, false, 1).then(...note('g2')); failLater(false, 1).then(...note('h'));
load((u) => u.length).then(...note('i')); load(() => { throw new RangeError }).then(...note('j')); load(async () => 9).then(...note('k'));
let a = new Animal('a'); same(a.ready, a.ready); same(a.ready instanceof Promise, true); a.ready.then(...note('l'));
Object.getOwnPropertyDescriptor(Animal.prototype, 'ready').get.call({}).then(...note('m'));
`)
	err := p.Do(context.Background(), func() error { p.world.Pending.Reject(errors.New("host")); return p.Checkpoint() })
	if err != nil {
		t.Fatal(err)
	}
	p.run(`log.sort(); eq(log, ['a 2', 'b 6', 'c error no', 'd 8', 'e error TypeError', 'f error AbortError', 'g error TypeError',
 'g2 error TypeError', 'h error Error', 'i 3', 'j error RangeError', 'k 9', 'm error TypeError'])`)
}

func TestCollections(t *testing.T) {
	p := newPage(t, "Window", js.Options{})
	p.run(`
let a = new Animal('a'), b = new Dog, t = a.tags;
// Indexed properties.
t[0] = 'x'; t[1] = 5; same(t[1], '5'); same(t.length, 2); same(t[2], undefined); same(2 in t, false); same(1 in t, true); same(t.item(9), null);
eq([...t], ['x', '5']); eq(Object.keys(t), ['0', '1']); eq([...t.entries()], [[0, 'x'], [1, '5']]); same(Tags.prototype.values, Array.prototype.values);
same(Tags.prototype[Symbol.iterator], Array.prototype[Symbol.iterator]); let seen = []; t.forEach((v, i, o) => seen.push(v, i, o === t)); eq(seen, ['x', 0, true, '5', 1, true]);
fails(() => { t[9] = 1 }, 'IndexSizeError'); (function () { 'use strict'; fails(() => { delete t[0] }, 'TypeError') })(); same(delete t[7], true);
// Named properties.
zoo.rex = a; zoo['b c'] = b; same(zoo.rex, a); same(zoo[1], b); same(zoo.length, 2); eq(Object.keys(zoo), ['0', '1', 'rex', 'b c']); same('rex' in zoo, true);
eq([...zoo].length, 2); same(zoo.namedItem('none'), null); fails(() => { zoo.length = 5 }, 'TypeError', 'Animal'); same(zoo.length, 2);
let derived = Object.create(zoo); derived.rex = 1; same(derived.rex, 1); same(zoo.rex, a); zoo[7] = 1; same(zoo[7], undefined); fails(() => { zoo.x = 1 }, 'TypeError', 'Animal');
same(delete zoo.rex, true); same(zoo.rex, undefined); same(delete zoo.nothing, true); same(typeof zoo.namedItem, 'function');
zoo.namedItem = b; same(typeof zoo.namedItem == 'function' || zoo.namedItem === b, true);
let g = bigZoo; g.tags = a; g.length = b; same(g.tags, a.tags); same(g.length, b); eq(Object.keys(g), ['0', '1']); same(g.namedItem('tags'), a.tags);
same(Zoo.prototype.namedItem.call(g, 'tags'), a); same(Object.getOwnPropertyDescriptor(g, 'tags').enumerable, false);
// Iterables with keys.
headers.append('k', 'v'); headers.append('k2', 'v2'); eq([...headers], [['k', 'v'], ['k2', 'v2']]); eq([...headers.keys()], ['k', 'k2']); eq([...headers.values()], ['v', 'v2']);
same(Headers.prototype.entries, Headers.prototype[Symbol.iterator]); let it = headers.entries(); same(Object.prototype.toString.call(it), '[object Headers Iterator]');
same(it[Symbol.iterator](), it); fails(() => it.next.call({}), 'TypeError'); it.next(); headers.append('k3', 'v3'); eq([...it].length, 2); same(it.next().done, true);
seen = []; headers.forEach(function (v, k, o) { seen.push(this.n, v, k, o === headers) }, { n: 1 }); same(seen.length, 12); fails(() => headers.forEach(1), 'TypeError');
// Maps and sets.
same(ages.set('a', '1'), ages); ages.set('b', 2); same(ages.get('a'), 1); same(ages.get('z'), undefined); same(ages.has('b'), true); same(ages.size, 2);
seen = []; for (let [k, v] of ages) { seen.push(k); if (k == 'a') { ages.delete('a'); ages.set('c', 3) } } eq(seen, ['a', 'b', 'c']);
ages.clear(); eq([...ages], [['cleared', 1]]); fails(() => ages.set('a'), 'TypeError', '2 argument');
same(fixedAges.get(NaN), 'nan'); same(fixedAges.get('k'), null); same('set' in fixedAges, false);
same(herd.add(a), herd); herd.add(a); herd.add(b); same(herd.size, 2); same(herd.has(b), true); eq([...herd].length, 2); same([...herd.keys()][0], a);
same([...herd.entries()][0][1], a); same(herd.delete(a), true); same(herd.delete(a), false); herd.clear(); herd.add(a); same(Herd.prototype.keys === Herd.prototype.values, false); fails(() => herd.add({}), 'TypeError');
let left = 3; for (let x of herd) { same(x, a); if (--left == 0) break; herd.clear(); herd.add(a) } same(left, 0); // as with a Set
`)
}

// TestRealms uses the same objects from two realms.
func TestRealms(t *testing.T) {
	p := newPage(t, "Window", js.Options{})
	err := p.Do(context.Background(), func() error {
		other, err := p.realm("Window", zoo.NewWorld())
		if err != nil {
			return err
		}
		if err := p.rl.Set(p.rl.Global(), "other", other.Global()); err != nil {
			return err
		}
		_, err = p.rl.Eval("test.js", `
let a = new Animal('a'), b = new other.Animal('b');
same(b instanceof Animal, false); same(b instanceof other.Animal, true); a.append(b); same(b.parent, a);
same(other.Object.getPrototypeOf(b), other.Animal.prototype); same(other.which(a), 'animal a');
let e; try { b.append(a) } catch (x) { e = x } same(e instanceof other.DOMException, true)`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

const garbage = `for (let i = 0; i < N; i++) {
  let a = new Animal('a'), b = new Dog, c = new Animal({ name: 'c', onfeed: () => a, extra: { a } });
  a.append(b); b.append(c); a.addListener('x', () => c); b.onfeed = () => a; b.data = { a, b }; c.chooser = () => b;
  a.tags.owner = a; b.ready.then(() => b); b.ready.b = b; c.traits.length;
  a.it = ages.entries(); a.it2 = headers.entries(); a.it2.a = a;
}`

func TestGarbage(t *testing.T) {
	p := newPage(t, "Window", js.Options{})
	n := "2000"
	if testing.Short() {
		n = "200"
	}
	p.run("zoo; headers; ages; bigZoo; herd; let N = 1;" + garbage)
	before := p.stats()
	for range 3 {
		p.run("let N = " + n + ";" + garbage)
	}
	runtime.GC()
	after := p.stats()
	if after.Wrappers != before.Wrappers || after.Heap > before.Heap+64<<10 {
		t.Errorf("before %+v, after %+v", before, after)
	}
	// What the world holds stays, with what scripts added to it.
	p.run(`{ let a = new Animal('a'), kid = new Dog; a.append(kid); kid.mark = 1; zoo.a = kid; herd.add(a); a.mark = 2; a.addListener('x', () => { a.mark++ }) }`)
	p.stats()
	p.run(`same(zoo.a.mark, 1); same(zoo.a.parent.mark, 2); zoo.a.parent.feed('x'); same([...herd][0].mark, 3); delete zoo.a; herd.clear()`)
	if s := p.stats(); s.Wrappers != before.Wrappers {
		t.Errorf("before %+v, at the end %+v", before, s)
	}
}

// TestLimits runs the bindings out of memory and time at many points.
func TestLimits(t *testing.T) {
	src := "{let N = 1e9;" + garbage + "}"
	for i := range 12 {
		p := newPage(t, "Window", js.Options{MemoryLimit: int64(1200+i*37) << 10})
		p.Do(context.Background(), func() error { // keeps all, so that it runs out
			_, err := p.rl.Eval("x.js", "let all = []; for (;;) { let a = new Animal('x'); all.push(a, options({ name: 'x', extra: a }), a.ready, a.traits, [...headers]) }")
			if err == nil || !strings.Contains(err.Error(), "out of memory") {
				t.Errorf("got %v", err)
			}
			return nil
		})
		p.Close()
		p = newPage(t, "Window", js.Options{})
		ctx, cancel := context.WithCancel(context.Background())
		n := 0
		p.world.Herd() // the world is not used from here on
		err := p.Do(ctx, func() error {
			fn, err := p.rl.NewFunction("tick", 0, func(*js.Call) (js.Value, error) {
				if n++; n > i*7 {
					cancel()
				}
				return js.Value{}, nil
			})
			if err != nil {
				return err
			}
			if err := p.rl.Set(p.rl.Global(), "tick", fn); err != nil {
				return err
			}
			_, err = p.rl.Eval("x.js", strings.Replace(src, "a.append(b);", "tick(); a.append(b); a.addListener('t', () => { for (;;) tick() }); try { a.feed('t') } catch {} finally { tick() }", 1))
			return err
		})
		if !errors.Is(err, js.ErrInterrupted) {
			t.Errorf("got %v", err)
		}
		cancel()
		p.stats()
	}
}

// TestHostile re-enters and destroys things from every conversion.
func TestHostile(t *testing.T) {
	p := newPage(t, "Window", js.Options{})
	p.run(`
let bad = [() => { throw 'x' }, () => { for (let i = 0; i < 50; i++) new Animal('g'); return 1 }, () => a.append(new Dog), () => { a.removeListener('x', f); a = new Dog }];
let a = new Dog, f = () => {};
for (let g of bad) for (let i = 0; i < 3; i++) {
  let o = { valueOf: g, toString: g, get name() { return g() }, get [Symbol.iterator]() { g(); return function* () { yield g(); yield o } } };
  let p = new Proxy(o, { get: (t, k) => { g(); return t[k] }, ownKeys: () => { g(); return ['a', 'a2'] }, getOwnPropertyDescriptor: () => { g(); return { value: 1, enumerable: true, configurable: true } } });
  for (let v of [o, p, g]) for (let call of [() => l(v), () => str(v), () => seq(v), () => rec(v), () => options(v), () => which(v), () => new Animal(v), () => a.speak(v), () => a.speak(v, v),
    () => { a.name = v }, () => { a.style = v }, () => { a.age = v }, () => { a.data = v }, () => filter(v), () => choose(v), () => later(v).catch(() => {}), () => load(v).catch(() => {}),
    () => headers.append(v, v), () => ages.set(v, v), () => fixedAges.get(v), () => { a.tags[0] = v }, () => { zoo.q = v }, () => headers.forEach(v), () => a.tags.forEach(v),
    () => herd.add(v), () => new DOMException(v, v), () => buffer(v), () => Reflect.construct(Animal, ['n'], v), () => a.addListener('x', v), () => a.feed('x')])
    try { call() } catch {}
}
// A chain of re-entry through callbacks ends with an error.
let deep = 0; let e = fails(() => (function again() { deep++; choose(again) })(), 'InternalError', 'stack'); same(deep > 5, true);
let r = new Dog; r.addListener('x', () => r.feed('x')); fails(() => r.feed('x'), 'InternalError', 'stack');
`)
	p.stats()
}

// TestDropped passes large objects that Go does not keep. The Go collector
// sees only small Refs, so it would come too late by itself.
func TestDropped(t *testing.T) {
	p := newPage(t, "Window", js.Options{MemoryLimit: 32 << 20})
	p.run("let a = new Animal('a'); for (let i = 0; i < 2000; i++) { anything(new ArrayBuffer(1 << 20)); a.data = [new ArrayBuffer(1 << 20)] }")
}

// Host functions that call each other through callbacks, without a script in
// between, end with an error and not with the process.
func TestHostRecursion(t *testing.T) {
	p := newPage(t, "Window", js.Options{})
	p.run(`
let a = new Animal('a');
a.addListener('x', a.feed.bind(a, 'x')); fails(() => a.feed('x'), 'InternalError', 'stack overflow');
a.onfeed = a.feed.bind(a, 'y'); fails(() => a.feed('y'), 'InternalError', 'stack overflow');
a.onfeed = null; a.feed('y');
let f = filter.bind(null, { get acceptAnimal() { return f } }); fails(f, 'InternalError', 'stack overflow');
let o = {}; o[Symbol.iterator] = seq.bind(null, o); fails(() => seq(o), 'InternalError', 'stack overflow');
let r = new Proxy({}, { ownKeys: () => rec(r) }); fails(() => rec(r), 'InternalError', 'stack overflow');
let n = { toString: null }; n.toString = str.bind(null, n); fails(() => str(n), 'InternalError', 'stack overflow');
let d = {}; Object.defineProperty(d, 'id', { get: options.bind(null, d) }); fails(() => options(d), 'InternalError', 'stack overflow');
let u = {}; Object.defineProperty(u, Symbol.iterator, { get: which.bind(null, u) }); fails(() => which(u), 'InternalError', 'stack overflow');
`)
}
