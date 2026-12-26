package wpt

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/AriT93/bobo/engine/encoding"
	weburl "github.com/AriT93/bobo/engine/url"
	"github.com/AriT93/bobo/internal/conformance"
)

// Encoding runs the data of the WPT encoding tests in dir, without a browser,
// against engine/encoding and engine/url. urlDir is the checkout with
// url/resources.
//
//   - labels: every label of resources/encodings.js
//   - index: every entry of the index files, decoded and encoded
//   - chars: every character of the legacy-mb *_chars*.html pages
//   - cases: the inputs and expected outputs that the script tests write out
func Encoding(dir, urlDir string, f conformance.Filter) ([]conformance.Report, error) {
	s := &encodingSuite{dir: filepath.Join(dir, "encoding")}
	var reports []conformance.Report
	for _, r := range []struct {
		name string
		run  func()
	}{
		{"labels", s.labels},
		{"index", s.index},
		{"chars", s.chars},
		{"cases", func() { s.decodeCases(); s.encodeCases(urlDir) }},
	} {
		s.cases = nil
		r.run()
		if s.err != nil {
			return nil, fmt.Errorf("wpt encoding %s: %w", r.name, s.err)
		}
		reports = append(reports, conformance.Report{
			Suite: "wpt-encoding-" + r.name + "/bobo", Commit: conformance.WPT.Commit, Cases: filtered(s.cases, f),
		})
	}
	return reports, nil
}

type encodingSuite struct {
	dir   string
	cases []conformance.Case
	err   error // the first file that could not be read
}

func (s *encodingSuite) add(id string, body func() error) {
	s.cases = append(s.cases, try(id, body))
}

func (s *encodingSuite) read(name string) string {
	data, err := os.ReadFile(filepath.Join(s.dir, filepath.FromSlash(name)))
	if err != nil && s.err == nil {
		s.err = err
	}
	return string(data)
}

// value reads the literal that follows marker in a file.
func (s *encodingSuite) value(name, marker string, vars map[string]any) any {
	src := s.read(name)
	i := strings.Index(src, marker)
	if i < 0 {
		if s.err == nil {
			s.err = fmt.Errorf("%s: no %q", name, marker)
		}
		return nil
	}
	l := literal{src: src, i: i + len(marker), vars: vars}
	v, err := l.value()
	if err != nil && s.err == nil {
		s.err = fmt.Errorf("%s: %w", name, err)
	}
	return v
}

// calls returns the arguments of every call of fn that starts a line and whose
// first argument begins with open.
func (s *encodingSuite) calls(name, fn, open string) [][]any {
	src := s.read(name)
	var out [][]any
	re := regexp.MustCompile(`(?m)^[ \t]*` + fn + `\(` + regexp.QuoteMeta(open))
	for _, m := range re.FindAllStringIndex(src, -1) {
		l := literal{src: src, i: m[1] - len(open)}
		var args []any
		for !l.next(')') {
			v, err := l.value()
			if err != nil {
				if s.err == nil {
					s.err = fmt.Errorf("%s: %w", name, err)
				}
				return nil
			}
			args = append(args, v)
			l.next(',')
		}
		out = append(out, args)
	}
	if len(out) == 0 && s.err == nil {
		s.err = fmt.Errorf("%s: no calls of %s", name, fn)
	}
	return out
}

func list(v any) []any            { a, _ := v.([]any); return a }
func object(v any) map[string]any { m, _ := v.(map[string]any); return m }
func text(v any) string           { s, _ := v.(string); return s }
func number(v any) int            { n, _ := v.(int); return n }

func byteList(v any) []byte {
	var out []byte
	for _, n := range list(v) {
		out = append(out, byte(number(n)))
	}
	return out
}

func codePoints(v any) string {
	var out []rune
	for _, n := range list(v) {
		out = append(out, rune(number(n)))
	}
	return string(out)
}

func lookup(label string) (*encoding.Encoding, error) {
	e, ok := encoding.Lookup(label)
	if !ok {
		return nil, fmt.Errorf("unknown label %q", label)
	}
	return e, nil
}

func decodes(label string, in []byte, want string) error {
	e, err := lookup(label)
	if err != nil {
		return err
	}
	got, err := e.NewDecoder(encoding.DecoderOptions{}).Decode(nil, in, false)
	if err != nil || string(got) != want {
		return fmt.Errorf("decode % x = %+q, %v; want %+q", in, got, err, want)
	}
	return nil
}

