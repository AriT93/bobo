package bidi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestFirefox(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	const body = "<title>Example</title><p>original</p><script>document.querySelector('p').textContent='changed'</script>"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			user, pass, ok := r.BasicAuth()
			if !ok || user != "test" || pass != "example" {
				w.Header().Set("WWW-Authenticate", `Basic realm="test"`)
				w.WriteHeader(401)
				return
			}
			w.Header().Set("Content-Type", "text/html")
			w.Header().Set("X-Example", "yes")
			w.WriteHeader(201)
			w.Write([]byte(body))
		case "/popup":
			w.Write([]byte("popup"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	t.Setenv("TEMP", temp)
	c, err := Launch(ctx, "")
	if errors.Is(err, ErrFirefoxMissing) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := c.Close(); err != nil {
			t.Error(err)
		}
	}()
	id, err := c.Create(ctx, CreateOptions{Type: "tab"})
	if err != nil {
		t.Fatal(err)
	}
	methods := []string{AuthRequired, BeforeRequestSent, ContextCreated, Load}
	queue := c.Listen(128, methods...)
	defer queue.Close()
	sub, err := c.Subscribe(ctx, Subscription{Events: methods})
	if err != nil {
		t.Fatal(err)
	}
	intercept, err := c.AddIntercept(ctx, Intercept{Phases: []string{"authRequired", "beforeRequestSent"}, Contexts: []string{id}})
	if err != nil {
		t.Fatal(err)
	}
	pages := make(chan Page, 1)
	failures := make(chan error, 1)
	go func() {
		page, err := c.LoadPage(ctx, id, server.URL+"/")
		if err != nil {
			failures <- err
			return
		}
		pages <- page
	}()
	var auth, blocked, loaded bool
	var page Page
	for page.URL == "" || !loaded {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case err := <-failures:
			t.Fatal(err)
		case page = <-pages:
		case event, ok := <-queue.Events:
			if !ok {
				t.Fatal(queue.Err())
			}
			if event.Method == Load {
				var load NavigationEvent
				if err := event.Decode(&load); err != nil {
					t.Fatal(err)
				}
				loaded = load.Context == id
				continue
			}
			if event.Method == ContextCreated {
				continue
			}
			var n NetworkEvent
			if err := event.Decode(&n); err != nil {
				t.Fatal(err)
			}
			if !n.IsBlocked {
				continue
			}
			switch event.Method {
			case AuthRequired:
				if auth {
					t.Fatal("repeated authentication challenge")
				}
				auth = true
				err = c.ContinueWithAuth(ctx, Auth{Request: n.Request.Request, Action: "provideCredentials", Credentials: &Credentials{Type: "password", Username: "test", Password: "example"}})
			case BeforeRequestSent:
				blocked = true
				err = c.ContinueRequest(ctx, ContinueRequestOptions{Request: n.Request.Request})
			}
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if !auth || !blocked || page.URL != server.URL+"/" || page.Title != "Example" || !strings.Contains(page.DOM, "<p>changed</p>") || page.Status != 201 || page.Headers.Get("X-Example") != "yes" || string(page.Body) != body {
		t.Fatalf("auth=%v blocked=%v page=%+v body=%q", auth, blocked, page, page.Body)
	}
	t.Log("load, DOM, status, headers, body, authentication and interception passed")
	if err := c.RemoveIntercept(ctx, intercept); err != nil {
		t.Fatal(err)
	}
	_, err = c.Evaluate(ctx, Evaluation{ScriptOptions: ScriptOptions{Target: Target{Context: id}, UserActivation: true}, Expression: "window.open('/popup'); true"})
	if err != nil {
		t.Fatal(err)
	}
	var popup string
	for popup == "" {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case event, ok := <-queue.Events:
			if !ok {
				t.Fatal(queue.Err())
			}
			if event.Method != ContextCreated {
				continue
			}
			var info ContextInfo
			if err := event.Decode(&info); err != nil {
				t.Fatal(err)
			}
			if info.OriginalOpener == id {
				popup = info.Context
			}
		}
	}
	if err := c.CloseContext(ctx, popup, false); err != nil {
		t.Fatal(err)
	}
	if err := c.Unsubscribe(ctx, []string{sub}); err != nil {
		t.Fatal(err)
	}
	if err := c.End(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "linux" {
		profiles, err := filepath.Glob(filepath.Join(temp, "bobo-firefox-*"))
		if err != nil || len(profiles) != 0 {
			t.Fatalf("temporary profile cleanup: %d profiles, %v", len(profiles), err)
		}
	}
	t.Log("popup and shutdown passed")
}
