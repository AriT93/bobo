package cli

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"git.turetzky.org/bobo/bobo/internal/docs"
	"git.turetzky.org/bobo/bobo/internal/ui"
)

const repoRoot = "../.."

func TestObsidianConfig(t *testing.T) {
	resetUI(t)
	t.Setenv("BOBO_OBSIDIAN_INBOX", "")
	t.Setenv("BOBO_OBSIDIAN_OPEN", "")
	path := writeConfig(t, "[obsidian]\ninbox = \"Notes/Quotes.md\"\nopen = \"cli\"\n")
	out, _, err := runCapture(t, "-config", path, "-print-config")
	if err != nil || !strings.Contains(out, `inbox = "Notes/Quotes.md"`) || !strings.Contains(out, `open = "cli"`) {
		t.Fatalf("config = %q, %v", out, err)
	}
	t.Setenv("BOBO_OBSIDIAN_INBOX", "Other/Inbox.md")
	out, _, err = runCapture(t, "-config", path, "-print-config")
	if err != nil || !strings.Contains(out, `inbox = "Other/Inbox.md"`) {
		t.Fatalf("config with environment override = %q, %v", out, err)
	}
	t.Setenv("BOBO_OBSIDIAN_OPEN", "invalid")
	if _, _, err := runCapture(t, "-config", path, "-print-config"); exitCode(err) != 2 ||
		!strings.Contains(err.Error(), "accepts none, uri, or cli") {
		t.Fatalf("invalid open mode = %v", err)
	}
}

func TestOrgProtocolConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[general]\norg_protocol = \"capture\"\norg_protocol_template = \"q\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := loadSettings(map[string]bool{"config": true}, flagValues{config: path}, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if s.orgProtocol.value != "capture" || s.orgProtocolTemplate.value != "q" {
		t.Fatalf("got %q / %q", s.orgProtocol.value, s.orgProtocolTemplate.value)
	}
	if err := os.WriteFile(path, []byte("[general]\norg_protocol = \"invalid\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSettings(map[string]bool{"config": true}, flagValues{config: path}, func(string) string { return "" }); err == nil || !strings.Contains(err.Error(), "roam-ref or capture") {
		t.Fatalf("invalid protocol error = %v", err)
	}
}

// TestMain keeps the developer's own config file and cache out of the tests.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "bobo-tests-")
	if err != nil {
		panic(err)
	}
	os.Setenv("BOBO_CONFIG", "none")
	os.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	os.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	os.Unsetenv("BOBO_MAX_AGE")
	os.Unsetenv("BOBO_CACHE_MAX_SIZE")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// writeConfig writes a config file and returns its path.
func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// resetUI restores the search engine and keywords that loadSettings sets.
func resetUI(t *testing.T) {
	t.Cleanup(func() {
		ui.SetSearchEngine(ui.SearchURL)
		ui.SetKeywords(nil)
	})
}

// runCapture runs bobo and returns stdout, stderr and the error.
func runCapture(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	oldOut, oldErr := os.Stdout, os.Stderr
	ro, wo, _ := os.Pipe()
	re, we, _ := os.Pipe()
	os.Stdout, os.Stderr = wo, we
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	outc, errc := make(chan string), make(chan string)
	go func() { b, _ := io.ReadAll(ro); outc <- string(b) }()
	go func() { b, _ := io.ReadAll(re); errc <- string(b) }()
	err := runTest(args)
	wo.Close()
	we.Close()
	return <-outc, <-errc, err
}