func rejects(label string, in []byte) error {
	e, err := lookup(label)
	if err != nil {
		return err
	}
	if got, err := e.NewDecoder(encoding.DecoderOptions{Fatal: true}).Decode(nil, in, false); err == nil {
		return fmt.Errorf("decode % x = %+q, want an error", in, got)
	}
	return nil
}

func encodes(label, in string, want []byte) error {
	e, err := lookup(label)
	if err != nil {
		return err
	}
	got, err := e.NewEncoder(encoding.EncodeFatal).Encode(nil, in, false)
	if err != nil || string(got) != string(want) {
		return fmt.Errorf("encode %+q = % x, %v; want % x", in, got, err, want)
	}
	return nil
}

func (s *encodingSuite) encodingsTable() []any {
	return list(s.value("resources/encodings.js", "const encodings_table =", nil))
}

func (s *encodingSuite) labels() {
	for _, group := range s.encodingsTable() {
		for _, e := range list(object(group)["encodings"]) {
			name := text(object(e)["name"])
			for _, l := range list(object(e)["labels"]) {
				label := text(l)
				s.add(label+" => "+name, func() error {
					for _, in := range []string{label, strings.ToUpper(label), "\t\n\f\r " + label + " \r\f\n\t"} {
						if got, ok := encoding.Lookup(in); !ok || got.Name() != name {
							return fmt.Errorf("Lookup(%q) = %v", in, got)
						}
					}
					_, err := encoding.NewTextDecoder(label, encoding.DecoderOptions{})
					if (err != nil) != (name == "replacement") {
						return fmt.Errorf("TextDecoder: %v", err)
					}
					return nil
				})
			}
		}
	}
}

// pointerBytes is the byte sequence that the encoder of the standard writes for
// a pointer.
var pointerBytes = map[string]func(int) []byte{
	"Big5": func(p int) []byte {
		t := p % 157
		if t < 0x3f {
			return []byte{byte(p/157 + 0x81), byte(t + 0x40)}
		}
		return []byte{byte(p/157 + 0x81), byte(t + 0x62)}
	},
	"EUC-KR": func(p int) []byte { return []byte{byte(p/190 + 0x81), byte(p%190 + 0x41)} },
	"EUC-JP": func(p int) []byte { return []byte{byte(p/94 + 0xa1), byte(p%94 + 0xa1)} },
	"ISO-2022-JP": func(p int) []byte {
		return []byte{0x1b, '$', 'B', byte(p/94 + 0x21), byte(p%94 + 0x21), 0x1b, '(', 'B'}
	},
	"Shift_JIS": func(p int) []byte {
		lead, trail := p/188, p%188
		if lead < 0x1f {
			lead += 0x81
		} else {
			lead += 0xc1
		}
		if trail < 0x3f {
			return []byte{byte(lead), byte(trail + 0x40)}
		}
		return []byte{byte(lead), byte(trail + 0x41)}
	},
}

// encoderPointer is which pointer of a code point the encoder uses, from the
// pointers that have it in ascending order, or -1.
func encoderPointer(label string, r rune, pointers []int) int {
	switch label {
	case "Big5":
		pointers = slices.DeleteFunc(slices.Clone(pointers), func(p int) bool { return p < (0xa1-0x81)*157 })
		if len(pointers) > 0 && strings.ContainsRune("\u2550\u255e\u2561\u256a\u5341\u5345", r) {
			return pointers[len(pointers)-1]
		}
	case "Shift_JIS":
		pointers = slices.DeleteFunc(slices.Clone(pointers), func(p int) bool { return p >= 8272 && p <= 8835 })
	}
	if len(pointers) == 0 {
		return -1
	}
	return pointers[0]
}

