package js

// Wrappers of Go objects and the garbage collection that spans both sides.
// README.md explains the design.

import (
	"reflect"
	"runtime"
	"weak"

	"modernc.org/libc"

	q "modernc.org/libquickjs"
)

// Tracer is implemented by wrapped Go objects that keep other wrapped objects
// alive. Without it an object keeps only its own Refs alive.
type Tracer interface {
	// TraceJS reports the object's edges. It runs during garbage collection
	// and must not use the runtime or change anything.
	TraceJS(Trace)
}

// Trace takes the edges of one object. It is an alias, so that a package can
// implement Tracer with an alias of its own and need not import this one.
type Trace = interface {
	// Group puts the object in a group whose members live and die together.
	// The key is any comparable value. A DOM node names the root of its tree.
	Group(key any)
	// Keep says that target lives as long as the object. The target is a
	// wrapped Go object or the key of a group. Anything else is ignored, so an
	// object that has no wrapper is not traced through.
	Keep(target any)
}

type trace struct {
	groups map[any][]*cell
	keeps  []keep
	from   *cell
}

type keep struct {
	from *cell
	to   any
}

func (t *trace) Group(key any) { t.groups[key] = append(t.groups[key], t.from) }

func (t *trace) Keep(target any) { t.keeps = append(t.keeps, keep{t.from, target}) }

// cell is the Go side of a JavaScript object that this package made: the
// wrapper of a Go object, the anchor of a realm, or the holder of a function.
type cell struct {
	r     *Runtime
	index int
	kind  cellKind
	class *Class
	obj   any
	realm *Realm
	fn    func(*Call) (Value, error)
	kept  int // values kept by a function
	data  any // of NewFunctionFor

	// value is the wrapper, borrowed. handle is the object to reference to
	// keep the cell alive.
	value, handle raw

	held  []raw   // owned references, all reported to the collector
	slots []*slot // owned references that a Ref can release
	edges []raw   // owned references that exist during a collection only
	refs  map[uintptr]weak.Pointer[Ref]
	cache map[string]cached
	pins  int

	// outer stands for the global object of an anchor. inner is the anchor that
	// an outerCell leads to, if any.
	outer, inner *cell
}

type cellKind uint8

const (
	wrapperCell cellKind = iota
	anchorCell
	functionCell
	outerCell // see SetOuter
)

func (r *Runtime) newCell(kind cellKind) *cell {
	c := &cell{r: r, kind: kind}
	if n := len(r.freeCell); n > 0 {
		c.index = r.freeCell[n-1]
		r.freeCell = r.freeCell[:n-1]
		r.cells[c.index] = c
	} else {
		c.index = len(r.cells)
		r.cells = append(r.cells, c)
	}
	return c
}

// drop cuts the cell's ties to Go objects. The pending cleanups of its Refs
// still refer to it, and must not keep the Refs alive through its object.
func (c *cell) drop() {
	for _, s := range c.slots {
		s.dead = true
	}
	if c.outer != nil && c.outer.inner == c {
		c.outer.inner = nil
	}
	c.outer, c.inner = nil, nil
	c.held, c.edges, c.slots, c.refs, c.cache, c.obj, c.fn, c.data = nil, nil, nil, nil, nil, nil, nil, nil
}

// attach makes v the JavaScript object of c. The object's opaque value is the
// index plus one, so that zero means none.
func (r *Runtime) attach(c *cell, v raw) {
	c.value, c.handle = v, v
	q.XJS_SetOpaque(r.tls, v, uintptr(c.index+1))
}

func (r *Runtime) isHost(v raw) bool {
	if v.Ftag != q.EJS_TAG_OBJECT {
		return false
	}
	id := at[q.TJSObject](address(v)).Fclass_id
	return uint32(id) == classIDs.plain || uint32(id) == classIDs.exotic
}

// hostCell returns the cell of an object of our own classes.
func (r *Runtime) hostCell(v raw) *cell {
	if i := int(at[q.TJSObject](address(v)).Fu.Fopaque); i > 0 && i <= len(r.cells) {
		return r.cells[i-1]
	}
	return nil
}

// wrapperOf returns the cell of a wrapper or of a global object, or nil.
func (r *Runtime) wrapperOf(v raw) *cell {
	if v.Ftag != q.EJS_TAG_OBJECT {
		return nil
	}
	if !r.isHost(v) {
		c := r.globals[address(v)]
		if c != nil && c.kind == outerCell && c.inner != nil {
			return c.inner
		}
		return c
	}
	if c := r.hostCell(v); c != nil && c.kind == wrapperCell {
		return c
	}
	return nil
}

