package fetch

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// RFC 6265bis accepts dates with the month, day and year in different orders.
func cookieDate(value string) time.Time {
	var day, year, month int
	var clock string
	for _, part := range strings.FieldsFunc(value, func(r rune) bool {
		return r == '\t' || r >= 32 && r <= 47 || r >= 59 && r <= 64 || r >= 91 && r <= 96 || r >= 123 && r <= 126
	}) {
		if len(part) >= 3 && month == 0 {
			for i, label := range strings.Fields("jan feb mar apr may jun jul aug sep oct nov dec") {
				if strings.EqualFold(part[:3], label) {
					month = i + 1
					break
				}
			}
		}
		if clock == "" && strings.Count(part, ":") == 2 {
			clock = part
			continue
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			continue
		}
		if day == 0 && len(part) <= 2 {
			day = n
		} else if year == 0 && len(part) >= 2 && len(part) <= 4 {
			year = n
			if len(part) == 2 {
				if year >= 70 {
					year += 1900
				} else {
					year += 2000
				}
			}
		}
	}
	if year < 1601 || month == 0 || day == 0 {
		return time.Time{}
	}
	parsed, err := time.Parse("15:4:5", clock)
	if err != nil {
		return time.Time{}
	}
	date := time.Date(year, time.Month(month), day, parsed.Hour(), parsed.Minute(), parsed.Second(), 0, time.UTC)
	if date.Day() != day {
		return time.Time{}
	}
	return date
}

func cookieFields(raw string) *http.Cookie {
	pair, attrs, _ := strings.Cut(raw, ";")
	name, value, hasName := strings.Cut(pair, "=")
	if !hasName {
		value = name
		name = ""
	}
	name = strings.Trim(name, " \t")
	value = strings.Trim(value, " \t")
	if len(name)+len(value) > 4096 || name == "" && value == "" {
		return nil
	}
	for _, s := range []string{name, value} {
		for _, b := range s {
			if b < 32 || b == 127 {
				return nil
			}
		}
	}
	c := &http.Cookie{Name: name, Value: value}
	for attr := range strings.SplitSeq(attrs, ";") {
		key, val, _ := strings.Cut(attr, "=")
		val = strings.Trim(val, " \t")
		if len(val) > 1024 {
			continue
		}
		switch strings.ToLower(strings.Trim(key, " \t")) {
		case "domain":
			c.Domain = val
		case "path":
			c.Path = val
		case "secure":
			c.Secure = true
		case "httponly":
			c.HttpOnly = true
		case "partitioned":
			c.Partitioned = true
		case "samesite":
			switch strings.ToLower(val) {
			case "strict":
				c.SameSite = http.SameSiteStrictMode
			case "none":
				c.SameSite = http.SameSiteNoneMode
			case "lax":
				c.SameSite = http.SameSiteLaxMode
			default:
				c.SameSite = http.SameSiteDefaultMode
			}
		case "expires":
			if date := cookieDate(val); !date.IsZero() {
				c.Expires = date
			}
		case "max-age":
			digits := strings.TrimPrefix(val, "-")
			if digits == "" || strings.Trim(digits, "0123456789") != "" {
				continue
			}
			n, _ := strconv.ParseInt(val, 10, 64)
			if n <= 0 {
				c.MaxAge = -1
			} else {
				c.MaxAge = int(min(n, 400*86400))
			}
		}
	}
	return c
}
