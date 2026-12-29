package wpt

import "testing"

func TestDOMFrameOwnership(t *testing.T) {
	tests := []struct {
		name string
		file string
		src  string
		want bool
	}{
		{"cross realm DOM goes to broker", "dom/nodes/owner-document.html", "const frame = document.createElement('iframe');", true},
		{"ordinary DOM stays in pages", "dom/nodes/node.html", "test(() => assert_true(true));", false},
		{"unsupported Python helper stays out of frame ownership", "dom/nodes/remote.html", "// helper.py\niframe.contentWindow", false},
		{"non DOM suite stays in its current owner", "webmessaging/message.html", "iframe.contentWindow", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := domFileUsesFrames(tt.file, []byte(tt.src)); got != tt.want {
				t.Fatalf("domFileUsesFrames(%q) = %t, want %t", tt.file, got, tt.want)
			}
		})
	}
}
