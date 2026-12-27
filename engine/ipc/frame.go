package ipc

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"
)

// kind is the first byte of a frame. An id (4 bytes) and the length of the
// payload (4 bytes) follow, both big endian.
type kind uint8

const (
	kindHello   kind = iota + 1 // JSON, the first frame and only that
	kindRequest                 // JSON
	kindReply                   // JSON
	kindEvent                   // JSON, id 0
	kindCancel                  // empty: the caller gave up
	kindData                    // bytes of a body
	kindEnd                     // of a body: empty, or a JSON Error
	kindCredit                  // 4 bytes: more bytes of a body may come
	kindReset                   // empty: the reader of a body gave up
)

const (
	headerSize = 9
	maxHello   = 4 << 10
	maxData    = 32 << 10
	maxDepth   = 32
	window     = 128 << 10 // bytes of a body on their way

	// MaxMessage bounds the JSON of a request, a reply or an event.
	MaxMessage = 256 << 10
	// MaxRequests bounds the requests of one side whose reply and bodies have
	// not ended.
	MaxRequests = 128
)

// Violation means that the peer broke the protocol. The connection ends. A
// handler returns one for parameters that no honest peer sends.
type Violation string

func (v Violation) Error() string { return "protocol violation: " + string(v) }

// Violationf makes a Violation.
func Violationf(format string, args ...any) error { return Violation(fmt.Sprintf(format, args...)) }

type frame struct {
	kind    kind
	id      uint32
	payload []byte
}

// check bounds the length before anything is allocated for it.
func (k kind) check(n uint32) error {
	lo, hi := uint32(0), uint32(0)
	switch k {
	case kindHello:
		lo, hi = 2, maxHello
	case kindRequest, kindReply, kindEvent:
		lo, hi = 2, MaxMessage
	case kindData:
		lo, hi = 1, maxData
	case kindEnd:
		hi = 8 << 10
	case kindCredit:
		lo, hi = 4, 4
	case kindCancel, kindReset:
	default:
		return Violationf("frame of kind %d", k)
	}
	if n < lo || n > hi {
		return Violationf("frame of kind %d with %d bytes", k, n)
	}
	return nil
}

// readFrame returns io.EOF only between frames.
func readFrame(r io.Reader) (frame, error) {
	var h [headerSize]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return frame{}, err
	}
	f := frame{kind: kind(h[0]), id: binary.BigEndian.Uint32(h[1:])}
	n := binary.BigEndian.Uint32(h[5:])
	if err := f.kind.check(n); err != nil {
		return frame{}, err
	}
	f.payload = make([]byte, n)
	if _, err := io.ReadFull(r, f.payload); err != nil {
		if errors.Is(err, io.EOF) {
			err = io.ErrUnexpectedEOF
		}
		return frame{}, err
	}
	return f, nil
}

func appendFrame(b []byte, k kind, id uint32, payload []byte) []byte {
	b = append(b, byte(k))
	b = binary.BigEndian.AppendUint32(b, id)
	b = binary.BigEndian.AppendUint32(b, uint32(len(payload)))
	return append(b, payload...)
}

// Decode reads one JSON value strictly: valid UTF-8, bounded depth, no unknown
// fields and nothing after it.
func Decode(data []byte, v any) error {
	if !utf8.Valid(data) {
		return Violation("message is not UTF-8")
	}
	depth, text := 0, false
	for i := 0; i < len(data); i++ {
		switch c := data[i]; {
		case text && c == '\\':
			i++
		case c == '"':
			text = !text
		case text:
		case c == '{' || c == '[':
			if depth++; depth > maxDepth {
				return Violation("message is nested too deeply")
			}
		case c == '}' || c == ']':
			depth--
		}
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return Violationf("bad message: %v", err)
	}
	if _, err := d.Token(); err != io.EOF {
		return Violation("data after a message")
	}
	return nil
}
