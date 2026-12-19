package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/template"
	"unicode"

	"git.turetzky.org/bobo/bobo/internal/ui"
)

var intro = `# Keys

Press ? in bobo to see this list. Press ? again to close it.

The key names are the strings received by bobo. Sequences show keys in order.

Open the reader with -feeds; use -dump feeds:, -feeds-import FILE,
and -feeds-export for feed list output and OPML.

`

var extraDocs = `## Prompts and forms

Text entry, forms and password pickers accept raw typing. Their control keys include:

| Key | Action |
|---|---|
| <code>paste</code> | Insert into a prompt. With no prompt, an http or https URL opens. |
| <code>enter</code> | Submit a form field. In a textarea, add a newline. |
| <code>ctrl+s</code> | Fill a field without submitting. |
| <code>ctrl+enter</code> | Submit a textarea. |
| <code>P</code> | Log in with the configured password manager. |
| <code>ctrl+w</code> | Switch between a sign-in popup and its page. |

In visual cursor mode, press <code>v</code> to start a character selection at the cursor or
<code>V</code> to select whole lines. Copies drop link markers unless bobo started with
<code>-yank-markers</code>.

`

type group struct {
	Name string
	Rows []row
}
type row struct{ Keys, Desc, ID string }
type data struct {
	Intro  string
	Groups []group
	Extra  string
}

func main() {
	root := flag.String("root", "../..", "repository root")
	flag.Parse()
	if err := generate(*root); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func generate(root string) error {
	root, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	entries := ui.DefaultKeymapEntries()
	groups := map[string][]row{}
	var order []string
	for _, e := range entries {
		if _, ok := groups[e.Group]; !ok {
			order = append(order, e.Group)
		}
		keys := strings.Join(e.Keys, " ")
		if e.Mode != "reading" {
			keys = "[" + displayMode(e.Mode) + "] " + keys
		}
		groups[e.Group] = append(groups[e.Group], row{Keys: keys, Desc: e.Desc, ID: e.ID})
	}
	var gs []group
	for _, name := range order {
		rows := groups[name]
		sort.Slice(rows, func(i, j int) bool {
			if rows[i].Desc == rows[j].Desc {
				return rows[i].Keys < rows[j].Keys
			}
			return rows[i].Desc < rows[j].Desc
		})
		// Collapse aliases for a command and mode into a single row.
		var collapsed []row
		for _, r := range rows {
			found := -1
			for i := range collapsed {
				if collapsed[i].ID == r.ID && collapsed[i].Desc == r.Desc {
					found = i
					break
				}
			}
			if found < 0 {
				collapsed = append(collapsed, r)
			} else {
				collapsed[found].Keys += ", " + r.Keys
			}
		}
		gs = append(gs, group{Name: name, Rows: collapsed})
	}
	tmpl, err := template.New("keys").Funcs(template.FuncMap{"key": markdownKey}).Parse(`{{.Intro}}{{range .Groups}}## {{.Name}}

| Key | Action |
|---|---|
{{range .Rows}}| {{key .Keys}} | {{.Desc}} ({{.ID}}) |
{{end}}
{{end}}{{.Extra}}`)
	if err != nil {
		return err
	}
	var md strings.Builder
	if err = tmpl.Execute(&md, data{Intro: intro, Groups: gs, Extra: extraDocs}); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(root, "docs", "keys.md"), []byte(strings.TrimRight(md.String(), "\n")+"\n"), 0644); err != nil {
		return err
	}
	if err = writeTexinfoKeys(filepath.Join(root, "man", "keys.texi"), gs); err != nil {
		return err
	}
	return rewriteMan(filepath.Join(root, "man", "bobo.1"), entries)
}

