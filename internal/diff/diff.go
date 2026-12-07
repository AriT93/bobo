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
	Commit                   int
}
type Hunk struct {
	OldStart, OldLines, NewStart, NewLines int
	Section                                string
	Lines                                  []Line
}
type Line struct {
	Op             string
	Text           string
	OldNo, NewNo   int
	Pair           int // 1-based index of its paired line in the hunk; zero when unpaired
	Spans          []Span
	WhitespaceOnly bool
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
			lines[start+j].Pair = delEnd + j + 1
			lines[delEnd+j].Pair = start + j + 1
			if removeWhitespace(lines[start+j].Text) == removeWhitespace(lines[delEnd+j].Text) {
				lines[start+j].WhitespaceOnly = true
				lines[delEnd+j].WhitespaceOnly = true
			}
			oldWords, newWords := wordRE.FindAllString(lines[start+j].Text, -1), wordRE.FindAllString(lines[delEnd+j].Text, -1)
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

func removeWhitespace(s string) string { return strings.Join(strings.Fields(s), "") }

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
	starts := regexp.MustCompile(`(?m)^From [0-9a-fA-F]{7,40}(?: [^\r\n]*)?$`).FindAllIndex(data, -1)
	if len(starts) > 1 {
		p := &Patch{}
		for i, loc := range starts {
			end := len(data)
			if i+1 < len(starts) {
				end = starts[i+1][0]
			}
			files, pre, err := gitdiff.Parse(bytes.NewReader(data[loc[0]:end]))
			if err != nil {
				return nil, err
			}
			if len(files) == 0 {
				continue
			}
			p.Commits = append(p.Commits, commitMessage(pre))
			for _, raw := range files {
				f := convertFile(raw)
				f.Commit = len(p.Commits) - 1
				p.Files = append(p.Files, f)
			}
		}
		if len(p.Files) == 0 {
			return nil, fmt.Errorf("no diff files")
		}
		return p, nil
	}
	files, pre, err := gitdiff.Parse(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no diff files")
	}
	p := &Patch{Preamble: strings.TrimSpace(pre)}
	if strings.HasPrefix(p.Preamble, "From ") {
		p.Commits = append(p.Commits, commitMessage(p.Preamble))
	}
	for _, f := range files {
		item := convertFile(f)
		if len(p.Commits) > 0 {
			item.Commit = 0
		}
		p.Files = append(p.Files, item)
	}
	if !bytes.Contains(data, []byte("diff --git ")) {
		for i, pair := range gnuPathPairs(data) {
			if i < len(p.Files) {
				p.Files[i].OldPath = pair[0]
				p.Files[i].NewPath = pair[1]
			}
		}
	}
	return p, nil
}

func gnuPathPairs(data []byte) [][2]string {
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	var pairs [][2]string
	for i := 0; i+1 < len(lines); i++ {
		if !strings.HasPrefix(lines[i], "--- ") || !strings.HasPrefix(lines[i+1], "+++ ") {
			continue
		}
		old := strings.Fields(strings.TrimPrefix(lines[i], "--- "))[0]
		new := strings.Fields(strings.TrimPrefix(lines[i+1], "+++ "))[0]
		old = strings.Trim(old, `"`)
		new = strings.Trim(new, `"`)
		if old == "/dev/null" {
			old = ""
		}
		if new == "/dev/null" {
			new = ""
		}
		pairs = append(pairs, [2]string{old, new})
		i++
	}
	return pairs
}

func convertFile(f *gitdiff.File) File {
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
	case f.OldMode != 0 && f.NewMode != 0 && f.OldMode != f.NewMode && len(f.TextFragments) == 0:
		// git's "index a..b 100644" line sets only OldMode; a real mode
		// change has "old mode" and "new mode" lines.
		status = "mode"
	}
	old, new := f.OldName, f.NewName
	old = strings.TrimPrefix(old, "a/")
	new = strings.TrimPrefix(new, "b/")
	if old == "/dev/null" {
		old = ""
	}
	if new == "/dev/null" {
		new = ""
	}
	item := File{OldPath: old, NewPath: new, Status: status, Generated: isGenerated(new), Commit: -1}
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
	return item
}

