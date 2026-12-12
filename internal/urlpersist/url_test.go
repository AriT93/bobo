package urlpersist

import "testing"

func TestSafe(t *testing.T) {
	got := Safe("https://user:pass@example.test/search?q=go&page=2&access_token=secret#chapter&state=secret")
	if got != "https://example.test/search?page=2&q=go#chapter" {
		t.Fatalf("Safe = %q", got)
	}
}

func TestCallback(t *testing.T) {
	for _, raw := range []string{"https://id.test/cb?code=secret", "https://id.test/oauth/callback"} {
		if !Callback(raw) {
			t.Errorf("Callback(%q) = false", raw)
		}
	}
	if Callback("https://example.test/search?q=code") {
		t.Fatal("ordinary search classified as callback")
	}
}
