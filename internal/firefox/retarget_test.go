package firefox

import (
	"errors"
	"fmt"
	"testing"

	"github.com/AriT93/bobo/internal/bidi"
)

func TestRetargeted(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want bool
	}{
		{&bidi.Error{Code: "unknown error", Message: "Error: NS_BINDING_RETARGETED"}, true},
		{fmt.Errorf("navigate: %w", &bidi.Error{Message: "NS_BINDING_RETARGETED"}), true},
		{&bidi.Error{Code: "unknown error", Message: "Error: NS_ERROR_UNKNOWN_HOST"}, false},
		{errors.New("NS_BINDING_RETARGETED"), false},
		{nil, false},
	} {
		if got := retargeted(tc.err); got != tc.want {
			t.Errorf("%v: %v, want %v", tc.err, got, tc.want)
		}
	}
}
