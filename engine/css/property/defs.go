package property

// Named parts of the value grammars.

var definitions = map[string]string{
	"position":             `[ left | center | right ] && [ top | center | bottom ] | [ left | center | right | <length-percentage> ] [ top | center | bottom | <length-percentage> ]? | [ top | bottom ] | [ [ left | right ] <length-percentage> ] && [ [ top | bottom ] <length-percentage> ]`,
	"bg-position":          `<position> | [ center | [ left | right ] <length-percentage>? ] && [ center | [ top | bottom ] <length-percentage>? ]`,
	"image":                `<url> | <gradient> | image-set( <image-set-option># ) | -webkit-image-set( <image-set-option># ) | cross-fade( [ <percentage>? && [ <image> | <color> ] ]# )`,
	"image-set-option":     `[ <image> | <string> ] [ <resolution> || type( <string> ) ]?`,
	"gradient":             `linear-gradient( <linear-args> ) | repeating-linear-gradient( <linear-args> ) | -webkit-linear-gradient( <linear-args> ) | -webkit-repeating-linear-gradient( <linear-args> ) | radial-gradient( <radial-args> ) | repeating-radial-gradient( <radial-args> ) | -webkit-radial-gradient( <radial-args> ) | conic-gradient( <conic-args> ) | repeating-conic-gradient( <conic-args> ) | -webkit-gradient( <any># )`,
	"any":                  `[ <ident> | <number> | <percentage> | <color> | <length> | from( <any># ) | to( <any># ) | color-stop( <any># ) ]+`,
	"interpolation":        `in [ srgb | srgb-linear | display-p3 | a98-rgb | prophoto-rgb | rec2020 | lab | oklab | xyz | xyz-d50 | xyz-d65 | [ hsl | hwb | lch | oklch ] [ [ shorter | longer | increasing | decreasing ] hue ]? ]`,
	"linear-args":          `[ [ <angle-zero> | to [ [ left | right ] || [ top | bottom ] ] | [ left | right | top | bottom ] ] || <interpolation> ]? , <color-stops>`,
	"radial-args":          `[ [ [ circle | ellipse ] || [ closest-side | closest-corner | farthest-side | farthest-corner | contain | cover | <length-percentage [0,]>{1,2} ] ]? [ at <position> ]? || <interpolation> ]? , <color-stops>`,
	"conic-args":           `[ [ [ from <angle-zero> ]? [ at <position> ]? ] || <interpolation> ]? , <angular-stops>`,
	"color-stops":          `<color-stop> , [ <color-stop> | <length-percentage> ]#`,
	"color-stop":           `<color> <length-percentage>{0,2}`,
	"angular-stops":        `<angular-stop> , [ <angular-stop> | <angle-percentage> ]#`,
	"angular-stop":         `<color> <angle-percentage>{0,2}`,
	"transform-function":   `matrix( <number>#{6} ) | matrix3d( <number>#{16} ) | translate( <length-percentage> , <length-percentage>? ) | translatex( <length-percentage> ) | translatey( <length-percentage> ) | translatez( <length> ) | translate3d( <length-percentage> , <length-percentage> , <length> ) | scale( <number-percentage>#{1,2} ) | scalex( <number-percentage> ) | scaley( <number-percentage> ) | scalez( <number-percentage> ) | scale3d( <number-percentage>#{3} ) | rotate( <angle-zero> ) | rotatex( <angle-zero> ) | rotatey( <angle-zero> ) | rotatez( <angle-zero> ) | rotate3d( <number> , <number> , <number> , <angle-zero> ) | skew( <angle-zero> , <angle-zero>? ) | skewx( <angle-zero> ) | skewy( <angle-zero> ) | perspective( <length [0,]> | none )`,
	"number-percentage":    `<number> | <percentage>`,
	"filter-function":      `blur( <length [0,]>? ) | brightness( <amount>? ) | contrast( <amount>? ) | drop-shadow( <color>? && <length>{2} <length [0,]>? ) | grayscale( <amount>? ) | hue-rotate( <angle-zero>? ) | invert( <amount>? ) | opacity( <amount>? ) | saturate( <amount>? ) | sepia( <amount>? ) | <url>`,
	"amount":               `<number [0,]> | <percentage [0,]>`,
	"color-mix-args":       `[ <interpolation> , ]? [ <color> && <percentage [0,100]>? ] , [ <color> && <percentage [0,100]>? ]`,
	"basic-shape":          `inset( <length-percentage>{1,4} [ round <radius> ]? ) | xywh( <length-percentage>{2} <length-percentage [0,]>{2} [ round <radius> ]? ) | rect( [ <length-percentage> | auto ]{4} [ round <radius> ]? ) | circle( <shape-radius>? [ at <position> ]? ) | ellipse( [ <shape-radius>{2} ]? [ at <position> ]? ) | polygon( <fill-rule>? , [ <length-percentage> <length-percentage> ]# ) | path( <fill-rule>? , <string> )`,
	"radius":               `<length-percentage [0,]>{1,4} [ / <length-percentage [0,]>{1,4} ]?`,
	"shape-radius":         `<length-percentage [0,]> | closest-side | farthest-side`,
	"fill-rule":            `nonzero | evenodd`,
	"shape-box":            `border-box | padding-box | content-box | margin-box`,
	"geometry-box":         `border-box | padding-box | content-box | margin-box | fill-box | stroke-box | view-box`,
	"counter":              `counter( <custom-ident> , <counter-style>? ) | counters( <custom-ident> , <string> , <counter-style>? )`,
	"counter-style":        `<custom-ident> | symbols( <any>+ )`,
	"attr":                 `attr( <any># )`,
	"quote":                `open-quote | close-quote | no-open-quote | no-close-quote`,
	"content-item":         `<string> | <image> | <counter> | <quote> | <attr> | leader( <any># ) | element( <custom-ident> )`,
	"shadow":               `<color>? && [ <length>{2} <length [0,]>? <length>? ] && inset?`,
	"text-shadow":          `<color>? && [ <length>{2} <length [0,]>? ]`,
	"line-width":           `<length [0,]> | thin | medium | thick`,
	"line-style":           `none | hidden | dotted | dashed | solid | double | groove | ridge | inset | outset`,
	"easing":               `linear | ease | ease-in | ease-out | ease-in-out | step-start | step-end | steps( <integer [1,]> , [ jump-start | jump-end | jump-none | jump-both | start | end ]? ) | cubic-bezier( <number [0,1]> , <number> , <number [0,1]> , <number> ) | linear( [ <number> && <percentage>{0,2} ]# )`,
	"track-size":           `<track-breadth> | minmax( <inflexible-breadth> , <track-breadth> ) | fit-content( <length-percentage [0,]> )`,
	"track-breadth":        `<length-percentage [0,]> | <flex [0,]> | min-content | max-content | auto`,
	"inflexible-breadth":   `<length-percentage [0,]> | min-content | max-content | auto`,
	"track-list":           `[ <line-names>? [ <track-size> | repeat( [ <integer [1,]> | auto-fill | auto-fit ] , [ <line-names>? <track-size> ]+ <line-names>? ) ] ]+ <line-names>? | subgrid [ <line-names> | repeat( [ <integer [1,]> | auto-fill ] , <line-names>+ ) ]*`,
	"grid-line":            `auto | [ <integer> && <line-ident>? ] | <line-ident> | [ span && [ <integer [1,]> || <line-ident> ] ]`,
	"blend-mode":           `normal | multiply | screen | overlay | darken | lighten | color-dodge | color-burn | hard-light | soft-light | difference | exclusion | hue | saturation | color | luminosity`,
	"break":                `auto | avoid | always | all | avoid-page | page | left | right | recto | verso | avoid-column | column | avoid-region | region`,
	"size":                 `auto | <length-percentage [0,]> | min-content | max-content | stretch | -webkit-fill-available | -moz-fit-content | -webkit-max-content | -webkit-min-content | fit-content | fit-content( <length-percentage [0,]> ) | contain | calc-size( <any># )`,
	"max-size":             `none | <size>`,
	"margin":               `<length-percentage> | auto`,
	"inset-value":          `auto | <length-percentage>`,
	"baseline":             `[ first | last ]? baseline`,
	"overflow-position":    `unsafe | safe`,
	"self-position":        `center | start | end | self-start | self-end | flex-start | flex-end`,
	"content-distribution": `space-between | space-around | space-evenly | stretch`,
	"content-position":     `center | start | end | flex-start | flex-end`,
	"display-outside":      `block | inline | run-in`,
	"display-inside":       `flow | flow-root | table | flex | grid | ruby`,
}

