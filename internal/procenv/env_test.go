package procenv

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestWithoutNotionToken(t *testing.T) {
	t.Setenv("BOBO_NOTION_TOKEN", "must-not-leak")
	env := WithoutNotionToken(os.Environ())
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
