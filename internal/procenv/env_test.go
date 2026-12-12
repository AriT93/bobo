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
