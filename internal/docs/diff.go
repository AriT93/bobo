package docs

import (
	"html"
	"net/url"
	"path"
	"regexp"
	"strings"

	"git.turetzky.org/ari/bobo/internal/diff"
)

var diffProse = true

// SetDiffProse controls whether document files in diff views use prose rendering.
func SetDiffProse(enabled bool) { diffProse = enabled }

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
		if diffProse && diffFileIsDocument(p.Files[i]) {
			for hi := range p.Files[i].Hunks {
				h := &p.Files[i].Hunks[hi]
				if prose, ok := renderProseHunk(h.Lines, p.Files[i].NewPath); ok && !startsInsideIndentedCode(h.Lines, h.OldStart, h.NewStart) {
					h.ProseHTML = prose
				}
			}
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

func diffFileIsDocument(f diff.File) bool {
	if f.Generated {
		return false
	}
	name := f.NewPath
	if name == "" {
		name = f.OldPath
	}
	name = strings.ToLower(path.Ext(name))
	switch name {
	case ".md", ".markdown", ".org", ".txt", ".rst", ".adoc":
		return true
	}
	return false
}

var fenceLine = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")
var urlRange = regexp.MustCompile(`https?://[^\s)\]]+`)
var wordToken = regexp.MustCompile(`^[\p{L}\p{N}_]+$`)

const (
	insOpen  = "\ue000"
	insClose = "\ue001"
	delOpen  = "\ue002"
	delClose = "\ue003"
)

func renderProseHunk(lines []diff.Line, name string) (string, bool) {
	var oldLines, newLines []string
	for _, line := range lines {
		if line.Op != "add" {
			oldLines = append(oldLines, line.Text)
		}
		if line.Op != "del" {
			newLines = append(newLines, line.Text)
		}
	}
	oldText, newText := strings.Join(oldLines, "\n"), strings.Join(newLines, "\n")
	if strings.ContainsRune(oldText+newText, '\x00') {
		return "", false
	}
	// Fenced code is kept in line view because paragraph splitting can separate
	// a fence from its content or its matching closing fence.
	if strings.EqualFold(path.Ext(name), ".md") || strings.EqualFold(path.Ext(name), ".markdown") {
		for _, line := range append(strings.Split(oldText, "\n"), strings.Split(newText, "\n")...) {
			if fenceLine.MatchString(line) {
				return "", false
			}
		}
	}
	oldParas, newParas := splitParagraphs(oldText), splitParagraphs(newText)
	if len(oldParas)+len(newParas) == 0 {
		return "", false
	}
	var out strings.Builder
	// Align paragraphs with LCS so insertions do not displace later matches.
	pairs := paragraphPairs(oldParas, newParas)
	oi, ni := 0, 0
	for _, pair := range pairs {
		for oi < pair[0] {
			out.WriteString(labelProseParagraph(renderParagraph(wrapParagraph(oldParas[oi], "del"), name), "[removed]"))
			oi++
		}
		for ni < pair[1] {
			out.WriteString(labelProseParagraph(renderParagraph(wrapParagraph(newParas[ni], "ins"), name), "[new]"))
			ni++
		}
		if oldParas[pair[0]] == newParas[pair[1]] {
			out.WriteString(renderParagraph(newParas[pair[1]], name))
		} else {
			oldWords, newWords := strings.Fields(oldParas[pair[0]]), strings.Fields(newParas[pair[1]])
			if len(oldWords) <= 6 && len(newWords) <= 6 {
				if replacement, ok := shortReplacement(oldParas[pair[0]], newParas[pair[1]]); ok {
					out.WriteString(renderParagraph(replacement, name))
				} else {
					out.WriteString(renderParagraph(markParagraph(oldParas[pair[0]], newParas[pair[1]]), name))
				}
			} else {
				out.WriteString(renderParagraph(markParagraph(oldParas[pair[0]], newParas[pair[1]]), name))
			}
		}
		oi, ni = pair[0]+1, pair[1]+1
	}
	for oi < len(oldParas) {
		out.WriteString(labelProseParagraph(renderParagraph(wrapParagraph(oldParas[oi], "del"), name), "[removed]"))
		oi++
	}
	for ni < len(newParas) {
		out.WriteString(labelProseParagraph(renderParagraph(wrapParagraph(newParas[ni], "ins"), name), "[new]"))
		ni++
	}
	return out.String(), true
}

var blockPrefix = regexp.MustCompile(`^(\s*(?:#{1,6}|\*{1,6}|[-+*]|[0-9]+[.)])\s+)`)
var labelBlock = regexp.MustCompile(`<(?:p|li|h[1-6])(?:\s[^>]*)?>`)

func labelProseParagraph(source, label string) string {
	loc := labelBlock.FindStringIndex(source)
	if loc == nil {
		return source
	}
	marker := `<span class="bobo-diff-paragraph-label">` + label + `</span> `
	return source[:loc[1]] + marker + source[loc[1]:]
}

func startsInsideIndentedCode(lines []diff.Line, oldStart, newStart int) bool {
	if oldStart <= 1 && newStart <= 1 {
		return false
	}
	for _, line := range lines {
		if strings.TrimSpace(line.Text) == "" {
			continue
		}
		return strings.HasPrefix(line.Text, "    ") || strings.HasPrefix(line.Text, "\t")
	}
	return false
}

func wrapParagraph(source, tag string) string {
	open, close := diffMarkers(tag)
	if match := blockPrefix.FindStringIndex(source); match != nil {
		return source[:match[1]] + open + source[match[1]:] + close
	}
	return open + source + close
}

func diffMarkers(tag string) (string, string) {
	if tag == "ins" {
		return insOpen, insClose
	}
	return delOpen, delClose
}

func shortReplacement(oldText, newText string) (string, bool) {
	oldSpans, newSpans := diff.WordSpans(oldText, newText)
	var oldChanged, newChanged strings.Builder
	for _, s := range oldSpans {
		if s.Op == "change" {
			oldChanged.WriteString(s.Text)
		}
	}
	for _, s := range newSpans {
		if s.Op == "change" {
			newChanged.WriteString(s.Text)
		}
	}
	if oldChanged.Len() == 0 || newChanged.Len() == 0 {
		return "", false
	}
	oldTokens, newTokens := regexp.MustCompile(`\s+|[^\s]+`).FindAllString(oldText, -1), regexp.MustCompile(`\s+|[^\s]+`).FindAllString(newText, -1)
	// Retain common Markdown/Org block markers such as heading and list prefixes.
	prefix := ""
	if len(oldTokens) > 0 && len(newTokens) > 0 && oldTokens[0] == newTokens[0] && regexp.MustCompile(`^[#*+-]+$`).MatchString(strings.TrimSpace(oldTokens[0])) {
		prefix = oldTokens[0]
		if len(oldTokens) > 1 && len(newTokens) > 1 && strings.TrimSpace(oldTokens[1]) == "" && strings.TrimSpace(newTokens[1]) == "" {
			prefix += oldTokens[1]
		}
	}
	oldRest, newRest := strings.TrimPrefix(oldText, prefix), strings.TrimPrefix(newText, prefix)
	if strings.ContainsAny(oldRest+newRest, "[]()_*~`") {
		return "", false
	}
	return prefix + delOpen + oldRest + delClose + " → " + insOpen + newRest + insClose, true
}

func paragraphPairs(oldParas, newParas []string) [][2]int {
	m, n := len(oldParas), len(newParas)
	dp := make([][]int, m+1)
	for i := range dp {
		dp[i] = make([]int, n+1)
	}
	for i := m - 1; i >= 0; i-- {
		for j := n - 1; j >= 0; j-- {
			if oldParas[i] == newParas[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else {
				dp[i][j] = max(dp[i+1][j], dp[i][j+1])
			}
		}
	}
	var matches [][2]int
	for i, j := 0, 0; i < m && j < n; {
		if oldParas[i] == newParas[j] {
			matches = append(matches, [2]int{i, j})
			i++
			j++
		} else if dp[i+1][j] >= dp[i][j+1] {
			i++
		} else {
			j++
		}
	}
	// Unmatched runs are replacements when both sides have a paragraph.
	var aligned [][2]int
	oi, ni := 0, 0
	for _, match := range matches {
		for oi < match[0] && ni < match[1] {
			aligned = append(aligned, [2]int{oi, ni})
			oi++
			ni++
		}
		oi = match[0]
		ni = match[1]
		aligned = append(aligned, match)
		oi++
		ni++
	}
	for oi < m && ni < n {
		aligned = append(aligned, [2]int{oi, ni})
		oi++
		ni++
	}
	return aligned
}

func splitParagraphs(text string) []string {
	var paras []string
	for _, p := range regexp.MustCompile(`\n[ \t]*\n+`).Split(strings.TrimSpace(text), -1) {
		if strings.TrimSpace(p) != "" {
			paras = append(paras, strings.TrimSpace(p))
		}
	}
	return paras
}

func renderParagraph(source, name string) string {
	if strings.EqualFold(path.Ext(name), ".org") {
		h, _, err := convertOrg([]byte(source), nil)
		if err == nil {
			return replaceDiffMarkers(innerArticle(h))
		}
	}
	h, _, err := convertMarkdown([]byte(source), nil)
	if err == nil {
		return replaceDiffMarkers(innerArticle(h))
	}
	return replaceDiffMarkers(`<p>` + html.EscapeString(source) + `</p>`)
}

func replaceDiffMarkers(s string) string {
	return strings.NewReplacer(insOpen, `<ins>`, insClose, `</ins>`, delOpen, `<del>`, delClose, `</del>`).Replace(s)
}

func innerArticle(doc string) string {
	if i := strings.Index(doc, "<article>\n"); i >= 0 {
		doc = doc[i+len("<article>\n"):]
	}
	if i := strings.LastIndex(doc, "</article>"); i >= 0 {
		doc = doc[:i]
	}
	return doc
}

func markParagraph(oldText, newText string) string {
	oldSpans, newSpans := diff.WordSpans(oldText, newText)
	newURLs, oldURLs := urlRange.FindAllStringIndex(newText, -1), urlRange.FindAllStringIndex(oldText, -1)
	markedNew := markChangedSpans(newSpans, newURLs, false)
	markedOld := markChangedSpans(oldSpans, oldURLs, true)
	if markedOld != "" {
		return markedNew + " " + delOpen + markedOld + delClose
	}
	return markedNew
}

func markChangedSpans(spans []diff.Span, urls [][]int, onlyChanges bool) string {
	var out strings.Builder
	offset := 0
	for i := 0; i < len(spans); {
		inURL := spanInURL(offset, urls)
		if spans[i].Op != "change" || inURL || !markableDiffToken(spans[i].Text) {
			if !onlyChanges {
				out.WriteString(spans[i].Text)
			}
			offset += len(spans[i].Text)
			i++
			continue
		}
		var run strings.Builder
		j := i
		for j < len(spans) {
			if spans[j].Op == "change" && !spanInURL(offset, urls) && (markableDiffToken(spans[j].Text) || (structuralDiffToken(spans[j].Text) && nextChangedWord(spans, j+1, offset+len(spans[j].Text), urls))) {
				run.WriteString(spans[j].Text)
				offset += len(spans[j].Text)
				j++
				continue
			}
			if strings.TrimSpace(spans[j].Text) == "" && nextChangedWord(spans, j+1, offset+len(spans[j].Text), urls) {
				run.WriteString(spans[j].Text)
				offset += len(spans[j].Text)
				j++
				continue
			}
			break
		}
		if onlyChanges {
			out.WriteString(run.String())
		} else if run.Len() > 0 {
			out.WriteString(insOpen + run.String() + insClose)
		} else {
			out.WriteString(spans[j].Text)
			offset += len(spans[j].Text)
			j++
		}
		i = j
	}
	return out.String()
}

func spanInURL(offset int, urls [][]int) bool {
	for _, rg := range urls {
		if offset >= rg[0] && offset < rg[1] {
			return true
		}
	}
	return false
}

func markableDiffToken(token string) bool {
	if strings.TrimSpace(token) == "" || wordToken.MatchString(token) {
		return true
	}
	return !structuralDiffToken(token)
}

func structuralDiffToken(token string) bool { return strings.ContainsAny(token, "`*_[]!#") }

func nextChangedWord(spans []diff.Span, start, offset int, urls [][]int) bool {
	for i := start; i < len(spans); i++ {
		if spans[i].Op == "change" {
			if spanInURL(offset, urls) {
				return false
			}
			if wordToken.MatchString(spans[i].Text) {
				return true
			}
			offset += len(spans[i].Text)
			continue
		}
		if strings.TrimSpace(spans[i].Text) == "" {
			offset += len(spans[i].Text)
			continue
		}
		return false
	}
	return false
}

func containsGeneratedHeader(f diff.File) bool {
	for _, h := range f.Hunks {
		for _, line := range h.Lines {
			if line.Op == "del" || line.NewNo == 0 || line.NewNo > 10 {
				continue
			}
			text := strings.TrimSpace(line.Text)
			comment := strings.HasPrefix(text, "//") || strings.HasPrefix(text, "#") || strings.HasPrefix(text, "/*") || strings.HasPrefix(text, "*")
			if comment && strings.Contains(text, "Code generated") && strings.Contains(text, "DO NOT EDIT") {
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
