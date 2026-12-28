package conformance

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseMeta(t *testing.T) {
	m, err := parseMeta("/*---\r\ndescription: >\r\n  flags: [not, a, key]\r\nincludes: [a.js,\r\n  b.js]\r\n" +
		"flags:\r\n  - onlyStrict\r\n  - async\r\nfeatures: [Temporal]\r\nnegative:\r\n  phase: parse\r\n  type: SyntaxError\r\n---*/")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.includes, []string{"a.js", "b.js"}) || !slices.Equal(m.flags, []string{"onlyStrict", "async"}) ||
		!slices.Equal(m.features, []string{"Temporal"}) || !m.negative || m.phase != "parse" || m.errType != "SyntaxError" {
		t.Fatalf("got %+v", m)
	}
	for _, bad := range []string{"", "/*--- flags: [raw]", "/*---\nnegative:\n  phase: parse\n---*/"} {
		if _, err := parseMeta(bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

// fakeEngine acts on directives in the test source.
type fakeEngine struct{}

func (fakeEngine) Name() string { return "fake" }

func (fakeEngine) NewRealm(h JSHost) (JSRealm, error) {
	return &fakeRealm{host: h, stop: make(chan struct{})}, nil
}

type fakeRealm struct {
	host JSHost
	stop chan struct{}
}

func (*fakeRealm) Close() {}

func (r *fakeRealm) Interrupt() { close(r.stop) }

func (r *fakeRealm) Run(name, source string) error {
	switch {
	case strings.HasPrefix(name, "harness/"):
		return nil
	case strings.Contains(source, "@hang"):
		<-r.stop
		return errors.New("interrupted")
	case strings.Contains(source, "@panic"):
		panic("boom")
	case strings.Contains(source, "@done"):
		r.host.Print(asyncComplete)
	case strings.Contains(source, "@syntax"):
		return &JSError{Phase: PhaseParse, Type: "SyntaxError"}
	case strings.Contains(source, "@throw-if-strict") && strings.HasPrefix(source, `"use strict"`):
		return &JSError{Phase: PhaseRuntime, Type: "TypeError"}
	}
	return nil
}

func (r *fakeRealm) RunModule(name, source string) error {
	if _, err := r.host.Load("harness/sta.js"); err == nil {
		return errors.New("loaded a module outside the tests")
	}
	if dep, err := r.host.Load(path.Join(path.Dir(name), "dep_FIXTURE.js")); err != nil || dep == "" {
		return errors.New("fixture not loaded")
	}
	return r.Run(name, source)
}

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRunTest262(t *testing.T) {
	dir := t.TempDir()
	test := func(front, body string) string { return "/*---\n" + front + "\n---*/\n" + body }
	negative := "negative:\n  phase: early\n  type: SyntaxError"
	writeTree(t, dir, map[string]string{
		"harness/assert.js":                 "",
		"harness/sta.js":                    "",
		"harness/doneprintHandle.js":        "",
		"test/a/pass.js":                    test("description: x", ""),
		"test/a/strict-fails.js":            test("description: x", "@throw-if-strict"),
		"test/a/sloppy-only.js":             test("flags: [noStrict]", "@throw-if-strict"),
		"test/a/negative.js":                test(negative, "@syntax"),
		"test/a/negative-no-error.js":       test(negative, ""),
		"test/a/async.js":                   test("flags: [async]", "@done"),
		"test/a/async-silent.js":            test("flags: [async]", ""),
		"test/a/module.js":                  test("flags: [module]", ""),
		"test/a/dep_FIXTURE.js":             "export default 1;",
		"test/a/hang.js":                    test("flags: [raw]", "@hang"),
		"test/a/panic.js":                   test("flags: [raw]", "@panic"),
		"test/a/featured.js":                test("features: [Symbol]", ""),
		"test/built-ins/Temporal/x.js":      test("features: [Temporal]", ""),
		"test/intl402/no-front-matter.js":   "",
		"test/intl402/missing-include.js":   test("includes: [nope.js]", ""),
		"test/intl402/unused_FIXTURE.js":    "",
		"test/intl402/not-javascript.json":  "",
		"harness/unused-outside-test-dir":   "",
		"outside/not-collected-anyway.js":   "",
		"test/a/nested/also-collected.js":   test("description: x", ""),
		"test/a/runtime-negative-parsed.js": test("negative:\n  phase: runtime\n  type: SyntaxError", "@syntax"),
	})
	o := Options{Timeout: 100 * time.Millisecond, Workers: 4}
	reports, err := RunTest262(dir, fakeEngine{}, o)
	if err != nil {
		t.Fatal(err)
	}
	var passed []string
	for _, c := range reports[0].Cases {
		if c.Pass {
			passed = append(passed, c.ID)
		}
	}
	want := []string{
		"test/a/async.js", "test/a/featured.js", "test/a/module.js", "test/a/negative.js",
		"test/a/nested/also-collected.js", "test/a/pass.js", "test/a/sloppy-only.js", "test/built-ins/Temporal/x.js",
	}
	slices.Sort(passed)
	if !slices.Equal(passed, want) {
		t.Errorf("passed %q, want %q", passed, want)
	}
	if all, core := len(reports[0].Cases), len(reports[1].Cases); all != 16 || core != 13 {
		t.Errorf("totals %d and %d, want 16 and 13", all, core)
	}

	o.Filter = Filter{Features: []string{"Symbol", "Temporal"}, SkipFeatures: []string{"Temporal"}}
	reports, err = RunTest262(dir, fakeEngine{}, o)
	if err != nil {
		t.Fatal(err)
	}
	// A file whose front matter cannot be read is reported despite the filter.
	if got := len(reports[0].Cases); got != 2 {
		t.Errorf("filtered total %d, want 2", got)
	}
}

func TestCheckAndUpdate(t *testing.T) {
	dir := t.TempDir()
	report := func(pass ...bool) []Report {
		r := Report{Suite: "s/x", Commit: "c1"}
		for i, p := range pass {
			r.Cases = append(r.Cases, Case{ID: string(rune('a' + i)), Pass: p})
		}
		return []Report{r}
	}
	check := func(r []Report) (string, error) {
		var out strings.Builder
		err := Check(&out, dir, "the update command", r)
		return out.String(), err
	}
	if _, err := check(report(true)); err == nil {
		t.Error("a suite missing from the baseline passed")
	}
	if err := Update(dir, report(true, true, false, false)); err != nil {
		t.Fatal(err)
	}
	if out, err := check(report(true, true, false, false)); err != nil || out != "" {
		t.Errorf("unchanged: %v %q", err, out)
	}
	out, err := check(report(true, true, true, false))
	if err == nil || !strings.Contains(err.Error(), "the update command") || !strings.Contains(out, "newly passing:\n    c\n") {
		t.Errorf("a stale baseline: %v %q", err, out)
	}
	for name, r := range map[string][]Report{
		"drop":                           report(true, false, false, false),
		"regression hidden by two gains": report(true, false, true, true),
		"total":                          report(true, true, false),
	} {
		if _, err := check(r); err == nil {
			t.Errorf("%s: passed", name)
		}
	}
	if out, _ := check(report(true, false, true, true)); !strings.Contains(out, "newly failing:\n    b\n") {
		t.Errorf("regression not named: %q", out)
	}
	timedOut := report(true, false, true, true)
	timedOut[0].Cases[1].Detail = "sloppy:\n timed out"
	if out, _ := check(timedOut); !strings.Contains(out, "\n    b: sloppy: timed out\n") {
		t.Errorf("no reason given: %q", out)
	}
	moved := report(true, true, false, false)
	moved[0].Commit = "c2"
	if _, err := check(moved); err == nil {
		t.Error("a changed commit passed")
	}
	other := Report{Suite: "a/y", Commit: "c1", CountOnly: true, Cases: []Case{{ID: "a"}}}
	if err := Update(dir, []Report{other}); err != nil {
		t.Fatal(err)
	}
	entries, err := readBaseline(dir)
	if err != nil || len(entries) != 2 || entries[0].Suite != "a/y" || entries[1].Passed != 2 {
		t.Errorf("baseline %+v, %v", entries, err)
	}
}

func TestVaryingTests(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "varies.txt"), []byte("# why\n\nb\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(b, c bool) []Report {
		return []Report{{Suite: "s/x", Commit: "1", Cases: []Case{{ID: "a", Pass: true}, {ID: "b", Pass: b}, {ID: "c", Pass: c}}}}
	}
	if err := Update(dir, run(true, true)); err != nil {
		t.Fatal(err)
	}
	for _, b := range []bool{true, false} {
		in := run(b, true)
		if err := Check(io.Discard, dir, "", in); err != nil {
			t.Errorf("b=%v: %v", b, err)
		}
		if in[0].Cases[1].Pass != b {
			t.Error("Check changed its input")
		}
	}
	if err := Check(io.Discard, dir, "", run(true, false)); err == nil {
		t.Error("another test's failure passed")
	}
}

func TestFetch(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	upstream := t.TempDir()
	writeTree(t, upstream, map[string]string{"wanted/a.txt": "a\n", "other/b.txt": "b\n"})
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", upstream, "-c", "user.name=t", "-c", "user.email=t@example.com",
			"-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("config", "uploadpack.allowAnySHA1InWant", "true")
	git("config", "uploadpack.allowFilter", "true")
	git("add", ".")
	git("commit", "-q", "-m", "one")
	s := Source{Name: "s", URL: "file://" + filepath.ToSlash(upstream), Commit: git("rev-parse", "HEAD"), Paths: []string{"wanted"}}
	cache := t.TempDir()
	dir, err := s.Fetch(cache)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "wanted", "a.txt")); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "other")); err == nil {
		t.Error("checkout is not sparse")
	}
	if _, err := s.Fetch(cache); err != nil {
		t.Errorf("cached: %v", err)
	}
	s.Paths = append(s.Paths, "other")
	if _, err := s.Fetch(cache); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "other", "b.txt")); err != nil {
		t.Errorf("a new directory is missing from the checkout: %v", err)
	}
	writeTree(t, dir, map[string]string{"wanted/a.txt": "changed\n"})
	if _, err := s.Fetch(cache); err == nil {
		t.Error("a modified checkout was accepted")
	}
}
