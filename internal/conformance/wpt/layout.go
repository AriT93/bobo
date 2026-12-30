package wpt

import (
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // sizes of test images
	_ "image/jpeg"
	_ "image/png"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/AriT93/bobo/engine/css/selector"
	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/html"
	"github.com/AriT93/bobo/engine/layout"
	"github.com/AriT93/bobo/internal/conformance"
)

// The layout tests run without script. The CSS tests that call checkLayout
// state what they expect in data attributes, and the innerText tests pass
// literals to one function, so both can be read from Go.

var layoutSuites = []struct {
	name string
	dirs []string
}{
	{"wpt-css-grid/bobo", []string{"css/css-grid"}},
	{"wpt-css-flexbox/bobo", []string{"css/css-flexbox"}},
	{"wpt-css-tables/bobo", []string{"css/css-tables"}},
	{"wpt-css-sizing/bobo", []string{"css/css-sizing"}},
	{"wpt-css-writing-modes/bobo", []string{"css/css-writing-modes"}},
	{"wpt-css-logical/bobo", []string{"css/css-logical"}},
	{"wpt-css2-floats/bobo", []string{"css/CSS2/floats", "css/CSS2/floats-clear"}},
	{"wpt-css2-positioning/bobo", []string{"css/CSS2/positioning"}},
	{"wpt-css2-normal-flow/bobo", []string{"css/CSS2/normal-flow"}},
}

const innerTextDir = "html/dom/elements/the-innertext-and-outertext-properties"

// ahem measures the Ahem test font, whose glyphs are squares of one em, and
// everything else with the engine's own fonts.
type ahem struct{ layout.Measurer }

func isAhem(f layout.Font) bool {
	first, _, _ := strings.Cut(f.Family, ",")
	return strings.EqualFold(strings.Trim(strings.TrimSpace(first), `"'`), "ahem")
}

func (a ahem) Advance(text string, f layout.Font) float64 {
	if !isAhem(f) {
		return a.Measurer.Advance(text, f)
	}
	n := utf8.RuneCountInString(text)
	for _, r := range text {
		if r == '\u200b' || unicode.Is(unicode.Mn, r) {
			n--
		}
	}
	return float64(n) * f.Size
}

func (a ahem) Metrics(f layout.Font) layout.FontMetrics {
	if !isAhem(f) {
		return a.Measurer.Metrics(f)
	}
	return layout.FontMetrics{Ascent: 0.8 * f.Size, Descent: 0.2 * f.Size, XHeight: 0.8 * f.Size}
}

const testOrigin = "https://wpt.test/"

// view makes a view of a test document. name is its path in the checkout.
func layoutView(root *os.Root, name string, doc *dom.Document) *layout.View {
	read := func(base, ref string) (string, []byte, bool) {
		if data, ok := strings.CutPrefix(ref, "data:"); ok {
			kind, body, _ := strings.Cut(data, ",")
			if strings.HasSuffix(kind, ";base64") {
				b, err := base64.StdEncoding.DecodeString(body)
				return ref, b, err == nil
			}
			return ref, []byte(body), true
		}
		if !strings.HasPrefix(base, testOrigin) {
			base = testOrigin + name
		}
		u := ref
		switch {
		case strings.Contains(ref, "://"):
		case strings.HasPrefix(ref, "/"):
			u = testOrigin + ref[1:]
		default:
			u = testOrigin + path.Join(path.Dir(strings.TrimPrefix(base, testOrigin)), ref)
		}
		p, ok := strings.CutPrefix(u, testOrigin)
		if !ok {
			return u, nil, false
		}
		p, _, _ = strings.Cut(p, "?")
		p, _, _ = strings.Cut(p, "#")
		f, err := root.ReadFile(filepath.FromSlash(p))
		return u, f, err == nil
	}
	sizes := map[*dom.Node][2]float64{}
	o := layout.Options{Width: 800, Height: 600, Scripting: true, URL: testOrigin + name, Measurer: ahem{layout.NewMeasurer()}}
	o.Load = func(base, ref string) (string, string, bool) {
		u, data, ok := read(base, ref)
		return u, string(data), ok
	}
	o.ImageSize = func(el *dom.Node) (float64, float64, bool) {
		if s, ok := sizes[el]; ok {
			return s[0], s[1], true
		}
		src, _ := el.GetAttribute("src")
		if el.Data == "video" {
			src, _ = el.GetAttribute("poster")
		}
		if src == "" {
			return 0, 0, false
		}
		_, data, ok := read(testOrigin+name, src)
		if !ok {
			return 0, 0, false
		}
		c, _, err := image.DecodeConfig(strings.NewReader(string(data)))
		if err != nil {
			return 0, 0, false
		}
		sizes[el] = [2]float64{float64(c.Width), float64(c.Height)}
		return float64(c.Width), float64(c.Height), true
	}
	return layout.NewView(doc, o)
}

