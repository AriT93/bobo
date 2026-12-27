package wpt

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/html"
)

// The scripted tree fixtures exercise host mutations. Interpret only their
// simple DOM operations and string literals at the parser's insertion point.
var (
	setID   = regexp.MustCompile(`^document\.getElementById\("([^"]*)"\)\.id = "([^"]*)"$`)
	setAttr = regexp.MustCompile(`^document\.getElementsByTagName\("([^"]*)"\)\[([0-9]+)\]\.setAttribute\("([^"]*)", "([^"]*)"\);$`)
)

func fixtureScript(p *html.Parser) error {
	source := p.Script().TextContent()
	doc := p.Document()
	if m := setID.FindStringSubmatch(source); m != nil {
		if n := doc.GetElementById(m[1]); n != nil {
			return n.SetAttribute("id", m[2])
		}
	} else if m := setAttr.FindStringSubmatch(source); m != nil {
		index, err := strconv.Atoi(m[2])
		if err != nil {
			return err
		}
		if n := doc.GetElementsByTagName(m[1]).Item(index); n != nil {
			return n.SetAttribute(m[3], m[4])
		}
	} else if source == "var t=document.querySelector('table');document.documentElement.remove();document.appendChild(t)" {
		table := doc.GetElementsByTagName("table").Item(0)
		if table != nil {
			doc.FirstElement().(*dom.Node).Remove()
			return doc.AppendChild(table)
		}
	} else if strings.HasPrefix(source, "document.write(") && strings.HasSuffix(source, ")") {
		args := literal{src: strings.TrimSuffix(strings.TrimPrefix(source, "document.write("), ")")}
		for {
			value, err := args.str()
			if err != nil {
				return err
			}
			if err := p.Write([]byte(value)); err != nil {
				return err
			}
			if !args.next('+') {
				break
			}
			args.skip()
		}
		if args.i != len(args.src) {
			return args.fail()
		}
		return nil
	}
	return fmt.Errorf("unsupported fixture script %q", source)
}
