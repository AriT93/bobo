package property

// Color space conversion and color-mix(), with the matrices of CSS Color 4.

import (
	"math"

	"github.com/AriT93/bobo/engine/css/syntax"
)

type vec = [3]float64

func mul(m [9]float64, v vec) vec {
	return vec{
		m[0]*v[0] + m[1]*v[1] + m[2]*v[2],
		m[3]*v[0] + m[4]*v[1] + m[5]*v[2],
		m[6]*v[0] + m[7]*v[1] + m[8]*v[2],
	}
}

var (
	srgbToXYZ = [9]float64{0.4123907992659595, 0.357584339383878, 0.1804807884018343, 0.21263900587151036, 0.715168678767756, 0.07219231536073371, 0.01933081871559185, 0.11919477979462599, 0.9505321522496606}
	xyzToSRGB = [9]float64{3.2409699419045213, -1.5373831775700935, -0.4986107602930033, -0.9692436362808798, 1.8759675015077206, 0.04155505740717561, 0.05563007969699361, -0.20397695888897657, 1.0569715142428786}
	p3ToXYZ   = [9]float64{0.4865709486482162, 0.26566769316909294, 0.1982172852343625, 0.2289745640697487, 0.6917385218365062, 0.079286914093745, 0, 0.04511338185890257, 1.043944368900976}
	a98ToXYZ  = [9]float64{0.5766690429101308, 0.1855582379065463, 0.1882286462349947, 0.29734497525053616, 0.627363566255466, 0.07529145849399789, 0.02703136138641237, 0.07068885253582714, 0.9913375368376389}
	proToD50  = [9]float64{0.7977666449006423, 0.13518129740053308, 0.0313477341283922, 0.2880748288194013, 0.711835234241873, 0.00008993693872564, 0, 0, 0.8251046025104602}
	r2020XYZ  = [9]float64{0.6369580483012914, 0.14461690358620832, 0.1688809751641721, 0.2627002120112671, 0.6779980715188708, 0.05930171646986196, 0, 0.028072693049087428, 1.060985057710791}
	d50ToD65  = [9]float64{0.955473421488075, -0.02309845494876471, 0.06325924320057072, -0.0283697093338637, 1.0099953980813041, 0.021041441191917323, 0.012314014864481998, -0.020507649298898964, 1.330365926242124}
	d65ToD50  = [9]float64{1.0479297925449969, 0.022946870601609652, -0.05019226628920524, 0.02962780877005599, 0.9904344267538799, -0.017073799063418826, -0.009243040646204504, 0.015055191490298152, 0.7518742814281371}
	xyzToLMS  = [9]float64{0.819022437996703, 0.3619062600528904, -0.1288737815209879, 0.0329836539323885, 0.9292868615863434, 0.0361446663506424, 0.0481771893596242, 0.2642395317527308, 0.6335478284694309}
	lmsToOk   = [9]float64{0.210454268309314, 0.7936177747023054, -0.0040720430116193, 1.9779985324311684, -2.4285922420485799, 0.450593709617411, 0.0259040424655478, 0.7827717124575296, -0.8086757549230774}
	okToLMS   = [9]float64{1, 0.3963377773761749, 0.2158037573099136, 1, -0.1055613458156586, -0.0638541728258133, 1, -0.0894841775298119, -1.2914855480194092}
	lmsToXYZ  = [9]float64{1.2268798758459243, -0.5578149944602171, 0.2813910456659647, -0.0405757452148008, 1.112286803280317, -0.0717110580655164, -0.0763729366746601, -0.4214933324022432, 1.5869240198367816}
	white50   = vec{0.3457 / 0.3585, 1, (1 - 0.3457 - 0.3585) / 0.3585}
)

func each(v vec, f func(float64) float64) vec { return vec{f(v[0]), f(v[1]), f(v[2])} }

// signed applies a transfer function to the magnitude.
func signed(x float64, f func(float64) float64) float64 { return math.Copysign(f(math.Abs(x)), x) }

func linear(x float64) float64 {
	return signed(x, func(a float64) float64 {
		if a <= 0.04045 {
			return a / 12.92
		}
		return math.Pow((a+0.055)/1.055, 2.4)
	})
}

func gamma(x float64) float64 {
	return signed(x, func(a float64) float64 {
		if a <= 0.0031308 {
			return a * 12.92
		}
		return 1.055*math.Pow(a, 1/2.4) - 0.055
	})
}

func power(p float64) func(float64) float64 {
	return func(x float64) float64 { return signed(x, func(a float64) float64 { return math.Pow(a, p) }) }
}

func polarToRect(v vec) vec {
	h := v[2] * math.Pi / 180
	return vec{v[0], v[1] * math.Cos(h), v[1] * math.Sin(h)}
}

func rectToPolar(v vec) vec {
	h := math.Mod(math.Atan2(v[2], v[1])*180/math.Pi+360, 360)
	return vec{v[0], math.Hypot(v[1], v[2]), h}
}