// finalize runs when the collector frees one of our objects, or for a function
// holder when its last reference goes.
func finalize(_ *libc.TLS, rt uintptr, v raw) {
	r := byRT(rt)
	c := r.hostCell(v)
	if c == nil {
		return
	}
	if c.obj != nil {
		delete(r.wrappers, c.obj)
	}
	held, edges, slots, cache := c.held, c.edges, c.slots, c.cache
	r.cells[c.index] = nil
	r.freeCell = append(r.freeCell, c.index)
	c.drop()
	if c.kind == anchorCell {
		c.realm.gone()
	}
	for _, list := range [][]raw{held, edges} {
		for _, v := range list {
			r.free(v)
		}
	}
	for _, s := range slots {
		r.free(s.v)
	}
	for _, e := range cache {
		r.free(e.v)
	}
}

// mark reports the references a cell owns to the QuickJS collector.
func mark(t *libc.TLS, rt uintptr, v raw, fn uintptr) {
	r := byRT(rt)
	c := r.hostCell(v)
	if c == nil {
		return
	}
	for _, list := range [][]raw{c.held, c.edges} {
		for _, v := range list {
			q.XJS_MarkValue(t, rt, v, fn)
		}
	}
	for _, s := range c.slots {
		q.XJS_MarkValue(t, rt, s.v, fn)
	}
	for _, e := range c.cache {
		q.XJS_MarkValue(t, rt, e.v, fn)
	}
}

// Collect runs a full garbage collection. It is normally not needed.
func (r *Runtime) Collect() {
	r.check()
	r.collect()
}

func (r *Runtime) collect() { r.collectOnce(false) }

func (r *Runtime) collectOnce(again bool) {
	if r.collecting {
		return
	}
	r.collecting = true
	defer func() { r.collecting = false }()
	r.heap.want = false
	r.drainDropped()
	if r.trace() {
		q.XJS_RunGC(r.tls, r.rt)
	}
	r.untrace()
	// Go sees a Ref as a few bytes, whatever it holds. So when memory gets
	// short, have Go find the Refs that nothing uses.
	if uintptr(r.used()) > r.heap.limit/2 && r.newRefs > 0 && !again {
		runtime.GC()
		r.dropUnused()
		r.newRefs = 0
		r.collecting = false
		r.collectOnce(true)
		return
	}
	r.heap.due = r.nextGC()
}

// dropUnused releases the Refs that Go has collected, without waiting for their
// cleanups.
func (r *Runtime) dropUnused() {
	var list []*slot
	for s := range r.roots {
		if s.ref.Value() == nil {
			list = append(list, s)
		}
	}
	for _, c := range r.cells {
		if c == nil {
			continue
		}
		for _, s := range c.slots {
			if s.ref.Value() == nil {
				list = append(list, s)
			}
		}
	}
	for _, s := range list {
		r.dropSlot(s)
	}
}

// nextGC gives the heap size for the next collection: half as much again as
// now, but no more than half way to the limit.
func (r *Runtime) nextGC() uintptr {
	used := uintptr(r.used())
	grow := max(used/2, firstGC)
	if used < r.heap.limit {
		grow = min(grow, max((r.heap.limit-used)/2, r.heap.limit/64))
	}
	return used + grow
}

// trace asks every wrapped object for its edges and adds them to the
// JavaScript heap as counted references. A panic in host code gives false:
// the edges are then incomplete and a collection could free live objects.
func (r *Runtime) trace() (ok bool) {
	defer func() {
		if p := recover(); p != nil {
			r.reportPanic(p)
			ok = false
		}
	}()
	t := &trace{groups: map[any][]*cell{}}
	for _, c := range r.cells {
		if c == nil || c.obj == nil {
			continue
		}
		if o, ok := c.obj.(Tracer); ok {
			t.from = c
			o.TraceJS(t)
		}
	}
	for _, g := range t.groups {
		for i, c := range g {
			r.edge(c, g[(i+1)%len(g)])
		}
	}
	for _, k := range t.keeps {
		if c := r.wrappers[k.to]; c != nil {
			r.edge(k.from, c)
		} else if g := t.groups[k.to]; len(g) > 0 {
			r.edge(k.from, g[0])
		}
	}
	return true
}

func (r *Runtime) edge(from, to *cell) {
	if from != to {
		from.edges = append(from.edges, r.dup(to.handle))
	}
}

