package url

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	dir := os.Getenv("BOBO_WPT_DIR")
	if dir == "" {
		t.Skip("BOBO_WPT_DIR unset")
	}
	for _, sub := range []string{"", "resources", "url", "url/resources"} {
		data, err := os.ReadFile(filepath.Join(dir, sub, name))
		if err == nil {
			return string(data)
		}
	}
	t.Fatal("missing fixture", name)
	return ""
}

func cases[T any](t *testing.T, name string) []T {
	var rows []json.RawMessage
	if err := json.Unmarshal([]byte(fixture(t, name)), &rows); err != nil {
		t.Fatal(err)
	}
	var tests []T
	for _, row := range rows {
		if row[0] == '"' {
			continue
		}
		var c T
		if err := json.Unmarshal(row, &c); err != nil {
			t.Fatal(err)
		}
		tests = append(tests, c)
	}
	t.Log(name, len(tests))
	return tests
}

func check(t *testing.T, label string, u *URL, want map[string]string) {
	fields := map[string]string{"href": u.Href(), "origin": u.Origin(), "protocol": u.Protocol(), "username": u.Username(), "password": u.Password(), "host": u.Host(), "hostname": u.Hostname(), "port": u.Port(), "pathname": u.Pathname(), "search": u.Search(), "hash": u.Hash(), "searchParams": u.SearchParams().String()}
	for k, v := range want {
		if got, ok := fields[k]; ok && got != v {
			t.Errorf("%s %s got %q want %q", label, k, got, v)
		}
	}
}
func TestWPTParse(t *testing.T) {
	for _, c := range cases[map[string]any](t, "urltestdata.json") {
		input := c["input"].(string)
		var base *URL
		if s, ok := c["base"].(string); ok {
			var err error
			base, err = Parse(s, nil)
			if err != nil {
				t.Fatal(s, err)
			}
		}
		u, err := Parse(input, base)
		if (err != nil) != (c["failure"] == true) {
			t.Errorf("%q base %v got %v %v want %v", input, base, u, err, c["href"])
			continue
		}
		if err != nil {
			continue
		}
		want := map[string]string{}
		for k, v := range c {
			if s, ok := v.(string); ok {
				want[k] = s
			}
		}
		check(t, input, u, want)
	}
}

func TestWPTSetters(t *testing.T) {
	type row struct {
		Href     string
		Value    string `json:"new_value"`
		Expected map[string]string
	}
	var tests map[string]json.RawMessage
	if err := json.Unmarshal([]byte(fixture(t, "setters_tests.json")), &tests); err != nil {
		t.Fatal(err)
	}
	for key, raw := range tests {
		if key == "comment" {
			continue
		}
		var rows []row
		if err := json.Unmarshal(raw, &rows); err != nil {
			t.Fatal(err)
		}
		for _, c := range rows {
			u, err := Parse(c.Href, nil)
			if err != nil {
				t.Fatal(err)
			}
			setters := map[string]func(string){"protocol": u.SetProtocol, "username": u.SetUsername, "password": u.SetPassword, "host": u.SetHost, "hostname": u.SetHostname, "port": u.SetPort, "pathname": u.SetPathname, "search": u.SetSearch, "hash": u.SetHash, "href": func(s string) { _ = u.SetHref(s) }}
			setters[key](c.Value)
			check(t, key+" "+c.Href+" "+c.Value, u, c.Expected)
		}
	}
}

func TestWPTASCII(t *testing.T) {
	for _, c := range cases[struct{ Input, Output string }](t, "toascii.json") {
		if got := domainASCII(c.Input); got != c.Output {
			t.Errorf("%q got %q want %q", c.Input, got, c.Output)
		}
	}
}

func TestWPTPercent(t *testing.T) {
	for _, c := range cases[struct {
		Input  string
		Output map[string]string
	}](t, "percent-encoding.json") {
		u, err := Parse("https://example.org/?"+c.Input, nil)
		if err != nil || u.Search() != "?"+c.Output["utf-8"] {
			t.Errorf("%q got %v want %q", c.Input, u, c.Output["utf-8"])
		}
	}
}

func TestWPTForm(t *testing.T) {
	data := fixture(t, "urlencoded-parser.any.js")
	data, _, _ = strings.Cut(data, ".forEach(")
	var tests []struct {
		Input  string
		Output [][2]string
	}
	if err := json.Unmarshal([]byte(strings.ReplaceAll(data, "'", "\"")), &tests); err != nil {
		t.Fatal(err)
	}
	for _, c := range tests {
		var want []Pair
		for _, pair := range c.Output {
			want = append(want, Pair{pair[0], pair[1]})
		}
		p := NewURLSearchParams(c.Input)
		if !slices.Equal(p.Entries(), want) || !slices.Equal(NewURLSearchParams(p.String()).Entries(), want) {
			t.Errorf("%q got %v want %v", c.Input, p.Entries(), want)
		}
	}
}
