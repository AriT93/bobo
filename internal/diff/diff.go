// Package diff parses unified patches into a reusable document model.
package diff

import (
	"bytes"
	"fmt"
	"html"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/bluekeyes/go-gitdiff/gitdiff"
)

type Patch struct {
	Preamble string
	Commits  []string
	Files    []File
}
type File struct {
	OldPath, NewPath, Status string
	Added, Deleted           int
	Hunks                    []Hunk
	Generated                bool
	Lang                     string
}
type Hunk struct {
	OldStart, OldLines, NewStart, NewLines int
	Section                                string
	Lines                                  []Line
}
type Line struct {
	Op           string
	Text         string
	OldNo, NewNo int
	Spans        []Span
}
type Span struct {
	Text string
	Op   string
}

var wordRE = regexp.MustCompile(`\s+|[[:alnum:]_]+|[^[:alnum:]_\s]+`)

// pairWords annotates changed runs with word-level spans when both sides
// contain the same number of lines. The line model remains intact for callers.
func pairWords(lines []Line) {
	for i := 0; i < len(lines); {
		if lines[i].Op != "del" {
			i++
			continue
		}
		start := i
		for i < len(lines) && lines[i].Op == "del" {
			i++
		}
		delEnd := i
		for i < len(lines) && lines[i].Op == "add" {
			i++
		}
		if delEnd-start != i-delEnd {
			continue
		}
		for j := 0; j < delEnd-start; j++ {
			oldWords, newWords := wordRE.FindAllString(lines[start+j].Text, -1), wordRE.FindAllString(lines[delEnd+j].Text, -1)
			if strings.Join(oldWords, "") == strings.Join(newWords, "") {
				lines[start+j].Op = "context"
				lines[delEnd+j].Op = "context"
				continue
			}
			common := make(map[string]int)
			for _, w := range newWords {
				common[w]++
			}
			for _, w := range oldWords {
				if common[w] > 0 {
					common[w]--
				}
			}
			lines[start+j].Spans = markWords(oldWords, newWords)
			lines[delEnd+j].Spans = markWords(newWords, oldWords)
		}
	}
}

func markWords(words, other []string) []Span {
	counts := map[string]int{}
	for _, w := range other {
		counts[w]++
	}
	var spans []Span
	for _, w := range words {
		op := ""
		if counts[w] > 0 {
			counts[w]--
		} else {
			op = "change"
		}
		spans = append(spans, Span{Text: w, Op: op})
	}
	return spans
}

// Parse converts unified diff bytes to a model. A malformed or empty patch is an error.
func Parse(data []byte) (*Patch, error) {
	files, pre, err := gitdiff.Parse(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no diff files")
	}
	p := &Patch{Preamble: strings.TrimSpace(pre)}
	if strings.HasPrefix(p.Preamble, "From ") {
		p.Commits = append(p.Commits, p.Preamble)
	}
	for _, f := range files {
		status := "modified"
		switch {
		case f.IsNew:
			status = "added"
		case f.IsDelete:
			status = "deleted"
		case f.IsRename:
			status = "renamed"
		case f.IsCopy:
			status = "copied"
		case f.IsBinary:
			status = "binary"
		case f.OldMode != f.NewMode:
			status = "mode"
		}
		old, new := f.OldName, f.NewName
		old = strings.TrimPrefix(old, "a/")
		new = strings.TrimPrefix(new, "b/")
		item := File{OldPath: old, NewPath: new, Status: status, Generated: isGenerated(new)}
		for _, frag := range f.TextFragments {
			h := Hunk{OldStart: int(frag.OldPosition), OldLines: int(frag.OldLines), NewStart: int(frag.NewPosition), NewLines: int(frag.NewLines), Section: strings.TrimSpace(frag.Comment)}
			oldNo, newNo := h.OldStart, h.NewStart
			for _, ln := range frag.Lines {
				op := "context"
				switch ln.Op {
				case gitdiff.OpAdd:
					op = "add"
					item.Added++
				case gitdiff.OpDelete:
					op = "del"
					item.Deleted++
				}
				line := Line{Op: op, Text: strings.TrimSuffix(ln.Line, "\n")}
				if op != "add" {
					line.OldNo = oldNo
					oldNo++
				}
				if op != "del" {
					line.NewNo = newNo
					newNo++
				}
				h.Lines = append(h.Lines, line)
			}
			item.Hunks = append(item.Hunks, h)
			pairWords(h.Lines)
		}
		p.Files = append(p.Files, item)
	}
	return p, nil
}

func isGenerated(p string) bool {
	b := strings.ToLower(path.Base(p))
	for _, s := range []string{"go.sum", "package-lock.json", "yarn.lock", "pnpm-lock.yaml", "cargo.lock", "gemfile.lock", "poetry.lock", "composer.lock"} {
		if b == s {
			return true
		}
	}
	return strings.HasSuffix(b, ".min.js") || strings.HasSuffix(b, ".pb.go") || strings.HasSuffix(b, "_generated.go") || strings.HasPrefix(b, "zz_generated")
}

