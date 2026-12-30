package js

import (
	"strings"

	q "modernc.org/libquickjs"
)

// This file is what a WindowProxy needs: an object that stands for the global
// object of one realm after another, and a way to find out who calls.

// SetOuter makes v, any object that is not a wrapper, the wrapper of obj. It is
// for a proxy of a global object. Direct says which one. The runtime keeps v
// until DropOuter.
func (r *Runtime) SetOuter(class *Class, obj any, v Value) error {
	r.check()
	x := r.raw(v)
	if x.Ftag != q.EJS_TAG_OBJECT || r.isHost(x) || r.globals[address(x)] != nil || !validObject(obj) || r.wrappers[obj] != nil {
		return usageError("SetOuter needs a new object and a plain one")
	}
	c := r.newCell(outerCell)
	c.class, c.obj, c.value, c.handle = class, obj, r.dup(x), x
	r.wrappers[obj], r.globals[address(x)] = c, c
	return nil
}

// Direct lets the outer object of obj stand for the global object of rl. As a
// receiver and as an argument it then counts as that object, and Wrap gives it
// in place of that object. With a nil realm it stands for obj only, and is no
// receiver of anything.
func (r *Runtime) Direct(obj any, rl *Realm) {
	r.check()
	c := r.wrappers[obj]
	if c == nil || c.kind != outerCell {
		return
	}
	if old := c.inner; old != nil {
		old.shown(nil)
	}
	c.inner = nil
	if rl != nil && !rl.dead && rl.anchor.obj != nil {
		c.inner = rl.anchor
		rl.anchor.shown(c)
	}
}

// shown sets the object that others get for the global object of an anchor. The
// anchor holds it, so that its scripts can go on with it.
func (c *cell) shown(outer *cell) {
	c.outer = outer
	if outer != nil {
		c.held = append(c.held, c.r.dup(outer.value))
	}
}

// DropOuter ends the use of the outer object of obj. Scripts may still have it.
func (r *Runtime) DropOuter(obj any) {
	r.check()
	c := r.wrappers[obj]
	if c == nil || c.kind != outerCell {
		return
	}
	r.Direct(obj, nil)
	delete(r.wrappers, obj)
	delete(r.globals, address(c.value))
	v := c.value
	r.cells[c.index] = nil
	r.freeCell = append(r.freeCell, c.index)
	c.drop()
	r.free(v)
}

// face is the object that scripts get for the object of a cell.
func (c *cell) face() raw {
	switch {
	case c.outer != nil:
		return c.outer.value
	case c.kind == anchorCell:
		return c.realm.global
	}
	return c.value
}

// Caller returns the realm of the script that runs now, which is that of the
// innermost function on the stack that is not native. Files whose name starts
// with skip do not count. It is nil if no script runs.
func (r *Runtime) Caller(skip string) *Realm {
	r.check()
	for f := at[q.TJSRuntime](r.rt).Fcurrent_stack_frame; f != 0; f = at[q.TJSStackFrame](f).Fprev_frame {
		fn := at[q.TJSStackFrame](f).Fcur_func
		b := bytecode(fn)
		if b == nil {
			continue
		}
		rl := r.realms[b.Frealm]
		if rl == nil || skip != "" && strings.HasPrefix(r.atomText(rl.ctx, b.Fdebug.Ffilename), skip) {
			continue
		}
		return rl
	}
	return nil
}

// RealmOf returns the realm in which a bytecode function was created.
func (r *Runtime) RealmOf(v Value) *Realm {
	r.check()
	b := bytecode(r.raw(v))
	if b == nil {
		return nil
	}
	return r.realms[b.Frealm]
}

// bytecode returns the script backing a JavaScript function, if any.
func bytecode(fn raw) *q.TJSFunctionBytecode {
	if fn.Ftag != q.EJS_TAG_OBJECT {
		return nil
	}
	o := at[q.TJSObject](address(fn))
	switch int32(o.Fclass_id) {
	case q.EJS_CLASS_BYTECODE_FUNCTION, q.EJS_CLASS_GENERATOR_FUNCTION, q.EJS_CLASS_ASYNC_FUNCTION, q.EJS_CLASS_ASYNC_GENERATOR_FUNCTION:
	default:
		return nil
	}
	return at[q.TJSFunctionBytecode](o.Fu.Fopaque) // the bytecode comes first
}
