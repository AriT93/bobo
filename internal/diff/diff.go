// Package diff parses unified patches into a reusable document model.
package diff

import (
	"bytes"
	"fmt"
	"html"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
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
	AddedWords, DeletedWords int
	Hunks                    []Hunk
	Generated                bool
	Lang                     string
	Commit                   int
}
type Hunk struct {
	OldStart, OldLines, NewStart, NewLines int
	Section                                string
	Lines                                  []Line
	ProseHTML                              string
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

var wordRE = regexp.MustCompile(`[\p{Z}\s]+|[\p{L}\p{N}_]+|[^\p{L}\p{N}_\p{Z}\s]+`)

const maxWordSpanBytes = 4096
const maxWordSpanTokens = 512

// WordSpans returns LCS-aligned token spans for a prose replacement.
func WordSpans(oldText, newText string) ([]Span, []Span) { return lcsSpans(oldText, newText) }

// TokenSpans aligns caller-supplied tokens with LCS. It is useful when a
// format has atomic constructs, such as Markdown code spans, that must not be
// split into word tokens.
func TokenSpans(oldTokens, newTokens []string) ([]Span, []Span) {
	return lcsTokenSpans(oldTokens, newTokens)
}

// pairWords annotates changed runs with token-level LCS spans and pairs lines
// by similarity, allowing blocks with different line counts.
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
		adds := i - delEnd
		if (delEnd-start)*adds > 10000 {
			continue
		}
		oldTokens := make([][]string, delEnd-start)
		newTokens := make([][]string, adds)
		for j := range oldTokens {
			oldTokens[j] = wordRE.FindAllString(lines[start+j].Text, -1)
		}
		for j := range newTokens {
			newTokens[j] = wordRE.FindAllString(lines[delEnd+j].Text, -1)
		}
		spanBudget := 2_000_000
		used := make([]bool, adds)
		for old := start; old < delEnd; old++ {
			best, score := -1, -1
			for j := 0; j < adds; j++ {
				if !used[j] {
					if len(lines[old].Text) > maxWordSpanBytes || len(lines[delEnd+j].Text) > maxWordSpanBytes || len(oldTokens[old-start]) > maxWordSpanTokens || len(newTokens[j]) > maxWordSpanTokens {
						continue
					}
					s := tokenSimilarity(oldTokens[old-start], newTokens[j])
					if s > score {
						best, score = j, s
					}
				}
			}
			if best < 0 {
				continue
			}
			used[best] = true
			new := delEnd + best
			lines[old].Pair, lines[new].Pair = new+1, old+1
			if removeWhitespace(lines[old].Text) == removeWhitespace(lines[new].Text) {
				lines[old].WhitespaceOnly, lines[new].WhitespaceOnly = true, true
			}
			cells := len(oldTokens[old-start]) * len(newTokens[best])
			if cells <= spanBudget && len(lines[old].Text) <= maxWordSpanBytes && len(lines[new].Text) <= maxWordSpanBytes && len(oldTokens[old-start]) <= maxWordSpanTokens && len(newTokens[best]) <= maxWordSpanTokens {
				lines[old].Spans, lines[new].Spans = lcsSpans(lines[old].Text, lines[new].Text)
				spanBudget -= cells
			}
		}
	}
}

func removeWhitespace(s string) string { return strings.Join(strings.Fields(s), "") }

func tokenSimilarity(x, y []string) int {
	if len(x) == 0 || len(y) == 0 {
		return 0
	}
	counts := make(map[string]int, len(x))
	for _, token := range x {
		counts[token]++
	}
	shared := 0
	for _, token := range y {
		if counts[token] > 0 {
			counts[token]--
			shared++
		}
	}
	return shared * 1000 / max(len(x), len(y))
}

func lcsSpans(oldText, newText string) ([]Span, []Span) {
	a, b := wordRE.FindAllString(oldText, -1), wordRE.FindAllString(newText, -1)
	if len(oldText) > maxWordSpanBytes || len(newText) > maxWordSpanBytes {
		return changedTokenSpans(a, b)
	}
	return lcsTokenSpans(a, b)
}

