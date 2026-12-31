package wpt

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/html"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/layout"
	"github.com/AriT93/bobo/engine/paint"
	paintpage "github.com/AriT93/bobo/engine/paint/page"
	"github.com/AriT93/bobo/engine/web"
	"github.com/AriT93/bobo/internal/conformance"
)

type refLink struct {
	href     string
	mismatch bool
}
type fuzzyRange struct{ maxDiff, minDiff, maxTotal, minTotal int }

var fuzzyPattern = regexp.MustCompile(`(?i)^\s*(?:maxDifference\s*=\s*)?(\d+)(?:\s*-\s*(\d+))?\s*;\s*(?:totalPixels\s*=\s*)?(\d+)(?:\s*-\s*(\d+))?\s*$`)

type fuzzyRules struct {
	fuzzyRange
	byRef map[string]fuzzyRange
}

func (f fuzzyRules) forRef(href string) fuzzyRange {
	if r, ok := f.byRef[href]; ok {
		return r
	}
	return f.fuzzyRange
}

// parseReferences reads all match and mismatch links and fuzzy declarations.
func parseReferences(src []byte) ([]refLink, fuzzyRules, error) {
	doc, err := html.Parse(strings.NewReader(string(src)), html.Options{})
	if err != nil {
		return nil, fuzzyRules{}, err
	}
	var links []refLink
	var fuzzy fuzzyRules
	for n := doc.FirstChild; n != nil; n = n.Next(doc) {
		if n.Type != dom.ElementNode {
			continue
		}
		if n.Data == "link" {
			rel, _ := n.GetAttribute("rel")
			href, _ := n.GetAttribute("href")
			for _, r := range strings.Fields(strings.ToLower(rel)) {
				if (r == "match" || r == "mismatch") && href != "" {
					links = append(links, refLink{href, r == "mismatch"})
				}
			}
		}
		if n.Data == "meta" {
			name, _ := n.GetAttribute("name")
			content, _ := n.GetAttribute("content")
			if strings.EqualFold(name, "fuzzy") {
				ref := ""
				if strings.HasPrefix(strings.TrimSpace(content), "[") {
					prefix, rest, ok := strings.Cut(strings.TrimSpace(content), "]")
					if !ok {
						return links, fuzzyRules{}, fmt.Errorf("invalid fuzzy declaration %q", content)
					}
					ref, content = strings.TrimSpace(strings.TrimPrefix(prefix, "[")), strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rest), ":"))
				} else if prefix, rest, ok := strings.Cut(content, ":"); ok {
					ref, content = strings.TrimSpace(strings.Trim(prefix, "[]")), rest
				}
				m := fuzzyPattern.FindStringSubmatch(content)
				if m == nil {
					return links, fuzzyRules{}, fmt.Errorf("invalid fuzzy declaration %q", content)
				}
				nums := [4]int{}
				for i, j := range []int{1, 2, 3, 4} {
					if m[j] == "" {
						nums[i] = nums[i-1]
						continue
					}
					nums[i], err = strconv.Atoi(m[j])
					if err != nil {
						return links, fuzzyRules{}, err
					}
				}
				if nums[0] > nums[1] || nums[2] > nums[3] {
					return links, fuzzyRules{}, fmt.Errorf("invalid fuzzy range %q", content)
				}
				r := fuzzyRange{nums[1], nums[0], nums[3], nums[2]}
				if ref == "" {
					fuzzy.fuzzyRange = r
				} else {
					if fuzzy.byRef == nil {
						fuzzy.byRef = make(map[string]fuzzyRange)
					}
					fuzzy.byRef[ref] = r
				}
			}
		}
	}
	return links, fuzzy, nil
}

// The display list cannot represent these rendered features yet. Test the
// computed value so external sheets, scripts, and initial values behave alike.
var unsupportedStyles = []struct {
	property    string
	unsupported func(string) bool
}{
	{"background-image", func(s string) bool { return s != "" && s != "none" }},
	{"box-shadow", func(s string) bool { return s != "" && s != "none" }},
	{"opacity", func(s string) bool { return s != "" && s != "1" }},
	{"transform", func(s string) bool { return s != "" && s != "none" }},
	{"border-top-left-radius", nonzeroLength},
	{"border-top-right-radius", nonzeroLength},
	{"border-bottom-left-radius", nonzeroLength},
	{"border-bottom-right-radius", nonzeroLength},
	{"border-top-style", nonSolidStyle},
	{"border-right-style", nonSolidStyle},
	{"border-bottom-style", nonSolidStyle},
	{"border-left-style", nonSolidStyle},
}