type definition struct {
	node      *node
	normalize func(Value) Value
}

var defCache = map[string]*definition{}

func define(name string) *definition {
	grammarMu.Lock()
	defer grammarMu.Unlock()
	d := defCache[name]
	if d == nil {
		d = &definition{node: parseGrammar(definitions[name]), normalize: normalizers[name]}
		defCache[name] = d
	}
	return d
}

var normalizers = map[string]func(Value) Value{
	"position":    normalizePosition,
	"bg-position": normalizePosition,
}

// normalizePosition writes one and two part positions as horizontal then
// vertical. Longer forms keep their offsets.
func normalizePosition(v Value) Value {
	kw := func(i int) string {
		if v[i].Kind == Keyword {
			return v[i].Str
		}
		return ""
	}
	vertical := func(s string) bool { return s == "top" || s == "bottom" }
	horizontal := func(s string) bool { return s == "left" || s == "right" }
	center := Item{Kind: Keyword, Str: "center"}
	switch len(v) {
	case 1:
		if vertical(kw(0)) {
			return Value{center, v[0]}
		}
		return Value{v[0], center}
	case 2:
		if vertical(kw(0)) || horizontal(kw(1)) {
			return Value{v[1], v[0]}
		}
	case 3, 4:
		// Put the horizontal pair first.
		for i := range v {
			if vertical(kw(i)) && i == 0 {
				n := 1
				if len(v) > 1 && v[1].Kind != Keyword {
					n = 2
				}
				return append(append(Value{}, v[n:]...), v[:n]...)
			}
		}
	}
	return v
}
