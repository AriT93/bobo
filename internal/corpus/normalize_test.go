package corpus

import "testing"

func TestNormalizeDOMStillFindsChanges(t *testing.T) {
	base := `<!doctype html><html><head><script>run()</script></head><body><p id="first">One</p><p>Two</p></body></html>`
	normalized, err := normalizeDOM(base)
	if err != nil {
		t.Fatal(err)
	}
	withoutChromeNoise, err := normalizeDOM(`<html><head></head><body><p id="first">One</p><p>Two</p></body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	if normalized != withoutChromeNoise {
		t.Fatal("doctype and script removal should make these DOMs equal")
	}

	for _, tc := range []struct{ name, changed string }{
		{"attribute", `<!doctype html><html><head><script>other()</script></head><body><p id="second">One</p><p>Two</p></body></html>`},
		{"missing element", `<!doctype html><html><head><script>other()</script></head><body><p id="first">One</p></body></html>`},
		{"text", `<!doctype html><html><head><script>other()</script></head><body><p id="first">Different</p><p>Two</p></body></html>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := normalizeDOM(tc.changed)
			if err != nil {
				t.Fatal(err)
			}
			if got == normalized {
				t.Fatalf("normalization hid a %s change", tc.name)
			}
		})
	}
}
