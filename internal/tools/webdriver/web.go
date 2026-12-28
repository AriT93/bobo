package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/AriT93/bobo/engine/ipc"
)

//go:embed helper.js
var helper string

const element = "element-6066-11e4-a52e-4f735466cecf"

func encode(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func (w *window) run(ctx context.Context, op string, args object, script string) (any, error) {
	if w.page.Static {
		return nil, unsupported
	}
	source := "(" + helper + ")(" + encode(fmt.Sprintf("%s-%d", w.key, w.document())) + "," + encode(op) + "," + encode(args) + ",function(){\n" + script + "\n})"
	var v ipc.Value
	var err error
	switch {
	case w.document() != 0:
		v, err = w.page.FrameEval(ctx, w.document(), source)
	case op == "click" || op == "value":
		v, err = w.page.Act(ctx, "webdriver", source)
	default:
		v, err = w.page.Eval(ctx, "webdriver", source)
	}
	if err != nil {
		var e *ipc.Error
		if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) || errors.As(err, &e) && e.Code == ipc.CodeDeadline {
			return nil, scriptTimeout
		}
		if errors.As(err, &e) && e.Code == ipc.CodeClosed && w.document() != 0 {
			return nil, noFrame
		}
		return nil, fmt.Errorf("%w: %v", fault("javascript error"), err)
	}
	var result struct {
		Value any
		Error fault
	}
	if json.Unmarshal([]byte(v.Text), &result) != nil {
		return nil, fault("javascript error")
	}
	if result.Error != "" {
		return nil, result.Error
	}
	return result.Value, nil
}

func (w *window) frame(ctx context.Context, args object) error {
	id, ok := args["id"]
	if !ok {
		return invalid
	}
	if id == nil {
		w.frames = nil
		return nil
	}
	index, number := id.(float64)
	if !number {
		ref, ok := id.(object)
		if !ok {
			return invalid
		}
		if _, ok := ref[element].(string); !ok {
			return invalid
		}
		n, err := w.run(ctx, "frame", object{"id": ref[element]}, "")
		if err != nil {
			return err
		}
		index, ok = n.(float64)
		if !ok {
			return noFrame
		}
	}
	if index < 0 || index > 65535 || index != float64(int(index)) {
		return invalid
	}
	child, err := w.page.Child(ctx, w.document(), int(index))
	if err != nil {
		return err
	}
	if child == 0 {
		return noFrame
	}
	w.frames = append(w.frames, child)
	return nil
}

func (d *session) web(ctx context.Context, w *window, method, path string, args object) (any, error) {
	cmd := method + " " + path
	switch cmd {
	case "POST execute/sync", "POST execute/async":
		script, ok := args["script"].(string)
		if !ok {
			return nil, invalid
		}
		if _, ok := args["args"].([]any); !ok {
			return nil, invalid
		}
		ctx, cancel := d.limit(ctx, "script")
		defer cancel()
		return w.run(ctx, path, args, script)
	case "POST element", "POST elements":
		return d.find(ctx, w, path, args)
	}
	rest, ok := strings.CutPrefix(path, "element/")
	if !ok {
		switch path {
		case "alert/accept", "alert/dismiss", "alert/text", "actions", "screenshot", "print", "window/rect", "window/maximize", "window/minimize", "window/fullscreen", "element/active":
			return nil, unsupported
		case "window", "window/new", "window/handles", "element", "elements", "execute/sync", "execute/async", "timeouts", "url", "title", "source", "back", "forward", "refresh", "frame", "frame/parent", "cookie":
			return nil, fault("unknown method")
		}
		if strings.HasPrefix(path, "shadow/") {
			return nil, unsupported
		}
		return nil, unknown
	}
	id, op, _ := strings.Cut(rest, "/")
	if id == "" {
		return nil, unknown
	}
	if op == "element" || op == "elements" {
		if method != "POST" {
			return nil, fault("unknown method")
		}
		args["id"] = id
		return d.find(ctx, w, op, args)
	}
	op, name, _ := strings.Cut(op, "/")
	name, err := url.PathUnescape(name)
	if err != nil {
		return nil, invalid
	}
	switch method + " " + op {
	case "GET text", "GET name", "GET rect", "GET enabled", "GET selected", "POST clear", "POST click":
	case "GET attribute", "GET property", "GET css":
		if name == "" {
			return nil, unknown
		}
	case "POST value":
		if _, ok := args["text"].(string); !ok {
			return nil, invalid
		}
	default:
		switch op {
		case "screenshot", "shadow":
			return nil, unsupported
		case "text", "name", "rect", "enabled", "selected", "clear", "click", "value", "attribute", "property", "css":
			return nil, fault("unknown method")
		}
		return nil, unknown
	}
	args["id"], args["name"] = id, name
	return w.run(ctx, op, args, "")
}

func (d *session) find(ctx context.Context, w *window, op string, args object) (any, error) {
	using, ok := args["using"].(string)
	if !ok {
		return nil, invalid
	}
	switch using {
	case "css selector", "tag name", "link text", "partial link text", "xpath":
	default:
		return nil, invalid
	}
	if _, ok := args["value"].(string); !ok {
		return nil, invalid
	}
	wait, _ := milliseconds(d.timeouts["implicit"])
	until := time.Now().Add(wait)
	for {
		v, err := w.run(ctx, op, args, "")
		if err != nil {
			return nil, err
		}
		if op == "elements" {
			list, ok := v.([]any)
			if !ok {
				return nil, fault("javascript error")
			}
			if len(list) > 0 {
				return list, nil
			}
		} else if v != nil {
			return v, nil
		}
		if time.Now().After(until) {
			if op == "element" {
				return nil, noElement
			}
			return []any{}, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(min(50*time.Millisecond, time.Until(until))):
		}
	}
}