func (r *Runtime) untrace() {
	for _, c := range r.cells {
		if c == nil || c.edges == nil {
			continue
		}
		edges := c.edges
		c.edges = nil
		for _, v := range edges {
			r.free(v)
		}
	}
}

func validObject(obj any) bool {
	v := reflect.ValueOf(obj)
	return v.Kind() == reflect.Pointer && !v.IsNil()
}

// Wrap returns the wrapper of obj, a non-nil pointer. The first call makes it,
// in this realm and with the given class. Later calls give the same object
// from any realm.
func (rl *Realm) Wrap(class *Class, obj any) (Value, error) {
	c, err := rl.wrap(class, obj, nil)
	if err != nil {
		return Value{}, err
	}
	return rl.r.own(rl.r.dup(c.face())), nil
}

// Wrapped returns the wrapper of obj if it has one.
func (r *Runtime) Wrapped(obj any) (Value, bool) {
	r.check()
	c := r.wrappers[obj]
	if c == nil {
		return Value{}, false
	}
	return r.own(r.dup(c.face())), true
}

func (rl *Realm) wrap(class *Class, obj any, proto *raw) (*cell, error) {
	r, ctx := rl.r, rl.use()
	if !validObject(obj) {
		panic(usageError("Wrap needs a non-nil pointer"))
	}
	if c := r.wrappers[obj]; c != nil {
		if proto != nil && q.XJS_SetPrototype(r.tls, ctx, c.value, *proto) < 0 {
			return nil, rl.exception()
		}
		return c, nil
	}
	info, err := rl.classInfo(class)
	if err != nil {
		return nil, err
	}
	if proto == nil {
		proto = &info.proto
	}
	id := classIDs.plain
	if class.exotic() != nil {
		id = classIDs.exotic
	}
	v := q.XJS_NewObjectProtoClass(r.tls, ctx, *proto, id)
	if v.Ftag == q.EJS_TAG_EXCEPTION {
		return nil, rl.exception()
	}
	c := r.newCell(wrapperCell)
	c.class, c.obj, c.realm = class, obj, rl
	r.attach(c, v)
	// The wrapper owns itself. So it dies in a collection only, which sees
	// the edges of the Go side, and never by reference counting.
	c.held = []raw{v, r.dup(rl.keeper)}
	r.wrappers[obj] = c
	for _, m := range info.own {
		if err := rl.defineMember(ctx, v, m); err != nil {
			// Forget the incomplete wrapper. A collection frees it.
			delete(r.wrappers, obj)
			c.obj = nil
			return nil, err
		}
	}
	return c, nil
}

// Unwrap returns the Go object of a wrapper and its class. It gives nil for
// other values.
func (r *Runtime) Unwrap(v Value) (any, *Class) {
	if c := r.wrapperOf(r.raw(v)); c != nil {
		return c.obj, c.class
	}
	return nil, nil
}

// Pin keeps the wrapper of obj alive, and all it keeps alive, until Unpin has
// been called as often. The host pins what is alive for its own reasons, such
// as the current document or a request in flight.
func (r *Runtime) Pin(obj any) error {
	r.check()
	c := r.wrappers[obj]
	if c == nil {
		return usageError("Pin needs a wrapped object")
	}
	if c.pins++; c.pins == 1 {
		r.dup(c.handle)
	}
	return nil
}

// Unpin undoes one Pin.
func (r *Runtime) Unpin(obj any) {
	r.check()
	if c := r.wrappers[obj]; c != nil && c.pins > 0 {
		if c.pins--; c.pins == 0 {
			r.free(c.handle)
		}
	}
}

// Ref is a reference from Go to a JavaScript value that outlives Do. It ends
// when it is released, when its owner dies or when Go drops the Ref.
type Ref struct{ s *slot }

type slot struct {
	r     *Runtime
	v     raw
	owner *cell // nil for a root
	index int   // in owner.slots
	ref   weak.Pointer[Ref]
	dead  bool
}

// NewRef makes a reference that owner, a wrapped Go object, holds. The
// collector sees it as an edge from the wrapper to v. So v may refer back to
// the owner without a leak. While a Ref for the same owner and object is in
// use, NewRef returns that one again.
//
// A nil owner makes a root, which keeps v alive by itself.
func (r *Runtime) NewRef(owner any, v Value) (*Ref, error) {
	x := r.raw(v)
	if owner == nil {
		s := &slot{r: r, v: r.dup(x)}
		r.roots[s] = struct{}{}
		return newRef(s), nil
	}
	c := r.wrappers[owner]
	if c == nil {
		return nil, usageError("the owner of a Ref needs a wrapper")
	}
	if x.Ftag == q.EJS_TAG_OBJECT {
		if ref := c.refs[address(x)].Value(); ref != nil && !ref.s.dead {
			return ref, nil
		}
	}
	ref := newRef(&slot{r: r, v: r.dup(x)})
	c.own(ref)
	return ref, nil
}

