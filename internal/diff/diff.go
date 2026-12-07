// Package diff parses unified patches into a reusable document model.
package diff

import (
	"bytes"
	"fmt"
	"html"
	"path"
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
	fmt.Fprintf(&b, "<h1>%s</h1><p>%d files changed · +%d −%d</p><ul class=\"bobo-diff-files\">", html.EscapeString(title), len(p.Files), sum(p.Files, true), sum(p.Files, false))
	for i, f := range p.Files {
		name := firstNonEmpty(f.NewPath, f.OldPath)
		fmt.Fprintf(&b, "<li><a href=\"#diff-file-%d\">%s</a> · %s · +%d −%d</li>", i, html.EscapeString(name), html.EscapeString(f.Status), f.Added, f.Deleted)
	}
	b.WriteString("</ul>")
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
				fmt.Fprintf(&b, "<span class=\"bobo-diff-line %s\" data-old=\"%d\" data-new=\"%d\">%s</span>\n", l.Op, l.OldNo, l.NewNo, html.EscapeString(l.Text))
			}
			b.WriteString("</pre>")
		}
		b.WriteString("</section>")
	}
	return b.String()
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
