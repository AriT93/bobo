package urlpersist

import "testing"

func TestSafe(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"https://user:pass@example.test/search?q=go&page=2&access_token=secret#chapter&token=secret",
			"https://example.test/search?q=go&page=2#chapter"},
		// Nothing sensitive: byte for byte, order and encoding kept.
		{"https://example.test/s?z=1&a=%2F&q=a+b#:~:text=foo%20bar", "https://example.test/s?z=1&a=%2F&q=a+b#:~:text=foo%20bar"},
		// Filters that share names with OAuth fields stay.
		{"https://git.example/o/r/issues?state=closed&type=all", "https://git.example/o/r/issues?state=closed&type=all"},
		{"https://cdn.example/f?X-Amz-Signature=abc&name=x", "https://cdn.example/f?name=x"},
		{"https://example.test/a?token=x", "https://example.test/a"},
	} {
		if got := Safe(tc.in); got != tc.want {
			t.Errorf("Safe(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCallback(t *testing.T) {
	for _, raw := range []string{
		"https://app.test/cb?code=secret&state=xyz",
		"https://app.test/cb#access_token=secret&token_type=bearer",
		"https://app.test/cb?error=access_denied&state=xyz",
		"https://id.test/oauth/callback",
		"https://app.test/signin-oidc",
	} {
		if !Callback(raw) {
			t.Errorf("Callback(%q) = false", raw)
		}
	}
	for _, raw := range []string{
		"https://example.test/search?q=code",
		"https://git.example/o/r/issues?state=closed",
		"https://shop.test/checkout?code=SAVE10",
		"https://example.test/callback-hell-explained",
	} {
		if Callback(raw) {
			t.Errorf("Callback(%q) = true for an ordinary page", raw)
		}
	}
}
