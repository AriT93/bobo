package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/pagecache"
	"github.com/AriT93/bobo/internal/reader"
)

// redditChallenge is the text of a human-verification page. Its title is
// generic, so only the body text can trigger the check.
const redditChallenge = `<html><head><title>Reddit</title></head><body>
<h1>Prove your humanity</h1>
<p>Complete the check below to continue to the site.</p>
</body></html>`

// emptyChallenge is an interstitial with a title and no body text, as some
// Stack Overflow challenge pages render.
const emptyChallenge = `<html><head><title>Just a moment...</title></head><body></body></html>`

const dataDomeChallenge = `<html><head><title>nytimes.com</title></head><body>
<script src="https://ct.captcha-delivery.com/c.js"></script>
<iframe src="https://geo.captcha-delivery.com/captcha/" title="DataDome CAPTCHA" style="height:100vh"></iframe>
</body></html>`

const dataDomeBootstrap = `<html><head><title>nytimes.com</title></head><body>
<script>var dd={host:"geo.captcha-delivery.com"}</script>
<script src="https://ct.captcha-delivery.com/c.js"></script>
</body></html>`

type refusalSession struct {
	engine.Session
	pages map[string]*engine.Page
}

func (s *refusalSession) LoadWaitFor(_ context.Context, url string, _, _ time.Duration, _ string) (*engine.Page, error) {
	p := *s.pages[url]
	return &p, nil
}

func (s *refusalSession) LoadFresh(ctx context.Context, url string, timeout, settle time.Duration, waitFor string) (*engine.Page, error) {
	return s.LoadWaitFor(ctx, url, timeout, settle, waitFor)
}

func (s *refusalSession) Close() {}

func (s *refusalSession) Private() bool { return false }

func TestRedditChallengeExits5(t *testing.T) {
	p, err := reader.Parse(redditChallenge, "https://www.reddit.com/r/golang/", "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = renderDump(p, reader.Page, 80, dumpOpts{})
	if got := exitCode(err); got != 5 {
		t.Fatalf("exit %d, want 5 (err %v)", got, err)
	}
	msg := blockedError("https://www.reddit.com/r/golang/").Error()
	if msg != "blocked by a bot check on www.reddit.com" {
		t.Fatalf("message %q", msg)
	}
	if exitCode(blockedError("https://www.reddit.com/")) != 5 {
		t.Fatal("blockedError is not exit 5")
	}
}

func TestEmptyChallengeIsNotExit4(t *testing.T) {
	p, err := reader.Parse(emptyChallenge, "https://stackoverflow.com/questions/1", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := renderDump(p, reader.Page, 80, dumpOpts{}); exitCode(err) != 5 {
		t.Fatalf("exit %d, want 5 (err %v)", exitCode(err), err)
	}
}

func TestBotCheckJSONSetsBlocked(t *testing.T) {
	p, err := reader.Parse(redditChallenge, "https://www.reddit.com/", "")
	if err != nil {
		t.Fatal(err)
	}
	res, _ := renderDump(p, reader.Page, 80, dumpOpts{})
	var b bytes.Buffer
	if err := writeJSONOpts(&b, "https://www.reddit.com/", "https://www.reddit.com/", res, time.Second, false, 200, true, "", ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), `"blocked":true`) {
		t.Fatalf("JSON lacks blocked:true: %s", b.String())
	}
}

func TestNormalJSONOmitsBlocked(t *testing.T) {
	res := fixtureParsed(t).Render(reader.Page, 80, false)
	var b bytes.Buffer
	if err := writeJSONOpts(&b, "u", "u", res, 0, false, 200, true, "", ""); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "blocked") {
		t.Fatalf("normal page has a blocked field: %s", b.String())
	}
}

func TestOfflineDataDomeChallengeExits5AndWidgetDoesNot(t *testing.T) {
	cacheDir := t.TempDir() + "/cache"
	cache := pagecache.Policy{Dir: cacheDir, MaxBytes: 1 << 20}
	targets := []struct {
		url, title, html string
		blocked          bool
	}{
		{"https://news.test/challenge", "nytimes.com", dataDomeChallenge, true},
		{"https://news.test/article", "Product review", `<html><head><title>Product review</title></head><body><article><p>` + strings.Repeat("A detailed paragraph about this product and how it performed in ordinary use. ", 60) + `</p></article><iframe title="reCAPTCHA" src="https://www.google.com/recaptcha/api2/anchor"></iframe></body></html>`, false},
	}
	for _, tc := range targets {
		cache.Save(tc.url, "", &engine.Page{URL: tc.url, Title: tc.title, HTML: tc.html, HTTPStatus: 200, FetchedAt: time.Now()})
	}
	for _, tc := range targets {
		t.Run(tc.url, func(t *testing.T) {
			var out, errout bytes.Buffer
			env := dumpIO{out: &out, errw: &errout, cache: pagecache.Policy{Dir: cacheDir, Offline: true}, open: func() (engine.Session, error) {
				t.Fatal("offline cache miss opened a browser")
				return nil, nil
			}}
			err := runDump(env, tc.url, reader.Page, 80, dumpOpts{}, true, time.Second, 0, "", newDumpAuth(tc.url))
			if tc.blocked {
				if exitCode(err) != 5 || !strings.Contains(out.String(), `"blocked":true`) {
					t.Fatalf("challenge: output %s, err %v", out.String(), err)
				}
			} else if err != nil || strings.Contains(out.String(), `"blocked":true`) {
				t.Fatalf("ordinary widget: output %s, err %v", out.String(), err)
			}
		})
	}
}

