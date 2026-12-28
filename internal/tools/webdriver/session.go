package main

import (
	"context"
	"crypto/rand"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/internal/engineproc"
)

const platform = runtime.GOOS

type session struct {
	id, profile, current, strategy string
	engine                         *engineproc.Engine
	windows                        map[string]*window
	timeouts                       object
	next                           uint64
}
type window struct {
	tab     uint64
	page    *engineproc.Page
	history []string
	index   int
	frames  []uint64
	key     string
}

func start(ctx context.Context, binary string, args object) (*session, object, error) {
	caps, err := capabilities(args)
	if err != nil {
		return nil, nil, err
	}
	profile, err := os.MkdirTemp("", "bobo-webdriver-")
	if err != nil {
		return nil, nil, err
	}
	d := &session{id: rand.Text(), profile: profile, windows: map[string]*window{}, strategy: caps["pageLoadStrategy"].(string), timeouts: caps["timeouts"].(object)}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	d.engine, err = engineproc.Start(ctx, engineproc.Options{Path: binary, Version: "dev", BrokerOptions: ipc.BrokerOptions{Profile: profile, AllowHeavyResources: true}})
	if err == nil {
		d.current, err = d.open(ctx, 0)
	}
	if err != nil {
		d.close()
		return nil, nil, fault("session not created")
	}
	return d, caps, nil
}

func (d *session) close() {
	if d.engine != nil {
		d.engine.Close()
	}
	os.RemoveAll(d.profile)
}

func (d *session) open(ctx context.Context, popup uint64) (string, error) {
	d.next++
	w := &window{tab: d.next, index: -1}
	err := d.load(ctx, w, ipc.PageOpenParams{URL: "about:blank", Popup: popup}, true)
	if err != nil {
		if w.page != nil {
			w.page.Close(context.Background())
		}
		d.engine.CloseTab(w.tab)
		return "", err
	}
	handle := rand.Text()
	d.windows[handle] = w
	return handle, nil
}

func (d *session) handles() []string {
	result := make([]string, 0, len(d.windows))
	for handle := range d.windows {
		result = append(result, handle)
	}
	return result
}

func (d *session) drop(handle string) {
	w := d.windows[handle]
	delete(d.windows, handle)
	w.page.Close(context.Background())
	d.engine.CloseTab(w.tab)
}

func (w *window) document() uint64 {
	if len(w.frames) == 0 {
		return 0
	}
	return w.frames[len(w.frames)-1]
}

func (d *session) limit(ctx context.Context, name string) (context.Context, context.CancelFunc) {
	t, ok := milliseconds(d.timeouts[name])
	if !ok {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, t)
}

func (d *session) load(ctx context.Context, w *window, a ipc.PageOpenParams, push bool) error {
	ctx, cancel := d.limit(ctx, "pageLoad")
	defer cancel()
	for range 21 {
		a.Tab = w.tab
		p, err := d.engine.OpenPage(ctx, a, nil)
		if err != nil {
			if ctx.Err() != nil {
				return timeout
			}
			return err
		}
		if w.page != nil {
			w.page.Close(context.Background())
		}
		w.page, w.frames, w.key = p, nil, rand.Text()
		if push {
			w.index++
			w.history = append(w.history[:w.index], p.URL)
			push = false
		} else {
			w.history[w.index] = p.URL
		}
		if p.Static || d.strategy == "none" {
			return nil
		}
		deadline, _ := ctx.Deadline()
		state, err := p.Settle(ctx, 0, time.Until(deadline))
		if ctx.Err() != nil || err == nil && !state.Loaded {
			return timeout
		}
		if err != nil {
			return err
		}
		n, err := p.Pending(ctx)
		if err != nil || n.ID == 0 {
			return err
		}
		a = ipc.PageOpenParams{From: n.Page, Navigation: n.ID}
	}
	return fault("unknown error")
}

func (d *session) pending(ctx context.Context, w *window) error {
	n, err := w.page.Pending(ctx)
	if err != nil {
		return err
	}
	if n.Closing {
		d.drop(d.current)
		return nil
	}
	if n.Popup != 0 {
		if _, err = d.open(ctx, n.Popup); err != nil {
			return err
		}
	}
	if n.ID != 0 {
		return d.load(ctx, w, ipc.PageOpenParams{From: n.Page, Navigation: n.ID}, true)
	}
	return nil
}