const (
	labE = 216.0 / 24389
	labK = 24389.0 / 27
)

// toXYZ converts channels of a space to XYZ with a D65 white.
func toXYZ(space string, c vec) vec {
	switch space {
	case "rgb":
		return mul(srgbToXYZ, each(c, func(x float64) float64 { return linear(x / 255) }))
	case "srgb":
		return mul(srgbToXYZ, each(c, linear))
	case "srgb-linear":
		return mul(srgbToXYZ, c)
	case "display-p3":
		return mul(p3ToXYZ, each(c, linear))
	case "display-p3-linear":
		return mul(p3ToXYZ, c)
	case "a98-rgb":
		return mul(a98ToXYZ, each(c, power(563.0/256)))
	case "prophoto-rgb":
		return mul(d50ToD65, mul(proToD50, each(c, func(x float64) float64 {
			if math.Abs(x) <= 16.0/512 {
				return x / 16
			}
			return power(1.8)(x)
		})))
	case "rec2020":
		return mul(r2020XYZ, each(c, power(2.4)))
	case "xyz-d50":
		return mul(d50ToD65, c)
	case "lab", "lch":
		if space == "lch" {
			c = polarToRect(c)
		}
		fy := (c[0] + 16) / 116
		fx, fz := c[1]/500+fy, fy-c[2]/200
		inv := func(f float64) float64 {
			if f*f*f > labE {
				return f * f * f
			}
			return (116*f - 16) / labK
		}
		y := c[0] / labK
		if c[0] > labK*labE {
			y = fy * fy * fy
		}
		return mul(d50ToD65, vec{inv(fx) * white50[0], y, inv(fz) * white50[2]})
	case "oklab", "oklch":
		if space == "oklch" {
			c = polarToRect(c)
		}
		return mul(lmsToXYZ, each(mul(okToLMS, c), func(x float64) float64 { return x * x * x }))
	case "hsl", "hwb":
		// Only used for mixing, with channels as in the CSS functions.
		if space == "hsl" {
			return toXYZ("rgb", hsl(c[0], c[1]/100, c[2]/100))
		}
		w, b := c[1]/100, c[2]/100
		if w+b >= 1 {
			g := w / (w + b) * 255
			return toXYZ("rgb", vec{g, g, g})
		}
		return toXYZ("rgb", each(hsl(c[0], 1, 0.5), func(x float64) float64 { return x*(1-w-b) + w*255 }))
	}
	return c
}

// fromXYZ converts XYZ to the channels of a space.
func fromXYZ(space string, v vec) vec {
	switch space {
	case "rgb":
		return each(mul(xyzToSRGB, v), func(x float64) float64 { return gamma(x) * 255 })
	case "srgb":
		return each(mul(xyzToSRGB, v), gamma)
	case "srgb-linear":
		return mul(xyzToSRGB, v)
	case "display-p3":
		return each(mul(inverse(p3ToXYZ), v), gamma)
	case "display-p3-linear":
		return mul(inverse(p3ToXYZ), v)
	case "a98-rgb":
		return each(mul(inverse(a98ToXYZ), v), power(256.0/563))
	case "prophoto-rgb":
		return each(mul(inverse(proToD50), mul(d65ToD50, v)), func(x float64) float64 {
			if math.Abs(x) < 1.0/512 {
				return x * 16
			}
			return power(1 / 1.8)(x)
		})
	case "rec2020":
		return each(mul(inverse(r2020XYZ), v), power(1/2.4))
	case "xyz-d50":
		return mul(d65ToD50, v)
	case "lab", "lch":
		d := mul(d65ToD50, v)
		f := func(x float64) float64 {
			if x > labE {
				return math.Cbrt(x)
			}
			return (labK*x + 16) / 116
		}
		fx, fy, fz := f(d[0]/white50[0]), f(d[1]), f(d[2]/white50[2])
		lab := vec{116*fy - 16, 500 * (fx - fy), 200 * (fy - fz)}
		if space == "lch" {
			return rectToPolar(lab)
		}
		return lab
	case "oklab", "oklch":
		ok := mul(lmsToOk, each(mul(xyzToLMS, v), math.Cbrt))
		if space == "oklch" {
			return rectToPolar(ok)
		}
		return ok
	case "hsl", "hwb":
		c := each(fromXYZ("srgb", v), func(x float64) float64 { return min(max(x, 0), 1) })
		hi, lo := max(c[0], c[1], c[2]), min(c[0], c[1], c[2])
		h, d := 0.0, hi-lo
		if d > 0 {
			switch hi {
			case c[0]:
				h = math.Mod((c[1]-c[2])/d+6, 6)
			case c[1]:
				h = (c[2]-c[0])/d + 2
			default:
				h = (c[0]-c[1])/d + 4
			}
			h *= 60
		}
		if space == "hwb" {
			return vec{h, lo * 100, (1 - hi) * 100}
		}
		l, s := (hi+lo)/2, 0.0
		if d > 0 && l > 0 && l < 1 {
			s = d / (1 - math.Abs(2*l-1))
		}
		return vec{h, s * 100, l * 100}
	}
	return v
}