func writeTexinfoKeys(path string, groups []group) error {
	var out strings.Builder
	out.WriteString("@node Key index\n@chapter Key index\n@cindex key index\n")
	for _, g := range groups {
		out.WriteString("@section " + texi(g.Name) + "\n")
		for _, r := range g.Rows {
			out.WriteString("@kindex " + texi(r.Keys) + "\n@table @asis\n@item " + texi(r.Keys) + "\n" + texi(r.Desc) + " (" + texi(r.ID) + ").\n@end table\n")
		}
	}
	return os.WriteFile(path, []byte(out.String()), 0644)
}

func texi(s string) string {
	s = strings.ReplaceAll(s, "@", "@@")
	s = strings.ReplaceAll(s, "{", "@{")
	return strings.ReplaceAll(s, "}", "@}")
}

func displayMode(mode string) string {
	switch mode {
	case "visual":
		return "visual"
	case "follow":
		return "follow prompt"
	case "info":
		return "page info"
	case "diff":
		return "diff"
	case "pr":
		return "PR"
	case "feeds":
		return "feed reader"
	case "help":
		return "help"
	}
	return mode
}
func markdownKey(s string) string {
	if s == "|" {
		return "<code>&#124;</code>"
	}
	return "`" + strings.ReplaceAll(s, "|", "&#124;") + "`"
}

func roff(s string) string {
	s = strings.ReplaceAll(s, `\`, `\e`)
	s = strings.ReplaceAll(s, "-", `\-`)
	if strings.HasPrefix(s, ".") || strings.HasPrefix(s, "'") {
		s = `\&` + s
	}
	return s
}

func rewriteMan(path string, entries []ui.KeymapEntry) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	source := string(b)
	const begin = `.\" BEGIN KEYS`
	const end = `.\" END KEYS`
	a := strings.Index(source, begin)
	z := strings.Index(source, end)
	if a < 0 || z < a {
		return fmt.Errorf("man page missing key markers")
	}
	commands := map[string][]string{}
	desc := map[string]string{}
	groups := map[string][]string{}
	for _, e := range entries {
		key := strings.Join(e.Keys, " ")
		if e.Mode != "reading" {
			key = "[" + displayMode(e.Mode) + "] " + key
		}
		if !contains(groups[e.Group], e.ID) {
			groups[e.Group] = append(groups[e.Group], e.ID)
		}
		if !contains(commands[e.ID], key) {
			commands[e.ID] = append(commands[e.ID], key)
		}
		desc[e.ID] = e.Desc
	}
	// Group order follows the command registry's group order.
	var out strings.Builder
	out.WriteString(".SH KEYS\n")
	for _, g := range []string{"Tabs", "Navigation", "View", "Links", "Find", "Org", "Tour", "Git", "Source", "Diff", "Pull requests", "Feeds", "Page info", "Visual", "Page", "Bookmarks", "Commands", "Help", "Login"} {
		ids := groups[g]
		if len(ids) == 0 {
			continue
		}
		sort.Strings(ids)
		out.WriteString(".SS " + roff(g) + "\n")
		for _, id := range ids {
			keys := commands[id]
			sort.Strings(keys)
			out.WriteString(".TP\n.B \"" + roff(strings.Join(keys, ", ")) + "\"\n")
			out.WriteString(wrapRoff(roff(desc[id]+" ("+id+")"), 76) + "\n")
		}
	}
	newSource := source[:a] + begin + "\n" + out.String() + end + source[z+len(end):]
	return os.WriteFile(path, []byte(newSource), 0644)
}
func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
func wrapRoff(s string, width int) string {
	words := strings.Fields(s)
	var lines []string
	line := ""
	for _, w := range words {
		if line != "" && len(line)+1+len(w) > width {
			lines = append(lines, line)
			line = ""
		}
		if line != "" {
			line += " "
		}
		line += w
	}
	if line != "" {
		lines = append(lines, line)
	}
	for i := range lines {
		if len(lines[i]) > 0 && unicode.IsSpace(rune(lines[i][0])) {
			lines[i] = `\&` + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}
