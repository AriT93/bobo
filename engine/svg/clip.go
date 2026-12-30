package svg

import (
	"strings"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/paint"
)

func resolveClipPath(id string, defs map[string]*dom.Node, target *paint.Path, viewport Viewport, maxDepth, maxPoints int) (*ClipPath, error) {
	active := make(map[string]bool)
	var resolve func(string, int) (*ClipPath, error)
	resolve = func(id string, depth int) (*ClipPath, error) {
		if depth > maxDepth || active[id] {
			return nil, ErrLimit
		}
		node := defs[id]
		if node == nil || node.LocalName() != "clipPath" {
			return nil, nil
		}
		active[id] = true
		defer delete(active, id)
		result := &ClipPath{}
		base := paint.Identity
		childViewport := viewport
		if attribute(node, "clipPathUnits") == "objectBoundingBox" && target != nil {
			childViewport = Viewport{1, 1}
			b := pathBounds(target)
			base = paint.Affine{A: b[2] - b[0], D: b[3] - b[1], E: b[0], F: b[1]}
		}
		if text := attribute(node, "transform"); text != "" {
			if tr, err := ParseTransform(text); err == nil {
				base = Mul(base, tr)
			}
		}
		if nested := gradientRef(attribute(node, "clip-path")); nested != "" {
			c, err := resolve(nested, depth+1)
			if err != nil {
				return nil, err
			}
			if c != nil {
				result.Nested = append(result.Nested, *c)
			}
		}
		count := 0
		var collect func(*dom.Node, paint.Affine, int) error
		collect = func(parent *dom.Node, tr paint.Affine, d int) error {
			if d > maxDepth {
				return ErrLimit
			}
			for child := parent.FirstChild; child != nil; child = child.NextSibling {
				if child.Type != dom.ElementNode {
					continue
				}
				local := tr
				if text := attribute(child, "transform"); text != "" {
					if t, err := ParseTransform(text); err == nil {
						local = Mul(local, t)
					}
				}
				if nested := gradientRef(attribute(child, "clip-path")); nested != "" {
					c, err := resolve(nested, depth+1)
					if err != nil {
						return err
					}
					if c != nil {
						result.Nested = append(result.Nested, *c)
					}
				}
				name := child.LocalName()
				if name == "g" || name == "a" {
					if err := collect(child, local, d+1); err != nil {
						return err
					}
					continue
				}
				if name != "rect" && name != "circle" && name != "ellipse" && name != "line" && name != "polyline" && name != "polygon" && name != "path" {
					continue
				}
				path, err := geometry(child, childViewport, maxPoints-count)
				if err != nil {
					return ErrLimit
				}
				if path == nil {
					continue
				}
				count += path.PointCount()
				if count > maxPoints {
					return ErrLimit
				}
				rule := paint.NonZero
				clipRule := attribute(child, "clip-rule")
				if styled := cssDecl(attribute(child, "style"), "clip-rule", ""); styled != "" {
					clipRule = styled
				}
				if strings.TrimSpace(clipRule) == "evenodd" {
					rule = paint.EvenOdd
				}
				result.Shapes = append(result.Shapes, ClipShape{Path: path, Transform: local, Rule: rule})
			}
			return nil
		}
		if err := collect(node, base, 0); err != nil {
			return nil, err
		}
		return result, nil
	}
	return resolve(id, 0)
}

func mergeClipShapes(shapes []ClipShape, maxPoints int) (*paint.Path, error) {
	out := paint.NewPath(maxPoints)
	for _, shape := range shapes {
		transformed, err := transformPath(shape.Path, shape.Transform)
		if err != nil {
			return nil, err
		}
		for _, c := range transformed.Commands() {
			var err error
			switch c.Verb {
			case paint.PathMove:
				err = out.MoveTo(c.Points[0], c.Points[1])
			case paint.PathLine:
				err = out.LineTo(c.Points[0], c.Points[1])
			case paint.PathQuad:
				err = out.QuadTo(c.Points[0], c.Points[1], c.Points[2], c.Points[3])
			case paint.PathCubic:
				err = out.CubicTo(c.Points[0], c.Points[1], c.Points[2], c.Points[3], c.Points[4], c.Points[5])
			case paint.PathClose:
				err = out.Close()
			}
			if err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}
