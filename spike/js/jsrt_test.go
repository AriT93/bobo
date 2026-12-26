package jsrt

import (
	"fmt"
	"testing"
	"time"
)

var enginesForTest = map[string]func() Runtime{
	"quick": func() Runtime { return NewQuick() },
	"goja":  func() Runtime { return NewGoja() },
}

func check(t *testing.T, r Runtime, src, want string) {
	t.Helper()
	got, err := r.Eval(src, time.Second)
	if err != nil || got != want {
		t.Fatalf("%s got %q %v", src, got, err)
	}
}

func TestRuntime(t *testing.T) {
	for name, newVM := range enginesForTest {
		t.Run(name, func(t *testing.T) {
			r := newVM()
			defer r.Close()
			r.Host("echo", func(s string) string { return s })
			r.Host("fail", func(string) string { panic("host") })
			r.Buffer("bytes", []byte{42})
			check(t, r, "echo(String(new Uint8Array(bytes)[0]))", "42")
			check(t, r, `let c=document.children, el=document.createElement(); el.name="hello"; document.appendChild(el); c[0]===el && c.hello===el && c.length===1 && "hello" in c`, "true")
			check(t, r, `let hits=0; el.addEventListener("x",()=>hits++); el.dispatchEvent({type:"x"}); hits`, "1")
			check(t, r, `Promise.resolve(3).then(v=>globalThis.result=v); 0`, "0")
			check(t, r, "result", "3")
			for _, src := range []string{"fail('x')", "({get x(){throw Error('getter')}}).x", "(function f(){f()})()", "while(true){}"} {
				if _, err := r.Eval(src, 50*time.Millisecond); err == nil {
					t.Errorf("expected error %s", src)
				} else {
					t.Log(src, err)
				}
			}
			check(t, r, `try { fail("x") } catch(e) { globalThis.caught=true }; caught`, "true")
			check(t, r, `el.name="changed"; c.hello===undefined && c.changed===el`, "true")
			check(t, r, "1+1", "2")
			timer := time.AfterFunc(10*time.Millisecond, r.Interrupt)
			_, err := r.Eval("while(true){}", time.Second)
			timer.Stop()
			if err == nil {
				t.Fatal("expected interrupt")
			}
			if err := r.Limit(8 << 20); err == nil {
				if _, err := r.Eval("new ArrayBuffer(64<<20)", time.Second); err == nil {
					t.Fatal("heap limit")
				}
			} else {
				t.Log(err)
			}
		})
	}
}

func TestModule(t *testing.T) {
	r := NewQuick()
	defer r.Close()
	if err := r.Load(func(name string) (string, error) { return "export const answer=42", nil }); err != nil {
		t.Fatal(err)
	}
	if err := r.Module(`import {answer} from "dep"; globalThis.n=await Promise.resolve(answer)`, time.Second); err != nil {
		t.Fatal(err)
	}
	check(t, r, "n", "42")
	if err := r.Module("throw Error('module')", time.Second); err == nil {
		t.Fatal("expected rejection")
	}
}

func TestParallel(t *testing.T) {
	for name, newVM := range enginesForTest {
		for i := range 32 {
			t.Run(fmt.Sprintf("%s%d", name, i), func(t *testing.T) {
				t.Parallel()
				r := newVM()
				defer r.Close()
				check(t, r, `for(let i=0;i<100;i++){let x=document.createElement();x.addEventListener("x",()=>x.name)}; document.createElement().name`, "")
				r.Collect()
			})
		}
	}
}
