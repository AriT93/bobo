package ipc

import (
	"context"
	"io"
	"strconv"
	"strings"
)

// This file has the messages about frames and popups. README.md in
// engine/broker says what they are for.

// From a content process.
const (
	FrameNew      = "frame.new"      // FrameParams, FrameMade
	FrameSet      = "frame.set"      // FrameParams
	FrameRemove   = "frame.remove"   // FrameID
	FrameNavigate = "frame.navigate" // FrameNavigation with text as body
	FrameInfo     = "frame.info"     // FrameID, FrameState
	FrameFind     = "frame.find"     // FrameName, FrameID
	FrameMessage  = "frame.message"  // MessageParams with the data as body
	FrameLoaded   = "frame.loaded"   // nothing
	FrameOpen     = "frame.open"     // FrameOpenParams, FrameMade
	FrameClose    = "frame.close"    // FrameID
)

// To a content process.
const (
	FrameCommit   = "frame.commit"   // event: FrameDocument. Load follows
	FrameUnload   = "frame.unload"   // event: DocumentID
	FrameDone     = "frame.done"     // event: FrameID
	FrameFragment = "frame.fragment" // event: Fragment
	FrameDeliver  = "frame.deliver"  // Delivery with the data as body
)

// In both directions.
const (
	PortMessage = "port.message" // PortParams with the data as body
	PortClose   = "port.close"   // PortParams
)

// The bounds of frames.
const (
	MaxPostMessage = 4 << 20
	MaxFrameText   = 16 << 20 // of a srcdoc or blob document
	MaxFrameName   = 1 << 10
	MaxPorts       = 32 // of one message
)

// CodeFrame says that there is no frame or no right to do that.
const CodeFrame = "frame"

// Of makes the name of a method for a document of a content process. The first
// document has the number 1 and the bare name.
func Of(method string, document uint32) string {
	if document <= 1 {
		return method
	}
	return method + "@" + strconv.FormatUint(uint64(document), 10)
}

// Split undoes Of.
func Split(method string) (string, uint32, error) {
	name, number, ok := strings.Cut(method, "@")
	if !ok {
		return method, 1, nil
	}
	n, err := strconv.ParseUint(number, 10, 32)
	if err != nil || n < 2 || strconv.FormatUint(n, 10) != number {
		return "", 0, Violation("document number")
	}
	return name, uint32(n), nil
}

// FrameParams is what an element says about its frame.
type FrameParams struct {
	Frame   uint64  `json:"frame,omitempty"` // of FrameSet
	Name    *string `json:"name,omitempty"`
	Sandbox *uint16 `json:"sandbox,omitempty"` // csp.Sandbox
}

// FrameMade has the numbers of a new frame and of its empty document. The
// document is 0 if this process may not have it.
type FrameMade struct {
	Frame    uint64 `json:"frame,omitempty"`
	Document uint32 `json:"document,omitempty"`
}

type FrameID struct {
	Frame uint64 `json:"frame"`
}

type DocumentID struct {
	Document uint32 `json:"document"`
}

type FrameName struct {
	Name string `json:"name"`
}

// FrameNavigation is the wish to load something in a frame. The policies come
// from meta elements of the document that asks, and can only forbid more.
type FrameNavigation struct {
	Frame uint64 `json:"frame"`
	Navigation
	// Text is "srcdoc" or "blob" if the document is in the body.
	Text           string   `json:"text,omitempty"`
	Type           string   `json:"type,omitempty"` // of a blob
	Base           string   `json:"base,omitempty"`
	Policies       []string `json:"policies,omitempty"`
	ReferrerPolicy string   `json:"referrer_policy,omitempty"`
}

// FrameState describes a frame of the group.
type FrameState struct {
	Closed   bool     `json:"closed,omitempty"`
	Parent   uint64   `json:"parent,omitempty"`
	Top      uint64   `json:"top,omitempty"`
	Opener   uint64   `json:"opener,omitempty"`
	Children []uint64 `json:"children,omitempty"`
}

// MessageParams is a message for the document in a frame.
type MessageParams struct {
	Frame  uint64   `json:"frame"`
	Target string   `json:"target"` // an origin or "*"
	Ports  []uint32 `json:"ports,omitempty"`
}

// Delivery is a message from the document in Frame, which is of Origin.
type Delivery struct {
	Frame  uint64   `json:"frame"`
	Origin string   `json:"origin"`
	Ports  []uint32 `json:"ports,omitempty"`
}

// PortParams names the end of a channel in the process that sends or gets the
// message. A content process gives new ends even numbers.
type PortParams struct {
	Port  uint32   `json:"port"`
	Ports []uint32 `json:"ports,omitempty"`
}

// FrameOpenParams is window.open.
type FrameOpenParams struct {
	URL        string `json:"url"`
	Name       string `json:"name,omitempty"`
	NoOpener   bool   `json:"no_opener,omitempty"`
	NoReferrer bool   `json:"no_referrer,omitempty"`
	Base       string `json:"base,omitempty"`
}

// FrameDocument is a document that comes to a content process.
type FrameDocument struct {
	Document uint32 `json:"document"`
	Frame    uint64 `json:"frame"`
	Parent   uint64 `json:"parent,omitempty"`
	Top      uint64 `json:"top"`
	Opener   uint64 `json:"opener,omitempty"`
	Name     string `json:"name,omitempty"`
}

// Fragment is a navigation within a document.
type Fragment struct {
	Document uint32 `json:"document"`
	URL      string `json:"url"`
	Replace  bool   `json:"replace,omitempty"`
}

// DocumentConn is a connection as one document uses it: its calls and events
// name the document.
type DocumentConn struct {
	*Conn
	Document uint32
}

func (c DocumentConn) Call(ctx context.Context, method string, params any, body io.Reader, result any) (*Body, error) {
	return c.Conn.Call(ctx, Of(method, c.Document), params, body, result)
}

func (c DocumentConn) Emit(method string, params any) error {
	return c.Conn.Emit(Of(method, c.Document), params)
}