func (s *encodingSuite) index() {
	for _, x := range []struct{ file, variable, label string }{
		{"legacy-mb-tchinese/big5/big5_index.js", "big5", "Big5"},
		{"legacy-mb-korean/euc-kr/euckr_index.js", "euckr", "EUC-KR"},
		{"legacy-mb-japanese/euc-jp/jis0208_index.js", "jis0208", "EUC-JP"},
		{"legacy-mb-japanese/iso-2022-jp/jis0208_index.js", "jis0208", "ISO-2022-JP"},
		{"legacy-mb-japanese/shift_jis/jis0208_index.js", "jis0208", "Shift_JIS"},
		{"legacy-mb-japanese/euc-jp/jis0212_index.js", "jis0212", "jis0212"},
	} {
		table := list(s.value(x.file, "var "+x.variable+" =", nil))
		pointers := map[rune][]int{}
		for p, v := range table {
			if v != nil {
				pointers[rune(number(v))] = append(pointers[rune(number(v))], p)
			}
		}
		for p, v := range table {
			// EUC-JP and ISO-2022-JP cannot reach beyond 94 rows.
			if v == nil || (x.label == "EUC-JP" || x.label == "ISO-2022-JP") && p >= 94*94 {
				continue
			}
			r := rune(number(v))
			id := fmt.Sprintf("%s %s %d", x.label, x.variable, p)
			if x.label == "jis0212" {
				// Only the EUC-JP decoder has it.
				s.add(id+" decode", func() error {
					return decodes("EUC-JP", append([]byte{0x8f}, pointerBytes["EUC-JP"](p)...), string(r))
				})
				continue
			}
			s.add(id+" decode", func() error { return decodes(x.label, pointerBytes[x.label](p), string(r)) })
			if encoderPointer(x.label, r, pointers[r]) == p {
				s.add(id+" encode", func() error { return encodes(x.label, string(r), pointerBytes[x.label](p)) })
			}
		}
	}
	single := object(s.value("resources/single-byte-decoder.js", "singleByteIndexes =", nil))
	names := make([]string, 0, len(single))
	for name := range single {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		for i, v := range list(single[name]) {
			b := []byte{byte(0x80 + i)}
			id := fmt.Sprintf("%s 0x%X", name, b[0])
			if v == nil {
				s.add(id+" decode", func() error {
					if err := decodes(name, b, "\ufffd"); err != nil {
						return err
					}
					return rejects(name, b)
				})
				continue
			}
			r := string(rune(number(v)))
			s.add(id+" decode", func() error { return decodes(name, b, r) })
			s.add(id+" encode", func() error { return encodes(name, r, b) })
		}
	}
}

var (
	spanPattern = regexp.MustCompile(`<span data-cp="([0-9A-Fa-f]+)" data-bytes="([0-9A-Fa-f ]+)"`)
	charset     = regexp.MustCompile(`<meta charset="([^"]+)"`)
)

// The encoders write these as another character's bytes.
var folded = map[string]map[rune]rune{
	"EUC-JP":      {0xa5: '\\', 0x203e: '~', 0x2212: 0xff0d},
	"Shift_JIS":   {0xa5: '\\', 0x203e: '~', 0x2212: 0xff0d},
	"ISO-2022-JP": {0x2212: 0xff0d},
}

// chars checks the pages that WPT generated by encoding characters: each span
// names a code point and the bytes it encodes to.
func (s *encodingSuite) chars() {
	pages, err := filepath.Glob(filepath.Join(s.dir, "legacy-mb-*", "*", "*_chars*.html"))
	if err != nil || len(pages) == 0 {
		s.err = fmt.Errorf("no character pages: %v", err)
		return
	}
	for _, page := range pages {
		name, err := filepath.Rel(s.dir, page)
		if err != nil {
			s.err = err
			return
		}
		name = filepath.ToSlash(name)
		src := s.read(name)
		label := charset.FindStringSubmatch(src)
		spans := spanPattern.FindAllStringSubmatch(src, -1)
		if label == nil {
			s.err = fmt.Errorf("%s: no charset", name)
			return
		}
		for _, span := range spans {
			s.add(name+" U+"+span[1], func() error {
				cp, err := strconv.ParseUint(span[1], 16, 32)
				if err != nil {
					return err
				}
				var b []byte
				for _, h := range strings.Fields(span[2]) {
					n, err := strconv.ParseUint(h, 16, 8)
					if err != nil {
						return err
					}
					b = append(b, byte(n))
				}
				e, err := lookup(label[1])
				if err != nil {
					return err
				}
				r := rune(cp)
				if f, ok := folded[e.Name()][r]; ok {
					r = f
				}
				if e == encoding.ISO2022JP && r >= 0xff61 && r <= 0xff9f {
					// Written as fullwidth, which has no single code point here.
					return encodes(label[1], string(rune(cp)), b)
				}
				// The standard's encoders write neither JIS X 0212 nor the Big5
				// extensions on the extra page; only decoding applies.
				decodeOnly := e == encoding.EUCJP && b[0] == 0x8f || strings.HasSuffix(name, "big5_chars_extra.html")
				if !decodeOnly {
					if err := encodes(label[1], string(rune(cp)), b); err != nil {
						return err
					}
				}
				return decodes(label[1], b, string(r))
			})
		}
	}
}

