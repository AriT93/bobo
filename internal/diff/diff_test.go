package diff

import "testing"

func TestParseUnified(t *testing.T) {
	got, err := Parse([]byte("diff --git a/a.go b/a.go\nindex 1..2 100644\n--- a/a.go\n+++ b/a.go\n@@ -1,2 +1,2 @@ func f\n old\n-removed\n+added\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Files) != 1 || got.Files[0].Added != 1 || got.Files[0].Deleted != 1 || got.Files[0].Hunks[0].Section != "func f" {
		t.Fatalf("unexpected parse: %#v", got)
	}
}

func TestGenerated(t *testing.T) {
	if !isGenerated("package-lock.json") || !isGenerated("x.pb.go") || isGenerated("main.go") {
		t.Fatal("generated detection")
	}
}
