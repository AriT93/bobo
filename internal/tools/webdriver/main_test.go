package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/AriT93/bobo/engine/broker"
	"github.com/AriT93/bobo/engine/content"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "content":
			os.Exit(content.Main("dev", os.Args[2:]))
		case "broker":
			if err := broker.Serve(broker.Config{Version: "dev", AllowNoSandbox: os.Getenv("BOBO_TEST_REQUIRE_SANDBOX") != "1"}, os.Stdin, os.Stdout); err != nil {
				os.Exit(1)
			}
			os.Exit(0)
		}
	}
	os.Exit(m.Run())
}

func TestRequests(t *testing.T) {
	s := &server{}
	for _, host := range []string{"example.org", "127.0.0.1.example.org", "localhost:abc", "0.0.0.0"} {
		r := httptest.NewRequest("GET", "/status", nil)
		r.Host = host
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Error(host, w.Code)
		}
	}
	r := httptest.NewRequest("GET", "http://127.0.0.1/status", nil)
	r.Header.Set("Origin", "null")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != 400 {
		t.Error(w.Code)
	}
}

func TestDriver(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s := &server{binary: exe}
	t.Cleanup(func() {
		if s.session != nil {
			s.session.close()
		}
	})
	prefix := ""
	call := func(method, path string, body any, want string) any {
		t.Helper()
		r := httptest.NewRequest(method, "http://localhost"+prefix+path, bytes.NewBufferString(encode(body)))
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		var reply struct{ Value any }
		if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
			t.Fatal(err)
		}
		if want != "" {
			failure, ok := reply.Value.(object)
			if !ok || failure["error"] != want || w.Code < 400 {
				t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
			}
		} else if w.Code != 200 {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		return reply.Value
	}
	get := func(path string) any { return call("GET", path, nil, "") }
	post := func(path string, a object) any { return call("POST", path, a, "") }
	check := func(got, want any) {
		t.Helper()
		if encode(got) != encode(want) {
			t.Fatalf("got %v want %v", got, want)
		}
	}
	check(get("/status").(object)["ready"], true)
	call("POST", "/session", object{}, "invalid argument")
	created := post("/session", object{"capabilities": object{"firstMatch": []any{object{"browserName": "other"}, object{"browserName": "bobo"}}}}).(object)
	profile := s.session.profile
	prefix = "/session/" + created["sessionId"].(string)
	check(get("/url"), "about:blank")
	post("/timeouts", object{"implicit": 10})
	check(get("/timeouts").(object)["implicit"], 10)
	call("POST", "/timeouts", object{"implicit": -1}, "invalid argument")
	script := func(src string, args ...any) any {
		if args == nil {
			args = []any{}
		}
		return post("/execute/sync", object{"script": src, "args": args})
	}
	script(`document.title='test'; document.body.innerHTML='<input id=x><button onclick="document.title=\'clicked\'">go</button><iframe onload="window.loaded=true" srcdoc="<p>inner</p>"></iframe>'`)
	check(get("/title"), "test")
	find := func(sel string) object {
		return post("/element", object{"using": "css selector", "value": sel}).(object)
	}
	input := find("#x")
	check(script("return arguments[0]", input), input)
	path := "/element/" + input[element].(string)
	check(get(path+"/name"), "input")
	check(get(path+"/attribute/id"), "x")
	check(get(path+"/enabled"), true)
	check(get(path+"/selected"), false)
	if get(path + "/rect").(object)["width"] == nil {
		t.Fatal("no width")
	}
	get(path + "/css/display")
	post(path+"/value", object{"text": "hi"})
	check(get(path+"/property/value"), "hi")
	post(path+"/clear", object{})
	check(get(path+"/property/value"), "")
	button := "/element/" + find("button")[element].(string)
	check(get(button+"/text"), "go")
	post(button+"/click", object{})
	check(get("/title"), "clicked")
	check(post("/execute/async", object{"script": "setTimeout(()=>arguments[0](42),0)", "args": []any{}}), 42)
	call("POST", "/execute/sync", object{"script": "throw Error('bad')", "args": []any{}}, "javascript error")
	call("POST", "/element", object{"using": "css selector", "value": "["}, "invalid selector")
	call("POST", "/element", object{"using": "css selector", "value": "missing"}, "no such element")
	if !strings.Contains(get("/source").(string), "button") {
		t.Fatal("source")
	}
	post("/execute/async", object{"script": `const done = arguments[0]
 if (window.loaded) done()
 else document.querySelector("iframe").addEventListener("load", () => done())`, "args": []any{}})
	post("/frame", object{"id": find("iframe")})
	check(script("return document.body.textContent"), "inner")
	post("/frame/parent", object{})
	script("arguments[0].remove()", input)
	call("GET", path+"/text", nil, "stale element reference")
	call("GET", "/screenshot", nil, "unsupported operation")
	call("GET", "/unknown", nil, "unknown command")
	call("GET", "/back", nil, "unknown method")
	call("GET", "/element/missing/text", nil, "no such element")
	post("/timeouts", object{"script": 50})
	call("POST", "/execute/async", object{"script": "", "args": []any{}}, "script timeout")
	post("/timeouts", object{"script": 30000})
	first := get("/window")
	second := post("/window/new", object{}).(object)["handle"]
	check(get("/window"), first)
	post("/window", object{"handle": second})
	check(call("DELETE", "/window", nil, ""), []any{first})
	post("/window", object{"handle": first})
	post("/url", object{"url": "about:blank#test"})
	post("/back", object{})
	check(get("/url"), "about:blank")
	post("/forward", object{})
	check(get("/url"), "about:blank#test")
	post("/refresh", object{})
	call("DELETE", "", nil, "")
	if _, err := os.Stat(profile); !os.IsNotExist(err) {
		t.Fatal("profile left behind")
	}
	call("GET", "/url", nil, "invalid session id")
}