func TestSettingsPrecedence(t *testing.T) {
	resetUI(t)
	full := writeConfig(t, `
[general]
images = "on"
colors = "256"
width = 100
profile = "/cfg/profile"
export_dir = "/cfg/export"
emacsclient = "emacsclient -s cfg"
inbox = "/cfg/inbox.org"
inbox_via_emacs = true

[search]
default = "https://cfg.example.org/?q=%s"
`)
	type want struct{ value, source string }
	home, _ := os.UserHomeDir()
	for _, tt := range []struct {
		name   string
		set    map[string]bool
		fv     flagValues
		env    map[string]string
		config string
		get    func(*settings) setting
		want   want
	}{
		{"images flag", map[string]bool{"images": true}, flagValues{images: "off"}, map[string]string{"BOBO_IMAGES": "auto"}, full,
			func(s *settings) setting { return s.images }, want{"off", "flag"}},
		{"images env", nil, flagValues{}, map[string]string{"BOBO_IMAGES": "off"}, full,
			func(s *settings) setting { return s.images }, want{"off", "env BOBO_IMAGES"}},
		{"images config", nil, flagValues{}, nil, full,
			func(s *settings) setting { return s.images }, want{"on", "config"}},
		{"images default", nil, flagValues{}, nil, "",
			func(s *settings) setting { return s.images }, want{"auto", "default"}},
		{"images empty env", nil, flagValues{}, map[string]string{"BOBO_IMAGES": ""}, full,
			func(s *settings) setting { return s.images }, want{"on", "config"}},
		{"colors flag", map[string]bool{"colors": true}, flagValues{colors: "16"}, map[string]string{"BOBO_COLORS": "none"}, full,
			func(s *settings) setting { return s.colors }, want{"16", "flag"}},
		{"colors env", nil, flagValues{}, map[string]string{"BOBO_COLORS": "none"}, full,
			func(s *settings) setting { return s.colors }, want{"none", "env BOBO_COLORS"}},
		{"colors config", nil, flagValues{}, nil, full,
			func(s *settings) setting { return s.colors }, want{"256", "config"}},
		{"width flag", map[string]bool{"width": true}, flagValues{width: 60}, nil, full,
			func(s *settings) setting { return s.width }, want{"60", "flag"}},
		{"width config", nil, flagValues{width: 80}, nil, full,
			func(s *settings) setting { return s.width }, want{"100", "config"}},
		{"width default", nil, flagValues{width: 80}, nil, "",
			func(s *settings) setting { return s.width }, want{"80", "default"}},
		{"profile flag", map[string]bool{"profile": true}, flagValues{profile: "/flag"}, nil, full,
			func(s *settings) setting { return s.profile }, want{"/flag", "flag"}},
		{"profile config", nil, flagValues{}, nil, full,
			func(s *settings) setting { return s.profile }, want{"/cfg/profile", "config"}},
		{"export_dir env", nil, flagValues{}, map[string]string{"BOBO_EXPORT_DIR": "/env"}, full,
			func(s *settings) setting { return s.exportDir }, want{"/env", "env BOBO_EXPORT_DIR"}},
		{"export_dir tilde", nil, flagValues{}, nil, writeConfig(t, "[general]\nexport_dir = \"~/org\"\nprofile = \"~/p\"\n"),
			func(s *settings) setting { return s.exportDir }, want{filepath.Join(home, "org"), "config"}},
		{"profile tilde", nil, flagValues{}, nil, writeConfig(t, "[general]\nprofile = \"~/p\"\n"),
			func(s *settings) setting { return s.profile }, want{filepath.Join(home, "p"), "config"}},
		{"export_dir env tilde kept", nil, flagValues{}, map[string]string{"BOBO_EXPORT_DIR": "~/x"}, full,
			func(s *settings) setting { return s.exportDir }, want{"~/x", "env BOBO_EXPORT_DIR"}},
		{"export_dir config", nil, flagValues{}, nil, full,
			func(s *settings) setting { return s.exportDir }, want{"/cfg/export", "config"}},
		{"emacsclient env", nil, flagValues{}, map[string]string{"BOBO_EMACSCLIENT": "ec"}, full,
			func(s *settings) setting { return s.emacs }, want{"ec", "env BOBO_EMACSCLIENT"}},
		{"emacsclient config", nil, flagValues{}, nil, full,
			func(s *settings) setting { return s.emacs }, want{"emacsclient -s cfg", "config"}},
		{"inbox env", nil, flagValues{}, map[string]string{"BOBO_INBOX": "/env/in.org"}, full,
			func(s *settings) setting { return s.inbox }, want{"/env/in.org", "env BOBO_INBOX"}},
		{"inbox config", nil, flagValues{}, nil, full,
			func(s *settings) setting { return s.inbox }, want{"/cfg/inbox.org", "config"}},
		{"inbox tilde", nil, flagValues{}, nil, writeConfig(t, "[general]\ninbox = \"~/org/in.org\"\n"),
			func(s *settings) setting { return s.inbox }, want{filepath.Join(home, "org/in.org"), "config"}},
		{"inbox default follows export_dir", nil, flagValues{}, map[string]string{"BOBO_EXPORT_DIR": "/env"}, writeConfig(t, "[general]\n"),
			func(s *settings) setting { return s.inbox }, want{"/env/inbox.org", "default"}},
		{"inbox default", nil, flagValues{}, nil, "",
			func(s *settings) setting { return s.inbox }, want{"inbox.org", "default"}},
		{"inbox_via_emacs config", nil, flagValues{}, nil, full,
			func(s *settings) setting { return s.inboxViaEmacs }, want{"true", "config"}},
		{"inbox_via_emacs default", nil, flagValues{}, nil, "",
			func(s *settings) setting { return s.inboxViaEmacs }, want{"false", "default"}},
		{"search flag", map[string]bool{"search": true}, flagValues{search: "https://flag.example.org/?q=%s"}, map[string]string{"BOBO_SEARCH": "https://env.example.org/?q=%s"}, full,
			func(s *settings) setting { return s.search }, want{"https://flag.example.org/?q=%s", "flag"}},
		{"search env", nil, flagValues{}, map[string]string{"BOBO_SEARCH": "https://env.example.org/?q=%s"}, full,
			func(s *settings) setting { return s.search }, want{"https://env.example.org/?q=%s", "env BOBO_SEARCH"}},
		{"search config", nil, flagValues{}, nil, full,
			func(s *settings) setting { return s.search }, want{"https://cfg.example.org/?q=%s", "config"}},
		{"search default", nil, flagValues{}, nil, "",
			func(s *settings) setting { return s.search }, want{ui.SearchURL, "default"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{"BOBO_CONFIG": "none"}
			if tt.config != "" {
				env["BOBO_CONFIG"] = tt.config
			}
			for k, v := range tt.env {
				env[k] = v
			}
			s, err := loadSettings(tt.set, tt.fv, func(k string) string { return env[k] })
			if err != nil {
				t.Fatal(err)
			}
			if got := tt.get(s); got.value != tt.want.value || got.source != tt.want.source {
				t.Errorf("got %q (%s), want %q (%s)", got.value, got.source, tt.want.value, tt.want.source)
			}
		})
	}
}

