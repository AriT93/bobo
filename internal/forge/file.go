package forge

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/docs"
)

// FileHistoryDocument builds the readable history listing shown by D on a
// forge file page. commits are in the forge's newest-first order.
func FileHistoryDocument(raw string, r Ref, commits []Commit, client Client) *browser.Page {
	var body strings.Builder
	fmt.Fprintf(&body, "# File history: %s\n\n", r.Path)
	meta := docs.Meta{Title: "File history: " + r.Path, CommitIndex: -1}
	for _, c := range commits {
		short := c.Short
		if short == "" {
			short = c.SHA[:min(12, len(c.SHA))]
		}
		commitURL := client.WebURL(Ref{Host: r.Host, Owner: r.Owner, Repo: r.Repo, Kind: KindCommit, SHA: c.SHA})
		if u, err := url.Parse(commitURL); err == nil {
			q := u.Query()
			q.Set("path", r.Path)
			u.RawQuery = q.Encode()
			commitURL = u.String()
		}
		fmt.Fprintf(&body, "- [%s](%s) %s — %s · %s\n", short, commitURL, c.Subject, c.Author, relativeDate(c.Date))
	}
	if len(commits) > 0 && commits[len(commits)-1].More {
		body.WriteString("\nShowing the latest commits; more history is available on the forge.\n")
	}
	for i := len(commits) - 1; i >= 0; i-- {
		c := commits[i]
		label := c.Short
		if label == "" {
			label = c.SHA[:min(12, len(c.SHA))]
		}
		commitURL := client.WebURL(Ref{Host: r.Host, Owner: r.Owner, Repo: r.Repo, Kind: KindCommit, SHA: c.SHA})
		u, err := url.Parse(commitURL)
		if err == nil {
			q := u.Query()
			q.Set("path", r.Path)
			u.RawQuery = q.Encode()
			commitURL = u.String()
		}
		meta.Commits = append(meta.Commits, docs.CommitNav{URL: commitURL, Label: label + " " + c.Subject})
	}
	u, _ := url.Parse(raw)
	htmlText, info, err := docs.Load(docs.Markdown, []byte(body.String()), u)
	if err != nil {
		return &browser.Page{URL: raw, Title: meta.Title, HTML: "<h1>File history unavailable</h1>", Settled: true}
	}
	info.Meta = meta
	return &browser.Page{URL: raw, Title: meta.Title, HTML: htmlText, Doc: info, Settled: true}
}

func relativeDate(t time.Time) string {
	if t.IsZero() {
		return "date unknown"
	}
	d := time.Since(t)
	if d < 0 {
		d = -d
	}
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%d minutes ago", max(1, int(d.Minutes())))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d hours ago", max(1, int(d.Hours())))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%d days ago", max(1, int(d.Hours()/24)))
	case d < 365*24*time.Hour:
		return fmt.Sprintf("%d months ago", max(1, int(d.Hours()/(24*30.4375))))
	default:
		return fmt.Sprintf("%d years ago", max(1, int(d.Hours()/(24*365.2425))))
	}
}
