package property

// The longhand properties, one per line: name|flags|initial|grammar.
//
// Flags: i inherited, l comma separated list, q takes a unitless length in
// quirks mode, c takes a color without # in quirks mode.
const longhandTable = `
display||inline|none | contents | [ <display-outside> || <display-inside> ] | [ <display-outside>? && [ flow | flow-root ]? && list-item ] | inline-block | inline-table | inline-flex | inline-grid | list-item | table-row-group | table-header-group | table-footer-group | table-row | table-cell | table-column-group | table-column | table-caption | ruby-base | ruby-text | ruby-base-container | ruby-text-container | -webkit-box | -webkit-inline-box | math
visibility|i|visible|visible | hidden | collapse
content||normal|normal | none | [ <content-item> ]+ [ / [ <string> | <counter> | <attr> ]+ ]?
content-visibility||visible|visible | auto | hidden
interactivity|i|auto|auto | inert
opacity||1|<number> | <percentage>
position||static|static | relative | absolute | sticky | -webkit-sticky | fixed
float||none|left | right | none | inline-start | inline-end
clear||none|none | left | right | both | inline-start | inline-end
z-index||auto|auto | <integer>
box-sizing||content-box|content-box | border-box
overflow-x||visible|visible | hidden | clip | scroll | auto | overlay
overflow-y||visible|visible | hidden | clip | scroll | auto | overlay
overflow-block||visible|visible | hidden | clip | scroll | auto
overflow-inline||visible|visible | hidden | clip | scroll | auto
overflow-clip-margin||0px|[ content-box | padding-box | border-box ] || <length [0,]>
overflow-anchor||auto|auto | none
text-overflow||clip|[ clip | ellipsis | <string> ]{1,2}
resize||none|none | both | horizontal | vertical | block | inline
scroll-behavior||auto|auto | smooth

white-space-collapse|i|collapse|collapse | discard | preserve | preserve-breaks | preserve-spaces | break-spaces
text-wrap-mode|i|wrap|wrap | nowrap
text-wrap-style|i|auto|auto | balance | stable | pretty | avoid-short-last-lines
white-space-trim||none|none | discard-before || discard-after || discard-inner
tab-size|i|8|<number [0,]> | <length [0,]>
word-break|i|normal|normal | break-all | keep-all | break-word | auto-phrase
line-break|i|auto|auto | loose | normal | strict | anywhere
overflow-wrap|i|normal|normal | break-word | anywhere
hyphens|i|manual|none | manual | auto
hyphenate-character|i|auto|auto | <string>
text-transform|i|none|none | [ capitalize | uppercase | lowercase ] || full-width || full-size-kana | math-auto
direction|i|ltr|ltr | rtl
unicode-bidi||normal|normal | embed | isolate | bidi-override | isolate-override | plaintext
writing-mode|i|horizontal-tb|horizontal-tb | vertical-rl | vertical-lr | sideways-rl | sideways-lr
text-orientation|i|mixed|mixed | upright | sideways
text-combine-upright|i|none|none | all

color|ic|canvastext|<color>
font-family|il|"Times New Roman"|<string> | <custom-ident>+
font-size|iq|medium|<length-percentage [0,]> | xx-small | x-small | small | medium | large | x-large | xx-large | xxx-large | larger | smaller | math
font-style|i|normal|normal | italic | oblique <angle>?
font-weight|i|normal|normal | bold | bolder | lighter | <number [1,1000]>
font-stretch|i|normal|normal | ultra-condensed | extra-condensed | condensed | semi-condensed | semi-expanded | expanded | extra-expanded | ultra-expanded | <percentage [0,]>
font-variant-caps|i|normal|normal | small-caps | all-small-caps | petite-caps | all-petite-caps | unicase | titling-caps
font-variant-ligatures|i|normal|normal | none | [ common-ligatures | no-common-ligatures ] || [ discretionary-ligatures | no-discretionary-ligatures ] || [ historical-ligatures | no-historical-ligatures ] || [ contextual | no-contextual ]
font-variant-numeric|i|normal|normal | [ lining-nums | oldstyle-nums ] || [ proportional-nums | tabular-nums ] || [ diagonal-fractions | stacked-fractions ] || ordinal || slashed-zero
font-variant-east-asian|i|normal|normal | [ jis78 | jis83 | jis90 | jis04 | simplified | traditional ] || [ full-width | proportional-width ] || ruby
font-variant-alternates|i|normal|normal | stylistic( <custom-ident> ) || historical-forms || styleset( <custom-ident># ) || character-variant( <custom-ident># ) || swash( <custom-ident> ) || ornaments( <custom-ident> ) || annotation( <custom-ident> )
font-variant-position|i|normal|normal | sub | super
font-variant-emoji|i|normal|normal | text | emoji | unicode
font-size-adjust|i|none|none | [ ex-height | cap-height | ch-width | ic-width | ic-height ]? [ from-font | <number [0,]> ]
font-kerning|i|auto|auto | normal | none
font-optical-sizing|i|auto|auto | none
font-feature-settings|i|normal|normal | [ <string> [ <integer [0,]> | on | off ]? ]#
font-variation-settings|i|normal|normal | [ <string> <number> ]#
font-language-override|i|normal|normal | <string>
font-palette|i|normal|normal | light | dark | <dashed-ident>
font-synthesis-weight|i|auto|auto | none
font-synthesis-style|i|auto|auto | none
font-synthesis-small-caps|i|auto|auto | none
font-synthesis-position|i|auto|auto | none
line-height|i|normal|normal | <number [0,]> | <length-percentage [0,]>
letter-spacing|iq|normal|normal | <length-percentage>
word-spacing|iq|normal|normal | <length-percentage>
text-indent|iq|0px|<length-percentage> && hanging? && each-line?
text-align|i|start|start | end | left | right | center | justify | match-parent | justify-all | -webkit-left | -webkit-right | -webkit-center
text-align-last|i|auto|auto | start | end | left | right | center | justify | match-parent
text-justify|i|auto|auto | none | inter-word | inter-character
vertical-align|q|baseline|baseline | sub | super | top | text-top | middle | bottom | text-bottom | <length-percentage>
text-decoration-line||none|none | underline || overline || line-through || blink | spelling-error | grammar-error
text-decoration-style||solid|solid | double | dotted | dashed | wavy
text-decoration-color|c|currentcolor|<color>
text-decoration-thickness||auto|auto | from-font | <length-percentage>
text-decoration-skip-ink|i|auto|auto | none | all
text-underline-offset|i|auto|auto | <length-percentage>
text-underline-position|i|auto|auto | [ from-font | under ] || [ left | right ]
text-emphasis-style|i|none|none | [ filled | open ] || [ dot | circle | double-circle | triangle | sesame ] | <string>
text-emphasis-color|i|currentcolor|<color>
text-emphasis-position|i|over right|[ over | under ] && [ right | left ]?
text-shadow|il|none|none | <text-shadow>
text-rendering|i|auto|auto | optimizespeed | optimizelegibility | geometricprecision
quotes|i|auto|auto | none | match-parent | [ <string> <string> ]+

list-style-type|i|disc|<counter-style> | <string> | none
list-style-position|i|outside|inside | outside
list-style-image|i|none|none | <image>
counter-reset||none|none | [ [ <custom-ident> | reversed( <custom-ident> ) ] <integer>? ]+
counter-increment||none|none | [ <custom-ident> <integer>? ]+
counter-set||none|none | [ <custom-ident> <integer>? ]+

margin-top|q|0px|<margin>
margin-right|q|0px|<margin>
margin-bottom|q|0px|<margin>
margin-left|q|0px|<margin>
margin-block-start||0px|<margin>
margin-block-end||0px|<margin>
margin-inline-start||0px|<margin>
margin-inline-end||0px|<margin>
padding-top|q|0px|<length-percentage [0,]>
padding-right|q|0px|<length-percentage [0,]>
padding-bottom|q|0px|<length-percentage [0,]>
padding-left|q|0px|<length-percentage [0,]>
padding-block-start||0px|<length-percentage [0,]>
padding-block-end||0px|<length-percentage [0,]>
padding-inline-start||0px|<length-percentage [0,]>
padding-inline-end||0px|<length-percentage [0,]>
width|q|auto|<size>
height|q|auto|<size>
min-width|q|auto|<size>
min-height|q|auto|<size>
max-width|q|none|<max-size>
max-height|q|none|<max-size>
block-size||auto|<size>
inline-size||auto|<size>
min-block-size||auto|<size>
min-inline-size||auto|<size>
max-block-size||none|<max-size>
max-inline-size||none|<max-size>
aspect-ratio||auto|auto || [ <number [0,]> [ / <number [0,]> ]? ]
top|q|auto|<inset-value>
right|q|auto|<inset-value>
bottom|q|auto|<inset-value>
left|q|auto|<inset-value>
inset-block-start||auto|<inset-value>
inset-block-end||auto|<inset-value>
inset-inline-start||auto|<inset-value>
inset-inline-end||auto|<inset-value>

border-top-width|q|medium|<line-width>
border-right-width|q|medium|<line-width>
border-bottom-width|q|medium|<line-width>
border-left-width|q|medium|<line-width>
border-block-start-width||medium|<line-width>
border-block-end-width||medium|<line-width>
border-inline-start-width||medium|<line-width>
border-inline-end-width||medium|<line-width>
border-top-style||none|<line-style>
border-right-style||none|<line-style>
border-bottom-style||none|<line-style>
border-left-style||none|<line-style>
border-block-start-style||none|<line-style>
border-block-end-style||none|<line-style>
border-inline-start-style||none|<line-style>
border-inline-end-style||none|<line-style>
border-top-color|c|currentcolor|<color>
border-right-color|c|currentcolor|<color>
border-bottom-color|c|currentcolor|<color>
border-left-color|c|currentcolor|<color>
border-block-start-color||currentcolor|<color>
border-block-end-color||currentcolor|<color>
border-inline-start-color||currentcolor|<color>
border-inline-end-color||currentcolor|<color>
border-top-left-radius||0px|<length-percentage [0,]>{1,2}
border-top-right-radius||0px|<length-percentage [0,]>{1,2}
border-bottom-right-radius||0px|<length-percentage [0,]>{1,2}
border-bottom-left-radius||0px|<length-percentage [0,]>{1,2}
border-start-start-radius||0px|<length-percentage [0,]>{1,2}
border-start-end-radius||0px|<length-percentage [0,]>{1,2}
border-end-start-radius||0px|<length-percentage [0,]>{1,2}
border-end-end-radius||0px|<length-percentage [0,]>{1,2}
border-image-source||none|none | <image>
border-image-slice||100%|[ <number [0,]> | <percentage [0,]> ]{1,4} && fill?
border-image-width||1|[ <length-percentage [0,]> | <number [0,]> | auto ]{1,4}
border-image-outset||0|[ <length [0,]> | <number [0,]> ]{1,4}
border-image-repeat||stretch|[ stretch | repeat | round | space ]{1,2}
box-shadow|l|none|none | <shadow>
box-decoration-break||slice|slice | clone
outline-width||medium|<line-width>
outline-style||none|auto | <line-style>
outline-color|c|currentcolor|<color> | auto
outline-offset||0px|<length>

background-color|c|transparent|<color>
background-image|l|none|none | <image>
background-position-x|l|0%|center | [ left | right | x-start | x-end ]? <length-percentage>? | [ left | right | x-start | x-end ]
background-position-y|l|0%|center | [ top | bottom | y-start | y-end ]? <length-percentage>? | [ top | bottom | y-start | y-end ]
background-size|l|auto|[ <length-percentage [0,]> | auto ]{1,2} | cover | contain
background-repeat|l|repeat|repeat-x | repeat-y | [ repeat | space | round | no-repeat ]{1,2}
background-attachment|l|scroll|scroll | fixed | local
background-origin|l|padding-box|border-box | padding-box | content-box
background-clip|l|border-box|border-box | padding-box | content-box | text | border-area
background-blend-mode|l|normal|<blend-mode>
mix-blend-mode||normal|<blend-mode> | plus-lighter | plus-darker
isolation||auto|auto | isolate

transform||none|none | <transform-function>+
transform-origin||50% 50%|[ left | center | right | top | bottom | <length-percentage> ] | [ left | center | right | <length-percentage> ] [ top | center | bottom | <length-percentage> ] <length>? | [ [ center | left | right ] && [ center | top | bottom ] ] <length>?
transform-style||flat|flat | preserve-3d
transform-box||view-box|content-box | border-box | fill-box | stroke-box | view-box
translate||none|none | <length-percentage> [ <length-percentage> <length>? ]?
rotate||none|none | <angle> | [ x | y | z | <number>{3} ] && <angle>
scale||none|none | <number-percentage>{1,3}
perspective||none|none | <length [0,]>
perspective-origin||50% 50%|<position>
backface-visibility||visible|visible | hidden
clip||auto|auto | rect( [ <length> | auto ] , [ <length> | auto ] , [ <length> | auto ] , [ <length> | auto ] ) | rect( [ <length> | auto ]{4} )
clip-path||none|none | <url> | <basic-shape> || <geometry-box>
clip-rule|i|nonzero|<fill-rule>
filter||none|none | <filter-function>+
backdrop-filter||none|none | <filter-function>+
will-change||auto|auto | <custom-ident>#
contain||none|none | strict | content | [ size | inline-size ] || layout || style || paint
contain-intrinsic-width||none|auto? [ none | <length [0,]> ]
contain-intrinsic-height||none|auto? [ none | <length [0,]> ]
container-type||normal|normal | [ [ size | inline-size ] || scroll-state ]
container-name||none|none | <custom-ident>+
shape-outside||none|none | [ <basic-shape> || <shape-box> ] | <image>
shape-margin||0px|<length-percentage [0,]>
shape-image-threshold||0|<number> | <percentage>

flex-direction||row|row | row-reverse | column | column-reverse
flex-wrap||nowrap|nowrap | wrap | wrap-reverse
flex-grow||0|<number [0,]>
flex-shrink||1|<number [0,]>
flex-basis||auto|content | <size>
order||0|<integer>
justify-content||normal|normal | <content-distribution> | <overflow-position>? [ <content-position> | left | right ]
align-content||normal|normal | <baseline> | <content-distribution> | <overflow-position>? <content-position>
justify-items||legacy|normal | stretch | <baseline> | <overflow-position>? [ <self-position> | left | right ] | anchor-center | legacy | legacy && [ left | right | center ]
align-items||normal|normal | stretch | <baseline> | <overflow-position>? <self-position> | anchor-center
justify-self||auto|auto | normal | stretch | <baseline> | <overflow-position>? [ <self-position> | left | right ] | anchor-center
align-self||auto|auto | normal | stretch | <baseline> | <overflow-position>? <self-position> | anchor-center
row-gap||normal|normal | <length-percentage [0,]>
column-gap||normal|normal | <length-percentage [0,]>
column-count||auto|auto | <integer [1,]>
column-width||auto|auto | <length [0,]> | min-content | max-content | fit-content( <length-percentage> )
column-fill||balance|auto | balance | balance-all
column-span||none|none | all
column-rule-width||medium|<line-width>
column-rule-style||none|<line-style>
column-rule-color||currentcolor|<color>
break-before||auto|<break>
break-after||auto|<break>
break-inside||auto|auto | avoid | avoid-page | avoid-column | avoid-region
orphans|i|2|<integer [1,]>
widows|i|2|<integer [1,]>

grid-template-columns||none|none | <track-list> | masonry
grid-template-rows||none|none | <track-list> | masonry
grid-template-areas||none|none | <string>+
grid-auto-columns||auto|<track-size>+
grid-auto-rows||auto|<track-size>+
grid-auto-flow||row|[ row | column ] || dense
grid-row-start||auto|<grid-line>
grid-row-end||auto|<grid-line>
grid-column-start||auto|<grid-line>
grid-column-end||auto|<grid-line>

table-layout||auto|auto | fixed
border-collapse|i|separate|collapse | separate
border-spacing|iq|0px|<length [0,]>{1,2}
caption-side|i|top|top | bottom
empty-cells|i|show|show | hide

user-select||auto|auto | text | none | contain | all
pointer-events|i|auto|auto | none | visiblepainted | visiblefill | visiblestroke | visible | painted | fill | stroke | all | bounding-box
touch-action||auto|auto | none | [ pan-x | pan-left | pan-right ] || [ pan-y | pan-up | pan-down ] || pinch-zoom | manipulation
cursor|i|auto|[ <url> <number>{2}? , ]* [ auto | default | none | context-menu | help | pointer | progress | wait | cell | crosshair | text | vertical-text | alias | copy | move | no-drop | not-allowed | grab | grabbing | e-resize | n-resize | ne-resize | nw-resize | s-resize | se-resize | sw-resize | w-resize | ew-resize | ns-resize | nesw-resize | nwse-resize | col-resize | row-resize | all-scroll | zoom-in | zoom-out | -webkit-grab | -webkit-grabbing | -webkit-zoom-in | -webkit-zoom-out ]
caret-color|i|auto|auto | <color>
accent-color|i|auto|auto | <color>
appearance||none|none | auto | button | checkbox | listbox | menulist | menulist-button | meter | progress-bar | push-button | radio | searchfield | slider-horizontal | square-button | textarea | textfield | base-select
color-scheme|i|normal|normal | [ light | dark | <custom-ident> ]+ && only?
forced-color-adjust|i|auto|auto | none | preserve-parent-color
print-color-adjust|i|economy|economy | exact
image-rendering|i|auto|auto | smooth | high-quality | crisp-edges | pixelated | -webkit-optimize-contrast
image-orientation|i|from-image|from-image | none
object-fit||fill|fill | contain | cover | none | scale-down
object-position||50% 50%|<position>
fill|i|black|none | <url> [ none | <color> ]? | <color> | context-fill | context-stroke
stroke|i|none|none | <url> [ none | <color> ]? | <color> | context-fill | context-stroke
stroke-width|i|1px|<length-percentage [0,]> | <number [0,]>

transition-property|l|all|none | all | <custom-ident>
transition-duration|l|0s|auto | <time [0,]>
transition-timing-function|l|ease|<easing>
transition-delay|l|0s|<time>
transition-behavior|l|normal|normal | allow-discrete
animation-name|l|none|none | <custom-ident> | <string>
animation-duration|l|0s|auto | <time [0,]>
animation-timing-function|l|ease|<easing>
animation-delay|l|0s|<time>
animation-iteration-count|l|1|infinite | <number [0,]>
animation-direction|l|normal|normal | reverse | alternate | alternate-reverse
animation-fill-mode|l|none|none | forwards | backwards | both
animation-play-state|l|running|running | paused
`

