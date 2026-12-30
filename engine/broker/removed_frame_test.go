package broker

import (
	"context"
	"testing"
	"time"
)

// A page can remove a frame while its document is on the way. The process then
// says that the document is gone, which is not a fault of the page.
func TestFrameRemovedWhileLoading(t *testing.T) {
	s := newSites(t, map[string]string{"/": `<iframe id=child src="/in"></iframe>`, "/in": "<p>in</p>"}, nil)
	b, _ := newBroker(t, "content", Limits{})
	p := open(t, b, s.a+"/")
	settle(t, p, 30*time.Second)
	g := p.frame.g
	g.mu.Lock()
	child := p.frame.children[0].doc
	g.mu.Unlock()
	want(t, p, `child.remove(); "removed"`, "removed")
	<-child.done
	want(t, p, `1`, "1")

	// A late delivery, which saw the answer before the end of its context.
	late := &Page{b: child.b, process: child.process, number: child.number, conn: child.conn, content: child.content, ctx: context.Background()}
	late.send()
	time.Sleep(200 * time.Millisecond)
	want(t, p, `"alive"`, "alive")
}
