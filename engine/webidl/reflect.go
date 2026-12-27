package webidl

import (
	"fmt"
	"strings"
)

// This file writes attributes that need no Go method of their own: those that
// reflect a content attribute and event handlers.

var reflects = map[string]string{
	"DOMString": "String", "USVString": "String", "boolean": "Bool", "long": "Long", "unsigned long": "ULong",
	"double": "Double", "DOMTokenList": "Tokens",
}

// reflection is the bind.Reflected of an attribute.
func (g *gen) reflection(x *Member) (string, error) {
	kind, name := reflects[x.Type.Name], strings.ToLower(x.Name)
	if kind == "" {
		return "", x.Pos.errorf("an attribute of this type cannot reflect")
	}
	s := ""
	for _, e := range x.Ext {
		if !strings.HasPrefix(e.Name, "Reflect") && !strings.HasPrefix(e.Name, "Enum") {
			continue
		}
		switch e.Name {
		case "Reflect", "ReflectURL", "ReflectSetter":
			if len(e.Values) == 1 {
				name = e.Values[0]
			}
			if e.Name == "ReflectURL" {
				kind = "URL"
			}
		case "ReflectNonNegative", "ReflectPositive", "ReflectPositiveWithFallback":
			s += ", Limit: bind." + strings.TrimPrefix(e.Name, "Reflect")
		case "ReflectDefault":
			s += ", Default: " + e.Values[0]
		case "ReflectRange":
			if len(e.Values) != 2 {
				return "", x.Pos.errorf("[ReflectRange] needs two numbers")
			}
			s += ", Min: " + e.Values[0] + ", Max: " + e.Values[1]
		case "ReflectEnum":
			kind = "Enum"
			s += fmt.Sprintf(", Values: %#v", e.Values)
		case "EnumMissing":
			s += fmt.Sprintf(", Missing: %q", e.Values[0])
		case "EnumInvalid":
			s += fmt.Sprintf(", Invalid: %q", e.Values[0])
		}
	}
	if has(x.Type.Ext, "LegacyNullToEmptyString") {
		s += ", NullToEmpty: true"
	}
	if x.Type.Nullable {
		s += ", Nullable: true"
	}
	return fmt.Sprintf("bind.Reflected{Attr: %q, Kind: bind.Reflect%s%s}", name, kind, s), nil
}

// reflected is the member for such an attribute, or "".
func (g *gen) reflected(d *Definition, x *Member) (string, error) {
	class := classVar(d.Name)
	if has(x.Ext, "EventHandler") {
		if g.kind(x.Type) != "callback" || !x.Type.Nullable || !strings.HasPrefix(x.Name, "on") {
			return "", x.Pos.errorf("[EventHandler] needs a nullable callback and a name with on")
		}
		return fmt.Sprintf("bind.EventHandler(%s, %q, %s)", class, x.Name, g.flags(x)), nil
	}
	if !has(x.Ext, "Reflect") && !has(x.Ext, "ReflectURL") && !has(x.Ext, "ReflectEnum") {
		return "", nil
	}
	r, err := g.reflection(x)
	if err != nil {
		return "", err
	}
	if x.Type.Name == "DOMTokenList" {
		return fmt.Sprintf("bind.ReflectTokenList(%s, Classes, %q, %s)", class, x.Name, r), nil
	}
	return fmt.Sprintf("bind.Reflect(%s, %q, %s, %s)", class, x.Name, g.flags(x), r), nil
}

// factory writes the class of a legacy factory function.
func (g *gen) factory(d *Definition, e *Ext, static staticFunc) error {
	name := e.Values[0]
	op := &Member{Pos: d.Pos, Kind: "constructor", Name: name, Args: e.Args}
	m, err := static(d.Pos, goName(name), "("+g.params(e.Args, "")+") ("+goName(d.Name)+", error)")
	if err != nil {
		return err
	}
	body, need, err := g.operation(d, name+"()", []*Member{op}, []string{m})
	if err != nil {
		return err
	}
	g.factories = append(g.factories, name)
	fmt.Fprintf(&g.classes, "\n%s.Factory = %s\n%s.Exposed = %#v\n%s.Length = %d\n%s.New = bind.Constructor(%q, %d, 0, func(c *bind.Ctx, self api.%sStatics) (idl.Object, error) {\n%s})\n",
		classVar(name), classVar(d.Name), classVar(name), exposed(d.Ext), classVar(name), need, classVar(name), d.Name, need, goName(d.Name), body)
	return nil
}