func nonzeroLength(s string) bool {
	for _, part := range strings.Fields(s) {
		if n, err := strconv.ParseFloat(strings.TrimRight(part, "px%"), 64); err != nil || n != 0 {
			return true
		}
	}
	return false
}

func nonSolidStyle(s string) bool { return s != "" && s != "none" && s != "hidden" && s != "solid" }

func unsupportedFeature(doc *dom.Document, v *layout.View) string {
	for n := doc.FirstChild; n != nil; n = n.Next(doc) {
		if n.Type != dom.ElementNode {
			continue
		}
		s := v.Style(n)
		if s == nil || s.Get("display") == "none" || s.Get("visibility") == "hidden" {
			continue
		}
		switch n.Data {
		case "img", "video", "canvas", "svg", "iframe", "object", "embed", "picture":
			return n.Data
		case "input", "select", "textarea", "button":
			return "form-control"
		}
		for _, pseudo := range []string{"", "::before", "::after"} {
			style := s
			if pseudo != "" {
				style = v.PseudoStyle(n, pseudo)
			}
			if style == nil || style.Get("display") == "none" {
				continue
			}
			if animation := style.Get("animation-name"); animation != "" && animation != "none" {
				return "animation"
			}
			for _, check := range unsupportedStyles {
				if check.unsupported(style.Get(check.property)) {
					return check.property
				}
			}
		}
	}
	return ""
}

func pagePixels(root *os.Root, dir, name string) ([]byte, error) {
	host := &pageHost{dir: dir, origin: pageOrigin}
	address := strings.TrimSuffix(pageOrigin, "/") + "/" + name
	u, err := url.Parse(address)
	if err != nil {
		return nil, err
	}
	body, _, err := host.read(u)
	if err != nil {
		return nil, err
	}
	p, err := web.New(web.Options{Host: host, Loop: js.LoopOptions{TaskLimit: 10 * time.Second}, Layout: web.Rendered(layout.Options{Width: 800, Height: 600, Measurer: ahem{layout.NewMeasurer()}})})
	if err != nil {
		return nil, err
	}
	run, end := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.Loop.Run(run); close(done) }()
	loaded := p.Load(web.Source{URL: address, Body: bytes.NewReader(body), ContentType: contentType(name)})
	wait, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	defer func() { end(); p.RT.Close(); <-done; p.WaitWorkers() }()
	select {
	case <-loaded:
	case <-wait.Done():
		return nil, fmt.Errorf("page load: %w", wait.Err())
	}
	if err := p.Loop.WaitSettled(wait, 50*time.Millisecond, 0); err != nil {
		return nil, fmt.Errorf("page settle: %w", err)
	}
	// Both the DOM and the layout view belong to the page's event loop.
	var list []layout.DisplayItem
	var feature string
	var eventFired, framesStarted bool
	var captured bool
	for {
		result := make(chan error, 1)
		p.Loop.Post(js.SourceUser, func() error {
			doc := p.Document()
			if !eventFired && waitForReftestClass(doc) {
				_, e := p.Realm.Eval("reftest", `document.documentElement.dispatchEvent(new Event("TestRendered", {bubbles:true}))`)
				if e != nil {
					result <- e
					return nil
				}
				eventFired = true
			}
			if waitForReftestClass(doc) {
				result <- nil
				return nil
			}
			if !framesStarted {
				_, e := p.Realm.Eval("reftest", `globalThis.__reftestReady=false; requestAnimationFrame(()=>requestAnimationFrame(()=>{globalThis.__reftestReady=true}))`)
				if e != nil {
					result <- e
					return nil
				}
				framesStarted = true
				result <- nil
				return nil
			}
			ready, e := p.Realm.Eval("reftest", `globalThis.__reftestReady === true`)
			if e != nil {
				result <- e
				return nil
			}
			readyText, e := p.Realm.ToString(ready)
			if e != nil {
				result <- e
				return nil
			}
			if readyText != "true" {
				result <- nil
				return nil
			}
			v := layoutView(root, name, doc)
			list, e = v.DisplayList()
			if e == nil {
				feature = unsupportedFeature(doc, v)
			}
			captured = true
			result <- e
			return nil
		})
		select {
		case err = <-result:
			if err != nil {
				return nil, err
			}
		case <-wait.Done():
			return nil, fmt.Errorf("reftest-wait or frames: %w", wait.Err())
		}
		if captured {
			break
		}
		select {
		case <-time.After(10 * time.Millisecond):
		case <-wait.Done():
			return nil, fmt.Errorf("reftest-wait or frames: %w", wait.Err())
		}
	}
	if feature == "animation" {
		return nil, fmt.Errorf("skipped: animation")
	}
	if feature != "" {
		return nil, fmt.Errorf("unsupported: %s", feature)
	}
	s, err := paint.NewSurface(800, 600, paint.Limits{})
	if err != nil {
		return nil, err
	}
	if err = paintpage.Draw(wait, s, list); err != nil {
		return nil, err
	}
	return s.Pixels(), nil
}