func lcsTokenSpans(a, b []string) ([]Span, []Span) {
	m, n := len(a), len(b)
	if m > maxWordSpanTokens || n > maxWordSpanTokens {
		return changedTokenSpans(a, b)
	}
	dp := make([][]int, m+1)
	for i := range dp {
		dp[i] = make([]int, n+1)
	}
	for i := m - 1; i >= 0; i-- {
		for j := n - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else {
				dp[i][j] = max(dp[i+1][j], dp[i][j+1])
			}
		}
	}
	ma, mb := make([]bool, m), make([]bool, n)
	for i, j := 0, 0; i < m && j < n; {
		if a[i] == b[j] {
			ma[i], mb[j] = true, true
			i++
			j++
		} else if dp[i+1][j] >= dp[i][j+1] {
			i++
		} else {
			j++
		}
	}
	left, right := make([]Span, m), make([]Span, n)
	for i, w := range a {
		op := "change"
		if ma[i] {
			op = ""
		}
		left[i] = Span{w, op}
	}
	for j, w := range b {
		op := "change"
		if mb[j] {
			op = ""
		}
		right[j] = Span{w, op}
	}
	return left, right
}

func changedTokenSpans(a, b []string) ([]Span, []Span) {
	left, right := make([]Span, len(a)), make([]Span, len(b))
	for i, token := range a {
		left[i] = Span{Text: token, Op: "change"}
	}
	for i, token := range b {
		right[i] = Span{Text: token, Op: "change"}
	}
	return left, right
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
	oldRemain, newRemain := 0, 0
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if strings.HasPrefix(line, "@@") {
			if match := unifiedHunkHeader.FindStringSubmatch(line); match != nil {
				oldRemain, newRemain = hunkCount(match[1]), hunkCount(match[2])
			}
			continue
		}
		if oldRemain > 0 || newRemain > 0 {
			if strings.HasPrefix(line, "\\ No newline") || len(line) == 0 {
				continue
			}
			switch line[0] {
			case ' ':
				oldRemain--
				newRemain--
			case '-':
				oldRemain--
			case '+':
				newRemain--
			}
			continue
		}
		if i+1 < len(lines) && strings.HasPrefix(line, "--- ") && strings.HasPrefix(lines[i+1], "+++ ") {
			old := diffHeaderPath(strings.TrimPrefix(line, "--- "))
			new := diffHeaderPath(strings.TrimPrefix(lines[i+1], "+++ "))
			if old == "/dev/null" {
				old = ""
			} else {
				old = strings.TrimPrefix(old, "a/")
			}
			if new == "/dev/null" {
				new = ""
			} else {
				new = strings.TrimPrefix(new, "b/")
			}
			pairs = append(pairs, [2]string{old, new})
			i++
		}
	}
	return pairs
}

var unifiedHunkHeader = regexp.MustCompile(`^@@ -[0-9]+(?:,([0-9]+))? \+[0-9]+(?:,([0-9]+))? @@`)

func hunkCount(s string) int {
	if s == "" {
		return 1
	}
	n, _ := strconv.Atoi(s)
	return n
}

