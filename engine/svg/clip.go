package svg

import (
	"strings"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/paint"
)

func resolveClipPath(id string, defs map[string]*dom.Node, bbox [4]float64, viewport Viewport, ctm paint.Affine, maxDepth, maxPoints int, budget *int) (*ClipPath, error) {
	active := make(map[string]bool)
	var resolve func(string, int, [4]float64, paint.Affine) (*ClipPath, error)
	resolve = func(id string, depth int, box [4]float64, transform paint.Affine) (*ClipPath, error) {
		if depth > maxDepth {
			return nil, ErrLimit
		}
		if active[id] {
			return nil, nil
		}
		node := defs[id]
		if node == nil || node.LocalName() != "clipPath" {
			return nil, nil
		}
		active[id] = true
		defer delete(active, id)
		result := &ClipPath{Transform: transform}
		base := paint.Identity
		childViewport := viewport
		if attribute(node, "clipPathUnits") == "objectBoundingBox" {
			childViewport = Viewport{1, 1}
			base = paint.Affine{A: box[2] - box[0], D: box[3] - box[1], E: box[0], F: box[1]}
		}
		if text := attribute(node, "transform"); text != "" {
			if tr, err := ParseTransform(text); err == nil {
				base = Mul(base, tr)
			}
		}
		if nested := gradientRef(styleAttribute(node, "clip-path")); nested != "" {
			c, err := resolve(nested, depth+1, box, transform)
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
				*budget--
				if *budget < 0 {
					return ErrLimit
				}
				if child.Type != dom.ElementNode {
					continue
				}
				local := tr
				if text := attribute(child, "transform"); text != "" {
					if t, err := ParseTransform(text); err == nil {
						local = Mul(local, t)
					}
				}
				name := child.LocalName()
				geometryNode := child
				if name == "use" {
					ref := attribute(child, "href")
					if ref == "" {
						ref = attribute(child, "xlink:href")
					}
					if len(ref) < 2 || ref[0] != '#' {
						continue
					}
					target := defs[ref[1:]]
					if target == nil {
						continue
					}
					name = target.LocalName()
					if name == "g" || name == "a" || name == "use" {
						continue
					}
					x, _ := getLength(child, "x", childViewport.Width)
					y, _ := getLength(child, "y", childViewport.Height)
					local = Mul(local, paint.Affine{A: 1, D: 1, E: x, F: y})
					if text := attribute(target, "transform"); text != "" {
						if t, err := ParseTransform(text); err == nil {
							local = Mul(local, t)
						}
					}
					if name != "rect" && name != "circle" && name != "ellipse" && name != "line" && name != "polyline" && name != "polygon" && name != "path" {
						continue
					}
					geometryNode = target
				}
				if name != "rect" && name != "circle" && name != "ellipse" && name != "line" && name != "polyline" && name != "polygon" && name != "path" {
					continue
				}
				if name == "path" {
					// Refuse obviously over-budget path text before rebuilding the
					// same geometry for every referring shape.
					if d := attribute(geometryNode, "d"); len(d) > 64<<10 && len(d)/3 > *budget {
						return ErrLimit
					}
				}
				style := resolveStyle(geometryNode, defaultStyle(), childViewport)
				if style.displayNone || !style.visible {
					continue
				}
				path, err := geometry(geometryNode, childViewport, maxPoints-count)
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
				*budget -= path.PointCount()
				if *budget < 0 {
					return ErrLimit
				}
				rule := paint.NonZero
				clipRule := styleAttribute(geometryNode, "clip-rule")
				if clipRule == "" && child.LocalName() == "use" {
					clipRule = styleAttribute(child, "clip-rule")
				}
				for n := child.Parent; n != nil && clipRule == ""; n = n.Parent {
					clipRule = styleAttribute(n, "clip-rule")
					if n == node {
						break
					}
				}
				if strings.TrimSpace(clipRule) == "evenodd" {
					rule = paint.EvenOdd
				}
				shape := ClipShape{Path: path, Transform: local, Rule: rule}
				nestedText := styleAttribute(geometryNode, "clip-path")
				if child.LocalName() == "use" && styleAttribute(child, "clip-path") != "" {
					nestedText = styleAttribute(child, "clip-path")
				}
				if nested := gradientRef(nestedText); nested != "" {
					c, err := resolve(nested, depth+1, pathBounds(path), Mul(transform, local))
					if err != nil {
						return err
					}
					if c != nil {
						shape.Nested = append(shape.Nested, *c)
					}
				}
				result.Shapes = append(result.Shapes, shape)
			}
			return nil
		}
		if err := collect(node, base, 0); err != nil {
			return nil, err
		}
		return result, nil
	}
	return resolve(id, 0, bbox, ctm)
}

func styleAttribute(node *dom.Node, name string) string {
	if v := cssDecl(attribute(node, "style"), name, ""); v != "" {
		return v
	}
	return attribute(node, name)
}
