package svg

import (
	"errors"
	"math"
	"strconv"

	"github.com/AriT93/bobo/engine/paint"
)

// pathToken is either an SVG command letter or one parsed number.
type pathToken struct {
	command byte
	number  float64
	raw     string
	isCmd   bool
}

// tokenizePath keeps valid tokens before the first malformed number.
func tokenizePath(data string) []pathToken {
	var tokens []pathToken
	for offset := 0; offset < len(data); {
		char := data[offset]
		if char == ',' || isSVGSpace(char) {
			offset++
			continue
		}
		if isLetter(char) {
			tokens = append(tokens, pathToken{command: char, isCmd: true})
			offset++
			continue
		}
		start := offset
		if char == '+' || char == '-' {
			offset++
		}
		hasDigits := false
		for offset < len(data) && isDigit(data[offset]) {
			offset++
			hasDigits = true
		}
		if offset < len(data) && data[offset] == '.' {
			offset++
			for offset < len(data) && isDigit(data[offset]) {
				offset++
				hasDigits = true
			}
		}
		if !hasDigits {
			return append(tokens, pathToken{isCmd: true})
		}
		if offset < len(data) && (data[offset] == 'e' || data[offset] == 'E') {
			offset++
			if offset < len(data) && (data[offset] == '+' || data[offset] == '-') {
				offset++
			}
			exponentStart := offset
			for offset < len(data) && isDigit(data[offset]) {
				offset++
			}
			if exponentStart == offset {
				return append(tokens, pathToken{isCmd: true})
			}
		}
		value, err := strconv.ParseFloat(data[start:offset], 64)
		if err != nil || math.IsInf(value, 0) || math.IsNaN(value) {
			return append(tokens, pathToken{isCmd: true})
		}
		tokens = append(tokens, pathToken{number: value, raw: data[start:offset]})
	}
	return tokens
}

// isSVGSpace recognizes only SVG's space, tab, line feed, carriage return,
// and form feed separators. Other Unicode spacing characters are not syntax.
func isSVGSpace(char byte) bool {
	return char == ' ' || char == '\t' || char == '\n' || char == '\r' || char == '\f'
}

func trimSVGSpace(text string) string {
	start := 0
	for start < len(text) && isSVGSpace(text[start]) {
		start++
	}
	end := len(text)
	for end > start && isSVGSpace(text[end-1]) {
		end--
	}
	return text[start:end]
}

func isLetter(char byte) bool {
	return char >= 'A' && char <= 'Z' || char >= 'a' && char <= 'z'
}

func isDigit(char byte) bool { return char >= '0' && char <= '9' }

