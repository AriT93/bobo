package render

import (
	"golang.org/x/net/html"
	"strings"
	"testing"
)

func TestNumberedControlsHidePasswords(t *testing.T) {
	node, err := html.Parse(strings.NewReader(`<body><a href="https://example.org">link</a><input data-bobo-id="1" type="password" value="secret"><textarea data-bobo-id="2">text</textarea><select data-bobo-id="3"><option>one</option></select><input data-bobo-id="4" type="checkbox"><button data-bobo-id="5">Go</button></body>`))
	if err != nil {
		t.Fatal(err)
	}
	doc := Render(node, Options{Width: 80})
	if len(doc.Links) != 6 {
		t.Fatalf("entries=%+v", doc.Links)
	}
	for i, l := range doc.Links {
		if l.N != i+1 || l.Line < 0 {
			t.Errorf("bad entry %+v", l)
		}
		if i > 0 && l.Selector == "" {
			t.Errorf("missing selector %+v", l)
		}
	}
	if strings.Contains(strings.Join(doc.Plain, "\n"), "secret") {
		t.Fatal("password rendered")
	}
}
