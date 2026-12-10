package render

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestButtonLabels(t *testing.T) {
	cases := []struct {
		name, html, want string
	}{
		{"typed button keeps its text", `<button type="button">Save draft</button>`, "Save draft"},
		{"submit button keeps its text", `<button type="submit"> Sign
			in </button>`, "Sign in"},
		{"aria-label wins", `<button type="button" aria-label="Close dialog">×</button>`, "Close dialog"},
		{"aria-labelledby", `<span id="l1">Next</span><span id="l2">page</span><button aria-labelledby="l1 l2"></button>`, "Next page"},
		{"title on icon button", `<button title="Search"><svg></svg></button>`, "Search"},
		{"svg title", `<button><svg><title>Menu</title></svg></button>`, "Menu"},
		{"img alt", `<button><img src="x.png" alt="Share"></button>`, "Share"},
		{"icon aria-label", `<button><i class="icon" aria-label="Settings"></i></button>`, "Settings"},
		{"input value", `<input type="submit" value="Go">`, "Go"},
		{"input title", `<input type="button" title="Refresh">`, "Refresh"},
		{"image input alt", `<input type="image" src="s.png" alt="Find">`, "Find"},
		{"name fallback", `<button name="like"></button>`, "like"},
		{"bare submit", `<input type="submit">`, "submit"},
		{"bare button", `<button><span class="icon"></span></button>`, "button"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := strings.Replace(c.html, "<button", `<button data-bobo-id="1"`, 1)
			src = strings.Replace(src, "<input", `<input data-bobo-id="1"`, 1)
			node, err := html.Parse(strings.NewReader("<body>" + src + "</body>"))
			if err != nil {
				t.Fatal(err)
			}
			doc := Render(node, Options{Width: 80})
			if len(doc.Links) != 1 || doc.Links[0].Text != c.want {
				t.Fatalf("links = %+v, want label %q", doc.Links, c.want)
			}
			if !strings.Contains(strings.Join(doc.Plain, "\n"), "["+c.want+"]") {
				t.Fatalf("page = %q, want [%s]", doc.Plain, c.want)
			}
		})
	}
}
