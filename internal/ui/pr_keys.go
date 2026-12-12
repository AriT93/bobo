package ui

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"os"
	"os/exec"
	"strings"

	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/ari/bobo/internal/browser"
	"git.turetzky.org/ari/bobo/internal/docs"
	"git.turetzky.org/ari/bobo/internal/forge"
	"git.turetzky.org/ari/bobo/internal/procenv"
)

func forgeErrorPage(raw string, cause error) *browser.Page {
	body := "<h1>Forge page unavailable</h1><p>" + html.EscapeString(cause.Error()) + "</p><p>Press r to try the forge page in your signed-in browser.</p>"
	return &browser.Page{URL: raw, Title: "Forge page unavailable", HTML: body, Doc: docs.Info{Kind: docs.HTML}, Settled: true}
}

func toggleForgeURL(raw string) (string, bool) {
	if _, ok := forge.ParseURL(raw); !ok {
		return "", false
	}
	u, e := url.Parse(raw)
	if e != nil {
		return "", false
	}
	if u.Fragment == "bobo-web" {
		u.Fragment = ""
	} else {
		u.Fragment = "bobo-web"
	}
	return u.String(), true
}

func (m *Model) reviewHandoff() tea.Cmd {
	if m.cur == nil {
		m.setStatus("not a pull request", false)
		return nil
	}
	r, ok := m.currentForgeRef()
	if !ok || r.Number == 0 {
		m.setStatus("not a pull request", false)
		return nil
	}
	web := m.cur.url
	tabID := m.currentTabID()
	if u, e := url.Parse(web); e == nil {
		u.RawQuery = ""
		u.Fragment = ""
		web = u.String()
	}
	web = strings.TrimRight(web, "/")
	if !strings.HasSuffix(web, "/files") {
		web += "/files"
	}
	lookup := m.cfg.LookPath
	if lookup == nil {
		lookup = exec.LookPath
	}
	if forge.IsGitHub(context.Background(), r.Host, m.cfg.Forge) {
		if gh, err := lookup("gh"); err == nil {
			repo := r.Host + "/" + r.Owner + "/" + r.Repo
			argv := []string{gh, "pr", "review", fmt.Sprint(r.Number), "--repo", repo}
			if m.cfg.ReviewCommand != nil {
				return m.cfg.ReviewCommand(argv)
			}
			cmd := exec.Command(argv[0], argv[1:]...)
			cmd.Env = procenv.WithoutNotionToken(os.Environ())
			return tea.ExecProcess(cmd, func(err error) tea.Msg {
				if err != nil {
					return openedMsg{tabID: tabID, url: web, err: err}
				}
				return openedMsg{tabID: tabID, url: web}
			})
		}
	}
	if len(m.cfg.Opener) == 0 && os.Getenv("BOBO_OPENER") == "" {
		m.setStatus("set BOBO_OPENER or general.opener (e.g. xdg-open or open), then press X", true)
		return nil
	}
	argv := append(strings.Fields(firstSet(m.cfg.Opener, os.Getenv("BOBO_OPENER"))), web)
	start := m.cfg.StartOpener
	if start == nil {
		start = StartDetached
	}
	return func() tea.Msg { return openedMsg{tabID: tabID, url: web, err: start(argv)} }
}
