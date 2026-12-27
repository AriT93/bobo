package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/engine/enginetest"
	"github.com/AriT93/bobo/internal/warm"
)

// addFakeEngine registers "fake", an engine with no optional features.
func addFakeEngine(t *testing.T) *enginetest.Session {
	t.Helper()
	s := &enginetest.Session{HTML: `<h1>Fake page</h1><p>Engine text.</p><a href="https://fake.test/next">next</a><button data-bobo-id="1">go</button>`}
	old := engines
	engines = append(engine.Registry{enginetest.Backend("fake", s)}, old...)
	t.Cleanup(func() { engines = old })
	t.Setenv("BOBO_CONFIG", "none")
	t.Setenv("BOBO_PROFILE", "")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	return s
}

func wantUsage(t *testing.T, err error, text string) {
	t.Helper()
	if exitCode(err) != 2 || !strings.Contains(err.Error(), text) {
		t.Errorf("err %v (exit %d), want exit 2 with %q", err, exitCode(err), text)
	}
}

func TestEngineSetting(t *testing.T) {
	resetUI(t)
	unknown := `unknown engine "netscape"; valid engines: ` + strings.Join(engines.Names(), ", ")
	_, _, err := runCapture(t, "-config", "none", "-engine", "netscape", "-print-config")
	wantUsage(t, err, "-engine: "+unknown)
	path := writeConfig(t, "[general]\nengine = \"netscape\"\n")
	_, _, err = runCapture(t, "-config", path, "-print-config")
	wantUsage(t, err, "general.engine: "+unknown)
	out, _, err := runCapture(t, "-config", path, "-engine", "chrome", "-print-config")
	if err != nil || !strings.Contains(out, `engine = "chrome"  # flag`) {
		t.Errorf("flag over config: %v\n%s", err, out)
	}
	out, _, err = runCapture(t, "-config", writeConfig(t, "[general]\nengine = \"chrome\"\n"), "-print-config")
	if err != nil || !strings.Contains(out, `engine = "chrome"  # config`) {
		t.Errorf("config: %v\n%s", err, out)
	}
	out, _, err = runCapture(t, "-config", "none", "-print-config")
	if err != nil || !strings.Contains(out, `engine = "chrome"  # default`) {
		t.Errorf("default: %v\n%s", err, out)
	}
}

func TestDumpWithMinimalEngine(t *testing.T) {
	resetUI(t)
	s := addFakeEngine(t)
	base := []string{"-engine", "fake", "-dump"}
	out, _, err := runCapture(t, append(base, "https://fake.test/")...)
	if err != nil || !strings.Contains(out, "Engine text.") {
		t.Fatalf("dump: %v %q", err, out)
	}
	if !s.Closed() {
		t.Error("session left open")
	}
	out, _, err = runCapture(t, append(base, "-controls", "https://fake.test/")...)
	if err != nil || !strings.Contains(out, "https://fake.test/next") {
		t.Errorf("controls: %v %q", err, out)
	}
	out, _, err = runCapture(t, append(base, "-do", "click 1", "https://fake.test/")...)
	if err != nil || !strings.Contains(out, "Engine text.") {
		t.Errorf("following a link needs no optional feature: %v %q", err, out)
	}
	for do, want := range map[string]string{
		"click 2":   "this engine does not support form controls",
		"wait p":    "this engine cannot wait for page changes",
		"waitnav":   "this engine cannot wait for page changes",
		"submit 2":  "this engine does not support form controls",
		"fill 2=hi": "this engine does not support form controls",
	} {
		_, _, err := runCapture(t, append(base, "-do", do, "https://fake.test/")...)
		wantUsage(t, err, want)
	}
}

func TestMinimalEngineRefusesModes(t *testing.T) {
	resetUI(t)
	addFakeEngine(t)
	t.Setenv("DISPLAY", ":0")
	for _, tc := range []struct {
		want string
		args []string
	}{
		{"the fake engine does not support -serve", []string{"-serve"}},
		{"the fake engine does not support visible sign-in", []string{"-login"}},
		{"the fake engine does not support profiles", []string{"-profile", "default", "-dump", "https://fake.test/"}},
	} {
		_, _, err := runCapture(t, append([]string{"-engine", "fake"}, tc.args...)...)
		wantUsage(t, err, tc.want)
	}
	b, err := engines.Lookup("fake")
	if err != nil {
		t.Fatal(err)
	}
	wantUsage(t, visibleLoginAvailability(b, false, false, "/p"), "the fake engine does not support visible sign-in")
}

// Neither the warm server nor the disk cache may answer for another engine.
func TestDumpDoesNotMixEngines(t *testing.T) {
	resetUI(t)
	s := addFakeEngine(t)
	// The daemon reports chrome's engine, so the fake dump must not use it.
	stop := startDumpHandler(t, func(context.Context, warm.Request) warm.Response {
		return warm.Response{Stdout: []byte("from the chrome daemon\n")}
	})
	defer stop()
	const url = "https://fake.test/"
	args := []string{"-dump", "-max-age", "1h", url}
	out, _, err := runCapture(t, append([]string{"-engine", "fake"}, args...)...)
	if err != nil || !strings.Contains(out, "Engine text.") {
		t.Fatalf("fake dump: %v %q", err, out)
	}
	if out, _, err = runCapture(t, args...); err != nil || out != "from the chrome daemon\n" {
		t.Fatalf("chrome dump did not use its daemon: %v %q", err, out)
	}
	if out, _, err = runCapture(t, append([]string{"-engine", "fake"}, args...)...); err != nil || s.Loads() != 1 || !strings.Contains(out, "Engine text.") {
		t.Fatalf("fake engine missed its own snapshot: %v, %d loads", err, s.Loads())
	}
	_, _, err = runCapture(t, "-no-serve", "-offline", "-dump", url)
	if err == nil || !strings.Contains(err.Error(), "not in cache") {
		t.Fatalf("chrome read the fake engine's snapshot: %v", err)
	}
}

func TestLazyBrowserDropsTypedNil(t *testing.T) {
	l := lazyBrowser{open: func() (engine.Session, error) { return (*enginetest.Session)(nil), errors.New("no start") }}
	if s, err := l.get(); s != nil || err == nil {
		t.Fatalf("get = %v, %v", s, err)
	}
	l.Close()
}

// The profile lock check must keep protecting chrome's profile.
func TestResolveProfileUsesBackend(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "p")
	got, err := resolveProfile(engines[0], dir)
	if err != nil || got != dir {
		t.Fatalf("resolveProfile = %q, %v", got, err)
	}
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("profile directory: %v %v", fi, err)
	}
	if engines[0].CheckProfileInUse == nil {
		t.Fatal("chrome has no profile check")
	}
}
