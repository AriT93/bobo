# SVG geometry

`Shapes(root, viewport, limits)` walks SVG `svg`, `g`, and basic shape elements
in DOM order. It returns one `paint.Path`, affine transform, and fill rule per
shape. Geometry attributes are read; CSS and presentation style are not.

`Viewport` supplies the outer viewport in CSS pixels. `Limits` bounds total
estimated path points, element nesting, and returned shapes; zero fields use
defaults. `ParseTransform` accepts SVG matrix, translate, scale, rotate, skewX,
and skewY functions. `Mul(a,b)` applies `b` then `a`.

Malformed path data retains the successfully parsed prefix. Invalid transforms
and complexity errors are returned. SVG arcs and ellipses are cubic Beziers.
Nested SVG viewports and viewBox mappings are included.

## Next step (B2)

Use each shape's fill rule and transform when painting. Add fill and stroke
style resolution, stroke widths, line caps and joins, dash arrays, and paint
server handling. Keep style inheritance outside this geometry package.