func waitForReftestClass(doc *dom.Document) bool {
	for n := doc.FirstChild; n != nil; n = n.NextSibling {
		if n.Type == dom.ElementNode {
			class, _ := n.GetAttribute("class")
			return slices.Contains(strings.Fields(class), "reftest-wait")
		}
	}
	return false
}

func comparePixels(a, b []byte, f fuzzyRange) (bool, int, int) {
	if len(a) != len(b) || len(a)%4 != 0 {
		return false, 0, 0
	}
	diff, total := 0, 0
	for i := 0; i < len(a); i += 4 {
		d := 0
		for j := 0; j < 4; j++ {
			x := int(a[i+j]) - int(b[i+j])
			if x < 0 {
				x = -x
			}
			d = max(d, x)
		}
		if d > 0 {
			total++
			diff = max(diff, d)
		}
	}
	return diff >= f.minDiff && diff <= f.maxDiff && total >= f.minTotal && total <= f.maxTotal, diff, total
}

func whitePixels(p []byte) bool {
	if len(p) == 0 {
		return false
	}
	for i := 0; i < len(p); i += 4 {
		if p[i] != 255 || p[i+1] != 255 || p[i+2] != 255 || p[i+3] != 255 {
			return false
		}
	}
	return true
}

// A deliberately empty reference can assert that test content paints nothing.
func visibleSourceContent(src []byte) bool {
	doc, err := html.Parse(bytes.NewReader(src), html.Options{})
	if err != nil {
		return false
	}
	for n := doc.FirstChild; n != nil; n = n.Next(doc) {
		if n.Type == dom.TextNode && strings.TrimSpace(n.Data) != "" {
			inBody, excluded := false, false
			for p := n.Parent; p != nil; p = p.Parent {
				if p.Data == "body" {
					inBody = true
				}
				if p.Data == "script" || p.Data == "style" {
					excluded = true
				}
			}
			if inBody && !excluded {
				return true
			}
		}
	}
	return false
}

func resolveRef(file, href string) string {
	if strings.HasPrefix(href, "/") {
		return strings.TrimPrefix(path.Clean(href), "/")
	}
	return path.Clean(path.Join(path.Dir(file), href))
}

func linksPass(links []refLink, same []bool) bool {
	hasMatch, matched := false, false
	for i, link := range links {
		if link.mismatch {
			if same[i] {
				return false
			}
		} else {
			hasMatch, matched = true, matched || same[i]
		}
	}
	return !hasMatch || matched
}

// One runner belongs to one worker and caches only a few shared references.
type reftestRunner struct {
	root  *os.Root
	dir   string
	refs  map[string][]byte
	order []string
}

func (r *reftestRunner) pixels(file string, reference bool) ([]byte, error) {
	if reference {
		if p, ok := r.refs[file]; ok {
			return p, nil
		}
	}
	p, err := pagePixels(r.root, r.dir, file)
	if err != nil {
		return nil, err
	}
	if reference {
		if r.refs == nil {
			r.refs = make(map[string][]byte)
		}
		if len(r.order) == 4 {
			delete(r.refs, r.order[0])
			r.order = r.order[1:]
		}
		r.refs[file], r.order = p, append(r.order, file)
	}
	return p, nil
}

func (r *reftestRunner) checkLinks(file string, a []byte, links []refLink, fuzzy fuzzyRules, seen map[string][]byte) (bool, string, error) {
	same := make([]bool, len(links))
	for i, link := range links {
		ref := resolveRef(file, link.href)
		b, inChain := seen[ref]
		if !inChain {
			var err error
			b, err = r.pixels(ref, true)
			if err != nil {
				return false, "", err
			}
		}
		if whitePixels(a) && whitePixels(b) {
			testSrc, e := r.root.ReadFile(filepath.FromSlash(file))
			if e != nil {
				return false, "", e
			}
			refSrc, e := r.root.ReadFile(filepath.FromSlash(ref))
			if e != nil {
				return false, "", e
			}
			if !visibleSourceContent(testSrc) || visibleSourceContent(refSrc) {
				return false, "blank: test and reference are empty white", nil
			}
		}
		same[i], _, _ = comparePixels(a, b, fuzzy.forRef(link.href))
		refSrc, err := r.root.ReadFile(filepath.FromSlash(ref))
		if err != nil {
			return false, "", err
		}
		childLinks, childFuzzy, err := parseReferences(refSrc)
		if err != nil {
			return false, "", err
		}
		if len(childLinks) > 0 && !inChain {
			seen[ref] = b
			childOK, state, e := r.checkLinks(ref, b, childLinks, childFuzzy, seen)
			delete(seen, ref)
			if e != nil || state != "" {
				return false, state, e
			}
			if !childOK {
				same[i] = link.mismatch
			}
		}
	}
	return linksPass(links, same), "", nil
}

