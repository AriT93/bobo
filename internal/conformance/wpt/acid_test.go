package wpt

import (
	"fmt"
	"strings"
	"testing"
)

func TestAcidReport(t *testing.T) {
	var results []string
	for i := range 100 {
		results = append(results, fmt.Sprintf(`[%d,"pass",""]`, i))
	}
	results[69] = `[69,"fail","missing load"]`
	raw := "[" + strings.Join(results, ",") + "]"
	r, err := acidReport(raw)
	if err != nil || len(r.Cases) != 100 || r.Passed() != 99 || r.Cases[69].Detail != "missing load" {
		t.Fatalf("bad Acid3 report: %d/%d, %v", r.Passed(), len(r.Cases), err)
	}
	for _, bad := range []string{"[]", strings.Replace(raw, "[69,", "[68,", 1), strings.Replace(raw, "fail", "retry", 1)} {
		if _, err := acidReport(bad); err == nil {
			t.Error("accepted incomplete or invalid report")
		}
	}
}
