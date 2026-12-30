package wpt

import (
	"bytes"
	"testing"
)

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

func TestEscapeFormBody(t *testing.T) {
	got := escapeFormBody([]byte{'a', '\\', 0, '\r', '\n', 0x7f, 0xc3, 0xa9})
	want := []byte("a\\\\\\x00\r\n\\x7f\\xc3\\xa9")
	if !bytes.Equal(got, want) {
		t.Fatalf("escapeFormBody() = %q, want %q", got, want)
	}
}

func TestFormsFrameOwnership(t *testing.T) {
	tests := []struct {
		name string
		file string
		src  string
		want bool
	}{
		{"urlencoded iframe submission goes to broker", "html/semantics/forms/form-submission-0/urlencoded2.window.js", "// META: script=enctypes-helper.js\nformSubmissionTemplate(\"application/x-www-form-urlencoded\")", true},
		{"multipart iframe submission goes to broker", "html/semantics/forms/form-submission-0/multipart-formdata.window.js", "// META: script=enctypes-helper.js\nformSubmissionTemplate(\"multipart/form-data\")", true},
		{"text plain iframe submission goes to broker", "html/semantics/forms/form-submission-0/text-plain.window.js", "// META: script=enctypes-helper.js\nformSubmissionTemplate(\"text/plain\")", true},
		{"targetted form helper goes to broker", "html/semantics/forms/form-submission-0/form-double-submit-requestsubmit.html", "<script src=\"./resources/targetted-form.js\"></script>", true},
		{"any iframe submission goes to broker", "html/semantics/forms/form-submission-0/form-submit-iframe-next.html", "<iframe name=target></iframe>", true},
		{"ordinary form page stays in pages", "html/semantics/forms/form-submission-0/action-encoding.html", "formSubmissionTemplate()", false},
		{"different helper stays in pages", "html/semantics/forms/form-submission-0/other.window.js", "// META: script=other.js\nformSubmissionTemplate()", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formsFileUsesFrames(tt.file, []byte(tt.src)); got != tt.want {
				t.Fatalf("formsFileUsesFrames(%q) = %t, want %t", tt.file, got, tt.want)
			}
		})
	}
}

func TestFileAPIFrameOwnership(t *testing.T) {
	for _, tc := range []struct {
		file string
		src  string
		want bool
	}{
		{"FileAPI/file/send-file-form.html", `formPostFileUploadTest({});`, true},
		{"FileAPI/file/send-file-form-utf-8.html", `formPostFileUploadTest({});`, true},
		{"FileAPI/file/send-file-form-controls.html", `formPostFileUploadTest({});`, true},
		{"FileAPI/file/send-file-formdata.any.js", `formPostFileUploadTest({});`, false},
		{"FileAPI/file/send-file-form-other.html", `unrelated();`, false},
	} {
		if got := fileAPIFileUsesFrames(tc.file, []byte(tc.src)); got != tc.want {
			t.Errorf("fileAPIFileUsesFrames(%q) = %t, want %t", tc.file, got, tc.want)
		}
	}
}

func TestCustomElementsFrameOwnership(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
		want bool
	}{
		{"targeted form helper uses an iframe", `<script src="/html/semantics/forms/form-submission-0/resources/targetted-form.js"></script>`, true},
		{"direct iframe", `const frame = document.createElement("iframe")`, true},
		{"shared iframe helper", `test_with_window(() => {})`, true},
		{"direct window helper", `create_window_in_test(t)`, true},
		{"ordinary custom element", `customElements.define("x-test", class {})`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := customElementsFileUsesFrames([]byte(tc.src)); got != tc.want {
				t.Fatalf("customElementsFileUsesFrames() = %t, want %t", got, tc.want)
			}
		})
	}
}