func TestTerminalStatusDefaultAndOverride(t *testing.T) {
	for _, tc := range []struct {
		body string
		want bool
	}{
		{"", true},
		{"[general]\nterminal_status = false\n", false},
		{"[general]\nterminal_status = true\n", true},
	} {
		p := writeConfig(t, tc.body)
		cfg, err := loadSettings(map[string]bool{"config": true}, flagValues{config: p}, os.Getenv)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.terminalStatus != tc.want {
			t.Errorf("terminal_status for %q = %v", tc.body, cfg.terminalStatus)
		}
	}
}

func TestProfileSettingPrecedenceForResumeArgv(t *testing.T) {
	path := writeConfig(t, "[general]\nprofile = \"/config/profile\"\n")
	getenv := func(k string) string {
		if k == "BOBO_PROFILE" {
			return "/env/profile"
		}
		return ""
	}
	for _, tc := range []struct {
		name string
		set  map[string]bool
		fv   flagValues
		want string
	}{
		{"env", map[string]bool{"config": true}, flagValues{config: path}, "/env/profile"},
		{"flag", map[string]bool{"config": true, "profile": true}, flagValues{config: path, profile: "/flag/profile"}, "/flag/profile"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := loadSettings(tc.set, tc.fv, getenv)
			if err != nil {
				t.Fatal(err)
			}
			got := resumeArgv(cfg.profile.value, "0123456789abcdef")
			if !reflect.DeepEqual(got, []string{"bobo", "-resume", "0123456789abcdef", "-profile", tc.want}) {
				t.Fatalf("resume argv = %q", got)
			}
		})
	}
}

func TestDiffProseSetting(t *testing.T) {
	t.Cleanup(func() { docs.SetDiffProse(true) })
	for _, tc := range []struct{ body, want, source string }{
		{"", "true", "default"},
		{"[diff]\nprose = false\n", "false", "config"},
	} {
		cfg := ""
		if tc.body != "" {
			cfg = writeConfig(t, tc.body)
		}
		s, err := loadSettings(nil, flagValues{}, func(k string) string {
			if k == "BOBO_CONFIG" {
				if cfg == "" {
					return "none"
				}
				return cfg
			}
			return ""
		})
		if err != nil {
			t.Fatal(err)
		}
		if s.diffProse.value != tc.want || s.diffProse.source != tc.source {
			t.Errorf("diff prose = %#v, want %s (%s)", s.diffProse, tc.want, tc.source)
		}
	}
}

