package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestInvalidSiteRegex(t *testing.T) {
	for key, entry := range map[string]string{
		"match_url": "match_url = '['",
		"rewrite":   "match = 'example.test'\nrewrite = ['[', 'replacement']",
	} {
		t.Run(key, func(t *testing.T) {
			path := writeConfig(t, "[[site]]\nmatch = 'valid.test'\n[[site]]\n"+entry+"\n")
			_, _, err := runCapture(t, "-config", path, "-print-config")
			if exitCode(err) != 2 || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "site[2]."+key) {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestSiteRulesDumpAndDaemon(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/rewritten/topic":
			io.WriteString(w, `<title>Fixture</title><nav>outside selection</nav>
<main><p>keep me</p><p class="ad">strip me</p></main>
<script>setTimeout(() => {
 const p = document.createElement("p"); p.id = "late"; p.textContent = "late content";
 document.querySelector("main").append(p);
}, 350)</script>`)
		case "/view":
			fmt.Fprintf(w, "<title>Article</title><nav>page navigation</nav><article><h1>Article</h1><p>%s</p></article>",
				strings.Repeat("This article explains the topic in detail, with examples and practical advice. ", 12))
		default:
			io.WriteString(w, "<p>unmatched content</p>")
		}
	}))
	defer srv.Close()
	cfg := writeConfig(t, `
[[site]]
match_url = '/source/'
rewrite = ['/source/(.*)$', '/rewritten/$1']
view = 'page'
wait_for = '#late'
settle = '0s'
select = 'main'
strip = ['.ad']
[[site]]
match_url = '/rewritten/'
rewrite = ['/rewritten/', '/source/']
[[site]]
match_url = '/view$'
view = 'page'
settle = '0s'
`)
	stop := startDaemon(t)
	defer stop()

	check := func(chrome string, extra ...string) []map[string]any {
		t.Helper()
		args := append([]string{"-config", cfg, "-json", "-chrome", chrome}, extra...)
		args = append([]string{"-dump"}, args...)
		if os.Getuid() == 0 {
			args = append([]string{"-no-sandbox"}, args...)
		}
		out, stderr, err := runCapture(t, args...)
		if err != nil {
			t.Fatalf("dump: %v (%s)", err, stderr)
		}
		return jsonLines(t, out)
	}
	source, dest := srv.URL+"/source/topic", srv.URL+"/rewritten/topic"
	warm := check("/missing/chrome", source, srv.URL+"/view", srv.URL+"/unmatched")
	private := check(dumpChrome(t), "-no-serve", source, srv.URL+"/view", srv.URL+"/unmatched")
	for i, row := range warm {
		for _, k := range []string{"elapsed_ms", "fetched_at"} {
			delete(row, k)
			delete(private[i], k)
		}
		if !reflect.DeepEqual(row, private[i]) {
			t.Fatalf("warm %v differs from private %v", row, private[i])
		}
	}
	row := warm[0]
	if row["site_rule"] != "/source/" || row["url"] != source || row["final_url"] != dest || row["settled"] != true ||
		!strings.Contains(row["text"].(string), "late content") || strings.Contains(row["text"].(string), "strip me") ||
		strings.Contains(row["text"].(string), "outside selection") {
		t.Errorf("rule did not restrict or wait: %v", row)
	}
	if warm[1]["mode"] != "page" || warm[1]["settled"] != false || !strings.Contains(warm[1]["text"].(string), "page navigation") || warm[2]["site_rule"] != nil {
		t.Errorf("view or unmatched rule: %v", warm)
	}
	row = check("/missing/chrome", "-select", "nav", "-wait-for=", source)[0]
	if row["text"] != "outside selection" || row["settled"] != false {
		t.Errorf("explicit selection and empty wait selector: %v", row)
	}
	row = check("/missing/chrome", "-settle=0s", source)[0]
	if row["settled"] != false {
		t.Errorf("explicit settle should take precedence over the rule's wait selector: %v", row)
	}
	row = check("/missing/chrome", "-page=false", srv.URL+"/view")[0]
	if row["mode"] != "reader" || strings.Contains(row["text"].(string), "page navigation") {
		t.Errorf("explicit reader view: %v", row)
	}
}
