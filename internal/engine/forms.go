package engine

import "errors"

// Field describes a control on the live page. Password values are never read.
type Field struct {
	MaxLength       int      `json:"maxLength,omitempty"`
	Multiple        bool     `json:"multiple,omitempty"`
	Accept          string   `json:"accept,omitempty"`
	WebkitDirectory bool     `json:"webkitdirectory,omitempty"`
	Frame           uint64   `json:"frame,omitempty"`
	Form            int      `json:"form"`            // index of the owning <form>, -1 when outside any form
	Selector        string   `json:"selector"`        // stable CSS selector, valid until the document is replaced
	Type            string   `json:"type"`            // input type, lower case ("text", "password", ...)
	Name            string   `json:"name"`            // name attribute
	ID              string   `json:"id"`              // id attribute
	Label           string   `json:"label"`           // associated label, aria-label or placeholder
	Autocomplete    string   `json:"autocomplete"`    // autocomplete attribute, e.g. "username", "one-time-code"
	Value           string   `json:"value,omitempty"` // Never populated for passwords.
	Options         []Option `json:"options,omitempty"`
	Disabled        bool     `json:"disabled"`
	Visible         bool     `json:"visible"` // rendered with a non-empty box
	Checked         bool     `json:"checked"` // checkbox or radio state
	// Origin and Doc identify the document the scan ran in: its
	// location.origin and a random per-document token. FillField only
	// writes into a document that still has both, so a navigation after
	// the scan cannot redirect a secret into a different page.
	Origin string `json:"origin"`
	Doc    string `json:"doc"`
}

type Option struct {
	Label    string `json:"label"`
	Value    string `json:"value"`
	Disabled bool   `json:"disabled"`
	Selected bool   `json:"selected"`
}

// IsPassword reports whether the field is a password input.
func (f Field) IsPassword() bool { return f.Type == "password" }

// ErrFillAborted is returned when the page changed after the field scan.
// Nothing was written.
var ErrFillAborted = errors.New("page changed since the form was scanned; nothing was filled")
