package wpt

import (
	"reflect"
	"testing"
)

func TestLiteral(t *testing.T) {
	l := literal{src: `[ // a comment
		{ name: 'a\x41\u0042\u{1D11E}\uD800', "bytes": [0x80, 10, null, r], }, /* another */
		"\ud83d\udca9\n",
	]`, vars: map[string]any{"r": 7}}
	got, err := l.value()
	want := []any{
		map[string]any{"name": "aAB\U0001d11e\ufffd", "bytes": []any{128, 10, nil, 7}},
		"\U0001f4a9\n",
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v, %v", got, err)
	}
	for _, bad := range []string{"", "[1", "{a 1}", "'open", `'\u{'`, "Math.floor(1)"} {
		l := literal{src: bad}
		if v, err := l.value(); err == nil {
			t.Errorf("%q: got %v, want an error", bad, v)
		}
	}
}
