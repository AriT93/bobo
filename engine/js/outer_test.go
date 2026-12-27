package js_test

import (
	"context"
	"testing"

	"github.com/AriT93/bobo/engine/js"
)

type outerWindow struct{ name string }
type outerFrame struct{ _ int }

func TestOuter(t *testing.T) {
	r, err := js.New(js.Options{StressGC: true})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var class *js.Class
	class = &js.Class{Name: "Window", Global: true, Members: []*js.Member{
		{Name: "title", Get: func(c *js.Call) (js.Value, error) {
			o, err := c.Receiver(class)
			if err != nil {
				return js.Undefined, err
			}
			return c.Realm.NewString(o.(*outerWindow).name)
		}},
		{Name: "me", Get: func(c *js.Call) (js.Value, error) {
			o, err := c.Receiver(class)
			if err != nil {
				return js.Undefined, err
			}
			return c.Realm.Wrap(class, o)
		}},
		{Name: "caller", Call: func(c *js.Call) (js.Value, error) {
			rl := c.Realm.Runtime().Caller("bobo:")
			if rl == nil {
				return c.Realm.NewString("none")
			}
			return c.Realm.NewString(rl.Data.(string))
		}},
	}}
	err = r.Do(context.Background(), func() error {
		var realms []*js.Realm
		for _, name := range []string{"main", "one", "two"} {
			rl, err := r.NewRealm()
			if err != nil {
				return err
			}
			rl.Data = name
			w := &outerWindow{name}
			if err := rl.SetGlobal(class, w); err != nil {
				return err
			}
			if err := r.Pin(w); err != nil {
				return err
			}
			realms = append(realms, rl)
		}
		main := realms[0]
		is := func(rl *js.Realm, src, want string) {
			t.Helper()
			v, err := rl.Eval("test.js", src)
			if err != nil {
				t.Errorf("%s: %v", src, err)
				return
			}
			if got, _ := rl.ToString(v); got != want {
				t.Errorf("%s: %s, want %s", src, got, want)
			}
		}
		// A page's own window is the global object itself.
		is(main, `me === this && me === globalThis`, "true")

		p, err := main.Eval("bobo:proxy", `(get => new Proxy({}, {get: (t, k) => Reflect.get(get(), k)}))`)
		if err != nil {
			return err
		}
		inner := realms[1]
		get, err := main.NewFunction("get", 0, func(c *js.Call) (js.Value, error) { return inner.Global(), nil })
		if err != nil {
			return err
		}
		if p, err = main.Call(p, js.Undefined, get); err != nil {
			return err
		}
		f := &outerFrame{}
		if err := r.SetOuter(class, f, p); err != nil {
			return err
		}
		if err := main.Set(main.Global(), "frame", p); err != nil {
			return err
		}
		if o, _ := r.Unwrap(p); o != any(f) {
			t.Error("not the wrapper of the frame:", o)
		}
		is(main, `(() => { const g = Object.getOwnPropertyDescriptor(globalThis, "title").get; try { return g.call(frame) } catch (e) { return e.name } })()`, "TypeError")
		for i, name := range []string{"one", "two"} {
			inner = realms[i+1]
			r.Direct(f, inner)
			is(main, `Object.getOwnPropertyDescriptor(globalThis, "title").get.call(frame)`, name)
			is(main, `frame.me === frame`, "true")
			is(inner, `me === this`, "true")
			is(inner, `caller()`, name)
			is(main, `frame.caller()`, "main")
			if err := inner.Set(inner.Global(), "outerCaller", mustEval(t, main, `() => frame.caller()`)); err != nil {
				return err
			}
			is(inner, `outerCaller()`, "main")
			if o, _ := r.Unwrap(p); o.(*outerWindow).name != name {
				t.Error("unwrapped", o)
			}
		}
		// The realm that it left shows its own global object.
		is(realms[1], `me === globalThis`, "true")
		if r.Caller("") != nil {
			t.Error("a caller without a script")
		}
		r.DropOuter(f)
		if o, _ := r.Unwrap(p); o != nil {
			t.Error("still a wrapper", o)
		}
		r.Collect()
		is(realms[2], `me === globalThis`, "true")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func mustEval(t *testing.T, rl *js.Realm, src string) js.Value {
	t.Helper()
	v, err := rl.Eval("test.js", src)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