// The search engine and keywords from the config reach Normalize.
func TestConfigSearchApplied(t *testing.T) {
	resetUI(t)
	path := writeConfig(t, `
[search]
default = "https://cfg.example.org/?q=%s"
[search.keywords]
so = "https://stackoverflow.com/search?q=%s"
wk = ""
`)
	if _, _, err := runCapture(t, "-config", path, "-print-config"); err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{
		"two words":    "https://cfg.example.org/?q=two+words",
		"so: go maps":  "https://stackoverflow.com/search?q=go+maps",
		"wk: x":        "https://cfg.example.org/?q=wk%3A+x",
		"gh: bobo":     "https://github.com/search?q=bobo",
		"so:":          "https://stackoverflow.com/",
		"example.org":  "https://example.org",
		"http://a.org": "http://a.org",
	} {
		if got := ui.Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestConfigErrorsExit2(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		want       []string
	}{
		{"keyword template", "[search.keywords]\nwk = \"https://en.wikipedia.org/\"\n", []string{"search.keywords.wk", "%s"}},
		{"keyword scheme", "[search.keywords]\nx = \"ftp://example.org/?q=%s\"\n", []string{"search.keywords.x", "http"}},
		{"keyword name", "[search.keywords]\n\"a b\" = \"https://example.org/?q=%s\"\n", []string{"search.keywords.a b"}},
		{"default", "[search]\ndefault = \"https://example.org/\"\n", []string{"search.default", "%s"}},
		{"images", "[general]\nimages = \"maybe\"\n", []string{"general.images"}},
		{"colors", "[general]\ncolors = \"lots\"\n", []string{"general.colors"}},
		{"width", "[general]\nwidth = 0\n", []string{"general.width"}},
		{"type", "[general]\nwidth = \"wide\"\n", []string{"width"}},
		{"syntax", "[general\n", []string{"config"}},
		{"command key", "[commands]\n0 = { run = \"cat\" }\n", []string{"commands.0", "1 to 9"}},
		{"command run", "[commands]\n1 = { name = \"x\" }\n", []string{"commands.1", "run"}},
		{"command input", "[commands]\n2 = { run = \"cat\", input = \"all\" }\n", []string{"commands.2", "input"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resetUI(t)
			path := writeConfig(t, tt.body)
			_, _, err := runCapture(t, "-config", path, "-print-config")
			if exitCode(err) != 2 {
				t.Fatalf("exit %d (%v), want 2", exitCode(err), err)
			}
			for _, w := range append(tt.want, path) {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q does not mention %q", err, w)
				}
			}
		})
	}
	t.Run("missing explicit file", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "nope.toml")
		t.Setenv("BOBO_CONFIG", missing)
		_, _, err := runCapture(t, "-print-config")
		if exitCode(err) != 2 || !strings.Contains(err.Error(), missing) {
			t.Errorf("err = %v", err)
		}
	})
}

func TestConfigUnknownKeyWarns(t *testing.T) {
	resetUI(t)
	path := writeConfig(t, "[general]\nwidht = 90\n[sites]\n")
	_, stderr, err := runCapture(t, "-config", path, "-print-config")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr, "unknown key general.widht") || !strings.Contains(stderr, path) {
		t.Errorf("stderr = %q", stderr)
	}
}

func TestPrintConfig(t *testing.T) {
	resetUI(t)
	t.Setenv("BOBO_IMAGES", "off")
	t.Setenv("BOBO_EXPORT_DIR", "")
	t.Setenv("BOBO_INBOX", "")
	path := writeConfig(t, `
[general]
width = 72
[search.keywords]
so = "https://stackoverflow.com/search?q=%s"
wk = ""
`)
	out, _, err := runCapture(t, "-config", path, "-colors", "16", "-print-config")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"# config file: " + path + "\n",
		"[general]\n",
		`images = "off"  # env BOBO_IMAGES` + "\n",
		`colors = "16"  # flag` + "\n",
		"width = 72  # config\n",
		`profile = ""  # default` + "\n",
		`inbox = "inbox.org"  # default` + "\n",
		"inbox_via_emacs = false  # default\n",
		"[search]\n",
		`default = "` + ui.SearchURL + `"  # default` + "\n",
		"[search.keywords]\n",
		`so = "https://stackoverflow.com/search?q=%s"  # config` + "\n",
		`gh = "https://github.com/search?q=%s"  # default` + "\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "wk =") {
		t.Errorf("removed keyword printed:\n%s", out)
	}

	out, _, err = runCapture(t, "-config", "none", "-print-config")
	if err != nil || !strings.HasPrefix(out, "# config file: none\n") {
		t.Errorf("-config none: %v %q", err, out)
	}

	t.Setenv("BOBO_CONFIG", "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	out, _, err = runCapture(t, "-print-config")
	if err != nil || !strings.Contains(out, "(not found)") {
		t.Errorf("missing default file: %v %q", err, out)
	}
}

