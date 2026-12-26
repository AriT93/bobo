package style

import (
	"strings"

	"github.com/AriT93/bobo/engine/css/property"
)

// logicalMap gives, for a logical longhand, its physical name in each
// writing mode. Sides are named block-start, block-end, inline-start and
// inline-end.
var logicalMap = map[property.ID]logical{}

type logical struct {
	prefix, suffix string
	part           string // "block-start", ..., "block", "inline" or a corner
}

func init() {
	add := func(name, prefix, part, suffix string) {
		logicalMap[property.Lookup(name).ID] = logical{prefix, suffix, part}
	}
	for _, side := range []string{"block-start", "block-end", "inline-start", "inline-end"} {
		add("margin-"+side, "margin-", side, "")
		add("padding-"+side, "padding-", side, "")
		add("inset-"+side, "", side, "")
		for _, k := range []string{"width", "style", "color"} {
			add("border-"+side+"-"+k, "border-", side, "-"+k)
		}
	}
	for _, p := range []string{"", "min-", "max-"} {
		for _, axis := range []string{"block", "inline"} {
			add(p+axis+"-size", p, axis, "")
		}
	}
	for _, axis := range []string{"block", "inline"} {
		add("overflow-"+axis, "overflow-", axis, "")
	}
	for _, corner := range []string{"start-start", "start-end", "end-start", "end-end"} {
		add("border-"+corner+"-radius", "border-", corner, "-radius")
	}
}

// sides returns the physical sides for block-start, block-end, inline-start
// and inline-end.
func sides(writingMode, direction string) (bs, be, is, ie string) {
	switch writingMode {
	case "vertical-rl", "sideways-rl":
		bs, be, is, ie = "right", "left", "top", "bottom"
	case "vertical-lr":
		bs, be, is, ie = "left", "right", "top", "bottom"
	case "sideways-lr":
		bs, be, is, ie = "left", "right", "bottom", "top"
	default:
		bs, be, is, ie = "top", "bottom", "left", "right"
	}
	if direction == "rtl" {
		is, ie = ie, is
	}
	return
}

func physicalID(id property.ID, writingMode, direction string) property.ID {
	l, ok := logicalMap[id]
	if !ok {
		return id
	}
	bs, be, is, ie := sides(writingMode, direction)
	vertical := strings.HasPrefix(writingMode, "vertical") || strings.HasPrefix(writingMode, "sideways")
	var mid string
	switch l.part {
	case "block-start":
		mid = bs
	case "block-end":
		mid = be
	case "inline-start":
		mid = is
	case "inline-end":
		mid = ie
	case "block", "inline":
		wide := (l.part == "inline") != vertical
		switch {
		case l.prefix == "overflow-" && wide:
			mid = "x"
		case l.prefix == "overflow-":
			mid = "y"
		case wide:
			mid = "width"
		default:
			mid = "height"
		}
	default:
		// A corner is a block side and an inline side.
		a, b, _ := strings.Cut(l.part, "-")
		x, y := bs, is
		if a == "end" {
			x = be
		}
		if b == "end" {
			y = ie
		}
		if x == "left" || x == "right" {
			x, y = y, x
		}
		mid = x + "-" + y
	}
	return property.Lookup(l.prefix + mid + l.suffix).ID
}

func (c *Computed) physical(id property.ID) property.ID {
	if _, ok := logicalMap[id]; !ok {
		return id
	}
	return physicalID(id, c.Value(writingModeID).Keyword(), c.Value(directionID).Keyword())
}
