package main

import (
	"strings"
	"testing"
)

func TestWaitLoginPrecedence(t *testing.T) {
	resetUI(t)
	path := writeConfig(t, "[general]\nwait_login = \"5m\"\n")
	for _, c := range []struct {
		env  string
		args []string
		want string
	}{
		{"", []string{"-config", "none"}, `wait_login = "2m0s"  # default`},
		{"", []string{"-config", path}, `wait_login = "5m"  # config`},
		{"30s", []string{"-config", path}, `wait_login = "30s"  # env BOBO_WAIT_LOGIN`},
		{"30s", []string{"-config", path, "-wait-login", "1m"}, `wait_login = "1m0s"  # flag`},
	} {
		t.Setenv("BOBO_WAIT_LOGIN", c.env)
		out, _, err := runCapture(t, append(c.args, "-print-config")...)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, c.want+"\n") {
			t.Errorf("%v env %q: want %q in\n%s", c.args, c.env, c.want, out)
		}
	}
}

func TestWaitLoginRejectsBadValues(t *testing.T) {
	resetUI(t)
	for _, c := range []struct{ body, env string }{
		{"[general]\nwait_login = \"soon\"\n", ""},
		{"[general]\nwait_login = \"0s\"\n", ""},
		{"", "-5s"},
	} {
		t.Setenv("BOBO_WAIT_LOGIN", c.env)
		_, _, err := runCapture(t, "-config", writeConfig(t, c.body), "-print-config")
		if exitCode(err) != 2 {
			t.Errorf("%q %q: err = %v", c.body, c.env, err)
		}
	}
}

func TestLocalAccessConfig(t *testing.T) {
	resetUI(t)
	path := writeConfig(t, "[sso]\nlocal_access = [\"https://*.okta.com\", \"https://sso.example.com\"]\n")
	out, _, err := runCapture(t, "-config", path, "-print-config")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "[sso]\nlocal_access = [\"https://*.okta.com\", \"https://sso.example.com\"]  # config\n") {
		t.Errorf("print-config:\n%s", out)
	}
	if none, _, _ := runCapture(t, "-config", "none", "-print-config"); strings.Contains(none, "[sso]") {
		t.Errorf("empty allowlist printed:\n%s", none)
	}
	bad := writeConfig(t, "[sso]\nlocal_access = [\"okta.com\"]\n")
	_, _, err = runCapture(t, "-config", bad, "-print-config")
	if exitCode(err) != 2 || !strings.Contains(err.Error(), "sso.local_access[0]") {
		t.Errorf("err = %v", err)
	}
}