// -print-config output parses as a config file and gives the same values.
func TestPrintConfigRoundTrip(t *testing.T) {
	resetUI(t)
	path := writeConfig(t, "[general]\nwidth = 72\nimages = \"on\"\n[search.keywords]\nso = \"https://stackoverflow.com/search?q=%s\"\n")
	first, _, err := runCapture(t, "-config", path, "-print-config")
	if err != nil {
		t.Fatal(err)
	}
	again := writeConfig(t, first)
	second, _, err := runCapture(t, "-config", again, "-print-config")
	if err != nil {
		t.Fatal(err)
	}
	strip := func(s string) string {
		var b bytes.Buffer
		for _, l := range strings.Split(s, "\n") {
			if i := strings.Index(l, "  # "); i >= 0 {
				l = l[:i]
			}
			if !strings.HasPrefix(l, "# config file") {
				b.WriteString(l + "\n")
			}
		}
		return b.String()
	}
	if strip(first) != strip(second) {
		t.Errorf("round trip differs:\n%s\n---\n%s", first, second)
	}
}

func TestPrintConfigIncludesForgeHostsWithoutTokens(t *testing.T) {
	resetUI(t)
	t.Setenv("BOBO_TEST_FORGE_TOKEN", "secret-token-must-not-print")
	path := writeConfig(t, "[forge.\"forge.example.org\"]\ntype = \"forgejo\"\ntoken_env = \"BOBO_TEST_FORGE_TOKEN\"\ntoken_command = [\"op\", \"read\", \"op://vault/token\"]\n")
	out, _, err := runCapture(t, "-config", path, "-print-config")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"[forge.\"forge.example.org\"]", `type = "forgejo"`, `token_env = "BOBO_TEST_FORGE_TOKEN"`, `token_command = ["op", "read", "op://vault/token"]`} {
		if !strings.Contains(out, want) {
			t.Errorf("print-config missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "secret-token-must-not-print") {
		t.Fatal("print-config exposed the token value")
	}
}

func TestDumpTargetsKeyword(t *testing.T) {
	for _, args := range [][]string{
		{"wk:", "typewriter"},
		{"gh:", "example.org", "bobo"},
	} {
		got, err := dumpTargets(args, "", nil)
		if err != nil || got != nil {
			t.Errorf("dumpTargets(%q) = %v, %v; want a single target", args, got, err)
		}
	}
	got, err := dumpTargets([]string{"example.org", "example.com"}, "", nil)
	if err != nil || len(got) != 2 {
		t.Errorf("batch broken: %v %v", got, err)
	}
}

// A keyword search from the config file reaches the daemon as a URL, so
// warm and private dumps print the same thing.
func TestWarmDumpKeyword(t *testing.T) {
	resetUI(t)
	srv := batchServer()
	defer srv.Close()
	path := writeConfig(t, "[search.keywords]\nloc = \""+srv.URL+"/one?q=%s\"\n")
	stop := startDaemon(t)
	defer stop()
	for _, c := range [][]string{
		{"-config", path, "loc:", "some", "words"},
		{"-config", path, "-json", "loc: words"},
	} {
		wOut, wErr, wE := dumpBoth(t, c...)
		pOut, pErr, pE := dumpBoth(t, append([]string{"-no-serve"}, c...)...)
		if wE != nil || pE != nil {
			t.Fatalf("%v: %v / %v", c, wE, pE)
		}
		if !strings.Contains(wOut, "Page one") {
			t.Errorf("%v: keyword did not load the page: %q", c, wOut)
		}
		if norm(wOut) != norm(pOut) || norm(wErr) != norm(pErr) {
			t.Errorf("%v differs\nwarm: %q %q\nprivate: %q %q", c, wOut, wErr, pOut, pErr)
		}
	}
	// Without -no-serve and with a bogus -chrome only the daemon can answer.
	out, _, err := dumpBoth(t, "-config", path, "-chrome", "/nonexistent/chrome", "loc: words")
	if err != nil || !strings.Contains(out, "Page one") {
		t.Fatalf("daemon did not serve the keyword: %v %q", err, out)
	}
}

// The example config loads cleanly and matches the copy in docs/config.md.
func TestConfigExample(t *testing.T) {
	resetUI(t)
	example, err := os.ReadFile(repoRoot + "/contrib/config.example.toml")
	if err != nil {
		t.Fatal(err)
	}
	readme, err := os.ReadFile(repoRoot + "/docs/config.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(readme), "```toml\n"+string(example)+"```\n") {
		t.Error("docs/config.md example differs from contrib/config.example.toml")
	}
	_, stderr, err := runCapture(t, "-config", repoRoot+"/contrib/config.example.toml", "-print-config")
	if err != nil || stderr != "" {
		t.Errorf("example config: %v %q", err, stderr)
	}
}

func TestConfigCommands(t *testing.T) {
	resetUI(t)
	path := writeConfig(t, `
[general]
opener = "xdg-open"
subscribe = "newsboat-add"

[commands]
1 = { name = "speak", run = "piper --output-raw | aplay", input = "selection" }
3 = { run = "$EDITOR {file}", interactive = true }
`)
	s, err := loadSettings(map[string]bool{"config": true}, flagValues{config: path}, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	want := map[int]ui.Command{
		1: {Name: "speak", Run: "piper --output-raw | aplay", Input: ui.InputSelection},
		3: {Run: "$EDITOR {file}", Input: ui.InputText, Interactive: true},
	}
	if !reflect.DeepEqual(s.commands, want) {
		t.Errorf("commands = %+v", s.commands)
	}
	if s.opener != (setting{"xdg-open", "config"}) {
		t.Errorf("opener = %+v", s.opener)
	}
	if s.subscribe != (setting{"newsboat-add", "config"}) {
		t.Errorf("subscribe = %+v", s.subscribe)
	}
	s, err = loadSettings(map[string]bool{"config": true}, flagValues{config: path}, func(k string) string {
		switch k {
		case "BOBO_OPENER":
			return "open"
		case "BOBO_SUBSCRIBE_CMD":
			return "echo"
		}
		return ""
	})
	if err != nil || s.opener != (setting{"open", "env BOBO_OPENER"}) {
		t.Errorf("env opener = %+v %v", s.opener, err)
	}
	if s.subscribe != (setting{"echo", "env BOBO_SUBSCRIBE_CMD"}) {
		t.Errorf("env subscribe = %+v", s.subscribe)
	}

	out, _, err := runCapture(t, "-config", path, "-print-config")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{
		`opener = "xdg-open"  # config`,
		`subscribe = "newsboat-add"  # config`,
		"[commands]\n",
		`"1" = { name = "speak", run = "piper --output-raw | aplay", input = "selection", interactive = false }  # config`,
		`"3" = { name = "", run = "$EDITOR {file}", input = "text", interactive = true }  # config`,
	} {
		if !strings.Contains(out, w) {
			t.Errorf("output lacks %q:\n%s", w, out)
		}
	}
	again := writeConfig(t, out)
	if second, _, err := runCapture(t, "-config", again, "-print-config"); err != nil || !strings.Contains(second, `"1" = { name = "speak"`) {
		t.Errorf("round trip: %v\n%s", err, second)
	}
}

func TestCenterPrecedence(t *testing.T) {
	path := writeConfig(t, "[general]\ncenter = true\n")
	for _, tt := range []struct {
		name, env, want string
		flags           []string
	}{
		{"default", "", "center = false  # default", []string{"-config", "none"}},
		{"config", "", "center = true  # config", []string{"-config", path}},
		{"env on", "1", "center = true  # env BOBO_CENTER", []string{"-config", "none"}},
		{"env off", "0", "center = false  # env BOBO_CENTER", []string{"-config", path}},
		{"flag on", "0", "center = true  # flag", []string{"-config", path, "-center"}},
		{"flag off", "1", "center = false  # flag", []string{"-config", path, "-center=false"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("BOBO_CENTER", tt.env)
			out, _, err := runCapture(t, append(tt.flags, "-print-config")...)
			if err != nil || !strings.Contains(out, tt.want+"\n") {
				t.Fatalf("wanted %q, got %v\n%s", tt.want, err, out)
			}
		})
	}
}

func TestSecretsProviderPrecedence(t *testing.T) {
	resetUI(t)
	path := writeConfig(t, "[secrets]\nprovider = \"keepassxc\"\n")
	for _, tc := range []struct {
		name, file, env string
		flag            []string
		want            string
	}{
		{"default", "none", "", nil, `provider = "auto"  # default`},
		{"config", path, "", nil, `provider = "keepassxc"  # config`},
		{"env", path, "1password", nil, `provider = "1password"  # env BOBO_SECRETS_PROVIDER`},
		{"flag", path, "1password", []string{"-secrets-provider", "auto"}, `provider = "auto"  # flag`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("BOBO_SECRETS_PROVIDER", tc.env)
			args := append([]string{"-config", tc.file, "-print-config"}, tc.flag...)
			out, _, err := runCapture(t, args...)
			if err != nil || !strings.Contains(out, tc.want) {
				t.Fatalf("want %s, got %s (%v)", tc.want, out, err)
			}
		})
	}
	_, _, err := runCapture(t, "-config", path, "-secrets-provider", "", "-print-config")
	var cli cliError
	if !errors.As(err, &cli) || cli.code != 2 || !strings.Contains(err.Error(), "-secrets-provider") {
		t.Fatalf("empty provider flag: %v", err)
	}
}

// [lsp] keys may be any chroma name or alias. They map to the key a
// source file reports, and an unknown language gets its own languageId.
func TestConfigLSP(t *testing.T) {
	resetUI(t)
	path := writeConfig(t, `
[lsp.ruby]
command = ["ruby-lsp"]

[lsp.TypeScript]
command = ["deno", "lsp"]
markers = ["deno.json"]

[lsp.kotlin]
command = ["kotlin-language-server"]

[lsp.c]
command = []
`)
	s, err := loadSettings(map[string]bool{"config": true}, flagValues{config: path}, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if got := s.lsp["rb"]; !reflect.DeepEqual(got.Command, []string{"ruby-lsp"}) || got.LanguageID != "ruby" || got.Markers[0] != "Gemfile" {
		t.Errorf("ruby = %+v", got)
	}
	if got := s.lsp["ts"]; got.Command[0] != "deno" || got.LanguageID != "typescript" || !reflect.DeepEqual(got.Markers, []string{"deno.json"}) {
		t.Errorf("typescript = %+v", got)
	}
	if got := s.lsp["kotlin"]; got.LanguageID != "kotlin" {
		t.Errorf("kotlin = %+v", got)
	}
	if got, ok := s.lsp["c"]; !ok || len(got.Command) != 0 {
		t.Errorf("c should be off: %+v", got)
	}

	dup := writeConfig(t, "[lsp.ruby]\ncommand = [\"a\"]\n[lsp.rb]\ncommand = [\"b\"]\n")
	if _, err := loadSettings(map[string]bool{"config": true}, flagValues{config: dup}, func(string) string { return "" }); err == nil {
		t.Error("[lsp.ruby] and [lsp.rb] together should fail")
	}
}

func TestOpenFinderConfig(t *testing.T) {
	resetUI(t)
	path := writeConfig(t, "[open]\nfinder = 'fzf --prompt \"open file> \"'\n")
	opts, err := parseOptions([]string{"-config", path})
	if err != nil {
		t.Fatal(err)
	}
	if got := opts.cfg.openFinder; len(got) != 3 || got[0] != "fzf" || got[1] != "--prompt" || got[2] != "open file> " {
		t.Fatalf("finder argv = %q", got)
	}
	out, stderr, err := runCapture(t, "-config", path, "-print-config")
	if err != nil || stderr != "" || !strings.Contains(out, "[open]\nfinder = ") {
		t.Fatalf("effective config output = %q %q, %v", out, stderr, err)
	}
	path = writeConfig(t, "[open]\nfinder = 'fzf \"unterminated'\n")
	_, err = parseOptions([]string{"-config", path})
	if exitCode(err) != 2 || !strings.Contains(err.Error(), "open.finder") {
		t.Fatalf("invalid finder config = %v", err)
	}
}
