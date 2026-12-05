package reader

import (
	"reflect"
	"strings"
	"testing"
)

func TestDetectFeeds(t *testing.T) {
	const page = `<html lang="en-GB"><head>
<base href="/blog/">
<link rel="canonical" href="https://example.org/post">
<link rel="alternate" type="application/rss+xml" title="RSS" href="feed.xml">
<link rel="alternate" type="application/atom+xml; charset=utf-8" title="Atom" href="/atom.xml">
<link rel="Alternate" type="Application/Feed+JSON" title="JSON" href="https://example.org/feed.json">
<link rel="alternate" type="application/rss+xml" title="RSS again" href="/blog/feed.xml">
<link rel="alternate" type="text/html" hreflang="de" href="/de/">
<link rel="stylesheet" type="application/rss+xml" href="/not-a-feed.xml">
<link rel="alternate" type="application/rss+xml" href="javascript:alert(1)">
<link rel="alternate" type="application/rss+xml" href="">
</head><body><p>Hi</p>
<link rel="alternate feed" type="application/atom+xml" title="Comments
  feed" href="comments.atom">
<a rel="alternate" type="application/rss+xml" href="/anchor.xml">anchor</a>
</body></html>`
	p, err := Parse(page, "https://example.org/blog/post?x=1", "T")
	if err != nil {
		t.Fatal(err)
	}
	want := Meta{
		Canonical: "https://example.org/post",
		Lang:      "en-GB",
		Feeds: []Feed{
			{URL: "https://example.org/blog/feed.xml", Title: "RSS", Type: "application/rss+xml"},
			{URL: "https://example.org/atom.xml", Title: "Atom", Type: "application/atom+xml"},
			{URL: "https://example.org/feed.json", Title: "JSON", Type: "application/feed+json"},
			{URL: "https://example.org/blog/comments.atom", Title: "Comments feed", Type: "application/atom+xml"},
		},
	}
	if got := p.Render(Page, 80, false).Meta; !reflect.DeepEqual(got, want) {
		t.Fatalf("meta:\n got %+v\nwant %+v", got, want)
	}
	if got := p.Render(Reader, 80, false).Meta; !reflect.DeepEqual(got, want) {
		t.Fatalf("reader meta differs: %+v", got)
	}
}

func TestDetectFeedsRelativeToFinalURL(t *testing.T) {
	p, err := Parse(`<link rel=alternate type=application/rss+xml href="../rss">`, "https://example.org/a/b/c", "")
	if err != nil {
		t.Fatal(err)
	}
	res := p.Render(Page, 80, false)
	if len(res.Feeds) != 1 || res.Feeds[0].URL != "https://example.org/a/rss" {
		t.Fatalf("feeds: %+v", res.Feeds)
	}
	if res.Canonical != "" || res.Lang != "" {
		t.Fatalf("unexpected meta: %+v", res.Meta)
	}
}

func TestDetectFeedsNone(t *testing.T) {
	p, _ := Parse(`<p>no feeds</p>`, "https://example.org/", "")
	if f := p.Render(Page, 80, false).Feeds; f != nil {
		t.Fatalf("feeds: %+v", f)
	}
}

func TestDetectFeedsSanitizes(t *testing.T) {
	p, _ := Parse("<link rel=alternate type=application/rss+xml title=\"evil\x1b]52;c;eA==\x07\" href=/f>", "https://example.org/", "")
	f := p.Render(Page, 80, false).Feeds
	if len(f) != 1 || strings.ContainsAny(f[0].Title, "\x1b\x07") {
		t.Fatalf("feeds: %q", f)
	}
}

func TestPublished(t *testing.T) {
	body := strings.Repeat("<p>This paragraph is long enough to count as part of a real article body, with several sentences of text.</p>", 6)
	p, err := Parse(`<head><meta property="article:published_time" content="2026-11-30T08:00:00Z"></head><body><article><h1>Post</h1>`+body+`</article></body>`, "https://example.org/post", "Post")
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Published(); got != "2026-11-30" {
		t.Fatalf("published %q", got)
	}
	p, _ = Parse(`<p>short</p>`, "https://example.org/", "")
	if got := p.Published(); got != "" {
		t.Fatalf("published %q", got)
	}
}
