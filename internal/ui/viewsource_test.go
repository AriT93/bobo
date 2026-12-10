package ui

import "testing"

func TestServedSourceLinks(t *testing.T) {
	got := servedSourceLinks(`<a href="/next">Next</a><img src="/img.png"><form action="/send"></form><a href="javascript:alert(1)">bad</a>`, "https://example.test/a")
	if len(got) != 3 {
		t.Fatalf("links = %+v", got)
	}
	want := []string{"https://example.test/next", "https://example.test/img.png", "https://example.test/send"}
	for i := range want {
		if got[i].N != i+1 || got[i].URL != want[i] {
			t.Errorf("link %d = %+v", i, got[i])
		}
	}
}