func (d *session) navigate(ctx context.Context, w *window, path string, args object) error {
	a := ipc.PageOpenParams{}
	index := w.index
	switch path {
	case "url":
		raw, ok := args["url"].(string)
		u, err := url.Parse(raw, nil)
		if !ok || err != nil {
			return invalid
		}
		switch u.Protocol() {
		case "http:", "https:", "about:":
		default:
			return unsupported
		}
		a.URL = u.Href()
		if strings.Split(a.URL, "#")[0] == strings.Split(w.history[index], "#")[0] && strings.Contains(a.URL, "#") {
			_, err := w.page.Eval(ctx, "webdriver", "location.href="+encode(a.URL))
			if err != nil {
				return err
			}
			w.frames = nil
			w.history = append(w.history[:index+1], a.URL)
			w.index++
			return nil
		}
		return d.load(ctx, w, a, true)
	case "back":
		index--
	case "forward":
		index++
	case "refresh":
		a.Fresh = true
	}
	if index < 0 || index >= len(w.history) {
		return nil
	}
	a.URL = w.history[index]
	old, previous := w.page, w.index
	w.index = index
	err := d.load(ctx, w, a, false)
	if old == w.page {
		w.index = previous
	}
	return err
}

func (d *session) command(ctx context.Context, method, path string, args object) (any, error) {
	cmd := method + " " + path
	switch cmd {
	case "GET timeouts":
		return d.timeouts, nil
	case "POST timeouts":
		t := object{"script": d.timeouts["script"], "implicit": d.timeouts["implicit"], "pageLoad": d.timeouts["pageLoad"]}
		if err := setTimeouts(t, args); err != nil {
			return nil, err
		}
		d.timeouts = t
		return nil, nil
	case "POST window":
		handle, ok := args["handle"].(string)
		if !ok {
			return nil, invalid
		}
		w := d.windows[handle]
		if w == nil {
			return nil, noWindow
		}
		w.frames = nil
		d.current = handle
		return nil, nil
	}
	w := d.windows[d.current]
	if w != nil {
		if w.page.Err() != nil {
			d.drop(d.current)
		} else if err := d.pending(ctx, w); err != nil {
			return nil, err
		}
	}
	if cmd == "GET window/handles" {
		return d.handles(), nil
	}
	if d.windows[d.current] == nil {
		return nil, noWindow
	}
	switch cmd {
	case "GET window":
		return d.current, nil
	case "POST window/new":
		kind := args["type"]
		if kind == nil {
			kind = "tab"
		}
		if kind != "window" && kind != "tab" {
			return nil, invalid
		}
		handle, err := d.open(ctx, 0)
		return object{"handle": handle, "type": kind}, err
	case "DELETE window":
		d.drop(d.current)
		return d.handles(), nil
	case "POST url", "POST back", "POST forward", "POST refresh":
		return nil, d.navigate(ctx, w, path, args)
	case "GET url", "GET title":
		if w.page.Static {
			if path == "url" {
				return w.page.URL, nil
			}
			return "", nil
		}
		expr := "location.href"
		if path == "title" {
			expr = "document.title"
		}
		v, err := w.page.Eval(ctx, "webdriver", expr)
		return v.Text, err
	case "GET source":
		if w.page.Static {
			b, err := w.page.Source(ctx)
			return string(b), err
		}
		if w.document() == 0 {
			_, html, err := w.page.Document(ctx, ipc.DocumentParams{Scripts: true})
			return html, err
		}
		v, err := w.page.FrameEval(ctx, w.document(), "document.documentElement.outerHTML")
		return v.Text, err
	case "POST frame/parent":
		if n := len(w.frames); n > 0 {
			w.frames = w.frames[:n-1]
		}
		return nil, nil
	case "POST frame":
		return nil, w.frame(ctx, args)
	case "GET cookie", "POST cookie", "DELETE cookie":
		return w.cookies(ctx, method, "", args)
	}
	if name, ok := strings.CutPrefix(path, "cookie/"); ok && name != "" && !strings.Contains(name, "/") {
		if method != "GET" && method != "DELETE" {
			return nil, fault("unknown method")
		}
		return w.cookies(ctx, method, name, args)
	}
	return d.web(ctx, w, method, path, args)
}
