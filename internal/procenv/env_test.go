package procenv

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestWithoutCredentials(t *testing.T) {
	t.Setenv("BOBO_NOTION_TOKEN", "must-not-leak")
	env := WithoutCredentials(os.Environ())
	for _, v := range env {
		if strings.HasPrefix(v, "BOBO_NOTION_TOKEN=") {
			t.Fatal("token retained")
		}
	}
	cmd := exec.Command("sh", "-c", "env")
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "BOBO_NOTION_TOKEN=") {
		t.Fatal("child inherited token")
	}
}

func TestTakeNotionTokenRemovesItFromInheritedEnvironment(t *testing.T) {
	t.Setenv("BOBO_NOTION_TOKEN", "must-not-leak")
	token, err := TakeNotionToken()
	if err != nil || token != "must-not-leak" {
		t.Fatal("could not read the token")
	}
	if _, ok := os.LookupEnv("BOBO_NOTION_TOKEN"); ok {
		t.Fatal("token still present in the process environment")
	}
}

func TestChildrenDoNotSeeLogins(t *testing.T) {
	got := WithoutCredentials([]string{"A=1", "BOBO_AUTH_USER=u", "BOBO_AUTH_PASS=p", "BOBO_AUTH_ORIGINS=o", "BOBO_NOTION_TOKEN=t"})
	if len(got) != 2 || got[0] != "A=1" || got[1] != "BOBO_AUTH_ORIGINS=o" {
		t.Error(got)
	}
}
