package secrets

import "testing"

func TestMatchURL(t *testing.T) {
	for _, c := range []struct {
		page, item string
		want       int
	}{
		{"https://example.com/login", "https://example.com", 0},
		{"https://example.com/login", "https://example.com:443/x", 0},
		{"https://example.com/login", "http://example.com", 0},
		{"https://example.com/login", "example.com", 0},
		{"https://example.com:8443/", "https://example.com", 1},
		{"https://example.com:8443/", "http://example.com", 1},
		{"https://example.com:8443/", "example.com:8443", 0},
		{"http://example.com/", "https://example.com", 1},
		{"http://example.com/", "example.com", 1},
		{"http://localhost:3000/", "http://localhost:3000", 0},
		{"http://localhost:3000/", "localhost:3000", 0},
		{"http://localhost:9999/", "http://localhost:3000", 1},
		{"http://127.0.0.1:9999/", "http://127.0.0.1", 1},
		{"https://login.example.com/", "https://example.com", 1},
		{"https://example.org/", "https://example.com", -1},
	} {
		if got := matchURL(c.page, c.item); got != c.want {
			t.Errorf("matchURL(%q, %q) = %d, want %d", c.page, c.item, got, c.want)
		}
	}
}
