package ui

import (
	"errors"
	"reflect"
	"testing"
)

func TestExternalOpener(t *testing.T) {
	t.Setenv("BOBO_OPENER", "")
	t.Setenv("TERM_PROGRAM", "rex")
	t.Run("Rex opener", func(t *testing.T) {
		got := externalOpener("", "fallback", func(name string) (string, error) {
			if name != "rex-open" {
				t.Fatalf("looked up %q", name)
			}
			return "/bin/rex-open", nil
		})
		if !reflect.DeepEqual(got, []string{"/bin/rex-open"}) {
			t.Fatalf("opener = %q", got)
		}
	})
	t.Run("Rex opener unavailable", func(t *testing.T) {
		got := externalOpener("", "fallback", func(string) (string, error) { return "", errors.New("missing") })
		if !reflect.DeepEqual(got, []string{"fallback"}) {
			t.Fatalf("opener = %q", got)
		}
	})
	t.Run("explicit opener wins", func(t *testing.T) {
		got := externalOpener("browser --new-tab", "fallback", func(string) (string, error) {
			t.Fatal("looked up rex-open with explicit opener")
			return "", nil
		})
		if !reflect.DeepEqual(got, []string{"browser", "--new-tab"}) {
			t.Fatalf("opener = %q", got)
		}
	})
	t.Run("non Rex has no implicit opener", func(t *testing.T) {
		t.Setenv("TERM_PROGRAM", "")
		got := externalOpener("", "", func(string) (string, error) {
			t.Fatal("looked up rex-open outside Rex")
			return "", nil
		})
		if len(got) != 0 {
			t.Fatalf("opener = %q", got)
		}
	})
}