func TestHTTP(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if errors.Is(err, syscall.EPERM) {
		t.Skip("loopback unavailable")
	}
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s := &server{binary: exe}
	driver := httptest.NewUnstartedServer(s)
	driver.Listener.Close()
	driver.Listener = l
	driver.Start()
	defer driver.Close()
	defer func() {
		if s.session != nil {
			s.session.close()
		}
	}()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/" {
			http.SetCookie(w, &http.Cookie{Name: "secret", Value: "a", HttpOnly: true, Path: "/"})
		}
		w.Write([]byte(`<title>` + r.URL.Path + `</title><a href="/next">next</a>`))
	}))
	defer page.Close()
	prefix := driver.URL
	call := func(method, path string, args object) any {
		t.Helper()
		r, err := http.NewRequest(method, prefix+path, bytes.NewBufferString(encode(args)))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := driver.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var reply struct{ Value any }
		if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil || resp.StatusCode != 200 {
			t.Fatalf("%s: %v %v", path, err, reply.Value)
		}
		return reply.Value
	}
	created := call("POST", "/session", object{"capabilities": object{}}).(object)
	prefix += "/session/" + created["sessionId"].(string)
	call("POST", "/url", object{"url": page.URL})
	if call("GET", "/cookie/secret", nil).(object)["httpOnly"] != true {
		t.Fatal("missing HttpOnly cookie")
	}
	call("POST", "/cookie", object{"cookie": object{"name": "test", "value": "ok"}})
	if got := call("POST", "/execute/sync", object{"script": "return document.cookie", "args": []any{}}); got != "test=ok" {
		t.Fatal(got)
	}
	call("DELETE", "/cookie/secret", nil)
	if len(call("GET", "/cookie", nil).([]any)) != 1 {
		t.Fatal("delete named cookie")
	}
	link := call("POST", "/element", object{"using": "link text", "value": "next"}).(object)
	call("POST", "/element/"+link[element].(string)+"/click", object{})
	if got := call("GET", "/title", nil); got != "/next" {
		t.Fatal(got)
	}
	call("DELETE", "/cookie", nil)
	if len(call("GET", "/cookie", nil).([]any)) != 0 {
		t.Fatal("delete cookies")
	}
	call("DELETE", "", nil)
}
