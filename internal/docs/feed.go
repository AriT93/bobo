package docs

import (
	"fmt"
	"html"
	"net/url"
	"strings"
	"time"

	"git.turetzky.org/bobo/bobo/internal/feeds"
)

func init() { Register(Feed, convertFeed) }

func convertFeed(body []byte, base *url.URL) (string, Meta, error) {
	if base == nil {
		return "", Meta{}, fmt.Errorf("feed URL is missing")
	}
	f, err := feeds.Parse(body, base.String(), time.Now())
	if err != nil {
		return "", Meta{}, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "<html><head><title>%s</title></head><body><h1>%s</h1>", html.EscapeString(f.Title), html.EscapeString(f.Title))
	for _, e := range f.Entries {
		title := e.Title
		if title == "" {
			title = e.URL
		}
		timeLabel := feeds.TimeLabel(e.Date)
		date := e.Date.Format("2006-01-02")
		if timeLabel != "" {
			date += " " + timeLabel
		}
		fmt.Fprintf(&b, "<article><h2><a href=\"%s\">%s</a></h2><p>%s · %s</p><p>%s</p></article>", html.EscapeString(e.URL), html.EscapeString(title), html.EscapeString(date), html.EscapeString(e.Author), html.EscapeString(e.Summary))
	}
	b.WriteString("</body></html>")
	return b.String(), Meta{Title: f.Title}, nil
}
