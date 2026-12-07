package forge

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"path"
	"strings"
	"time"

	"git.turetzky.org/ari/bobo/internal/browser"
	diffdoc "git.turetzky.org/ari/bobo/internal/diff"
	"git.turetzky.org/ari/bobo/internal/docs"
)

// Document loads and converts a forge URL. A supplied client seam keeps callers and tests independent of networking.
func Document(ctx context.Context, raw string, cfg Config, client Client) (*browser.Page, bool, error) {
	r, ok := ParseURL(raw)
	if !ok {
		return nil, false, nil
	}
	if u, _ := url.Parse(raw); u != nil && u.Fragment == "bobo-web" {
		return nil, false, nil
	}
	if client == nil {
		var err error
		client, err = For(ctx, r.Host, cfg)
		if err != nil {
			return nil, true, err
		}
	}
	start := time.Now()
	u, _ := url.Parse(raw)
	var body []byte
	prefix := ""
	meta := docs.Meta{CommitIndex: -1}
	var commits []Commit
	if r.Kind == KindPR || r.Number > 0 {
		pr, err := client.PR(ctx, r)
		if err != nil {
			return nil, true, err
		}
		commits, err = client.Commits(ctx, r)
		if err != nil {
			return nil, true, err
		}
		versions, err := client.Versions(ctx, r)
		if err != nil {
			return nil, true, err
		}
		meta.Title = pr.Title
		pm := &docs.PRMeta{URL: client.WebURL(Ref{Host: r.Host, Owner: r.Owner, Repo: r.Repo, Kind: KindPR, Number: r.Number}), Title: pr.Title, State: pr.State, Author: pr.Author, Base: pr.Base.Ref, Head: pr.Head.Ref}
		root := strings.TrimSuffix(client.WebURL(Ref{Host: r.Host, Owner: r.Owner, Repo: r.Repo, Kind: KindPR, Number: r.Number}), "/")
		for _, cm := range commits {
			cmURL := root + "/commits/" + cm.SHA
			label := cm.Short + " " + cm.Subject
			nav := docs.CommitNav{URL: cmURL, Label: label}
			meta.Commits = append(meta.Commits, nav)
			pm.Commits = append(pm.Commits, nav)
		}
		for i, v := range versions {
			before := v.Before
			if before == "" {
				continue
			}
			target := root + "/files/" + url.PathEscape(before) + "..HEAD"
			if strings.Contains(root, "/pulls/") {
				target = root + "/files?bobo-since=" + url.QueryEscape(before)
			}
			nav := docs.CommitNav{URL: target, Label: fmt.Sprintf("Since version %d (pushed %s)", i+2, dateText(v.Time))}
			meta.Versions = append(meta.Versions, nav)
			pm.Versions = append(pm.Versions, nav)
		}
		meta.PR = pm
		prefix = fmt.Sprintf("<h1>%s</h1><p>%s · %s · %s ← %s</p><p>Created %s · updated %s</p>", html.EscapeString(pr.Title), html.EscapeString(stateWord(pr.State, pr.Draft)), html.EscapeString(pr.Author), html.EscapeString(pr.Base.Ref), html.EscapeString(pr.Head.Ref), dateText(pr.Created), dateText(pr.Updated))
		if pr.Body != "" {
			if md, _, e := docs.Convert(docs.Markdown, []byte(pr.Body), u); e == nil {
				prefix += markdownBody(md)
			}
		}
		prefix += "<h2>Summary</h2>"
		switch r.Kind {
		case KindCommit:
			body, err = client.Diff(ctx, r)
		case KindPR:
			if r.Base != "" {
				body, err = client.DiffRange(ctx, r, r.Base, "HEAD")
			} else if q := u.Query().Get("bobo-since"); q != "" {
				body, err = client.DiffRange(ctx, r, q, "HEAD")
			} else {
				body, err = client.Diff(ctx, r)
			}
		default:
			body, err = client.Diff(ctx, r)
		}
		if err != nil {
			return nil, true, err
		}
		if r.Base != "" || u.Query().Get("bobo-since") != "" {
			prefix += "<p>Changes since this pushed version. A rebase can make this include changes from the base branch.</p>"
		}
		_, patch, _ := docs.Load(docs.Diff, body, u)
		if patch.Diff != nil {
			groups := map[string][]diffdoc.File{}
			var order []string
			adds, dels := 0, 0
			for _, f := range patch.Diff.Files {
				name := f.NewPath
				if name == "" {
					name = f.OldPath
				}
				dir := path.Dir(name)
				if dir == "." {
					dir = "Files"
				}
				if _, ok := groups[dir]; !ok {
					order = append(order, dir)
				}
				f.NewPath = name
				groups[dir] = append(groups[dir], f)
				adds += f.Added
				dels += f.Deleted
			}
			prefix += fmt.Sprintf("<p>%d files changed · %d additions · %d deletions</p><h2>Files</h2>", len(patch.Diff.Files), adds, dels)
			for _, dir := range order {
				prefix += "<h3>" + html.EscapeString(dir) + "</h3><ul>"
				for _, f := range groups[dir] {
					prefix += fmt.Sprintf("<li>%s · +%d −%d</li>", html.EscapeString(f.NewPath), f.Added, f.Deleted)
				}
				prefix += "</ul>"
			}
		}
		prefix += "<h2>Commits</h2><ul>"
		for i, cm := range commits {
			cmURL := root + "/commits/" + cm.SHA
			prefix += fmt.Sprintf("<li><a href=%q>%d. %s %s</a> — %s · %s</li>", html.EscapeString(cmURL), i+1, html.EscapeString(cm.Short), html.EscapeString(cm.Subject), html.EscapeString(cm.Author), dateText(cm.Date))
		}
		prefix += "</ul>"
		if len(versions) > 0 {
			prefix += "<h2>Versions</h2><ul>"
			for i, v := range versions {
				if i < len(meta.Versions) {
					prefix += fmt.Sprintf("<li>Version %d · pushed %s by %s · <a href=%q>changes since this version</a></li>", i+2, dateText(v.Time), html.EscapeString(v.Actor), html.EscapeString(meta.Versions[i].URL))
				}
			}
			prefix += "</ul>"
		}
		if r.Kind == KindPR {
			prefix += `<p><a href="` + html.EscapeString(root) + `/commits/` + firstSHA(commits) + `">Read commit by commit</a></p>`
		}
	} else {
		var e error
		body, e = client.Diff(ctx, r)
		if e != nil {
			return nil, true, e
		}
	}
	_, info, err := docs.Load(docs.Diff, body, u)
	if err != nil {
		return nil, true, err
	}
	if r.Kind == KindCommit && r.Number > 0 && meta.PR != nil {
		for i, c := range commits {
			if strings.EqualFold(c.SHA, r.SHA) || strings.HasPrefix(strings.ToLower(c.SHA), strings.ToLower(r.SHA)) {
				meta.CommitIndex = i
				prefix = fmt.Sprintf("<h1>Commit %d/%d · %s · %s</h1><p>%s · %s</p><pre>%s</pre>", i+1, len(commits), html.EscapeString(c.Short), html.EscapeString(c.Subject), html.EscapeString(c.Author), dateText(c.Date), html.EscapeString(c.Message))
				break
			}
		}
	}
	meta.Title = info.Meta.Title
	if r.Kind == KindPR {
		meta.Title = meta.PR.Title
	}
	info.Meta = meta
	info.Source = string(body)
	content, _, _ := docs.Convert(docs.Diff, body, u)
	return &browser.Page{URL: raw, Title: meta.Title, HTML: prefix + content, Doc: info, Settled: true, Elapsed: time.Since(start)}, true, nil
}
func dateText(t time.Time) string {
	if t.IsZero() {
		return "date unknown"
	}
	days := int(time.Since(t).Hours() / 24)
	rel := "today"
	if days == 1 {
		rel = "yesterday"
	} else if days > 1 {
		rel = fmt.Sprintf("%d days ago", days)
	} else if days < 0 {
		rel = fmt.Sprintf("in %d days", -days)
	}
	return fmt.Sprintf("%s (%s)", rel, t.Format("2006-01-02"))
}
func stateWord(s string, draft bool) string {
	if draft {
		return "draft"
	}
	switch strings.ToLower(s) {
	case "merged", "closed", "open":
		return strings.ToLower(s)
	}
	return s
}
func firstSHA(cs []Commit) string {
	if len(cs) == 0 {
		return ""
	}
	return cs[0].SHA
}

func markdownBody(s string) string {
	if i := strings.Index(s, "<article>"); i >= 0 {
		s = s[i+len("<article>"):]
		if j := strings.LastIndex(s, "</article>"); j >= 0 {
			s = s[:j]
		}
	}
	return s
}
