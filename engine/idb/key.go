// Package idb implements the data and transaction rules of IndexedDB.
package idb

import (
	"cmp"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
)

const (
	Number = 1 + iota
	Date
	String
	Binary
	Array
)

// Text is a decimal number or date, or lowercase hex of UTF-16 code units
// or bytes. Hex preserves lone surrogates and IndexedDB's string ordering.
type Key struct {
	Kind  int
	Text  string `json:",omitempty"`
	Items []Key  `json:",omitempty"`
}

const MaxKey = 64 << 10

func (k *Key) validate(depth int, budget *int) bool {
	*budget -= len(k.Text) + 16
	if depth > 12 || *budget < 0 {
		return false
	}
	if k.Kind == Array {
		if k.Text != "" || len(k.Items) > 1024 {
			return false
		}
		for i := range k.Items {
			if !k.Items[i].validate(depth+1, budget) {
				return false
			}
		}
		return true
	}
	if len(k.Items) > 0 {
		return false
	}
	switch k.Kind {
	case Number, Date:
		n, err := strconv.ParseFloat(k.Text, 64)
		if err != nil || math.IsNaN(n) || k.Kind == Date && (math.Abs(n) > 8640000000000000 || math.Trunc(n) != n) {
			return false
		}
		if n == 0 {
			n = 0
		}
		k.Text = strconv.FormatFloat(n, 'g', -1, 64)
	case String, Binary:
		if len(k.Text)%2 != 0 || k.Kind == String && len(k.Text)%4 != 0 || strings.Trim(k.Text, "0123456789abcdef") != "" {
			return false
		}
	default:
		return false
	}
	return true
}

func (k *Key) Valid() bool    { budget := MaxKey; return k.validate(0, &budget) }
func (k Key) id() string      { b, _ := json.Marshal(k); return string(b) }
func (k Key) number() float64 { n, _ := strconv.ParseFloat(k.Text, 64); return n }

func Compare(a, b Key) int {
	if a.Kind != b.Kind {
		return cmp.Compare(a.Kind, b.Kind)
	}
	switch a.Kind {
	case Number, Date:
		return cmp.Compare(a.number(), b.number())
	case Array:
		return slices.CompareFunc(a.Items, b.Items, Compare)
	default:
		return strings.Compare(a.Text, b.Text)
	}
}

type Range struct {
	Lower, Upper         *Key
	LowerOpen, UpperOpen bool
}

func (r Range) valid() bool {
	if r.Lower != nil && !r.Lower.Valid() || r.Upper != nil && !r.Upper.Valid() {
		return false
	}
	if r.Lower == nil || r.Upper == nil {
		return true
	}
	n := Compare(*r.Lower, *r.Upper)
	return n < 0 || n == 0 && !r.LowerOpen && !r.UpperOpen
}
func (r Range) Contains(k Key) bool {
	if r.Lower != nil {
		n := Compare(k, *r.Lower)
		if n < 0 || n == 0 && r.LowerOpen {
			return false
		}
	}
	if r.Upper != nil {
		n := Compare(k, *r.Upper)
		if n > 0 || n == 0 && r.UpperOpen {
			return false
		}
	}
	return true
}