func diffHeaderPath(s string) string {
	if i := strings.IndexByte(s, '\t'); i >= 0 {
		s = s[:i]
	}
	return strings.Trim(strings.TrimSpace(s), `"`)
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
	old, new := strings.TrimSuffix(f.OldName, "\r"), strings.TrimSuffix(f.NewName, "\r")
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
				item.AddedWords += len(strings.Fields(ln.Line))
			case gitdiff.OpDelete:
				op = "del"
				item.Deleted++
				item.DeletedWords += len(strings.Fields(ln.Line))
			}
			line := Line{Op: op, Text: strings.TrimSuffix(strings.TrimSuffix(ln.Line, "\n"), "\r")}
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
	docCount, codeCount, docAdd, docDel, codeAdd, codeDel := 0, 0, 0, 0, 0, 0
	for _, kind := range []string{"documents", "code", "tests", "config", "generated"} {
		if n := len(groups[kind]); n > 0 {
			if kind == "documents" {
				docCount += n
				for _, i := range groups[kind] {
					docAdd += p.Files[i].AddedWords
					docDel += p.Files[i].DeletedWords
				}
			} else {
				codeCount += n
				for _, i := range groups[kind] {
					codeAdd += p.Files[i].Added
					codeDel += p.Files[i].Deleted
				}
			}
		}
	}
	if docCount > 0 {
		parts = append(parts, fmt.Sprintf("%d documents (+%d words −%d words)", docCount, docAdd, docDel))
	}
	if codeCount > 0 {
		parts = append(parts, fmt.Sprintf("%d code files (+%d −%d lines)", codeCount, codeAdd, codeDel))
	}
	fileWord := "files"
	if len(p.Files) == 1 {
		fileWord = "file"
	}
	fmt.Fprintf(&b, "<h1>%s</h1><p>%d %s changed: %s</p><div class=\"bobo-diff-files\">", html.EscapeString(title), len(p.Files), fileWord, strings.Join(parts, ", "))
	for _, kind := range []string{"documents", "code", "tests", "config", "generated"} {
		if len(groups[kind]) == 0 {
			continue
		}
		fmt.Fprintf(&b, "<h2>%s</h2><ul>", kind)
		for _, i := range groups[kind] {
			f := p.Files[i]
			name := firstNonEmpty(f.NewPath, f.OldPath)
			if kind == "documents" {
				fmt.Fprintf(&b, "<li><a href=\"bobo-diff-file:%d\">%s</a> · %s · +%d words −%d words</li>", i, html.EscapeString(name), html.EscapeString(f.Status), f.AddedWords, f.DeletedWords)
			} else {
				fmt.Fprintf(&b, "<li><a href=\"bobo-diff-file:%d\">%s</a> · %s · +%d −%d</li>", i, html.EscapeString(name), html.EscapeString(f.Status), f.Added, f.Deleted)
			}
		}
		b.WriteString("</ul>")
	}
	b.WriteString("</div>")
	for i, f := range p.Files {
		name := firstNonEmpty(f.NewPath, f.OldPath)
		if f.Status == "renamed" {
			name = f.OldPath + " → " + f.NewPath
		}
		if fileKind(f) == "documents" {
			fmt.Fprintf(&b, "<section id=\"diff-file-%d\"><h2>%s · %s · +%d words −%d words</h2>", i, html.EscapeString(name), html.EscapeString(f.Status), f.AddedWords, f.DeletedWords)
		} else {
			fmt.Fprintf(&b, "<section id=\"diff-file-%d\"><h2>%s · %s · +%d −%d</h2>", i, html.EscapeString(name), html.EscapeString(f.Status), f.Added, f.Deleted)
		}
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
			fmt.Fprintf(&b, "<p id=\"diff-hunk-%d-%d\" class=\"bobo-diff-context\">@@ -%d,%d +%d,%d @@ %s</p>", i, hi, h.OldStart, h.OldLines, h.NewStart, h.NewLines, html.EscapeString(h.Section))
			if h.ProseHTML != "" {
				b.WriteString(`<div class="bobo-diff-prose">` + h.ProseHTML + `</div>`)
				continue
			}
			fmt.Fprintf(&b, `<pre class="bobo-diff" data-lang="%s">`, html.EscapeString(f.Lang))
			for _, l := range h.Lines {
				cl := l.Op
				if l.WhitespaceOnly {
					cl += " whitespace-only"
				}
				fmt.Fprintf(&b, "<span class=\"bobo-diff-line %s\" data-old=\"%d\" data-new=\"%d\" data-pair=\"%d\">", cl, l.OldNo, l.NewNo, l.Pair)
				lineText := strings.ReplaceAll(l.Text, "\r", "")
				if len(l.Spans) == 0 {
					b.WriteString(html.EscapeString(lineText))
				} else {
					for _, sp := range l.Spans {
						cl := ""
						if sp.Op == "change" {
							cl = map[bool]string{true: "added-word", false: "removed-word"}[l.Op == "add"]
						}
						fmt.Fprintf(&b, "<span class=\"%s\">%s</span>", cl, html.EscapeString(strings.ReplaceAll(sp.Text, "\r", "")))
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
	return strings.ReplaceAll(b.String(), "\r", "")
}

func fileKind(f File) string {
	name := strings.ToLower(firstNonEmpty(f.NewPath, f.OldPath))
	base := filepath.Base(name)
	ext := filepath.Ext(base)
	if f.Generated || isGenerated(name) {
		return "generated"
	}
	if isTestPath(name, base) {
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

func isTestPath(name, base string) bool {
	for _, segment := range strings.Split(name, "/") {
		switch segment {
		case "test", "tests", "spec", "__tests__":
			return true
		}
	}
	return strings.HasPrefix(base, "test_") || strings.Contains(base, "_test.") || strings.Contains(base, ".test.") || strings.Contains(base, ".spec.")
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