// The shorthands: name|kind|longhands. Kinds: box (four sides), pair, any
// (in any order), same (one set for every side) and custom.
const shorthandTable = `
margin|box|margin-top margin-right margin-bottom margin-left
padding|box|padding-top padding-right padding-bottom padding-left
inset|box|top right bottom left
border-width|box|border-top-width border-right-width border-bottom-width border-left-width
border-style|box|border-top-style border-right-style border-bottom-style border-left-style
border-color|box|border-top-color border-right-color border-bottom-color border-left-color
margin-block|pair|margin-block-start margin-block-end
margin-inline|pair|margin-inline-start margin-inline-end
padding-block|pair|padding-block-start padding-block-end
padding-inline|pair|padding-inline-start padding-inline-end
inset-block|pair|inset-block-start inset-block-end
inset-inline|pair|inset-inline-start inset-inline-end
border-block-width|pair|border-block-start-width border-block-end-width
border-block-style|pair|border-block-start-style border-block-end-style
border-block-color|pair|border-block-start-color border-block-end-color
border-inline-width|pair|border-inline-start-width border-inline-end-width
border-inline-style|pair|border-inline-start-style border-inline-end-style
border-inline-color|pair|border-inline-start-color border-inline-end-color
overflow|pair|overflow-x overflow-y
gap|pair|row-gap column-gap
grid-gap|pair|row-gap column-gap
place-content|pair|align-content justify-content
place-items|pair|align-items justify-items
place-self|pair|align-self justify-self
contain-intrinsic-size|pair|contain-intrinsic-width contain-intrinsic-height
border-top|any|border-top-width border-top-style border-top-color
border-right|any|border-right-width border-right-style border-right-color
border-bottom|any|border-bottom-width border-bottom-style border-bottom-color
border-left|any|border-left-width border-left-style border-left-color
border-block-start|any|border-block-start-width border-block-start-style border-block-start-color
border-block-end|any|border-block-end-width border-block-end-style border-block-end-color
border-inline-start|any|border-inline-start-width border-inline-start-style border-inline-start-color
border-inline-end|any|border-inline-end-width border-inline-end-style border-inline-end-color
border|same|border-top-width border-top-style border-top-color border-right-width border-right-style border-right-color border-bottom-width border-bottom-style border-bottom-color border-left-width border-left-style border-left-color
border-block|same|border-block-start-width border-block-start-style border-block-start-color border-block-end-width border-block-end-style border-block-end-color
border-inline|same|border-inline-start-width border-inline-start-style border-inline-start-color border-inline-end-width border-inline-end-style border-inline-end-color
outline|any|outline-color outline-style outline-width
column-rule|any|column-rule-width column-rule-style column-rule-color
columns|any|column-width column-count
flex-flow|any|flex-direction flex-wrap
text-decoration|any|text-decoration-line text-decoration-thickness text-decoration-style text-decoration-color
text-emphasis|any|text-emphasis-style text-emphasis-color
text-wrap|any|text-wrap-mode text-wrap-style
font-synthesis|custom|font-synthesis-weight font-synthesis-style font-synthesis-small-caps font-synthesis-position
white-space|custom|white-space-collapse text-wrap-mode white-space-trim
list-style|custom|list-style-position list-style-image list-style-type
flex|custom|flex-grow flex-shrink flex-basis
border-radius|custom|border-top-left-radius border-top-right-radius border-bottom-right-radius border-bottom-left-radius
border-image|custom|border-image-source border-image-slice border-image-width border-image-outset border-image-repeat
background-position|custom|background-position-x background-position-y
background|custom|background-image background-position-x background-position-y background-size background-repeat background-attachment background-origin background-clip background-color
font|custom|font-style font-variant-caps font-weight font-stretch font-size line-height font-family font-variant-ligatures font-variant-numeric font-variant-east-asian font-variant-alternates font-variant-position font-variant-emoji font-size-adjust font-kerning font-optical-sizing font-feature-settings font-variation-settings font-language-override
font-variant|custom|font-variant-ligatures font-variant-caps font-variant-alternates font-variant-numeric font-variant-east-asian font-variant-position font-variant-emoji
container|custom|container-name container-type
grid-row|custom|grid-row-start grid-row-end
grid-column|custom|grid-column-start grid-column-end
grid-area|custom|grid-row-start grid-column-start grid-row-end grid-column-end
grid-template|custom|grid-template-rows grid-template-columns grid-template-areas
grid|custom|grid-template-rows grid-template-columns grid-template-areas grid-auto-flow grid-auto-rows grid-auto-columns
transition|custom|transition-property transition-duration transition-timing-function transition-delay transition-behavior
animation|custom|animation-duration animation-timing-function animation-delay animation-iteration-count animation-direction animation-fill-mode animation-play-state animation-name
all|all|
`

// Legacy names that stand for another property.
var aliases = map[string]string{
	"word-wrap": "overflow-wrap", "grid-row-gap": "row-gap", "grid-column-gap": "column-gap",
	"-webkit-transform": "transform", "-webkit-transform-origin": "transform-origin",
	"-webkit-box-sizing": "box-sizing", "-moz-box-sizing": "box-sizing",
	"-webkit-box-shadow": "box-shadow", "-webkit-border-radius": "border-radius",
	"-webkit-user-select": "user-select", "-moz-user-select": "user-select", "-ms-user-select": "user-select",
	"-webkit-appearance": "appearance", "-moz-appearance": "appearance",
	"-webkit-transition": "transition", "-webkit-animation": "animation",
	"-webkit-flex": "flex", "-webkit-flex-direction": "flex-direction", "-webkit-flex-wrap": "flex-wrap",
	"-webkit-justify-content": "justify-content", "-webkit-align-items": "align-items",
	"-webkit-order": "order", "-webkit-filter": "filter", "-webkit-clip-path": "clip-path",
	"font-width": "font-stretch", "page-break-before": "break-before", "page-break-after": "break-after",
	"page-break-inside": "break-inside", "-webkit-text-size-adjust": "",
}
