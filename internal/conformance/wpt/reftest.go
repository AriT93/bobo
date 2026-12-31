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
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/html"
	"github.com/AriT93/bobo/engine/layout"
	"github.com/AriT93/bobo/engine/paint"
	paintpage "github.com/AriT93/bobo/engine/paint/page"
	"github.com/AriT93/bobo/engine/web"
	"github.com/AriT93/bobo/internal/conformance"
	"github.com/go-text/typesetting/font/opentype"
)

type refLink struct {
	href     string
	mismatch bool
}
type fuzzyRange struct{ maxDiff, minDiff, maxTotal, minTotal int }

var fuzzyPattern = regexp.MustCompile(`(?i)(?:\[([^\]]+)\]:?\s*)?maxDifference\s*=\s*(\d+)\s*-\s*(\d+)\s*;\s*totalPixels\s*=\s*(\d+)\s*-\s*(\d+)`)
var shortFuzzyPattern = regexp.MustCompile(`^(\d+)\s*-\s*(\d+)\s*;\s*(\d+)\s*-\s*(\d+)\s*$`)

// parseReferences reads all match and mismatch links and fuzzy declarations.
func parseReferences(src []byte) ([]refLink, fuzzyRange, error) {
	doc, err := html.Parse(strings.NewReader(string(src)), html.Options{})
	if err != nil {
		return nil, fuzzyRange{}, err
	}
	var links []refLink
	var fuzzy fuzzyRange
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
				m := fuzzyPattern.FindStringSubmatch(content)
				if m == nil {
					m = shortFuzzyPattern.FindStringSubmatch(content)
				}
				if m == nil {
					return nil, fuzzyRange{}, fmt.Errorf("invalid fuzzy declaration %q", content)
				}
				start := 1
				if fuzzyPattern.MatchString(content) {
					start = 2
				}
				nums := make([]int, 4)
				for i := range nums {
					nums[i], err = strconv.Atoi(m[i+start])
					if err != nil {
						return nil, fuzzyRange{}, err
					}
				}
				fuzzy = fuzzyRange{nums[1], nums[0], nums[3], nums[2]}
			}
		}
	}
	return links, fuzzy, nil
}

var nonSolidBorder = regexp.MustCompile(`(?i)border(?:-(?:top|right|bottom|left))?\s*:[^;{}]*(?:dashed|dotted|double|groove|ridge|inset|outset)`)

func unsupportedFeature(src []byte) string {
	t := strings.ToLower(string(src))
	for _, entry := range []struct{ feature, needle string }{{"img", "<img"}, {"img", "background-image: url"}, {"linear-gradient", "linear-gradient("}, {"radial-gradient", "radial-gradient("}, {"box-shadow", "box-shadow:"}, {"border-radius", "border-radius:"}, {"opacity", "opacity:"}, {"transform", "transform:"}} {
		if strings.Contains(t, entry.needle) {
			return entry.feature
		}
	}
	if nonSolidBorder.MatchString(t) {
		return "border-style"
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
	p, err := web.New(web.Options{Host: host, Layout: web.Rendered(layout.Options{Width: 800, Height: 600, Measurer: ahem{layout.NewMeasurer()}})})
	if err != nil {
		return nil, err
	}
	run, end := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.Loop.Run(run); close(done) }()
	loaded := p.Load(web.Source{URL: address, Body: bytes.NewReader(body), ContentType: contentType(name)})
	wait, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	defer func() { end(); <-done; p.RT.Close(); p.WaitWorkers() }()
	select {
	case <-loaded:
	case <-wait.Done():
		return nil, fmt.Errorf("page load: %w", wait.Err())
	}
	if err := p.Loop.WaitSettled(wait, 50*time.Millisecond, 0); err != nil {
		return nil, fmt.Errorf("page settle: %w", err)
	}
	for waitForReftestClass(p.Document()) && wait.Err() == nil {
		time.Sleep(10 * time.Millisecond)
	}
	if wait.Err() != nil {
		return nil, fmt.Errorf("reftest-wait: %w", wait.Err())
	}
	// Allow two 60 Hz frames after load and reftest-wait completion.
	time.Sleep(34 * time.Millisecond)
	doc := p.Document()
	v := layoutView(root, name, doc)
	list, err := v.DisplayList()
	if err != nil {
		return nil, err
	}
	if strings.Contains(strings.ToLower(string(body)), "ahem") {
		ahemGlyphs(list)
	}
	s, err := paint.NewSurface(800, 600, paint.Limits{})
	if err != nil {
		return nil, err
	}
	if err = paintpage.Draw(context.Background(), s, list); err != nil {
		return nil, err
	}
	return s.Pixels(), nil
}

func waitForReftestClass(doc *dom.Document) bool {
	var visit func(*dom.Node) bool
	visit = func(n *dom.Node) bool {
		for ; n != nil; n = n.Next(doc) {
			if n.Type == dom.ElementNode && n.Data == "html" {
				class, _ := n.GetAttribute("class")
				for _, token := range strings.Fields(class) {
					if token == "reftest-wait" {
						return true
					}
				}
			}
			if visit(n.FirstChild) {
				return true
			}
		}
		return false
	}
	return visit(doc.FirstChild)
}

