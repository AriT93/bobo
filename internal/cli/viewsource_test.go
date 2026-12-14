package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/pagecache"
)

func TestDumpViewSourceAfterRedirect(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/final", http.StatusFound) })
	mux.HandleFunc("/final", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Source-Test", "present")
		w.Header().Set("Set-Cookie", "secret=hidden")
		_, _ = w.Write([]byte(`<html><body><p>served</p><script>document.body.innerHTML="rewritten"</script></body></html>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	out, errOut := new(strings.Builder), new(strings.Builder)
	chrome := dumpChrome(t)
	env := dumpIO{out: out, errw: errOut, cache: pagecache.Policy{Dir: t.TempDir()}, open: func() (*browser.Browser, error) {
		return browser.New(browser.Options{ExecPath: chrome, NoSandbox: os.Getuid() == 0})
	}}
	target := "view-source:" + srv.URL + "/start"
	if err := runDump(env, target, 0, 80, dumpOpts{}, true, 10*time.Second, 0, "", newDumpAuth(target)); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatal(err)
	}
	if got["final_url"] != srv.URL+"/final" || got["status"] != float64(http.StatusOK) || !strings.Contains(got["text"].(string), "<p>served</p>") || strings.Contains(got["text"].(string), "<p>rewritten</p>") {
		t.Fatalf("JSON = %s", out.String())
	}
	headers := got["headers"].(map[string]any)
	if headers["X-Source-Test"] != "present" || headers["Set-Cookie"] != nil {
		t.Fatalf("headers = %+v", headers)
	}
}