func (s *encodingSuite) decodeCases() {
	calls := func(name, label string) {
		for i, a := range s.calls(name, "decode", "[") {
			if len(a) < 2 {
				continue
			}
			s.add(fmt.Sprintf("%s #%d %s", name, i+1, text(a[len(a)-1])), func() error {
				return decodes(label, byteList(a[0]), text(a[1]))
			})
		}
	}
	calls("iso-2022-jp-decoder.any.js", "iso-2022-jp")
	calls("legacy-mb-schinese/gb18030/gb18030-decoder.any.js", "gb18030")
	calls("legacy-mb-schinese/gb18030/gb18030-decoder.any.js", "gbk")

	gbk := "legacy-mb-schinese/gbk/gbk-decoder.any.js"
	codes := list(s.value(gbk, "const codePoints =", nil))
	for i, v := range list(s.value(gbk, "const gbkPointers =", nil)) {
		p := number(v)
		s.add(fmt.Sprintf("%s pointer %d", gbk, p), func() error {
			trail := p%190 + 0x40
			if p%190 >= 0x3f {
				trail++
			}
			return decodes("gbk", []byte{byte(p/190 + 0x81), byte(trail)}, string(rune(number(codes[i]))))
		})
	}

	name := "textdecoder-fatal.any.js"
	for i, c := range list(s.value(name, "var bad =", nil)) {
		c := object(c)
		s.add(fmt.Sprintf("%s #%d %s %s", name, i+1, text(c["encoding"]), text(c["name"])), func() error {
			return rejects(text(c["encoding"]), byteList(c["input"]))
		})
	}

	name = "textdecoder-mistakes.any.js"
	for i, c := range list(s.value(name, "const invalid8 =", nil)) {
		c := object(c)
		s.add(fmt.Sprintf("%s utf-8 #%d", name, i+1), func() error {
			return decodes("utf-8", byteList(c["bytes"]), codePoints(c["charcodes"]))
		})
	}
	for i, c := range list(s.value(name, "const invalid16 =", nil)) {
		c := object(c)
		for _, label := range []string{"utf-16le", "utf-16be"} {
			s.add(fmt.Sprintf("%s %s #%d", name, label, i+1), func() error {
				var in []byte
				for _, u := range list(c["invalid"]) {
					lo, hi := byte(number(u)), byte(number(u)>>8)
					if label == "utf-16be" {
						lo, hi = hi, lo
					}
					in = append(in, lo, hi)
				}
				return decodes(label, in, codePoints(c["replaced"]))
			})
		}
	}
	fixtures := object(s.value(name, "const fixtures =", map[string]any{"r": 0xfffd}))
	for label, m := range fixtures {
		for offset, cp := range object(m) {
			s.add(fmt.Sprintf("%s %s %s", name, label, offset), func() error {
				n, err := strconv.Atoi(offset)
				if err != nil {
					return err
				}
				in := []byte{byte(n)}
				if number(cp) == 0xfffd {
					if err := rejects(label, in); err != nil {
						return err
					}
				}
				return decodes(label, in, string(rune(number(cp))))
			})
		}
	}

	name = "textdecoder-byte-order-marks.any.js"
	want := text(s.value(name, "var string =", nil))
	for _, c := range list(s.value(name, "var testCases =", nil)) {
		c := object(c)
		label := text(c["encoding"])
		s.add(name+" "+label, func() error {
			if err := decodes(label, byteList(c["bytes"]), want); err != nil {
				return err
			}
			return decodes(label, append(byteList(c["bom"]), byteList(c["bytes"])...), want)
		})
	}

	name = "textdecoder-streaming.any.js"
	want = text(s.value(name, "var string =", nil))
	octets := object(s.value(name, "var octets =", nil))
	for label, v := range octets {
		for size := 1; size <= 5; size++ {
			s.add(fmt.Sprintf("%s %s %d", name, label, size), func() error {
				e, err := lookup(label)
				if err != nil {
					return err
				}
				d := e.NewDecoder(encoding.DecoderOptions{})
				var got []byte
				for chunk := range slices.Chunk(byteList(v), size) {
					if got, err = d.Decode(got, chunk, true); err != nil {
						return err
					}
				}
				if got, err = d.Decode(got, nil, false); err != nil || string(got) != want {
					return fmt.Errorf("got %+q, %v; want %+q", got, err, want)
				}
				return nil
			})
		}
	}
}

