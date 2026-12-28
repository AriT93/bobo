// Command webdriver serves WebDriver Classic for local engine tests.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type object = map[string]any
type fault string

func (f fault) Error() string { return string(f) }

const (
	invalid       fault = "invalid argument"
	missing       fault = "invalid session id"
	unknown       fault = "unknown command"
	unsupported   fault = "unsupported operation"
	noWindow      fault = "no such window"
	noFrame       fault = "no such frame"
	noElement     fault = "no such element"
	stale         fault = "stale element reference"
	timeout       fault = "timeout"
	scriptTimeout fault = "script timeout"
)

type server struct {
	mu      sync.Mutex
	binary  string
	session *session
}

func main() {
	port := flag.Int("port", 4444, "loopback port")
	binary := flag.String("binary", "", "path to bobo-engine")
	flag.Parse()
	l, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(*port)))
	if err != nil {
		log.Fatal(err)
	}
	s := &server{binary: *binary}
	h := &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() { <-ctx.Done(); h.Close() }()
	log.Printf("WebDriver listening on %s", l.Addr())
	err = h.Serve(l)
	s.mu.Lock()
	if s.session != nil {
		s.session.close()
	}
	s.mu.Unlock()
	if !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func localHost(host string) bool {
	if h, p, err := net.SplitHostPort(host); err == nil {
		if _, err := strconv.ParseUint(p, 10, 16); err != nil {
			return false
		}
		host = h
	}
	return strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	var value any
	var err error
	if !localHost(r.Host) || r.Header.Values("Origin") != nil {
		err = invalid
	} else {
		value, err = s.dispatch(w, r)
	}
	if err != nil {
		code := fault("unknown error")
		errors.As(err, &code)
		status := 500
		switch code {
		case invalid, "invalid selector", "invalid cookie domain", "invalid element state", "element not interactable":
			status = 400
		case missing, unknown, noWindow, noFrame, noElement, stale, "no such cookie", "no such alert":
			status = 404
		case "unknown method":
			status = 405
		}
		w.WriteHeader(status)
		value = object{"error": code, "message": err.Error(), "stacktrace": ""}
	}
	json.NewEncoder(w).Encode(object{"value": value})
}

func (s *server) dispatch(w http.ResponseWriter, r *http.Request) (any, error) {
	path := strings.TrimPrefix(r.URL.EscapedPath(), "/")
	method := r.Method
	if path == "status" && method != "GET" || path == "session" && method != "POST" {
		return nil, fault("unknown method")
	}
	if path == "status" {
		s.mu.Lock()
		defer s.mu.Unlock()
		return object{"ready": s.session == nil, "message": "bobo WebDriver"}, nil
	}
	args := object{}
	if method == "POST" {
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil || json.Unmarshal(data, &args) != nil || args == nil {
			return nil, invalid
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if path == "session" && method == "POST" {
		if s.session != nil {
			return nil, fault("session not created")
		}
		next, caps, err := start(r.Context(), s.binary, args)
		if err != nil {
			return nil, err
		}
		s.session = next
		return object{"sessionId": next.id, "capabilities": caps}, nil
	}
	prefix, id, ok := strings.Cut(path, "/")
	if prefix != "session" || !ok {
		return nil, unknown
	}
	id, path, _ = strings.Cut(id, "/")
	d := s.session
	if d == nil || id != d.id {
		return nil, missing
	}
	if path == "" && method != "DELETE" {
		return nil, fault("unknown method")
	}
	if path == "" {
		d.close()
		s.session = nil
		return nil, nil
	}
	value, err := d.command(r.Context(), method, path, args)
	if len(d.windows) == 0 {
		d.close()
		s.session = nil
	}
	return value, err
}

func milliseconds(n any) (time.Duration, bool) {
	v, ok := n.(float64)
	if !ok || v < 0 || v > 9007199254740991 || v != float64(int64(v)) {
		return 0, false
	}
	return time.Duration(min(v, float64(1<<63-1)/1e6-1)) * time.Millisecond, true
}

func setTimeouts(t object, a object) error {
	for k, v := range a {
		if k == "script" && v == nil {
			t[k] = nil
			continue
		}
		if _, ok := milliseconds(v); !ok {
			return invalid
		}
		if _, ok := t[k]; ok {
			t[k] = v
		}
	}
	return nil
}

func capabilities(a object) (object, error) {
	raw, ok := a["capabilities"].(object)
	if !ok {
		return nil, invalid
	}
	always := object{}
	if v, ok := raw["alwaysMatch"]; ok {
		always, ok = v.(object)
		if !ok {
			return nil, invalid
		}
	}
	first := []any{object{}}
	if v, ok := raw["firstMatch"]; ok {
		first, ok = v.([]any)
		if !ok || len(first) == 0 {
			return nil, invalid
		}
	}
	var chosen object
	for _, candidate := range first {
		extra, ok := candidate.(object)
		if !ok {
			return nil, invalid
		}
		c := object{"browserName": "bobo", "browserVersion": "dev", "platformName": platform, "acceptInsecureCerts": false, "setWindowRect": false, "pageLoadStrategy": "normal", "timeouts": object{"implicit": 0, "pageLoad": 300000, "script": 30000}, "unhandledPromptBehavior": "dismiss and notify", "strictFileInteractability": false, "proxy": object{}}
		for k, v := range always {
			if _, dup := extra[k]; dup {
				return nil, invalid
			}
			extra[k] = v
		}
		match := true
		for k, v := range extra {
			switch k {
			case "timeouts":
				t, ok := v.(object)
				if !ok || setTimeouts(c[k].(object), t) != nil {
					return nil, invalid
				}
			case "pageLoadStrategy":
				if v != "normal" && v != "eager" && v != "none" {
					return nil, invalid
				}
				c[k] = v
			case "browserName", "browserVersion", "platformName":
				if _, ok := v.(string); !ok {
					return nil, invalid
				}
				match = match && v == c[k]
			case "acceptInsecureCerts", "strictFileInteractability", "webSocketUrl":
				if _, ok := v.(bool); !ok {
					return nil, invalid
				}
				match = match && v == false
			case "proxy":
				proxy, ok := v.(object)
				if !ok {
					return nil, invalid
				}
				match = match && len(proxy) == 0
			case "unhandledPromptBehavior":
				if v != "dismiss" && v != "accept" && v != "dismiss and notify" && v != "accept and notify" && v != "ignore" {
					return nil, invalid
				}
				c[k] = v
			default:
				if !strings.Contains(k, ":") {
					return nil, invalid
				}
			}
		}
		if match && chosen == nil {
			chosen = c
		}
	}
	if chosen == nil {
		return nil, fault("session not created")
	}
	return chosen, nil
}
