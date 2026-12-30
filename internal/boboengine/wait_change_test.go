package boboengine

import (
	"strings"
	"testing"
)

func TestWaitChangeStateTransfersRouteAndHash(t *testing.T) {
	if strings.Contains(waitChangeState, "JSON.stringify([location.href") {
		t.Fatal("wait state transfers the complete text")
	}
	for _, want := range []string{"location.href", "performance.timeOrigin", "return t.length + \":\" + h"} {
		if !strings.Contains(waitChangeState, want) {
			t.Errorf("wait state lacks %q", want)
		}
	}
}
