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
				if prose, ok := renderProseHunk(h.Lines, p.Files[i].NewPath); ok {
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

var fenceLine = regexp.MustCompile(`^ {0,3}(` + "`" + `{3,}|~{3,})`)
var urlRange = regexp.MustCompile(`https?://[^\s)\]]+`)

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
	// An odd fence count means the hunk edge cuts through a code block.
	if strings.EqualFold(path.Ext(name), ".md") || strings.EqualFold(path.Ext(name), ".markdown") {
		for _, text := range []string{oldText, newText} {
			open := false
			for _, line := range strings.Split(text, "\n") {
				if fenceLine.MatchString(line) {
					open = !open
				}
			}
			if open {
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
			out.WriteString(`<p class="bobo-diff-removed-label">removed paragraph</p>`)
			out.WriteString(renderParagraph(wrapParagraph(oldParas[oi], "del"), name))
			oi++
		}
		for ni < pair[1] {
			out.WriteString(`<p class="bobo-diff-new-label">new paragraph</p>`)
			out.WriteString(renderParagraph(wrapParagraph(newParas[ni], "ins"), name))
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
		out.WriteString(`<p class="bobo-diff-removed-label">removed paragraph</p>`)
		out.WriteString(renderParagraph(wrapParagraph(oldParas[oi], "del"), name))
		oi++
	}
	for ni < len(newParas) {
		out.WriteString(`<p class="bobo-diff-new-label">new paragraph</p>`)
		out.WriteString(renderParagraph(wrapParagraph(newParas[ni], "ins"), name))
		ni++
	}
	return out.String(), true
}

var blockPrefix = regexp.MustCompile(`^(\s*(?:#{1,6}|\*{1,6}|[-+*]|[0-9]+[.)])\s+)`)

func wrapParagraph(source, tag string) string {
	if match := blockPrefix.FindStringIndex(source); match != nil {
		return source[:match[1]] + "<" + tag + ">" + source[match[1]:] + "</" + tag + ">"
	}
	return "<" + tag + ">" + source + "</" + tag + ">"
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
	return prefix + `<del>` + oldRest + `</del> → <ins>` + newRest + `</ins>`, true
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
		source = strings.ReplaceAll(source, "<ins>", "@@html:<ins>@@")
		source = strings.ReplaceAll(source, "</ins>", "@@html:</ins>@@")
		source = strings.ReplaceAll(source, "<del>", "@@html:<del>@@")
		source = strings.ReplaceAll(source, "</del>", "@@html:</del>@@")
		h, _, err := convertOrg([]byte(source), nil)
		if err == nil {
			h = strings.NewReplacer(`<code>&lt;ins&gt;</code>`, `<ins>`, `<code>&lt;/ins&gt;</code>`, `</ins>`, `<code>&lt;del&gt;</code>`, `<del>`, `<code>&lt;/del&gt;</code>`, `</del>`).Replace(h)
			return innerArticle(h)
		}
	}
	h, _, err := convertMarkdown([]byte(source), nil)
	if err == nil {
		return innerArticle(h)
	}
	return `<p>` + html.EscapeString(source) + `</p>`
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
	var out strings.Builder
	// Insert deletion labels before the next corresponding new token; additions wrap
	// their token directly so Markdown structure around it remains intact.
	newURLs, oldURLs := urlRange.FindAllStringIndex(newText, -1), urlRange.FindAllStringIndex(oldText, -1)
	offset := 0
	for _, span := range newSpans {
		inURL := false
		for _, rg := range newURLs {
			if offset >= rg[0] && offset < rg[1] {
				inURL = true
				break
			}
		}
		if span.Op == "change" && !inURL {
			out.WriteString(`<ins>` + span.Text + `</ins>`)
		} else {
			out.WriteString(span.Text)
		}
		offset += len(span.Text)
	}
	var removed strings.Builder
	offset = 0
	for _, span := range oldSpans {
		inURL := false
		for _, rg := range oldURLs {
			if offset >= rg[0] && offset < rg[1] {
				inURL = true
				break
			}
		}
		if span.Op == "change" && !inURL {
			removed.WriteString(span.Text)
		}
		offset += len(span.Text)
	}
	if removed.Len() > 0 {
		return out.String() + ` <del>` + removed.String() + `</del>`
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
