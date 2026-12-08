package cli

import (
	"testing"
)

func TestResumeFlagValidation(t *testing.T) {
	t.Setenv("BOBO_CONFIG", "none")
	t.Setenv("BOBO_PRIVATE", "0")
	for _, id := range []string{"", "bad", "0123456789ABCDEf", "0123456789abcdef00", "../0123456789ab"} {
		if _, err := parseOptions([]string{"-resume", id}); err == nil {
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
