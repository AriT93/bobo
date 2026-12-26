package bidi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
)

type Page struct {
	URL     string
	Title   string
	DOM     string
	Status  int
	Headers http.Header
	Body    []byte
}

const idleTime = 500 * time.Millisecond

// LoadPage waits for load and a quiet network in the selected context.
// The response collector retains up to 64 MiB per response.
func (c *Client) LoadPage(ctx context.Context, id, address string) (page Page, err error) {
	methods := []string{BeforeRequestSent, ResponseCompleted, FetchError}
	q := c.Listen(1024, methods...)
	defer q.Close()
	subscription, err := c.Subscribe(ctx, Subscription{Events: methods, Contexts: []string{id}})
	if err != nil {
		return page, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		err = errors.Join(err, c.Unsubscribe(cleanup, []string{subscription}))
	}()
	collector, err := c.AddDataCollector(ctx, Collector{DataTypes: []string{"response"}, MaxEncodedDataSize: 64 << 20, Contexts: []string{id}})
	if err != nil {
		return page, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		err = errors.Join(err, c.RemoveDataCollector(cleanup, collector))
	}()
	nav, err := c.Navigate(ctx, NavigateOptions{Context: id, URL: address, Wait: "complete"})
	if err != nil {
		return page, err
	}
	if nav.Navigation == "" {
		return page, errors.New("navigation has no network response")
	}
	main, err := waitIdle(ctx, q, id, nav.Navigation)
	if err != nil {
		return page, err
	}
	page.Status = main.Response.Status
	page.Headers = make(http.Header)
	for _, h := range main.Response.Headers {
		value, err := h.Value.Bytes()
		if err != nil {
			return page, err
		}
		page.Headers.Add(h.Name, string(value))
	}
	data, err := c.GetData(ctx, DataRequest{Request: main.Request.Request, Collector: collector, DataType: "response", Disown: true})
	if err != nil {
		return page, err
	}
	page.Body, err = data.Bytes()
	if err != nil {
		return page, err
	}
	result, err := c.Evaluate(ctx, Evaluation{
		ScriptOptions: ScriptOptions{Target: Target{Context: id}},
		Expression:    "[location.href, document.title, document.documentElement.outerHTML]",
	})
	if err != nil {
		return page, err
	}
	value, err := result.Result.GoValue()
	if err != nil {
		return page, err
	}
	fields, ok := value.([]any)
	if !ok || len(fields) != 3 {
		return page, errors.New("invalid page snapshot")
	}
	for i, dest := range []*string{&page.URL, &page.Title, &page.DOM} {
		*dest, ok = fields[i].(string)
		if !ok {
			return page, errors.New("invalid page snapshot field")
		}
	}
	return page, nil
}

func waitIdle(ctx context.Context, q *Queue, id, navigation string) (NetworkEvent, error) {
	active := make(map[string]bool)
	var main NetworkEvent
	timer := time.NewTimer(idleTime)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return main, ctx.Err()
		case <-timer.C:
			if len(active) == 0 && main.Request.Request != "" && len(q.Events) == 0 {
				return main, nil
			}
			timer.Reset(idleTime)
		case event, ok := <-q.Events:
			if !ok {
				return main, q.Err()
			}
			var n NetworkEvent
			if err := event.Decode(&n); err != nil {
				return main, err
			}
			if n.Context != id {
				continue
			}
			request := n.Request.Request
			if event.Method == BeforeRequestSent {
				active[request] = true
			} else {
				delete(active, request)
				if n.Navigation == navigation {
					if event.Method == FetchError {
						return main, fmt.Errorf("navigation failed: %s", n.ErrorText)
					}
					main = n
				}
			}
			timer.Reset(idleTime)
		}
	}
}
