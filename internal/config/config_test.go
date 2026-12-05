package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestPath(t *testing.T) {
	home, _ := os.UserHomeDir()
	for _, tt := range []struct {
		name     string
		flag     string
		flagSet  bool
		env      map[string]string
		want     string
		explicit bool
		err      bool
	}{
		{"flag", "/a.toml", true, map[string]string{"BOBO_CONFIG": "/b.toml"}, "/a.toml", true, false},
		{"flag none", "none", true, map[string]string{"BOBO_CONFIG": "/b.toml"}, "", true, false},
		{"flag empty", "", true, nil, "", true, true},
		{"env", "", false, map[string]string{"BOBO_CONFIG": "/b.toml"}, "/b.toml", true, false},
		{"env none", "", false, map[string]string{"BOBO_CONFIG": "none"}, "", true, false},
		{"xdg", "", false, map[string]string{"XDG_CONFIG_HOME": "/x"}, "/x/bobo/config.toml", false, false},
		{"relative xdg ignored", "", false, map[string]string{"XDG_CONFIG_HOME": "rel"}, filepath.Join(home, ".config/bobo/config.toml"), false, false},
		{"home", "", false, nil, filepath.Join(home, ".config/bobo/config.toml"), false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, explicit, err := Path(tt.flag, tt.flagSet, env(tt.env))
			if (err != nil) != tt.err || got != tt.want || explicit != tt.explicit {
				t.Errorf("Path = %q, %v, %v; want %q, %v, err %v", got, explicit, err, tt.want, tt.explicit, tt.err)
			}
		})
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte(`
[general]
images = "off"
width = 100
colour = "typo"

[search]
default = "https://search.example.org/?q=%s"
extra = 1

[search.keywords]
so = "https://stackoverflow.com/search?q=%s"
wk = ""

[sites]
x = 1
`), 0o600); err != nil {
		t.Fatal(err)
	}
	f, warns, err := Load(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if *f.General.Images != "off" || *f.General.Width != 100 || f.General.Colors != nil || *f.Search.Default != "https://search.example.org/?q=%s" {
		t.Errorf("unexpected config: %+v", f)
	}
	if f.Search.Keywords["so"] == "" || f.Search.Keywords["wk"] != "" || len(f.Search.Keywords) != 2 {
		t.Errorf("keywords = %v", f.Search.Keywords)
	}
	want := []string{"general.colour", "search.extra", "sites", "sites.x"}
	got := strings.Join(warns, "\n")
	for _, k := range want {
		if !strings.Contains(got, "unknown key "+k+"\n") && !strings.HasSuffix(got, "unknown key "+k) {
			t.Errorf("warnings %q do not mention %s", got, k)
		}
	}
	if !strings.Contains(got, path) {
		t.Errorf("warnings do not name the file: %q", got)
	}
}

func TestLoadMissing(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.toml")
	if f, _, err := Load(missing, false); err != nil || f == nil {
		t.Errorf("implicit missing file: %v", err)
	}
	if _, _, err := Load(missing, true); err == nil || !strings.Contains(err.Error(), missing) {
		t.Errorf("explicit missing file: %v", err)
	}
	if f, _, err := Load("", true); err != nil || f == nil {
		t.Errorf("disabled: %v", err)
	}
}

func TestLoadSyntaxError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[general]\nwidth = \"wide\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := Load(path, false)
	if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "width") {
		t.Errorf("err = %v", err)
	}
}
