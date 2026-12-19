package notion

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestResolveToken(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("BOBO_NOTION_TOKEN", testToken)
	settings := Settings{
		Token:        NewToken(testToken),
		TokenCommand: []string{exe, "-test.run=^TestTokenCommandChild$", "--", "literal | arg"},
	}
	token, err := settings.ResolveToken(context.Background())
	if err != nil || token.Reveal() != testToken {
		t.Fatalf("environment token was bypassed: %v", err)
	}
	settings.Token = Token{}
	token, err = settings.ResolveToken(context.Background())
	if err != nil || token.Reveal() != "command-token" {
		t.Fatalf("command token not returned: %v", err)
	}
	settings.TokenCommand = append(settings.TokenCommand, "fail")
	token, err = settings.ResolveToken(context.Background())
	if err == nil || strings.Contains(err.Error(), "command-token") || strings.Contains(err.Error(), "secret-stderr") || token.Reveal() != "" {
		t.Fatal("failed command leaked output or returned a token")
	}
}

func TestTokenCommandChild(t *testing.T) {
	sep := slices.Index(os.Args, "--")
	if sep < 0 {
		return
	}
	args := os.Args[sep+1:]
	if os.Getenv("BOBO_NOTION_TOKEN") != "" || len(args) == 0 || args[0] != "literal | arg" {
		os.Exit(2)
	}
	_, _ = os.Stdout.WriteString(" command-token\n")
	if len(args) > 1 {
		_, _ = os.Stderr.WriteString("secret-stderr")
		os.Exit(1)
	}
	os.Exit(0)
}
