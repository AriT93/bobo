# SVG shapes and paint

`Shapes(root, viewport, limits)` walks SVG `svg`, `g`, `a`, `switch`, and basic shape elements in DOM order. It returns paths, transforms, fill rules, and resolved fill and stroke styles. `Draw(ctx, surface, shapes, transform)` fills then strokes each visible shape. A line has no fill. A polyline fills as a closed shape while its stroke stays open. Linear and radial gradients support object bounding box and user space units, gradient transforms, pad/reflect/repeat spreading, stop opacity, and bounded local `href` chains. Gradient stops interpolate straight-alpha sRGB in `engine/paint`.

`Viewport` supplies the outer viewport in CSS pixels. `Limits` bounds path points, element nesting, and returned shapes; zero fields use defaults. `ParseTransform` accepts SVG matrix, translate, scale, rotate, skewX, and skewY functions. `Mul(a,b)` applies `b` then `a`.

Paint and stroke values come from presentation attributes and inline `style`; valid inline values win. Fill, stroke, color, opacity of each paint, fill rule, visibility, and stroke geometry inherit. `currentColor` resolves against the inherited `color`. Colors use the CSS color parser. A `url(#x)` paint uses its fallback color, or none when there is no fallback, until paint servers arrive in step B3. Percent stroke widths use the normalized viewport diagonal. `vector-effect:non-scaling-stroke` creates its stroke in device space. `display:none` suppresses the subtree and `visibility:hidden` suppresses painting while remaining inheritable. Group `opacity` and `paint-order` are not implemented.

Malformed path data and point lists retain their successfully parsed prefix. Invalid transforms, geometry attributes, and paint values are ignored. Only complexity limit errors stop a picture. SVG arcs and ellipses are cubic Beziers. Nested SVG viewports and viewBox mappings are included.

`use` expands local `href` references, including `symbol` viewBox and width/height mappings. Nested expansions, active reference cycles, total visited elements, geometry points, and output shapes are bounded by `Limits`.

`clipPath` supports user space and object bounding box units, `clip-rule`, unions of child shapes, and nested clip references. Each clip is applied through the paint surface clip stack and consumes its configured mask and work budgets.

Definitions such as `defs`, `symbol`, `clipPath`, `mask`, `marker`, and `pattern` are skipped. `switch` selects the first element child without a nonempty `requiredExtensions` or `systemLanguage` attribute; this does not evaluate language tags or extension support.
