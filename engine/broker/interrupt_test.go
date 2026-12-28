package broker

import (
	"fmt"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/content"
	"github.com/AriT93/bobo/engine/ipc"
)

// A script that is stopped deep inside callbacks must not do work at each
// level that grows with the depth.
func TestInterruptedDepth(t *testing.T) {
	s := serve(t, nil, map[string]string{"/": "<!doctype html><body>"})
	const limit = 200 * time.Millisecond
	b, _ := newBroker(t, "content", Limits{Limits: content.Limits{Task: limit, Overdue: time.Minute}})
	stop := func(depth int) time.Duration {
		best := time.Hour
		for range 5 {
			p := open(t, b, s.URL+"/")
			settle(t, p, time.Minute)
			start := time.Now()
			_, err := p.Eval(t.Context(), "stop.js", fmt.Sprintf(`let n = 0
customElements.define("x-stop", class extends HTMLElement { connectedCallback() {
	if (++n == %d) for (;;);
	this.append(document.createElement("x-stop"))
} })
document.body.append(document.createElement("x-stop"))`, depth))
			best = min(best, time.Since(start)-limit)
			p.Close()
			if code(err) != ipc.CodeDeadline {
				t.Fatalf("depth %d: %v", depth, err)
			}
		}
		return best
	}
	shallow, deep := stop(100), stop(400)
	t.Log(shallow, deep)
	// Work that grows with the depth makes this 14 times as long, which is 600 ms
	// more with the race detector. The rest is room for a busy machine.
	if deep > 6*shallow+100*time.Millisecond {
		t.Errorf("stopping took %v at depth 100 and %v at depth 400", shallow, deep)
	}
}
