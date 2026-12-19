package export

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// momentDate formats the supported Moment.js tokens using t's time zone and
// Moment's default English locale.
func momentDate(format string, t time.Time) (string, error) {
	day, month, hour := t.Day(), int(t.Month()), t.Hour()
	weekday := t.Weekday().String()
	isoYear, isoWeek := t.ISOWeek()
	// The English locale starts weeks on Sunday, with January 1 in week 1.
	weekYear := t.AddDate(0, 0, 6-int(t.Weekday())).Year()
	values := map[string]string{
		"YYYY": t.Format("2006"), "YY": t.Format("06"),
		"MMMM": t.Month().String(), "MMM": t.Format("Jan"), "MM": t.Format("01"), "M": strconv.Itoa(month),
		"DDDD": fmt.Sprintf("%03d", t.YearDay()), "DDD": strconv.Itoa(t.YearDay()),
		"DD": t.Format("02"), "D": strconv.Itoa(day), "Do": ordinalDay(day),
		"dddd": weekday, "ddd": weekday[:3], "dd": weekday[:2], "d": strconv.Itoa(int(t.Weekday())),
		"HH": t.Format("15"), "H": strconv.Itoa(hour), "hh": t.Format("03"), "h": t.Format("3"),
		"mm": t.Format("04"), "ss": t.Format("05"), "A": t.Format("PM"), "a": t.Format("pm"),
		"Q": strconv.Itoa((month-1)/3 + 1), "W": strconv.Itoa(isoWeek), "WW": fmt.Sprintf("%02d", isoWeek),
		"gggg": fmt.Sprintf("%04d", weekYear), "GGGG": fmt.Sprintf("%04d", isoYear),
	}

	var out strings.Builder
	for len(format) > 0 {
		c := format[0]
		switch {
		case c == '[':
			literal, rest, ok := strings.Cut(format[1:], "]")
			if !ok {
				return "", fmt.Errorf("unclosed Moment literal %q", format)
			}
			out.WriteString(literal)
			format = rest
		case c == ']' || c == '\\':
			return "", fmt.Errorf("unsupported Moment format token %q", string(c))
		case c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z':
			n := 1
			for n < len(format) && format[n] == c {
				n++
			}
			// Moment ordinals combine a base token with an o.
			if n < len(format) && format[n] == 'o' {
				n++
			}
			token := format[:n]
			value, ok := values[token]
			if !ok {
				return "", fmt.Errorf("unsupported Moment format token %q", token)
			}
			out.WriteString(value)
			format = format[n:]
		default:
			out.WriteByte(c)
			format = format[1:]
		}
	}
	return out.String(), nil
}

func ordinalDay(day int) string {
	suffix := "th"
	if day < 11 || day > 13 {
		switch day % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return strconv.Itoa(day) + suffix
}
