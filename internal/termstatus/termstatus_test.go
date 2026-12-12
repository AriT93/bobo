package termstatus

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestStatusExample(t *testing.T) {
	got := Status("working", "Installing updates")
	want := "\x1b]7501;state=working:msg=SW5zdGFsbGluZyB1cGRhdGVz\x1b\\"
	if got != want {
		t.Fatalf("%q != %q", got, want)
	}
}

func TestWriteQuitWritesFinalIdleAndClear(t *testing.T) {
	var out bytes.Buffer
	if err := WriteQuit(&out, 123, time.Unix(10, 0), "dummy-token-replace-me"); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if !strings.HasPrefix(got, "\x1b]7501;state=idle\x1b\\") || !strings.Contains(got, "clear=1") || !strings.HasSuffix(got, "\x1b\\") {
		t.Fatalf("quit bytes = %q", got)
	}
}

func TestResumeExample(t *testing.T) {
	got := Resume([]string{"nvim", "-S", "/home/user/.local/state/nvim/sessions/8f2c1d.vim"}, 74877, time.Unix(1795543200, 0), "dummy-token-replace-me")
	want := "\x1b]7577;pid=74877:time=1795543200:argv=bnZpbQ==,LVM=,L2hvbWUvdXNlci8ubG9jYWwvc3RhdGUvbnZpbS9zZXNzaW9ucy84ZjJjMWQudmlt:mac=9dbb99bfb856749a87563839d7ce9062818d78cf25909db93f309e0cd3b1909b\x1b\\"
	if got != want {
		t.Fatalf("%q != %q", got, want)
	}
}

func TestResumeUsesOpaqueIDNotPageURL(t *testing.T) {
	got := Resume([]string{"bobo", "-resume", "0123456789abcdef", "-profile", "default"}, 123, time.Unix(10, 0), "dummy-token-replace-me")
	if strings.Contains(got, "example.com") || !strings.Contains(got, "LXJlc3VtZQ==,MDEyMzQ1Njc4OWFiY2RlZg==") {
		t.Fatalf("resume report = %q", got)
	}
}

func TestResumeNoToken(t *testing.T) {
	if got := Resume([]string{"bobo", "https://example.org"}, 1, time.Unix(1, 0), ""); got != "" {
		t.Fatal(got)
	}
}

func TestPrivateSessionClearsAndNeverRegistersResume(t *testing.T) {
	got := SessionResume(true, []string{"bobo", "https://private.example/"}, 123, time.Unix(10, 0), "dummy-token-replace-me")
	if !strings.Contains(got, ":clear=1:") || strings.Contains(got, "private.example") || strings.Contains(got, ":argv=") {
		t.Fatalf("private session report = %q", got)
	}
	if got := SessionResume(true, []string{"bobo"}, 123, time.Unix(10, 0), ""); got != "" {
		t.Fatalf("private clear without token = %q", got)
	}
}

func TestSafeURL(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"https://user:pass@example.org/a", "https://example.org/a"},
		{"https://example.org/a?x=1&token=secret", "https://example.org/a?x=1"},
		{"https://example.org/a?token=secret#part", "https://example.org/a#part"},
		{"https://example.org/a?x=1", "https://example.org/a?x=1"},
	} {
		if got := SafeURL(tc.in); got != tc.want {
			t.Errorf("SafeURL(%s)=%s", tc.in, got)
		}
	}
	if strings.Contains(SafeURL("https://example.org/?password=x"), "password") {
		t.Fatal("secret retained")
	}
}