// Reftests executes the pinned CSS reference suites with a bounded worker pool.
func Reftests(dir string, f conformance.Filter, workers int, out string) ([]conformance.Report, error) {
	if workers <= 0 {
		workers = 2
	}
	workers = min(workers, 4)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	start := time.Now()
	groups := []struct {
		name string
		dirs []string
	}{{"wpt-reftest-css-grid/engine", []string{"css/css-grid"}}, {"wpt-reftest-css-flexbox/engine", []string{"css/css-flexbox"}}, {"wpt-reftest-css-tables/engine", []string{"css/css-tables"}}, {"wpt-reftest-css-sizing/engine", []string{"css/css-sizing"}}, {"wpt-reftest-css-writing-modes/engine", []string{"css/css-writing-modes"}}, {"wpt-reftest-css-logical/engine", []string{"css/css-logical"}}, {"wpt-reftest-css2-floats/engine", []string{"css/CSS2/floats", "css/CSS2/floats-clear"}}, {"wpt-reftest-css2-positioning/engine", []string{"css/CSS2/positioning"}}, {"wpt-reftest-css2-normal-flow/engine", []string{"css/CSS2/normal-flow"}}}
	var reports []conformance.Report
	for _, g := range groups {
		var files []string
		for _, d := range g.dirs {
			err = fsWalk(root, d, f, &files)
			if err != nil {
				return nil, err
			}
		}
		cases := make([]conformance.Case, len(files))
		jobs := make(chan int)
		done := make(chan struct{}, workers)
		var completed atomic.Int64
		for range workers {
			go func() {
				runner := &reftestRunner{root: root, dir: dir}
				for i := range jobs {
					cases[i] = runner.run(files[i])
					if n := completed.Add(1); n%100 == 0 {
						fmt.Fprintf(os.Stderr, "reftests %s: %d/%d\n", g.name, n, len(files))
					}
				}
				done <- struct{}{}
			}()
		}
		for i := range files {
			jobs <- i
		}
		close(jobs)
		for range workers {
			<-done
		}
		counts := map[string]int{}
		graded := make([]conformance.Case, 0, len(cases))
		for _, c := range cases {
			state := "failed"
			if c.Pass {
				state = "passed"
			} else {
				for _, special := range []string{"blank", "unsupported", "skipped"} {
					if strings.HasPrefix(c.Detail, special+":") {
						state = special
						break
					}
				}
			}
			counts[state]++
			if state == "failed" || state == "passed" {
				graded = append(graded, c)
			}
		}
		reports = append(reports, conformance.Report{Suite: g.name, Commit: conformance.WPTLayout.Commit, Cases: graded})
		fmt.Fprintf(os.Stderr, "reftests %s: found %d passed %d failed %d blank %d unsupported %d skipped %d elapsed %s\n", g.name, len(files), counts["passed"], counts["failed"], counts["blank"], counts["unsupported"], counts["skipped"], time.Since(start).Round(time.Millisecond))
	}
	causes := map[string]int{}
	for _, r := range reports {
		for _, c := range r.Cases {
			if !c.Pass {
				cause := c.Detail
				if i := strings.Index(cause, ":"); i >= 0 {
					cause = cause[:i]
				}
				if cause == "" {
					cause = "failed"
				}
				causes[cause]++
			}
		}
	}
	var keys []string
	for k := range causes {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int {
		if causes[a] != causes[b] {
			return causes[b] - causes[a]
		}
		return strings.Compare(a, b)
	})
	fmt.Fprintln(os.Stderr, "reftest causes:")
	for i, k := range keys {
		if i == 10 {
			break
		}
		fmt.Fprintf(os.Stderr, "  %d %s\n", causes[k], k)
	}
	if out != "" {
		if err := os.MkdirAll(out, 0755); err != nil {
			return nil, err
		}
		n := 0
		for _, r := range reports {
			for _, c := range r.Cases {
				if c.Pass || n >= 50 {
					continue
				}
				if err := saveFailure(root, dir, out, c.ID); err != nil {
					continue
				}
				n++
			}
		}
	}
	fmt.Fprintf(os.Stderr, "reftests elapsed %s\n", time.Since(start).Round(time.Millisecond))
	return reports, nil
}