// Ahem's visible glyph is a full em square, independent of the host fonts.
func ahemGlyphs(list []layout.DisplayItem) {
	for i := range list {
		item := &list[i]
		if item.Kind != layout.DisplayText || item.FontSize <= 0 {
			continue
		}
		for j := range item.Glyphs {
			g := &item.Glyphs[j]
			x := item.Rect.X
			if len(g.Commands) > 0 {
				x = g.Commands[0].Points[0]
				for _, c := range g.Commands {
					if c.Points[0] < x {
						x = c.Points[0]
					}
				}
			}
			y := item.Baseline - .8*item.FontSize
			s := item.FontSize
			g.Commands = []layout.GlyphCommand{{Op: opentype.SegmentOpMoveTo, Points: [6]float64{x, y}}, {Op: opentype.SegmentOpLineTo, Points: [6]float64{x + s, y}}, {Op: opentype.SegmentOpLineTo, Points: [6]float64{x + s, y + s}}, {Op: opentype.SegmentOpLineTo, Points: [6]float64{x, y + s}}}
		}
	}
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

func resolveRef(file, href string) string {
	if strings.HasPrefix(href, "/") {
		return strings.TrimPrefix(path.Clean(href), "/")
	}
	return path.Clean(path.Join(path.Dir(file), href))
}

func matchesChain(root *os.Root, dir, test, ref string, seen map[string]bool, fuzzy fuzzyRange) (bool, error) {
	if seen[ref] {
		return false, fmt.Errorf("reference cycle at %s", ref)
	}
	seen[ref] = true
	defer delete(seen, ref)
	refSource, err := root.ReadFile(filepath.FromSlash(ref))
	if err != nil {
		return false, err
	}
	if feature := unsupportedFeature(refSource); feature != "" {
		return false, fmt.Errorf("unsupported: %s", feature)
	}
	a, err := pagePixels(root, dir, test)
	if err != nil {
		return false, err
	}
	b, err := pagePixels(root, dir, ref)
	if err != nil {
		return false, err
	}
	ok, _, _ := comparePixels(a, b, fuzzy)
	if !ok {
		return false, nil
	}
	src, err := root.ReadFile(filepath.FromSlash(ref))
	if err != nil {
		return false, err
	}
	links, rf, err := parseReferences(src)
	if err != nil {
		return false, err
	}
	if len(links) == 0 {
		return true, nil
	}
	anyMatch := false
	for _, link := range links {
		child := resolveRef(ref, link.href)
		same, e := matchesChain(root, dir, ref, child, seen, rf)
		if e != nil {
			return false, e
		}
		if link.mismatch && same {
			return false, nil
		}
		if !link.mismatch && same {
			anyMatch = true
		}
	}
	return anyMatch, nil
}

// Reftests executes the pinned CSS reference suites with a bounded worker pool.
func Reftests(dir string, f conformance.Filter, workers int, out string) ([]conformance.Report, error) {
	debug.SetMemoryLimit(768 << 20)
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
		for range workers {
			go func() {
				for i := range jobs {
					cases[i] = runReftest(root, dir, files[i])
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
		reports = append(reports, conformance.Report{Suite: g.name, Commit: conformance.WPTLayout.Commit, Cases: cases})
		fmt.Fprintf(os.Stdout, "reftests %s: %d found\n", g.name, len(cases))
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
	fmt.Fprintln(os.Stdout, "reftest causes:")
	for i, k := range keys {
		if i == 10 {
			break
		}
		fmt.Fprintf(os.Stdout, "  %d %s\n", causes[k], k)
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
	fmt.Fprintf(os.Stdout, "reftests elapsed %s\n", time.Since(start).Round(time.Millisecond))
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
		links, _, parseErr := parseReferences(src)
		if parseErr == nil && len(links) > 0 {
			*files = append(*files, p)
		}
		return nil
	})
}

func runReftest(root *os.Root, dir, file string) conformance.Case {
	c := conformance.Case{ID: file}
	src, err := root.ReadFile(filepath.FromSlash(file))
	if err != nil {
		c.Detail = err.Error()
		return c
	}
	text := strings.ToLower(string(src))
	for _, skip := range []struct{ needle, reason string }{{".sub.", "server handler"}, {"testdriver", "testdriver"}, {"https://www.", "second origin"}, {"requestanimationframe", "animations"}, {"@keyframes", "animations"}} {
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
	if feature := unsupportedFeature(src); feature != "" {
		c.Detail = "unsupported: " + feature
		return c
	}
	a, err := pagePixels(root, dir, file)
	if err != nil {
		c.Detail = "paint limit or engine error: " + err.Error()
		return c
	}
	matched := false
	hasMatch := false
	for _, l := range links {
		ref := resolveRef(file, l.href)
		b, e := pagePixels(root, dir, ref)
		if e != nil {
			c.Detail = "reference paint error: " + e.Error()
			return c
		}
		if whitePixels(a) && whitePixels(b) {
			c.Detail = "blank: test and reference are empty white"
			return c
		}
		match, e := matchesChain(root, dir, file, ref, map[string]bool{}, fuzzy)
		if e != nil {
			if strings.HasPrefix(e.Error(), "unsupported:") {
				c.Detail = e.Error()
			} else {
				c.Detail = "reference paint error: " + e.Error()
			}
			return c
		}
		if l.mismatch {
			if match {
				c.Detail = "mismatch reference matched: " + ref
				return c
			}
		} else {
			hasMatch = true
			if match {
				matched = true
			}
		}
	}
	if hasMatch && !matched {
		c.Detail = "no match reference matched"
		return c
	}
	c.Pass = true
	return c
}