// parsePath keeps successful drawing commands before the first malformed one.
func parsePath(data string, maxPoints int) (*paint.Path, error) {
	path := paint.NewPath(maxPoints)
	if len(data) > maxAttributeBytes {
		return path, ErrLimit
	}
	tokens := tokenizePath(data)
	index := 0
	var command byte
	var currentX, currentY, startX, startY float64
	var controlX, controlY float64
	var previous byte

	read := func(count int) ([]float64, bool) {
		if index+count > len(tokens) {
			return nil, false
		}
		values := make([]float64, count)
		for item := range count {
			if tokens[index+item].isCmd {
				return nil, false
			}
			values[item] = tokens[index+item].number
		}
		index += count
		return values, true
	}

	for index < len(tokens) {
		if tokens[index].isCmd {
			command = tokens[index].command
			index++
			if command == 0 {
				return path, nil
			}
		} else if command == 0 {
			return path, nil
		}
		relative := command >= 'a' && command <= 'z'
		upper := command
		if relative {
			upper -= 'a' - 'A'
		}
		if upper == 'Z' {
			if err := path.Close(); err != nil {
				return path, pathError(err)
			}
			currentX, currentY = startX, startY
			previous = upper
			command = 0
			continue
		}
		count := pathArgumentCount(upper)
		if count == 0 {
			return path, nil
		}
		var values []float64
		var ok bool
		if upper == 'A' {
			values, ok = readArcArguments(read, tokens, &index)
		} else {
			values, ok = read(count)
		}
		if !ok {
			return path, nil
		}
		for item := 0; item+1 < len(values); item += 2 {
			if relative && upper != 'A' {
				values[item] += currentX
				values[item+1] += currentY
			}
		}

		var err error
		switch upper {
		case 'M':
			currentX, currentY = values[0], values[1]
			err = path.MoveTo(currentX, currentY)
			startX, startY = currentX, currentY
			command = 'L'
			if relative {
				command = 'l'
			}
		case 'L':
			currentX, currentY = values[0], values[1]
			err = path.LineTo(currentX, currentY)
		case 'H':
			oldX := currentX
			currentX = values[0]
			if relative {
				currentX += oldX
			}
			err = path.LineTo(currentX, currentY)
		case 'V':
			oldY := currentY
			currentY = values[0]
			if relative {
				currentY += oldY
			}
			err = path.LineTo(currentX, currentY)
		case 'C':
			currentX, currentY = values[4], values[5]
			err = path.CubicTo(values[0], values[1], values[2], values[3], currentX, currentY)
			controlX, controlY = values[2], values[3]
		case 'S':
			firstX, firstY := controlX, controlY
			if previous != 'C' && previous != 'S' {
				firstX, firstY = currentX, currentY
			} else {
				firstX, firstY = float64(2*currentX)-controlX, float64(2*currentY)-controlY
			}
			currentX, currentY = values[2], values[3]
			err = path.CubicTo(firstX, firstY, values[0], values[1], currentX, currentY)
			controlX, controlY = values[0], values[1]
		case 'Q':
			currentX, currentY = values[2], values[3]
			err = path.QuadTo(values[0], values[1], currentX, currentY)
			controlX, controlY = values[0], values[1]
		case 'T':
			firstX, firstY := currentX, currentY
			if previous == 'Q' || previous == 'T' {
				firstX, firstY = float64(2*currentX)-controlX, float64(2*currentY)-controlY
			}
			currentX, currentY = values[0], values[1]
			err = path.QuadTo(firstX, firstY, currentX, currentY)
			controlX, controlY = firstX, firstY
		case 'A':
			endX, endY := values[5], values[6]
			if relative {
				endX += currentX
				endY += currentY
			}
			err = arc(path, currentX, currentY, values[0], values[1], values[2], values[3] != 0, values[4] != 0, endX, endY)
			currentX, currentY = endX, endY
		}
		if err != nil {
			return path, pathError(err)
		}
		if upper == 'H' || upper == 'V' || upper == 'L' || upper == 'M' {
			controlX, controlY = currentX, currentY
		}
		previous = upper
	}
	return path, nil
}

// readArcArguments consumes arc flags as one-character SVG tokens, including
// compact forms where a flag touches the next flag or coordinate.
func readArcArguments(read func(int) ([]float64, bool), tokens []pathToken, index *int) ([]float64, bool) {
	values, ok := read(3)
	if !ok {
		return nil, false
	}
	for range 2 {
		if *index >= len(tokens) || tokens[*index].isCmd {
			return nil, false
		}
		token := &tokens[*index]
		if token.raw == "" || token.raw[0] != '0' && token.raw[0] != '1' {
			return nil, false
		}
		values = append(values, float64(token.raw[0]-'0'))
		token.raw = token.raw[1:]
		if token.raw == "" {
			(*index)++
		} else {
			number, err := strconv.ParseFloat(token.raw, 64)
			if err != nil || math.IsInf(number, 0) || math.IsNaN(number) {
				return nil, false
			}
			token.number = number
		}
	}
	endpoints, ok := read(2)
	if !ok {
		return nil, false
	}
	return append(values, endpoints...), true
}

func pathError(err error) error {
	if errors.Is(err, paint.ErrLimit) {
		return err
	}
	return nil
}

func pathArgumentCount(command byte) int {
	switch command {
	case 'M', 'L', 'T':
		return 2
	case 'H', 'V':
		return 1
	case 'C':
		return 6
	case 'S', 'Q':
		return 4
	case 'A':
		return 7
	default:
		return 0
	}
}

