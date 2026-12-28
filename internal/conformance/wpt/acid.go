package wpt

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/AriT93/bobo/internal/conformance"
)

const acidPage = "acid/acid3/test.html"

// The page runs its own tests array, including retries. Read the messages
// intended for its parent, before the page starts updating the score.
const acidReporter = `
{
 const results = [];
 window.addEventListener("message", e => {
  if (e.source !== window || !e.data || !("test" in e.data)) return;
  results.push([e.data.test, e.data.result, String(e.data.message ?? "")]);
  if (results.length === tests.length) {
   const text = JSON.stringify(results);
   for (let i = 0; i < text.length; i += 1000)
    console.log("WPT:" + text.slice(i, i + 1000));
   console.log("WPT:end");
  }
 });
}
`

func acidScript(path string, body []byte) []byte {
	if path != "/"+acidPage {
		return body
	}
	marker := []byte("window.parent.postMessage({num_tests: tests.length}")
	return bytes.Replace(body, marker, append([]byte(acidReporter), marker...), 1)
}

func Acid(o conformance.Options) ([]conformance.Report, error) {
	if !o.Filter.Path(acidPage) {
		return nil, nil
	}
	dir, err := conformance.WPTAcid.Fetch(o.Cache)
	if err != nil {
		return nil, err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	h := &pageHost{dir: dir, instrument: acidScript}
	return h.serveFrames(func() ([]conformance.Report, error) {
		raw, log, err := h.frameResult(ctx, acidPage, 2*time.Minute)
		if err != nil {
			return nil, fmt.Errorf("Acid3: %w: %v", err, log)
		}
		r, err := acidReport(raw)
		return []conformance.Report{r}, err
	})
}

func acidReport(raw string) (conformance.Report, error) {
	r := conformance.Report{Suite: "wpt-acid3/engine-broker", Commit: conformance.WPTAcid.Commit}
	var results []json.RawMessage
	if err := json.Unmarshal([]byte(raw), &results); err != nil {
		return r, err
	}
	if len(results) != 100 {
		return r, fmt.Errorf("Acid3: got %d results, want 100", len(results))
	}
	for i, item := range results {
		var index int
		var status, detail string
		if err := json.Unmarshal(item, &[]any{&index, &status, &detail}); err != nil {
			return r, err
		}
		if index != i || (status != "pass" && status != "fail") {
			return r, fmt.Errorf("Acid3: bad result at %d: %s", i, item)
		}
		r.Cases = append(r.Cases, conformance.Case{
			ID: fmt.Sprintf("%s: %02d", acidPage, i), Pass: status == "pass", Detail: detail,
		})
	}
	return r, nil
}