func inverse(m [9]float64) [9]float64 {
	a, b, c, d, e, f, g, h, i := m[0], m[1], m[2], m[3], m[4], m[5], m[6], m[7], m[8]
	det := a*(e*i-f*h) - b*(d*i-f*g) + c*(d*h-e*g)
	return [9]float64{(e*i - f*h) / det, (c*h - b*i) / det, (b*f - c*e) / det,
		(f*g - d*i) / det, (a*i - c*g) / det, (c*d - a*f) / det,
		(d*h - e*g) / det, (b*g - a*h) / det, (a*e - b*d) / det}
}

// SRGB returns the color in sRGB, with channels from 0 to 255 clipped to the
// gamut and alpha from 0 to 1. Keyword colors must be resolved first;
// currentcolor gives black.
func (c *Color) SRGB() (r, g, b, a float64) {
	v := c.C
	switch {
	case c.Name != "":
		if c.IsCurrent() {
			return 0, 0, 0, 1
		}
		return c.Resolve(false).SRGB()
	case c.Space != "rgb":
		v = fromXYZ("rgb", toXYZ(c.Space, v))
	}
	clip := func(x float64) float64 { return min(max(x, 0), 255) }
	return clip(v[0]), clip(v[1]), clip(v[2]), c.A
}

// hueIndex is the hue channel of a polar space, or -1.
func hueIndex(space string) int {
	switch space {
	case "hsl", "hwb":
		return 0
	case "lch", "oklch":
		return 2
	}
	return -1
}

// MixColors evaluates the arguments of color-mix() once its colors are
// resolved. It reports false when they cannot be mixed yet.
func MixColors(args Value) (*Color, bool) {
	parts := args.Split()
	space, method := "oklab", "shorter"
	if len(parts) > 0 && len(parts[0]) > 1 && parts[0][0].Str == "in" {
		space = parts[0][1].Str
		if len(parts[0]) > 2 {
			method = parts[0][2].Str
		}
		parts = parts[1:]
	}
	if space == "xyz" {
		space = "xyz-d65"
	}
	if len(parts) != 2 {
		return nil, false
	}
	var colors [2]*Color
	pct := [2]float64{-1, -1}
	for i, p := range parts {
		for _, it := range p {
			switch it.Kind {
			case ColorValue:
				colors[i] = it.Color
			case Percentage:
				pct[i] = it.Num
			}
		}
		if colors[i] == nil || colors[i].IsCurrent() {
			return nil, false
		}
	}
	switch {
	case pct[0] < 0 && pct[1] < 0:
		pct = [2]float64{50, 50}
	case pct[0] < 0:
		pct[0] = 100 - pct[1]
	case pct[1] < 0:
		pct[1] = 100 - pct[0]
	}
	sum := pct[0] + pct[1]
	if sum <= 0 {
		return nil, false
	}
	p1, p2 := pct[0]/sum, pct[1]/sum
	var v [2]vec
	for i, c := range colors {
		v[i] = c.C
		from := c.Space
		if from != space && !(from == "rgb" && c.Name != "") {
			v[i] = fromXYZ(space, toXYZ(from, c.C))
		}
	}
	h := hueIndex(space)
	if h >= 0 {
		d := v[1][h] - v[0][h]
		switch {
		case method == "shorter" && d > 180, method == "increasing" && d < 0, method == "longer" && d > -180 && d <= 0:
			if method == "shorter" {
				v[0][h] += 360
			} else {
				v[1][h] += 360
			}
		case method == "shorter" && d < -180, method == "longer" && d > 0 && d < 180, method == "decreasing" && d > 0:
			if method == "decreasing" || method == "longer" {
				v[0][h] += 360
			} else {
				v[1][h] += 360
			}
		}
	}
	a1, a2 := colors[0].A, colors[1].A
	alpha := a1*p1 + a2*p2
	var out vec
	for i := range out {
		if i == h {
			out[i] = math.Mod(v[0][i]*p1+v[1][i]*p2, 360)
		} else if alpha > 0 {
			out[i] = (v[0][i]*a1*p1 + v[1][i]*a2*p2) / alpha
		}
	}
	alpha *= min(sum/100, 1)
	switch space {
	case "hsl", "hwb":
		return &Color{Space: "srgb", C: fromXYZ("srgb", toXYZ(space, out)), A: alpha}, true
	}
	return &Color{Space: space, C: out, A: alpha}, true
}

// isColorMix reports whether v is a color-mix() call.
func isColorMix(v *syntax.Value) bool {
	return v.Type == syntax.Function && syntax.EqualFold(v.Text, "color-mix")
}