var (
	checkCall = regexp.MustCompile(`checkLayout\(\s*(?:'([^']*)'|"([^"]*)")(?:\s*,\s*(?:true|false))?\s*\)`)
	comments  = regexp.MustCompile(`(?s)/\*.*?\*/|(?m)^\s*//.*$|<!--|-->|<!\[CDATA\[|\]\]>`)
	// wrappers is what may surround a checkLayout call without changing the
	// page.
	wrappers = regexp.MustCompile(`document\.fonts\.ready|\.then|window\.addEventListener|window\.onload|addEventListener|onload|['"]load['"]|\basync\b|\bawait\b|\bfunction\b|\bsetup\s*\(\s*\{[^}]*\}\s*\)|\bdone\s*\(\s*\)|\bwindow\.|=>|[{}();,=\s]`)
)

// checkSelectors returns the selectors a test passes to checkLayout, and
// whether it can run without its scripts.
func checkSelectors(doc *dom.Document) ([]string, bool) {
	var selectors []string
	runnable := true
	code := func(src string) {
		src = comments.ReplaceAllString(src, "")
		for _, m := range checkCall.FindAllStringSubmatch(src, -1) {
			selectors = append(selectors, m[1]+m[2])
		}
		if wrappers.ReplaceAllString(checkCall.ReplaceAllString(src, ""), "") != "" {
			runnable = false
		}
	}
	for n := doc.FirstChild; n != nil; n = n.Next(doc) {
		if n.Type != dom.ElementNode {
			continue
		}
		if n.Data == "script" {
			if src, ok := n.GetAttribute("src"); ok {
				switch path.Base(src) {
				case "testharness.js", "testharnessreport.js", "check-layout-th.js", "ahem.js":
				default:
					runnable = false
				}
				continue
			}
			code(n.TextContent())
		}
		if v, ok := n.GetAttribute("onload"); ok {
			code(v)
		}
	}
	return selectors, runnable
}

// layoutTest runs one file: a case for each node that checkLayout selects.
func layoutTest(root *os.Root, name string) (cases []conformance.Case) {
	data, err := root.ReadFile(filepath.FromSlash(name))
	if err != nil {
		return []conformance.Case{{ID: name, Detail: err.Error()}}
	}
	if !strings.Contains(string(data), "checkLayout") {
		return nil
	}
	doc, err := html.Parse(strings.NewReader(string(data)), html.Options{})
	if err != nil {
		return []conformance.Case{{ID: name, Detail: err.Error()}}
	}
	selectors, runnable := checkSelectors(doc)
	if !runnable || len(selectors) == 0 {
		return nil
	}
	view := layoutView(root, name, doc)
	n := 0
	for _, s := range selectors {
		list, err := selector.Parse(s)
		if err != nil {
			cases = append(cases, conformance.Case{ID: name + " " + s, Detail: err.Error()})
			continue
		}
		var m selector.Matcher
		for _, el := range m.QueryAll(doc, list) {
			n++
			node := el.(*dom.Node)
			c := conformance.Case{ID: fmt.Sprintf("%s %s %d", name, strings.Join(strings.Fields(s), " "), n)}
			err := checkNode(view, node)
			c.Pass = err == nil
			if err != nil {
				c.Detail = err.Error()
			}
			cases = append(cases, c)
		}
	}
	return cases
}