func (s *encodingSuite) encodeCases(urlDir string) {
	name := "encodeInto.any.js"
	for i, c := range list(s.value(name, "\n\n", nil)) {
		c := object(c)
		s.add(fmt.Sprintf("%s #%d %+q", name, i+1, text(c["input"])), func() error {
			dst := make([]byte, number(c["destinationLength"]))
			read, written := encoding.EncodeInto(dst, text(c["input"]))
			if read != number(c["read"]) || string(dst[:written]) != string(byteList(c["written"])) {
				return fmt.Errorf("read %d, wrote % x", read, dst[:written])
			}
			return nil
		})
	}
	for _, t := range []struct{ file, marker string }{
		{"api-surrogates-utf8.any.js", "var badStrings ="},
		{"textencoder-utf16-surrogates.any.js", "var bad ="},
	} {
		for i, c := range list(s.value(t.file, t.marker, nil)) {
			c := object(c)
			s.add(fmt.Sprintf("%s #%d %s", t.file, i+1, text(c["name"])), func() error {
				got := encoding.EncodeUTF8(text(c["input"]))
				if want := byteList(c["expected"]); len(want) > 0 {
					if string(got) != string(want) {
						return fmt.Errorf("encoded % x", got)
					}
					return decodes("utf-8", got, text(c["decoded"]))
				}
				return decodes("utf-8", got, text(c["expected"]))
			})
		}
	}

	// These set the query of a URL in a document of the encoding.
	query := func(id, label, in, want, around string) {
		s.add(id, func() error {
			e, err := lookup(label)
			if err != nil {
				return err
			}
			u, err := weburl.ParseWithEncoding("https://example.com/?"+around+in+around, nil, e)
			if err != nil {
				return err
			}
			if got := strings.TrimPrefix(u.Search(), "?"); got != around+want+around {
				return fmt.Errorf("query %q, want %q", got, around+want+around)
			}
			return nil
		})
	}
	for _, t := range []struct{ file, label, around string }{
		{"legacy-mb-schinese/gb18030/gb18030-encoder.html", "gb18030", ""},
		{"legacy-mb-schinese/gbk/gbk-encoder.html", "gbk", ""},
		{"iso-2022-jp-encoder.html", "iso-2022-jp", ""},
		{"big5-encoder.html", "big5", "X"},
	} {
		for i, a := range s.calls(t.file, "encode", `"`) {
			if len(a) < 2 {
				continue
			}
			query(fmt.Sprintf("%s #%d %+q", t.file, i+1, text(a[0])), t.label, text(a[0]), text(a[1]), t.around)
		}
	}
	name = "legacy-mb-schinese/gb18030/resources/ranges.js"
	for i, r := range list(s.value(name, "const ranges =", nil)) {
		r := list(r)
		if len(r) < 2 {
			continue
		}
		p := number(r[0])
		// The page writes the pointer as the query it expects.
		want := fmt.Sprintf("%%%02X%c%%%02X%c", p/12600+0x81, p%12600/1260+0x30, p%1260/10+0x81, p%10+0x30)
		query(fmt.Sprintf("%s #%d", name, i+1), "gb18030", text(r[1]), want, "")
	}

	data, err := os.ReadFile(filepath.Join(urlDir, filepath.FromSlash("url/resources/percent-encoding.json")))
	if err != nil {
		s.err = err
		return
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		s.err = err
		return
	}
	for i, m := range objects(raw) {
		var t struct {
			Input  string
			Output map[string]string
		}
		if err := json.Unmarshal(m, &t); err != nil {
			s.err = err
			return
		}
		for label, want := range t.Output {
			query(fmt.Sprintf("percent-encoding.json #%d %s", i+1, label), label, t.Input, want, "")
		}
	}
}
