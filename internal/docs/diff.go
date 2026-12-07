package docs

import (
	"html"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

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
var proseTokenRE = regexp.MustCompile(`[\p{Z}\s]+|[\p{L}\p{N}_]+|[^\p{L}\p{N}_\p{Z}\s]+`)
var inlineHTMLRE = regexp.MustCompile(`(?s)<!--|<\s*/?\s*[A-Za-z][^>]*>`)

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
	for _, paragraph := range append(append([]string{}, oldParas...), newParas...) {
		if unsafeProseParagraph(paragraph) {
			return "", false
		}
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
					if extractNewSource(replacement) != newParas[pair[1]] {
						return "", false
					}
					out.WriteString(renderParagraph(replacement, name))
				} else {
					marked, safe := markParagraph(oldParas[pair[0]], newParas[pair[1]])
					if !safe || extractNewSource(marked) != newParas[pair[1]] {
						return "", false
					}
					out.WriteString(renderParagraph(marked, name))
				}
			} else {
				marked, safe := markParagraph(oldParas[pair[0]], newParas[pair[1]])
				if !safe || extractNewSource(marked) != newParas[pair[1]] {
					return "", false
				}
				out.WriteString(renderParagraph(marked, name))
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

func unsafeProseParagraph(paragraph string) bool {
	if inlineHTMLRE.MatchString(paragraph) {
		return true
	}
	for _, line := range strings.Split(paragraph, "\n") {
		if strings.HasPrefix(strings.TrimLeft(line, " \t"), "|") {
			return true
		}
	}
	return false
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

type proseToken struct {
	key, source string
	code        bool
}

func markParagraph(oldText, newText string) (string, bool) {
	oldTokens, oldOK := tokenizeProse(oldText)
	newTokens, newOK := tokenizeProse(newText)
	if !oldOK || !newOK || len(oldTokens) > 512 || len(newTokens) > 512 {
		return "", false
	}
	oldKeys, newKeys := tokenKeys(oldTokens), tokenKeys(newTokens)
	oldSpans, newSpans := diff.TokenSpans(oldKeys, newKeys)
	oldGroups := changedTokenGroups(oldSpans)
	newGroups := changedTokenGroups(newSpans)
	if len(oldGroups) != len(newGroups) {
		return "", false
	}
	var out strings.Builder
	group := 0
	for i := 0; i < len(newTokens); {
		if newSpans[i].Op != "change" {
			out.WriteString(newTokens[i].source)
			i++
			continue
		}
		start, end := newGroups[group][0], newGroups[group][1]
		oldStart, oldEnd := oldGroups[group][0], oldGroups[group][1]
		oldRun, newRun := joinTokenSource(oldTokens[oldStart:oldEnd]), joinTokenSource(newTokens[start:end])
		if hasUnsafeChangedSyntax(oldTokens[oldStart:oldEnd]) || hasUnsafeChangedSyntax(newTokens[start:end]) {
			return "", false
		}
		if oldRun != "" {
			out.WriteString(delOpen + oldRun + delClose)
			if allCodeTokens(oldTokens[oldStart:oldEnd]) && allCodeTokens(newTokens[start:end]) {
				out.WriteString(" → ")
			}
		}
		out.WriteString(insOpen + newRun + insClose)
		i = end
		group++
	}
	return out.String(), true
}

func changedTokenGroups(spans []diff.Span) [][2]int {
	var groups [][2]int
	for i := 0; i < len(spans); {
		if spans[i].Op != "change" {
			i++
			continue
		}
		start := i
		for i < len(spans) && spans[i].Op == "change" {
			i++
		}
		groups = append(groups, [2]int{start, i})
	}
	return groups
}

func joinTokenSource(tokens []proseToken) string {
	var out strings.Builder
	for _, token := range tokens {
		out.WriteString(token.source)
	}
	return out.String()
}

func allCodeTokens(tokens []proseToken) bool {
	if len(tokens) == 0 {
		return false
	}
	for _, token := range tokens {
		if !token.code {
			return false
		}
	}
	return true
}

func hasUnsafeChangedSyntax(tokens []proseToken) bool {
	for _, token := range tokens {
		if !token.code && structuralSource(token.source) {
			return true
		}
	}
	return false
}

func tokenKeys(tokens []proseToken) []string {
	keys := make([]string, len(tokens))
	for i, token := range tokens {
		if token.code {
			keys[i] = "\x00code:" + token.source
		} else {
			keys[i] = token.source
		}
	}
	return keys
}

func tokenizeProse(source string) ([]proseToken, bool) {
	var tokens []proseToken
	for len(source) > 0 {
		if source[0] == '`' {
			run := 1
			for run < len(source) && source[run] == '`' {
				run++
			}
			needle := strings.Repeat("`", run)
			rest := source[run:]
			at := strings.Index(rest, needle)
			if at < 0 {
				return nil, false
			}
			end := run + at + run
			span := source[:end]
			tokens = append(tokens, proseToken{key: "", source: span, code: true})
			source = source[end:]
			continue
		}
		next := strings.IndexByte(source, '`')
		if next < 0 {
			next = len(source)
		}
		part := source[:next]
		for _, token := range proseTokenRE.FindAllString(part, -1) {
			tokens = append(tokens, proseToken{key: token, source: token})
		}
		source = source[next:]
	}
	return tokens, true
}

func structuralSource(source string) bool { return strings.ContainsAny(source, "`*_[]!#<>|") }

func extractNewSource(marked string) string {
	var out strings.Builder
	for len(marked) > 0 {
		if strings.HasPrefix(marked, delOpen) {
			marked = strings.TrimPrefix(marked, delOpen)
			if end := strings.Index(marked, delClose); end >= 0 {
				marked = marked[end+len(delClose):]
			}
			marked = strings.TrimPrefix(marked, " → ")
			continue
		}
		if strings.HasPrefix(marked, insOpen) {
			marked = strings.TrimPrefix(marked, insOpen)
			continue
		}
		if strings.HasPrefix(marked, insClose) {
			marked = strings.TrimPrefix(marked, insClose)
			continue
		}
		if strings.HasPrefix(marked, delClose) {
			marked = strings.TrimPrefix(marked, delClose)
			continue
		}
		_, size := utf8.DecodeRuneInString(marked)
		out.WriteString(marked[:size])
		marked = marked[size:]
	}
	return out.String()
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