// HTML builds a safe semantic diff page from the model.
func (p *Patch) HTML() string {
	var b strings.Builder
	title := "Diff"
	if len(p.Commits) > 0 {
		title = firstLine(p.Commits[0])
	}
	groups := map[string][]int{"documents": {}, "code": {}, "tests": {}, "config": {}, "generated": {}}
	for i, f := range p.Files {
		groups[fileKind(f)] = append(groups[fileKind(f)], i)
	}
	parts := []string{}
	for _, kind := range []string{"documents", "code", "tests", "config", "generated"} {
		if n := len(groups[kind]); n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, kind))
		}
	}
	fmt.Fprintf(&b, "<h1>%s</h1><p>%d files changed: %s · +%d −%d</p><div class=\"bobo-diff-files\">", html.EscapeString(title), len(p.Files), strings.Join(parts, ", "), sum(p.Files, true), sum(p.Files, false))
	for _, kind := range []string{"documents", "code", "tests", "config", "generated"} {
		if len(groups[kind]) == 0 {
			continue
		}
		fmt.Fprintf(&b, "<h2>%s</h2><ul>", kind)
		for _, i := range groups[kind] {
			f := p.Files[i]
			name := firstNonEmpty(f.NewPath, f.OldPath)
			fmt.Fprintf(&b, "<li><a href=\"#diff-file-%d\">%s</a> · %s · +%d −%d</li>", i, html.EscapeString(name), html.EscapeString(f.Status), f.Added, f.Deleted)
		}
		b.WriteString("</ul>")
	}
	b.WriteString("</div>")
	for i, f := range p.Files {
		name := firstNonEmpty(f.NewPath, f.OldPath)
		if f.Status == "renamed" {
			name = f.OldPath + " → " + f.NewPath
		}
		fmt.Fprintf(&b, "<section id=\"diff-file-%d\"><h2>%s · %s · +%d −%d</h2>", i, html.EscapeString(name), html.EscapeString(f.Status), f.Added, f.Deleted)
		if f.Status == "binary" {
			b.WriteString("<p>binary file changed</p>")
		}
		for _, h := range f.Hunks {
			fmt.Fprintf(&b, "<p class=\"bobo-diff-context\">@@ -%d,%d +%d,%d @@ %s</p><pre class=\"bobo-diff\" data-lang=\"%s\">", h.OldStart, h.OldLines, h.NewStart, h.NewLines, html.EscapeString(h.Section), html.EscapeString(f.Lang))
			for _, l := range h.Lines {
				fmt.Fprintf(&b, "<span class=\"bobo-diff-line %s\" data-old=\"%d\" data-new=\"%d\">", l.Op, l.OldNo, l.NewNo)
				if len(l.Spans) == 0 {
					b.WriteString(html.EscapeString(l.Text))
				} else {
					for _, sp := range l.Spans {
						cl := ""
						if sp.Op == "change" {
							cl = map[bool]string{true: "added-word", false: "removed-word"}[l.Op == "add"]
						}
						fmt.Fprintf(&b, "<span class=\"%s\">%s</span>", cl, html.EscapeString(sp.Text))
					}
				}
				b.WriteString("</span>\n")
			}
			b.WriteString("</pre>")
		}
		b.WriteString("</section>")
	}
	return b.String()
}

func fileKind(f File) string {
	name := strings.ToLower(firstNonEmpty(f.NewPath, f.OldPath))
	base := filepath.Base(name)
	ext := filepath.Ext(base)
	if f.Generated || isGenerated(name) {
		return "generated"
	}
	if strings.Contains(name, "test") || strings.Contains(name, "spec") || strings.Contains(base, "_test.") {
		return "tests"
	}
	switch ext {
	case ".md", ".org", ".txt", ".rst", ".adoc", ".1", ".2", ".3", ".4", ".5", ".6", ".7", ".8", ".9":
		return "documents"
	}
	switch base {
	case "dockerfile", "makefile", "go.mod", "go.sum":
		return "config"
	}
	if strings.HasPrefix(name, ".github/") || strings.HasPrefix(name, ".forgejo/") {
		return "config"
	}
	switch ext {
	case ".yaml", ".yml", ".toml", ".json", ".ini", ".conf", ".cfg":
		return "config"
	}
	return "code"
}
func sum(fs []File, add bool) (n int) {
	for _, f := range fs {
		if add {
			n += f.Added
		} else {
			n += f.Deleted
		}
	}
	return
}
func firstLine(s string) string { l, _, _ := strings.Cut(s, "\n"); return strings.TrimSpace(l) }
func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return "(unknown)"
}
