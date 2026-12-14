package cli

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	resumestore "git.turetzky.org/bobo/bobo/internal/resume"
)

func TestResumeFlagValidation(t *testing.T) {
	t.Setenv("BOBO_CONFIG", "none")
	t.Setenv("BOBO_PRIVATE", "0")
	for _, id := range []string{"", "bad", "0123456789ABCDEf", "0123456789abcdef00", "../0123456789ab"} {
		if _, err := parseOptions([]string{"-resume", id}); err == nil || err.Error() != "invalid -resume id" {
			t.Errorf("accepted resume ID %q", id)
		}
	}
	opts, err := parseOptions([]string{"-resume", "0123456789abcdef"})
	if err != nil {
		t.Fatal(err)
	}
	if opts.resumeID != "0123456789abcdef" {
		t.Fatalf("resumeID = %q", opts.resumeID)
	}
}

func TestInvalidResumeIDPrintsAndExitsTwo(t *testing.T) {
	t.Setenv("BOBO_CONFIG", "none")
	t.Setenv("BOBO_PRIVATE", "0")
	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	code := Main([]string{"-resume", "../../etc"}, "dev")
	_ = w.Close()
	os.Stderr = old
	b, err := io.ReadAll(r)
	_ = r.Close()
	if err != nil {
		t.Fatal(err)
	}
	if code != 2 || string(b) != "bobo: invalid -resume id\n" {
		t.Fatalf("code=%d stderr=%q", code, b)
	}
}

func TestLoadResumeTargetAndMissingIDNotice(t *testing.T) {
	store := resumestore.New(filepath.Join(t.TempDir(), "resume"))
	if err := store.Save("0123456789abcdef", "https://example.com/"); err != nil {
		t.Fatal(err)
	}
	url, notice := loadResumeTarget(store, "0123456789abcdef")
	if url != "https://example.com/" || notice != "" {
		t.Fatalf("resume target = %q, notice=%q", url, notice)
	}
	url, notice = loadResumeTarget(store, "fedcba9876543210")
	if url != "" || notice != "no saved page for -resume fedcba9876543210" {
		t.Fatalf("missing target = %q, notice=%q", url, notice)
	}
}

func TestLoadResumeTabs(t *testing.T) {
	store := resumestore.New(filepath.Join(t.TempDir(), "resume"))
	want := []string{"https://one.example/", "https://two.example/"}
	if err := store.SaveTabs("0123456789abcdef", want); err != nil {
		t.Fatal(err)
	}
	got, notice := loadResumeTabs(store, "0123456789abcdef")
	if notice != "" || !reflect.DeepEqual(got, want) {
		t.Fatalf("tabs=%v notice=%q", got, notice)
	}
}