// checkNode is checkExpectedValues of check-layout-th.js, on the parent of the
// node and on its subtree.
func checkNode(view *layout.View, node *dom.Node) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	if p := node.Parent; p != nil && p.Type == dom.ElementNode {
		if err := checkElement(view, p); err != nil {
			return err
		}
	}
	for n := node; n != nil; n = n.Next(node) {
		if n.Type == dom.ElementNode {
			if err := checkElement(view, n); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkElement(view *layout.View, el *dom.Node) error {
	for _, a := range el.Attributes {
		key, ok := strings.CutPrefix(a.Key, "data-")
		if !ok || a.Val == "" {
			continue
		}
		var got float64
		var err error
		offset := func() layout.Rect {
			var r layout.Rect
			r, err = view.OffsetRect(el)
			return r
		}
		client := func() layout.Rect {
			var r layout.Rect
			r, err = view.ClientRect(el)
			return r
		}
		switch key {
		case "expected-width":
			got = math.Round(offset().W)
		case "expected-height":
			got = math.Round(offset().H)
		case "offset-x":
			got = math.Round(offset().X)
		case "offset-y":
			got = math.Round(offset().Y)
		case "expected-client-width":
			got = math.Round(client().W)
		case "expected-client-height":
			got = math.Round(client().H)
		case "total-x":
			got = math.Round(client().X) + math.Round(offset().X)
		case "total-y":
			got = math.Round(client().Y) + math.Round(offset().Y)
		case "expected-scroll-width":
			got, _, err = view.ScrollSize(el)
			got = math.Round(got)
		case "expected-scroll-height":
			_, got, err = view.ScrollSize(el)
			got = math.Round(got)
		case "expected-bounding-client-rect-width", "expected-bounding-client-rect-height":
			var r layout.Rect
			r, err = view.BoundingClientRect(el)
			got = r.W
			if strings.HasSuffix(key, "height") {
				got = r.H
			}
		case "expected-display", "expected-padding-top", "expected-padding-bottom", "expected-padding-left",
			"expected-padding-right", "expected-margin-top", "expected-margin-bottom", "expected-margin-left",
			"expected-margin-right":
			prop := strings.TrimPrefix(key, "expected-")
			v, err := view.ResolvedValue(el, "", prop)
			if err != nil {
				return err
			}
			if prop != "display" {
				v = strings.TrimSuffix(v, "px")
			}
			if v != a.Val {
				return fmt.Errorf("%s: %s is %s, want %s", el.Data, prop, v, a.Val)
			}
			continue
		default:
			continue
		}
		if err != nil {
			return err
		}
		want, perr := strconv.ParseFloat(strings.TrimSpace(a.Val), 64)
		if perr != nil || math.Abs(got-want) >= 1 {
			return fmt.Errorf("%s: %s is %g, want %s", el.Data, key, got, a.Val)
		}
	}
	return nil
}

var testTextCall = regexp.MustCompile(`(?m)^[ \t]*testText(InSVG)?\(`)

// innerTextCases runs getter-tests.js as getter.html does.
func innerTextCases(root *os.Root) ([]conformance.Case, error) {
	name := innerTextDir + "/getter.html"
	page, err := root.ReadFile(filepath.FromSlash(name))
	if err != nil {
		return nil, err
	}
	script, err := root.ReadFile(filepath.FromSlash(innerTextDir + "/getter-tests.js"))
	if err != nil {
		return nil, err
	}
	// The page without its scripts, with the containers in place.
	shell, _, ok := strings.Cut(string(page), "<script>")
	if !ok {
		return nil, errors.New("getter.html has no script")
	}
	var cases []conformance.Case
	seen := map[string]int{}
	src := string(script)
	for _, m := range testTextCall.FindAllStringSubmatchIndex(src, -1) {
		l := literal{src: src, i: m[1], vars: map[string]any{"undefined": nil}}
		var args []string
		for len(args) < 2 {
			v, err := l.value()
			if err != nil {
				return nil, err
			}
			s, ok := v.(string)
			if !ok && v != nil {
				return nil, errors.New("testText without literal arguments")
			}
			args = append(args, s)
			l.next(',')
		}
		// undefined is what a binding gives for an element that is not
		// HTML, which has no innerText.
		if l.i > 0 && strings.HasSuffix(strings.TrimRight(src[:l.i], ", "), "undefined") {
			continue
		}
		// The message is what is left of the line.
		label, _, _ := strings.Cut(src[l.i:], "\n")
		label = strings.Trim(strings.TrimSuffix(strings.TrimSpace(label), ";"), "()\"' ")
		id := fmt.Sprintf("%s: %s (%q)", name, label, args[0])
		if seen[id]++; seen[id] > 1 {
			id += fmt.Sprintf(" %d", seen[id])
		}
		got, err := innerTextTest(root, name, shell, args[0], m[2] >= 0)
		c := conformance.Case{ID: id, Pass: err == nil && got == args[1]}
		switch {
		case err != nil:
			c.Detail = err.Error()
		case !c.Pass:
			c.Detail = fmt.Sprintf("got %q, want %q", got, args[1])
		}
		cases = append(cases, c)
	}
	return cases, nil
}

func innerTextTest(root *os.Root, name, shell, markup string, svg bool) (got string, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	doc, err := html.Parse(strings.NewReader(shell), html.Options{})
	if err != nil {
		return "", err
	}
	find := func(id string) *dom.Node {
		for n := doc.FirstChild; n != nil; n = n.Next(doc) {
			if v, _ := n.GetAttribute("id"); n.Type == dom.ElementNode && v == id {
				return n
			}
		}
		return nil
	}
	container := find("container")
	if container == nil {
		return "", errors.New("no container")
	}
	fragment, err := html.ParseFragment(strings.NewReader(markup), container, html.Options{})
	if err != nil {
		return "", err
	}
	if err := container.AppendChild(fragment); err != nil {
		return "", err
	}
	if svg {
		cont := find("svgContainer")
		for container.FirstChild != nil {
			if err := cont.AppendChild(container.FirstChild); err != nil {
				return "", err
			}
		}
		container = cont
	}
	target := find("target")
	if target == nil {
		target = container.FirstChild
	}
	// Scripted content: what the classes of the test ask for.
	var poked []*dom.Node
	for n := doc.FirstChild; n != nil; n = n.Next(doc) {
		if n.Type == dom.ElementNode && n.HasAttribute("class") {
			poked = append(poked, n)
		}
	}
	has := func(n *dom.Node, class string) bool {
		v, _ := n.GetAttribute("class")
		return slices.Contains(strings.Fields(v), class)
	}
	for _, n := range poked {
		if has(n, "poke") {
			n.SetTextContent("abc")
		}
	}
	for _, tag := range []string{"rp", "optgroup", "div"} {
		for _, n := range poked {
			if has(n, "poke-"+tag) {
				el, err := doc.CreateElement(tag)
				if err != nil {
					return "", err
				}
				el.SetTextContent("abc")
				if err := n.AppendChild(el); err != nil {
					return "", err
				}
			}
		}
	}
	for _, n := range poked {
		if has(n, "shadow") {
			r, err := n.AttachShadow("open")
			if err != nil {
				return "", err
			}
			r.SetTextContent("abc")
		}
	}
	for target != nil && target.Type != dom.ElementNode {
		target = target.NextSibling
	}
	if target == nil {
		return "", errors.New("no target")
	}
	return layoutView(root, name, doc).InnerText(target)
}

// Layout runs the layout suites against the checkout in dir.
func Layout(dir string, f conformance.Filter, workers int) ([]conformance.Report, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	var reports []conformance.Report
	for _, suite := range layoutSuites {
		var files []string
		for _, d := range suite.dirs {
			err := fs.WalkDir(root.FS(), d, func(p string, e fs.DirEntry, err error) error {
				if err == nil && p == "css/css-grid/grid-lanes" {
					return fs.SkipDir
				}
				if err == nil && !e.IsDir() && (strings.HasSuffix(p, ".html") || strings.HasSuffix(p, ".xht")) && f.Path(p) {
					files = append(files, p)
				}
				return err
			})
			if err != nil {
				return nil, err
			}
		}
		results := make([][]conformance.Case, len(files))
		var wg sync.WaitGroup
		next := make(chan int)
		for range workers {
			wg.Go(func() {
				for i := range next {
					done := make(chan []conformance.Case, 1)
					go func() { done <- layoutTest(root, files[i]) }()
					select {
					case results[i] = <-done:
					case <-time.After(time.Minute):
						results[i] = []conformance.Case{{ID: files[i], Detail: "timed out"}}
					}
				}
			})
		}
		for i := range files {
			next <- i
		}
		close(next)
		wg.Wait()
		r := conformance.Report{Suite: suite.name, Commit: conformance.WPTLayout.Commit}
		for _, c := range results {
			r.Cases = append(r.Cases, c...)
		}
		reports = append(reports, r)
	}
	if f.Path(innerTextDir + "/getter.html") {
		cases, err := innerTextCases(root)
		if err != nil {
			return nil, err
		}
		reports = append(reports, conformance.Report{Suite: "wpt-innertext/bobo", Commit: conformance.WPTLayout.Commit, Cases: cases})
	}
	return reports, nil
}