func TestEmptyHTTPRefusalUsesBotCheckExitAndJSONField(t *testing.T) {
	url := "https://news.test/challenge"
	session := &refusalSession{pages: map[string]*engine.Page{
		url: {URL: url, Title: "nytimes.com", HTML: dataDomeBootstrap, Doc: docs.Info{Kind: docs.HTML}, HTTPStatus: 403, FetchedAt: time.Now()},
	}}
	for _, jsonOut := range []bool{false, true} {
		var out, errout bytes.Buffer
		env := dumpIO{out: &out, errw: &errout, engineName: "bobo", open: func() (engine.Session, error) { return session, nil }}
		err := runDump(env, url, reader.Page, 80, dumpOpts{}, jsonOut, time.Second, 0, "", newDumpAuth(url))
		if exitCode(err) != 5 {
			t.Fatalf("json=%v exit = %d, want 5 (err %v)", jsonOut, exitCode(err), err)
		}
		if jsonOut {
			if !strings.Contains(out.String(), `"error":"the site refused the request to news.test (HTTP 403, bot check); -engine chrome may work"`) || !strings.Contains(out.String(), `"http_status":403`) || !strings.Contains(out.String(), `"blocked":true`) {
				t.Fatalf("JSON refusal lacks reason/status: %s", out.String())
			}
		} else if err.Error() != "the site refused the request to news.test (HTTP 403, bot check); -engine chrome may work" {
			t.Fatalf("refusal error = %q", err)
		}
	}
}

func TestEmptyHTTPRefusalWithoutBotCheckExitsFour(t *testing.T) {
	url := "https://news.test/limit"
	session := &refusalSession{pages: map[string]*engine.Page{
		url: {URL: url, Title: "news.test", HTML: `<html><head><title>news.test</title></head><body></body></html>`, Doc: docs.Info{Kind: docs.HTML}, HTTPStatus: 429, FetchedAt: time.Now()},
	}}
	var out, errout bytes.Buffer
	env := dumpIO{out: &out, errw: &errout, engineName: "bobo", open: func() (engine.Session, error) { return session, nil }}
	err := runDump(env, url, reader.Page, 80, dumpOpts{}, true, time.Second, 0, "", newDumpAuth(url))
	if exitCode(err) != 4 || !strings.Contains(out.String(), `"http_status":429`) || !strings.Contains(out.String(), "the site refused the request to news.test (HTTP 429)") || strings.Contains(out.String(), `"blocked":true`) {
		t.Fatalf("exit=%d JSON=%s error=%v", exitCode(err), out.String(), err)
	}
}

func TestBatchHTTPRefusalsKeepStatusesAndOverallExit(t *testing.T) {
	challengeURL, limitURL := "https://news.test/challenge", "https://news.test/limit"
	session := &refusalSession{pages: map[string]*engine.Page{
		challengeURL: {URL: challengeURL, Title: "nytimes.com", HTML: dataDomeChallenge, Doc: docs.Info{Kind: docs.HTML}, HTTPStatus: 403, FetchedAt: time.Now()},
		limitURL:     {URL: limitURL, Title: "news.test", HTML: `<html><head><title>news.test</title></head><body></body></html>`, Doc: docs.Info{Kind: docs.HTML}, HTTPStatus: 429, FetchedAt: time.Now()},
	}}
	var out, errout bytes.Buffer
	env := dumpIO{out: &out, errw: &errout, engineName: "bobo", open: func() (engine.Session, error) { return session, nil }}
	err := runDumpBatch(env, []string{limitURL, challengeURL}, reader.Page, 80, dumpOpts{}, true, time.Second, 0, "", newDumpAuth(limitURL))
	if exitCode(err) != 5 {
		t.Fatalf("batch exit = %d, want 5 (err %v)", exitCode(err), err)
	}
	rows := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(rows) != 2 || !strings.Contains(rows[0], `"http_status":429`) || strings.Contains(rows[0], `"blocked":true`) || !strings.Contains(rows[1], `"blocked":true`) || !strings.Contains(rows[1], `"http_status":403`) {
		t.Fatalf("batch refusal rows: %s", out.String())
	}
}
