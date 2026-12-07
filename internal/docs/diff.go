package docs

import (
	"net/url"
	"path"
	"strings"

	"git.turetzky.org/ari/bobo/internal/diff"
)

func init() { Register(Diff, convertDiff) }

func convertDiff(body []byte, base *url.URL) (string, Meta, error) {
	p, err := diff.Parse(body)
	if err != nil { // Invalid patch text remains readable as source.
		return convertSource(body, base)
	}
	for i := range p.Files {
		p.Files[i].Lang = strings.ToLower(pathLang(p.Files[i].NewPath))
		if containsGeneratedHeader(p.Files[i]) {
			p.Files[i].Generated = true
		}
	}
	title := "Diff"
	stdin := base != nil && strings.TrimSuffix(path.Base(base.Path), path.Ext(base.Path)) == "stdin"
	if stdin {
		title = "stdin"
	}
	if !stdin && len(p.Commits) > 0 {
		title = strings.TrimSpace(firstLine(p.Commits[0]))
	}
	return page(Meta{Title: title}, p.HTML()), Meta{Title: title}, nil
}

func containsGeneratedHeader(f diff.File) bool {
	for _, h := range f.Hunks {
		for _, line := range h.Lines {
			if strings.Contains(line.Text, "Code generated") && strings.Contains(line.Text, "DO NOT EDIT") {
				return true
			}
		}
	}
	return false
}

func pathLang(name string) string {
	if l := sourceLexer(name); l != nil {
		return LangKey(l.Config().Name)
	}
	return "plaintext"
}