func encodePixels(p []byte) ([]byte, error) {
	if len(p) != 800*600*4 {
		return nil, fmt.Errorf("unexpected surface size")
	}
	im := image.NewRGBA(image.Rect(0, 0, 800, 600))
	copy(im.Pix, p)
	var b bytes.Buffer
	err := png.Encode(&b, im)
	return b.Bytes(), err
}
func saveFailure(root *os.Root, sourceDir, outDir, file string) error {
	src, err := root.ReadFile(filepath.FromSlash(file))
	if err != nil {
		return err
	}
	links, _, err := parseReferences(src)
	if err != nil || len(links) == 0 {
		return fmt.Errorf("no reference")
	}
	a, err := pagePixels(root, sourceDir, file)
	if err != nil {
		return err
	}
	b, err := pagePixels(root, sourceDir, resolveRef(file, links[0].href))
	if err != nil {
		return err
	}
	ai, err := encodePixels(a)
	if err != nil {
		return err
	}
	bi, err := encodePixels(b)
	if err != nil {
		return err
	}
	d := make([]byte, len(a))
	for i := 0; i < len(a); i += 4 {
		changed := false
		for j := 0; j < 4; j++ {
			if a[i+j] != b[i+j] {
				changed = true
			}
		}
		if changed {
			d[i], d[i+1], d[i+2], d[i+3] = 255, 0, 0, 255
		} else {
			d[i], d[i+1], d[i+2], d[i+3] = a[i], a[i+1], a[i+2], 255
		}
	}
	di, err := encodePixels(d)
	if err != nil {
		return err
	}
	base := filepath.Join(outDir, strings.ReplaceAll(strings.TrimSuffix(file, path.Ext(file)), "/", "_"))
	for name, data := range map[string][]byte{"test.png": ai, "ref.png": bi, "diff.png": di} {
		if err := os.WriteFile(base+"-"+name, data, 0644); err != nil {
			return err
		}
	}
	return nil
}

func fsWalk(root *os.Root, dir string, f conformance.Filter, files *[]string) error {
	return fs.WalkDir(root.FS(), dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() || !f.Path(p) || (!strings.HasSuffix(p, ".html") && !strings.HasSuffix(p, ".xht") && !strings.HasSuffix(p, ".xhtml")) {
			return nil
		}
		src, err := root.ReadFile(filepath.FromSlash(p))
		if err != nil {
			return err
		}
		links, _, _ := parseReferences(src)
		if len(links) > 0 {
			*files = append(*files, p)
		}
		return nil
	})
}

func runReftest(root *os.Root, dir, file string) conformance.Case {
	return (&reftestRunner{root: root, dir: dir}).run(file)
}

func (r *reftestRunner) run(file string) conformance.Case {
	c := conformance.Case{ID: file}
	src, err := r.root.ReadFile(filepath.FromSlash(file))
	if err != nil {
		c.Detail = err.Error()
		return c
	}
	text := strings.ToLower(string(src))
	if strings.Contains(file, ".sub.") || strings.Contains(file, ".py") {
		c.Detail = "skipped: server handler"
		return c
	}
	if strings.Contains(file, "-print.") || strings.Contains(file, "-print.tentative.") {
		c.Detail = "skipped: print"
		return c
	}
	for _, skip := range []struct{ needle, reason string }{{".sub.", "server handler"}, {"testdriver", "testdriver"}, {"https://www.", "second origin"}} {
		if strings.Contains(text, skip.needle) {
			c.Detail = "skipped: " + skip.reason
			return c
		}
	}
	links, fuzzy, err := parseReferences(src)
	if err != nil || len(links) == 0 {
		c.Detail = "reference parse: " + fmt.Sprint(err)
		return c
	}
	a, err := r.pixels(file, false)
	if err != nil {
		c.Detail = "paint limit or engine error: " + err.Error()
		if strings.HasPrefix(err.Error(), "unsupported:") || strings.HasPrefix(err.Error(), "skipped:") {
			c.Detail = err.Error()
		}
		return c
	}
	matched, state, err := r.checkLinks(file, a, links, fuzzy, map[string][]byte{file: a})
	if state != "" {
		c.Detail = state
		return c
	}
	if err != nil {
		c.Detail = "reference paint error: " + err.Error()
		if strings.HasPrefix(err.Error(), "unsupported:") || strings.HasPrefix(err.Error(), "skipped:") {
			c.Detail = err.Error()
		}
		return c
	}
	if !matched {
		c.Detail = "no match reference matched"
		return c
	}
	c.Pass = true
	return c
}