func commitMessage(pre string) string {
	lines := strings.Split(pre, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "Subject: ") {
			subject := strings.TrimPrefix(line, "Subject: ")
			body := ""
			for j := i + 1; j < len(lines); j++ {
				if strings.TrimSpace(lines[j]) == "" {
					body = strings.TrimSpace(strings.Join(lines[j+1:], "\n"))
					break
				}
			}
			return subject + "\n" + body
		}
	}
	return strings.TrimSpace(pre)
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
		if f.Commit >= 0 && (i == 0 || p.Files[i-1].Commit != f.Commit) && f.Commit < len(p.Commits) {
			msg := strings.SplitN(p.Commits[f.Commit], "\n", 2)
			fmt.Fprintf(&b, "<h2 class=\"bobo-diff-commit\">%s</h2>", html.EscapeString(msg[0]))
			if len(msg) > 1 && strings.TrimSpace(msg[1]) != "" {
				fmt.Fprintf(&b, "<p class=\"bobo-diff-message\">%s</p>", strings.ReplaceAll(html.EscapeString(msg[1]), "\n", "<br>"))
			}
		}
		groups[fileKind(f)] = append(groups[fileKind(f)], i)
	}
	parts := []string{}
	for _, kind := range []string{"documents", "code", "tests", "config", "generated"} {
		if n := len(groups[kind]); n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, kind))
		}
	}
	fileWord := "files"
	if len(p.Files) == 1 {
		fileWord = "file"
	}
	fmt.Fprintf(&b, "<h1>%s</h1><p>%d %s changed: %s · +%d −%d</p><div class=\"bobo-diff-files\">", html.EscapeString(title), len(p.Files), fileWord, strings.Join(parts, ", "), sum(p.Files, true), sum(p.Files, false))
	for _, kind := range []string{"documents", "code", "tests", "config", "generated"} {
		if len(groups[kind]) == 0 {
			continue
		}
		fmt.Fprintf(&b, "<h2>%s</h2><ul>", kind)
		for _, i := range groups[kind] {
			f := p.Files[i]
			name := firstNonEmpty(f.NewPath, f.OldPath)
			fmt.Fprintf(&b, "<li><a href=\"bobo-diff-file:%d\">%s</a> · %s · +%d −%d</li>", i, html.EscapeString(name), html.EscapeString(f.Status), f.Added, f.Deleted)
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
		if f.Status == "mode" {
			b.WriteString("<p>file mode changed</p>")
		}
		if f.Generated {
			lines := 0
			for _, h := range f.Hunks {
				lines += len(h.Lines)
			}
			fmt.Fprintf(&b, "<div class=\"bobo-diff-generated\" data-file=\"%d\" data-lines=\"%d\">", i, lines)
		}
		for hi, h := range f.Hunks {
			fmt.Fprintf(&b, "<p id=\"diff-hunk-%d-%d\" class=\"bobo-diff-context\">@@ -%d,%d +%d,%d @@ %s</p><pre class=\"bobo-diff\" data-lang=\"%s\">", i, hi, h.OldStart, h.OldLines, h.NewStart, h.NewLines, html.EscapeString(h.Section), html.EscapeString(f.Lang))
			for _, l := range h.Lines {
				cl := l.Op
				if l.WhitespaceOnly {
					cl += " whitespace-only"
				}
				fmt.Fprintf(&b, "<span class=\"bobo-diff-line %s\" data-old=\"%d\" data-new=\"%d\" data-pair=\"%d\">", cl, l.OldNo, l.NewNo, l.Pair)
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
		if f.Generated {
			b.WriteString("</div>")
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
