package wpt

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/AriT93/bobo/internal/conformance"
)

const treeDir = "html/syntax/parsing/resources"

// datTest is one test from a .dat tree-construction file.
type datTest struct {
	data      string
	context   string // fragment context element, or ""
	scripting bool
	document  string // the expected tree
}

// parseDat splits a .dat file. A test starts at "#data" and each section runs
// to the next "#" heading.
func parseDat(s string) []datTest {
	var tests []datTest
	for i, block := range strings.Split("\n"+s, "\n#data\n") {
		if i == 0 {
			continue
		}
		t := datTest{scripting: true}
		section := "data"
		var data, document []string
		for _, line := range strings.Split(block, "\n") {
			// The expected tree may hold multi-line text, so only these
			// headings end a section.
			switch line {
			case "#errors", "#new-errors", "#document":
				section = line[1:]
				continue
			case "#document-fragment":
				section = "fragment"
				continue
			case "#script-off":
				t.scripting = false
				continue
			case "#script-on":
				continue
			case "#description":
				section = "description"
				continue
			}
			switch section {
			case "data":
				data = append(data, line)
			case "fragment":
				t.context = line
			case "document":
				document = append(document, line)
			}
		}
		t.data = strings.Join(data, "\n")
		t.document = strings.TrimRight(strings.Join(document, "\n"), "\n")
		tests = append(tests, t)
	}
	return tests
}

// runDat parses one test with x/net/html and returns its tree dump.
func runDat(t datTest) (got string, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("parser panic: %v", p)
		}
	}()
	opt := html.ParseOptionEnableScripting(t.scripting)
	var nodes []*html.Node
	if t.context == "" {
		doc, err := html.ParseWithOptions(strings.NewReader(t.data), opt)
		if err != nil {
			return "", err
		}
		for c := range doc.ChildNodes() {
			nodes = append(nodes, c)
		}
	} else {
		context := &html.Node{Type: html.ElementNode, Data: t.context}
		if ns, name, ok := strings.Cut(t.context, " "); ok {
			context.Namespace, context.Data = ns, name
		}
		context.DataAtom = atom.Lookup([]byte(context.Data))
		nodes, err = html.ParseFragmentWithOptions(strings.NewReader(t.data), context, opt)
		if err != nil {
			return "", err
		}
	}
	var b strings.Builder
	for _, n := range nodes {
		if err := dump(&b, n, 0); err != nil {
			return "", err
		}
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

// dump writes n in the .dat tree format.
func dump(b *strings.Builder, n *html.Node, depth int) error {
	line := func(depth int, s string) { b.WriteString("| " + strings.Repeat("  ", depth) + s + "\n") }
	name := func(namespace, data string) string {
		if namespace != "" {
			return namespace + " " + data
		}
		return data
	}
	switch n.Type {
	case html.ElementNode:
		line(depth, "<"+name(n.Namespace, n.Data)+">")
		var attrs []string
		for _, a := range n.Attr {
			attrs = append(attrs, name(a.Namespace, a.Key)+`="`+a.Val+`"`)
		}
		slices.Sort(attrs)
		for _, a := range attrs {
			line(depth+1, a)
		}
		if n.Namespace == "" && n.DataAtom == atom.Template {
			depth++
			line(depth, "content")
		}
	case html.TextNode:
		line(depth, `"`+n.Data+`"`)
	case html.CommentNode:
		line(depth, "<!-- "+n.Data+" -->")
	case html.DoctypeNode:
		s := "<!DOCTYPE " + n.Data
		var public, system string
		for _, a := range n.Attr {
			switch a.Key {
			case "public":
				public = a.Val
			case "system":
				system = a.Val
			}
		}
		if public != "" || system != "" {
			s += ` "` + public + `" "` + system + `"`
		}
		line(depth, s+">")
	default:
		return errors.New("unknown node type")
	}
	for c := range n.ChildNodes() {
		if err := dump(b, c, depth+1); err != nil {
			return err
		}
	}
	return nil
}

// treeAdapters are the parsers that run the tree construction tests. file is
// the base name of the test file, and run returns the tree in the .dat format.
var treeAdapters = []struct {
	name string
	run  func(file string, t datTest) (string, error)
}{
	{"x-net-html", func(_ string, t datTest) (string, error) { return runDat(t) }},
	{"engine-html", runEngine},
}

func treeConstruction(dir string, f conformance.Filter) ([]conformance.Report, error) {
	files, err := filepath.Glob(filepath.Join(dir, filepath.FromSlash(treeDir), "*.dat"))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no .dat files in %s", dir)
	}
	reports := make([]conformance.Report, len(treeAdapters))
	for i, a := range treeAdapters {
		reports[i] = conformance.Report{Suite: "wpt-tree-construction/" + a.name, Commit: conformance.WPT.Commit}
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		name := filepath.Base(file)
		for i, t := range parseDat(string(data)) {
			for j, a := range treeAdapters {
				c := conformance.Case{ID: fmt.Sprintf("%s#%d", name, i+1)}
				got, err := a.run(name, t)
				switch {
				case err != nil:
					c.Detail = err.Error()
				case got != t.document:
					c.Detail = fmt.Sprintf("input %q: got %q, want %q", t.data, got, t.document)
				default:
					c.Pass = true
				}
				reports[j].Cases = append(reports[j].Cases, c)
			}
		}
	}
	for i := range reports {
		reports[i].Cases = filtered(reports[i].Cases, f)
	}
	return reports, nil
}
