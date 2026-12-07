package ui

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"os"
	"strings"

	"git.turetzky.org/ari/bobo/internal/browser"
	"git.turetzky.org/ari/bobo/internal/docs"
	"git.turetzky.org/ari/bobo/internal/forge"
	"git.turetzky.org/ari/bobo/internal/localgit"
)

// loadForgePage converts a forge URL to the same reader document used by diffs.
func (m *Model) loadForgePage(ctx context.Context, raw string) (*browser.Page, bool, error) {
	r, ok := forge.ParseURL(raw)
	if !ok {
		return nil, false, nil
	}
	c, err := forge.For(ctx, r.Host, m.cfg.Forge)
	if err != nil {
		return nil, false, err
	}
	u, _ := url.Parse(raw)
	start := ""
	var body []byte
	meta := docs.Meta{CommitIndex: -1}
	if r.Kind == forge.KindPR {
		pr, e := c.PR(ctx, r)
		if e != nil {
			return nil, true, e
		}
		commits, e := c.Commits(ctx, r)
		if e != nil {
			return nil, true, e
		}
		versions, e := c.Versions(ctx, r)
		if e != nil {
			return nil, true, e
		}
		if since := u.Query().Get("bobo-since"); since != "" {
			for _, v := range versions {
				if v.Before == since {
					dir, _ := os.Getwd()
					if repo, openErr := localgit.Open(ctx, dir); openErr == nil && repo.HasCommit(ctx, pr.Base.SHA) && repo.HasCommit(ctx, v.Before) && repo.HasCommit(ctx, pr.Head.SHA) {
						entries, rangeErr := repo.RangeDiff(ctx, pr.Base.SHA+".."+v.Before, pr.Base.SHA+".."+pr.Head.SHA)
						if rangeErr == nil {
							return localRangeDiffPage(raw, entries), true, nil
						}
					}
				}
			}
		}
		for _, cm := range commits {
			meta.Commits = append(meta.Commits, docs.CommitNav{URL: cm.URL, Label: cm.Short + " " + cm.Subject})
		}
		for _, v := range versions {
			meta.Versions = append(meta.Versions, docs.CommitNav{URL: c.WebURL(forge.Ref{Host: r.Host, Owner: r.Owner, Repo: r.Repo, Kind: forge.KindPR, Number: r.Number}) + "/files?bobo-since=" + url.QueryEscape(v.Before), Label: v.Before})
		}
		meta.Title = pr.Title
		start = fmt.Sprintf("<h1>%s</h1><p>%s · %s · %s ← %s</p>", html.EscapeString(pr.Title), html.EscapeString(pr.State), html.EscapeString(pr.Author), html.EscapeString(pr.Base.Ref), html.EscapeString(pr.Head.Ref))
		if pr.Body != "" {
			rendered, _, _ := docs.Convert(docs.Markdown, []byte(pr.Body), u)
			start += rendered
		}
		start += "<h2>Commits</h2><ul>"
		for i, cm := range commits {
			start += fmt.Sprintf("<li><a href=%q>%d. %s %s</a> — %s</li>", html.EscapeString(cm.URL), i+1, html.EscapeString(cm.Short), html.EscapeString(cm.Subject), html.EscapeString(cm.Author))
		}
		start += "</ul>"
		for i, v := range versions {
			start += fmt.Sprintf("<p>Version · pushed by %s · <a href=%q>changes since this version</a></p>", html.EscapeString(v.Actor), html.EscapeString(meta.Versions[i].URL))
		}
		start += "<p><a href=" + html.EscapeString(c.WebURL(r)) + "/files>All changes</a></p>"
		if r.Kind == forge.KindPR {
			body, err = c.Diff(ctx, r)
			if err != nil {
				return nil, true, err
			}
		}
	} else {
		body, err = c.Diff(ctx, r)
		if err != nil {
			return nil, true, err
		}
	}
	_, info, err := docs.Load(docs.Diff, body, u)
	if err != nil {
		return nil, true, err
	}
	if start != "" {
		info.Meta = meta
		info.Meta.Title = meta.Title
		info.Meta.CommitIndex = -1
		info.Meta.Lang = strings.TrimSpace(info.Meta.Lang)
		info.Source = string(body)
	}
	content, _, _ := docs.Convert(docs.Diff, body, u)
	page := &browser.Page{URL: raw, Title: info.Meta.Title, HTML: start + content, Doc: info, Settled: true}
	return page, true, nil
}

func localRangeDiffPage(raw string, entries []localgit.RangeDiffEntry) *browser.Page {
	var b strings.Builder
	b.WriteString("# Changes since this PR version\n\n")
	for _, e := range entries {
		fmt.Fprintf(&b, "## %s: %s\n\n", e.Status, e.Subject)
		if e.Interdiff != "" {
			b.WriteString("```diff\n" + e.Interdiff + "```\n\n")
		}
	}
	u, _ := url.Parse(raw)
	htmlText, info, _ := docs.Load(docs.Markdown, []byte(b.String()), u)
	info.Meta.Title = "PR changes since version"
	return &browser.Page{URL: raw, Title: info.Meta.Title, HTML: htmlText, Doc: info, Settled: true}
}
