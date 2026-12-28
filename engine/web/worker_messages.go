package web

import (
	"context"
	"sync"

	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

// A wire connects two loops. Its number belongs to the process, including
// when one end is still waiting for the worker to start.
type wire struct {
	a, b *worker
}

func (pool *workerPool) channel() uint32 {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	pool.lastPort++
	return 0x80000000 | pool.lastPort
}

func (pool *workerPool) closePort(id uint32) bool {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	delete(pool.ports, id)
	return id >= 0x80000000
}

func (pool *workerPool) sendPort(w *Window, id uint32, data string, ports []uint32) bool {
	if id < 0x80000000 {
		return false
	}
	pool.mu.Lock()
	port := pool.ports[id]
	pool.mu.Unlock()
	if port != nil {
		up := w.page.worker == port.a
		port.a.send(up, "messaging", "through", data, ports, id)
	}
	return true
}

func (x *worker) send(toOwner bool, module, method, data string, ports []uint32, id uint32) error {
	pool := x.pool
	pool.mu.Lock()
	defer pool.mu.Unlock()
	if x.ctx.Err() != nil {
		return nil
	}
	if x.queued >= 1000 || x.bytes+len(data) > 16<<20 {
		return idl.NewDOMException("QuotaExceededError", "too many messages waiting for the worker")
	}
	x.queued++
	x.bytes += len(data)
	end := pool.loop.Begin()
	key := new(int)
	x.pending[key] = end
	deliver := func(w *Window) {
		defer end()
		pool.mu.Lock()
		x.queued--
		delete(x.pending, key)
		x.bytes -= len(data)
		pool.mu.Unlock()
		if !w.gone && (!toOwner || w.workers[x.id] == x) {
			w.report(w.receivedIn(module, method, data, ports, id))
		}
	}
	if toOwner {
		x.owner.loop.Post(js.SourceDOM, func() error { deliver(x.owner); return nil })
	} else if x.page == nil {
		x.waiting = append(x.waiting, deliver)
	} else {
		x.page.Loop.Post(js.SourceDOM, func() error { deliver(x.page.w); return nil })
	}
	return nil
}

func (w *Window) receivedIn(module, method, data string, ports []uint32, id uint32) error {
	text, err := w.rl.NewString(data)
	if err != nil {
		return err
	}
	list := make([]js.Value, len(ports))
	for i, v := range ports {
		list[i] = js.Number(float64(v))
	}
	array, err := w.rl.NewArray(list...)
	if err != nil {
		return err
	}
	_, err = w.call(module, method, text, array, js.Number(float64(id)))
	return err
}

func (n *natives) workerMessages() {
	w := n.w
	pool := w.page.all.pool
	n.add("subscribe", 0, func(c *js.Call) (js.Value, error) {
		pool.mu.Lock()
		defer pool.mu.Unlock()
		if origin := w.Origin(); origin != "null" && !pool.closed && !w.gone {
			pool.broadcasts[w] = origin
		}
		return js.Undefined, nil
	})
	n.add("unsubscribe", 0, func(c *js.Call) (js.Value, error) {
		pool.mu.Lock()
		defer pool.mu.Unlock()
		delete(pool.broadcasts, w)
		return js.Undefined, nil
	})
	n.add("broadcasting", 0, func(c *js.Call) (js.Value, error) {
		pool.mu.Lock()
		defer pool.mu.Unlock()
		return js.Bool(len(pool.broadcasts) > 1), nil
	})
	n.add("broadcast", 2, func(c *js.Call) (js.Value, error) {
		name, err := str0(c, 0)
		if err != nil {
			return js.Undefined, err
		}
		data, err := str0(c, 1)
		if err != nil {
			return js.Undefined, err
		}
		pool.mu.Lock()
		defer pool.mu.Unlock()
		if w.gone {
			return js.Undefined, nil
		}
		for to, origin := range pool.broadcasts {
			if to == w || origin != w.Origin() {
				continue
			}
			if pool.broadcastCount >= 1000 || pool.broadcastSize+len(data) > 16<<20 {
				break
			}
			pool.broadcastCount++
			pool.broadcastSize += len(data)
			end := pool.loop.Begin()
			done := sync.OnceFunc(func() {
				pool.mu.Lock()
				defer pool.mu.Unlock()
				pool.broadcastCount--
				pool.broadcastSize -= len(data)
				end()
			})
			stop := context.AfterFunc(to.ctx, done)
			to.loop.Post(js.SourceDOM, func() error {
				defer stop()
				defer done()
				if to.gone {
					return nil
				}
				text, err := to.rl.NewString(data)
				if err != nil {
					return err
				}
				key, err := to.rl.NewString(name)
				if err != nil {
					return err
				}
				list, err := to.rl.NewArray()
				if err != nil {
					return err
				}
				_, err = to.call("messaging", "broadcast", text, list, key)
				return err
			})
		}
		return js.Undefined, nil
	})
	peer := func(c *js.Call) (*worker, bool) {
		id, _ := c.Arg(0).Float()
		if id == 0 {
			return w.page.worker, true
		}
		return w.workers[uint32(id)], false
	}
	n.add("portPeer", 1, func(c *js.Call) (js.Value, error) {
		id, _ := c.Arg(0).Float()
		pool.mu.Lock()
		defer pool.mu.Unlock()
		if port := pool.ports[uint32(id)]; port != nil {
			if port.a == w.page.worker {
				return js.Number(0), nil
			}
			return js.Number(float64(port.a.id)), nil
		}
		return js.Undefined, nil
	})
	n.add("workerPort", 1, func(c *js.Call) (js.Value, error) {
		x, _ := peer(c)
		id := pool.channel()
		if x != nil {
			pool.mu.Lock()
			if len(pool.ports) >= 4096 {
				pool.mu.Unlock()
				return js.Undefined, w.exception(c.Realm, idl.NewDOMException("QuotaExceededError", "too many worker ports"))
			}
			pool.ports[id] = &wire{a: x, b: x.owner.page.worker}
			pool.mu.Unlock()
		}
		return js.Number(float64(id)), nil
	})
	n.add("sendWorker", 3, func(c *js.Call) (js.Value, error) {
		x, up := peer(c)
		if x == nil {
			return js.Undefined, nil
		}
		data, err := str0(c, 1)
		if err != nil {
			return js.Undefined, err
		}
		list, err := portList(c, 2)
		if err != nil {
			return js.Undefined, err
		}
		var id uint32
		if up {
			id = x.id
		}
		if err = x.send(up, "workers", "receive", data, list, id); err != nil {
			return js.Undefined, w.exception(c.Realm, err)
		}
		return js.Undefined, nil
	})
}