func newRef(s *slot) *Ref {
	ref := &Ref{s}
	s.ref = weak.Make(ref)
	s.r.newRefs++
	runtime.AddCleanup(ref, func(s *slot) {
		s.r.dropMu.Lock()
		if s.r.rt != 0 {
			s.r.dropped = append(s.r.dropped, s)
		}
		s.r.dropMu.Unlock()
	}, s)
	return ref
}

// Adopt gives a root Ref to an owner, a wrapped Go object.
func (r *Runtime) Adopt(owner any, ref *Ref) error {
	r.check()
	c, s := r.wrappers[owner], ref.s
	if c == nil {
		return usageError("the owner of a Ref needs a wrapper")
	}
	if s.dead || s.owner != nil {
		return nil
	}
	delete(r.roots, s)
	c.own(ref)
	return nil
}

// own adds a Ref to the cell.
func (c *cell) own(ref *Ref) {
	s := ref.s
	s.owner, s.index = c, len(c.slots)
	c.slots = append(c.slots, s)
	if s.v.Ftag == q.EJS_TAG_OBJECT {
		if c.refs == nil {
			c.refs = map[uintptr]weak.Pointer[Ref]{}
		}
		c.refs[address(s.v)] = weak.Make(ref)
	}
}

// Cached returns a value that SetCached stored with a wrapped object.
func (r *Runtime) Cached(obj any, key string) (v Value, note any) {
	r.check()
	if c := r.wrappers[obj]; c != nil {
		if e, ok := c.cache[key]; ok {
			return r.own(r.dup(e.v)), e.note
		}
	}
	return Value{}, nil
}

// SetCached stores a value that lives as long as the wrapper of obj, and a
// note for the host.
func (r *Runtime) SetCached(obj any, key string, v Value, note any) {
	if c := r.wrappers[obj]; c != nil {
		c.setCached(key, r.raw(v), note)
	}
}

// Cached returns a value that SetCached stored with the realm.
func (rl *Realm) Cached(key string) Value {
	rl.use()
	if e, ok := rl.anchor.cache[key]; ok {
		return rl.r.own(rl.r.dup(e.v))
	}
	return Undefined
}

// SetCached stores a value that lives as long as the realm. Packages prefix
// the key with their name.
func (rl *Realm) SetCached(key string, v Value) {
	rl.use()
	rl.anchor.setCached(key, rl.r.raw(v), nil)
}

func (c *cell) setCached(key string, x raw, note any) {
	r := c.r
	if c.cache == nil {
		c.cache = map[string]cached{}
	}
	old, ok := c.cache[key]
	c.cache[key] = cached{r.dup(x), note}
	if ok {
		r.free(old.v)
	}
}

type cached struct {
	v    raw
	note any
}

// Value returns the referenced value. It is false after the Ref has ended.
func (ref *Ref) Value() (Value, bool) {
	r := ref.s.r
	r.check()
	if ref.s.dead {
		return Value{}, false
	}
	return r.own(r.dup(ref.s.v)), true
}

// Runtime returns the runtime of the value.
func (ref *Ref) Runtime() *Runtime { return ref.s.r }

// Release ends the reference for everyone who holds it.
func (ref *Ref) Release() {
	ref.s.r.check()
	ref.s.r.dropSlot(ref.s)
}

func (r *Runtime) dropSlot(s *slot) {
	if s.dead {
		return
	}
	s.dead = true
	if c := s.owner; c == nil {
		delete(r.roots, s)
	} else {
		last := c.slots[len(c.slots)-1]
		c.slots[s.index], last.index = last, s.index
		c.slots[len(c.slots)-1] = nil
		c.slots = c.slots[:len(c.slots)-1]
		if s.v.Ftag == q.EJS_TAG_OBJECT {
			// A newer Ref may have taken the place of this one.
			if ref := c.refs[address(s.v)].Value(); ref == nil || ref.s == s {
				delete(c.refs, address(s.v))
			}
		}
	}
	r.free(s.v)
}

func (r *Runtime) drainDropped() {
	r.dropMu.Lock()
	dropped := r.dropped
	r.dropped = nil
	r.dropMu.Unlock()
	for _, s := range dropped {
		r.dropSlot(s)
	}
}