// arc converts an SVG endpoint arc into at most four cubic Bezier segments.
func arc(path *paint.Path, x1, y1, rx, ry, rotation float64, largeArc, sweep bool, x2, y2 float64) error {
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx == 0 || ry == 0 {
		return path.LineTo(x2, y2)
	}
	if x1 == x2 && y1 == y2 {
		return nil
	}
	phi := math.Mod(rotation, 360) * math.Pi / 180
	cosPhi, sinPhi := math.Cos(phi), math.Sin(phi)
	deltaX, deltaY := (x1-x2)/2, (y1-y2)/2
	xPrime := float64(cosPhi*deltaX) + float64(sinPhi*deltaY)
	yPrime := float64(-sinPhi*deltaX) + float64(cosPhi*deltaY)
	xPrimeSquared := float64(xPrime * xPrime)
	yPrimeSquared := float64(yPrime * yPrime)
	radiusXSquared := float64(rx * rx)
	radiusYSquared := float64(ry * ry)
	stretch := xPrimeSquared/radiusXSquared + yPrimeSquared/radiusYSquared
	if stretch > 1 {
		scale := math.Sqrt(stretch)
		rx, ry = rx*scale, ry*scale
		radiusXSquared = float64(rx * rx)
		radiusYSquared = float64(ry * ry)
	}
	numerator := radiusXSquared*radiusYSquared - radiusXSquared*yPrimeSquared - radiusYSquared*xPrimeSquared
	denominator := radiusXSquared*yPrimeSquared + radiusYSquared*xPrimeSquared
	sign := 1.0
	if largeArc == sweep {
		sign = -1
	}
	factor := 0.0
	if denominator != 0 {
		factor = sign * math.Sqrt(math.Max(0, numerator/denominator))
	}
	cxPrime := factor * rx * yPrime / ry
	cyPrime := -factor * ry * xPrime / rx
	cx := float64(cosPhi*cxPrime) - float64(sinPhi*cyPrime) + (x1+x2)/2
	cy := float64(sinPhi*cxPrime) + float64(cosPhi*cyPrime) + (y1+y2)/2
	startX, startY := (xPrime-cxPrime)/rx, (yPrime-cyPrime)/ry
	endX, endY := (-xPrime-cxPrime)/rx, (-yPrime-cyPrime)/ry
	start := math.Atan2(startY, startX)
	delta := math.Atan2(float64(startX*endY)-float64(startY*endX), float64(startX*endX)+float64(startY*endY))
	if !sweep && delta > 0 {
		delta -= 2 * math.Pi
	}
	if sweep && delta < 0 {
		delta += 2 * math.Pi
	}
	segments := int(math.Ceil(math.Abs(delta) / (math.Pi / 2)))
	step := delta / float64(segments)
	for segment := 0; segment < segments; segment++ {
		angle1 := start + float64(segment)*step
		angle2 := angle1 + step
		curveScale := 4.0 / 3 * math.Tan((angle2-angle1)/4)
		point := func(angle float64) (float64, float64) {
			return cx + float64(rx*math.Cos(angle)*cosPhi) - float64(ry*math.Sin(angle)*sinPhi),
				cy + float64(rx*math.Cos(angle)*sinPhi) + float64(ry*math.Sin(angle)*cosPhi)
		}
		startCurveX, startCurveY := point(angle1)
		endCurveX, endCurveY := point(angle2)
		firstX := startCurveX + float64(curveScale*(float64(-rx*math.Sin(angle1)*cosPhi)-float64(ry*math.Cos(angle1)*sinPhi)))
		firstY := startCurveY + float64(curveScale*(float64(-rx*math.Sin(angle1)*sinPhi)+float64(ry*math.Cos(angle1)*cosPhi)))
		secondX := endCurveX - float64(curveScale*(float64(-rx*math.Sin(angle2)*cosPhi)-float64(ry*math.Cos(angle2)*sinPhi)))
		secondY := endCurveY - float64(curveScale*(float64(-rx*math.Sin(angle2)*sinPhi)+float64(ry*math.Cos(angle2)*cosPhi)))
		if segment == segments-1 {
			endCurveX, endCurveY = x2, y2
		}
		if err := path.CubicTo(firstX, firstY, secondX, secondY, endCurveX, endCurveY); err != nil {
			return err
		}
	}
	return nil
}
