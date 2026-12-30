package botcheck

import "testing"

func TestLooks(t *testing.T) {
	for _, tt := range []struct {
		name  string
		title string
		lines []string
		want  bool
	}{
		{"google captcha title", "Sorry...", []string{"Our systems have detected unusual traffic from your computer network."}, true},
		{"title match", "Are you a robot?", nil, true},
		{"case insensitive", "", []string{"VERIFY YOU ARE HUMAN to continue"}, true},
		{"captcha widget", "Login", []string{"Solve the CAPTCHA below"}, true},
		{"reddit challenge", "Reddit - Prove your humanity", nil, true},
		{"reddit challenge body", "", []string{"Prove your humanity to continue"}, true},
		{"cloudflare interstitial", "Just a moment...", nil, true},
		{"phrase after line five", "Guide", []string{"a", "b", "c", "d", "e", "unusual traffic"}, false},
		{"article", "Go 1.22 release", []string{"Go 1.22 adds range over integers."}, false},
		{"empty", "", nil, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := Looks(tt.title, tt.lines); got != tt.want {
				t.Errorf("got %v want %v", got, tt.want)
			}
		})
	}
}

func TestBlockedNeedsShortPage(t *testing.T) {
	lines := []string{"Just a moment, before we start: this is a long article about captchas."}
	if !Blocked("Just a moment...", []string{"Checking your browser"}) {
		t.Error("short challenge page should be blocked")
	}
	long := append([]string{}, lines...)
	for i := 0; i < 80; i++ {
		long = append(long, "A long paragraph of ordinary article text that goes on for a while to make the page long.")
	}
	if Blocked("Captcha design notes", long) {
		t.Error("long article mentioning captcha must not be blocked")
	}
	if Blocked("Hello", []string{"ordinary"}) {
		t.Error("page without a challenge phrase must not be blocked")
	}
}

func TestHTTPRefusal(t *testing.T) {
	const challenge = `<p id="cmsg">Please enable JS and disable any ad blocker</p><script>document.querySelector("#cmsg").remove()</script><iframe src="https://geo.captcha-delivery.com/captcha/" title="DataDome CAPTCHA"></iframe><script src="https://ct.captcha-delivery.com/c.js"></script>`
	for _, tt := range []struct {
		name, pageURL, title string
		lines                []string
		status               int
		source               string
		want                 string
	}{
		{"datadome no text", "https://news.test/path", "nytimes.com", nil, 403, challenge, "the site refused the request to news.test (HTTP 403, bot check)"},
		{"unauthorized", "https://news.test/", "", nil, 401, "", "the site refused the request to news.test (HTTP 401)"},
		{"other refusal", "https://news.test/", "", nil, 429, "", "the site refused the request to news.test (HTTP 429)"},
		{"legal refusal", "https://news.test/", "", nil, 451, "", "the site refused the request to news.test (HTTP 451)"},
		{"visible response", "https://news.test/", "", []string{"Access denied"}, 403, "", ""},
		{"unlisted status", "https://news.test/", "", nil, 500, "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := HTTPRefusal(tt.status, tt.pageURL, tt.title, tt.lines, tt.source); got != tt.want {
				t.Fatalf("HTTPRefusal() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestHTTPRefusalRecognizesDataDomeBootstrapWithoutFrame(t *testing.T) {
	source := `<script>var dd={host:"geo.captcha-delivery.com"}</script><script src="https://ct.captcha-delivery.com/c.js"></script>`
	if BlockedHTML("nytimes.com", nil, source) {
		t.Fatal("BlockedHTML should continue requiring the full DataDome bootstrap")
	}
	if got := HTTPRefusal(403, "https://news.test/", "nytimes.com", nil, source); got != "the site refused the request to news.test (HTTP 403, bot check)" {
		t.Fatalf("HTTPRefusal() = %q", got)
	}
}

func TestDataDomeRefusalAfterInterstitialTextIsRemoved(t *testing.T) {
	const source = `<p id="cmsg">Please enable JS and disable any ad blocker</p><script>document.querySelector("#cmsg").remove()</script><script src="https://ct.captcha-delivery.com/c.js"></script><iframe src="https://geo.captcha-delivery.com/captcha/" title="DataDome CAPTCHA"></iframe>`
	if got := HTTPRefusal(403, "https://news.test/", "nytimes.com", nil, source); got != "the site refused the request to news.test (HTTP 403, bot check)" {
		t.Fatalf("HTTPRefusal() = %q", got)
	}
}
