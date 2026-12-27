package bidi

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
	"time"
)

func TestPage(t *testing.T) {
	c, p, ctx := fake(t)
	pages := make(chan Page, 1)
	errs := make(chan error, 1)
	go func() {
		page, err := c.LoadPage(ctx, "tab", "https://example.org/")
		pages <- page
		errs <- err
	}()
	p.reply(p.command("session.subscribe").ID, `{"subscription":"s"}`)
	p.reply(p.command("network.addDataCollector").ID, `{"collector":"c"}`)
	nav := p.command("browsingContext.navigate")
	if !strings.Contains(string(nav.Params), `"wait":"complete"`) {
		t.Fatal(string(nav.Params))
	}
	p.event(BeforeRequestSent, `{"context":"tab","navigation":"n","request":{"request":"main"}}`)
	p.event(ResponseCompleted, `{"context":"tab","navigation":"n","request":{"request":"main"},"response":{"status":302}}`)
	p.event(BeforeRequestSent, `{"context":"tab","navigation":"n","request":{"request":"final"}}`)
	p.event(ResponseCompleted, `{"context":"tab","navigation":"n","request":{"request":"final"},"response":{"status":201,"headers":[{"name":"X-Test","value":{"type":"string","value":"one"}},{"name":"x-test","value":{"type":"base64","value":"dHdv"}}]}}`)
	p.event(BeforeRequestSent, `{"context":"tab","request":{"request":"image"}}`)
	p.event(BeforeRequestSent, `{"context":"other","request":{"request":"other"}}`)
	p.reply(nav.ID, `{"navigation":"n","url":"https://example.org/"}`)
	time.Sleep(idleTime + 50*time.Millisecond)
	p.event(FetchError, `{"context":"tab","request":{"request":"image"}}`)
	start := time.Now()
	data := p.command("network.getData")
	if time.Since(start) < idleTime-20*time.Millisecond {
		t.Fatal("network still busy")
	}
	if !strings.Contains(string(data.Params), `"request":"final"`) {
		t.Fatal(string(data.Params))
	}
	p.reply(data.ID, `{"bytes":{"type":"base64","value":"Ym9keQ=="}}`)
	p.reply(p.command("script.evaluate").ID, `{"type":"success","realm":"r","result":{"type":"array","value":[{"type":"string","value":"url"},{"type":"string","value":"title"},{"type":"string","value":"dom"}]}}`)
	p.reply(p.command("network.removeDataCollector").ID, "{}")
	p.reply(p.command("session.unsubscribe").ID, "{}")
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
	page := <-pages
	if page.Status != 201 || page.Title != "title" || page.URL != "url" || page.DOM != "dom" || string(page.Body) != "body" || strings.Join(page.Headers.Values("X-Test"), ",") != "one,two" {
		t.Fatal(page)
	}
}

func TestAuthAndPopup(t *testing.T) {
	c, p, ctx := fake(t)
	q := c.Listen(4)
	defer q.Close()
	done := make(chan error, 1)
	go func() {
		for event := range q.Events {
			var n NetworkEvent
			if event.Method == ContextCreated {
				var info ContextInfo
				if err := event.Decode(&info); err != nil {
					done <- err
					return
				}
				done <- c.CloseContext(ctx, info.Context, false)
				return
			}
			if err := event.Decode(&n); err != nil {
				done <- err
				return
			}
			var err error
			if event.Method == BeforeRequestSent {
				err = c.ContinueRequest(ctx, ContinueRequestOptions{Request: n.Request.Request})
			} else {
				err = c.ContinueWithAuth(ctx, Auth{Request: n.Request.Request, Action: "provideCredentials", Credentials: &Credentials{Type: "password", Username: "test", Password: "example"}})
			}
			if err != nil {
				done <- err
				return
			}
		}
	}()
	p.event(BeforeRequestSent, `{"isBlocked":true,"request":{"request":"r"}}`)
	p.reply(p.command("network.continueRequest").ID, "{}")
	p.event(AuthRequired, `{"isBlocked":true,"request":{"request":"r"}}`)
	auth := p.command("network.continueWithAuth")
	if !strings.Contains(string(auth.Params), `"action":"provideCredentials"`) {
		t.Fatal("wrong auth action")
	}
	p.reply(auth.ID, "{}")
	p.event(ContextCreated, `{"context":"popup","originalOpener":"tab"}`)
	popup := p.command("browsingContext.close")
	if !strings.Contains(string(popup.Params), `"context":"popup"`) {
		t.Fatal("wrong popup")
	}
	p.reply(popup.ID, "{}")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestRemoteValue(t *testing.T) {
	var v RemoteValue
	if err := json.Unmarshal([]byte(`{"type":"object","value":[["items",{"type":"array","value":[{"type":"number","value":"-0"},{"type":"bigint","value":"12345678901234567890"},{"type":"null"}]}]]}`), &v); err != nil {
		t.Fatal(err)
	}
	result, err := v.GoValue()
	if err != nil {
		t.Fatal(err)
	}
	items := result.(map[string]any)["items"].([]any)
	if !math.Signbit(items[0].(float64)) || items[1].(interface{ String() string }).String() != "12345678901234567890" || items[2] != nil {
		t.Fatal(items)
	}
	c, p, ctx := fake(t)
	done := make(chan error, 1)
	go func() {
		_, err := c.CallFunction(ctx, Function{FunctionDeclaration: "()=>{throw 1}"})
		done <- err
	}()
	p.reply(p.command("script.callFunction").ID, `{"type":"exception","exceptionDetails":{"text":"1"}}`)
	var ex *Exception
	if err := <-done; !errors.As(err, &ex) || ex.Text != "1" {
		t.Fatal(err)
	}
}
