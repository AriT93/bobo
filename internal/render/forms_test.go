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

func TestControlsShowValues(t *testing.T) {
	node, err := html.Parse(strings.NewReader(`<body>
<p><input data-bobo-id="1" name="name" value="Ari Test"></p>
<p><input data-bobo-id="2" name="empty"></p>
<p><select data-bobo-id="3" name="color"><option value="r">Red</option><optgroup label="g"><option value="b" selected>Blue</option></optgroup></select></p>
<p><select data-bobo-id="4" name="size"><option>Small</option><option>Large</option></select></p>
<p><input data-bobo-id="5" type="checkbox" name="agree" checked></p>
<p><input data-bobo-id="6" type="checkbox" name="news"></p>
<p><textarea data-bobo-id="7" name="msg">first line
second line</textarea></p>
<p><input data-bobo-id="8" type="password" name="pw" value="secret"></p>
<p><input data-bobo-id="9" name="long" value="` + strings.Repeat("a", 60) + `"></p>
</body>`))
	if err != nil {
		t.Fatal(err)
	}
	doc := Render(node, Options{Width: 100})
	text := strings.Join(doc.Plain, "\n")
	for _, want := range []string{
		"[name: Ari Test][1]", "[empty][2]", "[color: Blue][3]", "[size: Small][4]",
		"[checkbox agree: on][5]", "[checkbox news: off][6]", "[msg: first line …][7]",
		"[password][8]", "[long: " + strings.Repeat("a", 30) + "…][9]",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	if doc.Links[0].Text != "name" {
		t.Errorf("link text %q, want the label without the value", doc.Links[0].Text)
	}
}
