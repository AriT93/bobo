package encoding

import (
	"strings"
	"testing"
)

func TestPrescan(t *testing.T) {
	for in, want := range map[string]*Encoding{
		`<meta charset=utf-8>`:                                                  UTF8,
		`<META CHARSET="ISO-8859-2">`:                                           ISO88592,
		`<meta/charset='koi8-r'/>`:                                              KOI8R,
		`<meta charset = shift_jis >`:                                           ShiftJIS,
		`<meta charset=utf-16le>`:                                               UTF8,
		`<meta charset=x-user-defined>`:                                         Windows1252,
		`<meta charset=iso-2022-kr>`:                                            Replacement,
		`<meta charset=nope>`:                                                   nil,
		`<meta charset=nope charset=gbk>`:                                       nil,
		`<meta charset=nope><meta charset=gbk>`:                                 GBK,
		`<meta http-equiv="Content-Type" content="text/html; charset=big5">`:    Big5,
		`<meta content="text/html;charset = 'euc-kr'" http-equiv=content-type>`: EUCKR,
		`<meta content="text/html; charset=big5">`:                              nil,
		`<meta http-equiv=refresh content="charset=big5">`:                      nil,
		`<!-- <meta charset=gbk> --><meta charset=big5>`:                        Big5,
		`<!--><meta charset=gbk>`:                                               GBK,
		`<!-- <meta charset=gbk>`:                                               nil,
		`<a title="<meta charset=gbk>"><meta charset=big5>`:                     Big5,
		`</p title=">"<meta charset=gbk>`:                                       nil,
		`<!doctype <meta charset=gbk>><meta charset=big5>`:                      Big5,
		`<meta charset=gbk`:                                                     nil,
		`<metaa charset=gbk>`:                                                   nil,
		`<?xml version="1.0" encoding="koi8-u"?><p>`:                            KOI8U,
		`<?xml version="1.0" encoding="utf-16"?>`:                               UTF8,
		`<?xml encoding="koi8-u"?><meta charset=gbk>`:                           GBK,
		`<?xml encoding="koi8 u"?>`:                                             nil,
		"<\x00?\x00x\x00m\x00l\x00":                                             UTF16LE,
		"\x00<\x00?\x00x\x00m\x00l":                                             UTF16BE,
		strings.Repeat(" ", PrescanLimit-20) + `<meta charset=gbk>`:             GBK,
		strings.Repeat(" ", PrescanLimit-10) + `<meta charset=gbk>`:             nil,
	} {
		if got := Prescan([]byte(in)); got != want {
			t.Errorf("Prescan(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestSniff(t *testing.T) {
	meta := []byte(`<meta charset=gbk>`)
	for _, c := range []struct {
		in   string
		opts SniffOptions
		want Sniffed
	}{
		{"\xef\xbb\xbf<meta charset=gbk>", SniffOptions{Label: "big5"}, Sniffed{UTF8, Certain, FromBOM}},
		{"\xff\xfe", SniffOptions{}, Sniffed{UTF16LE, Certain, FromBOM}},
		{string(meta), SniffOptions{Label: " Big5"}, Sniffed{Big5, Certain, FromTransport}},
		{string(meta), SniffOptions{Label: "nope"}, Sniffed{GBK, Tentative, FromMeta}},
		{"caf\u00e9", SniffOptions{}, Sniffed{Windows1252, Tentative, FromDefault}},
		{"caf\u00e9", SniffOptions{DetectUTF8: true}, Sniffed{UTF8, Tentative, FromContent}},
		{"caf\xc3", SniffOptions{DetectUTF8: true}, Sniffed{Windows1252, Tentative, FromDefault}},
		{"caf\u00e9 \xe2\x82", SniffOptions{DetectUTF8: true}, Sniffed{UTF8, Tentative, FromContent}},
		{"caf\xe9 au lait", SniffOptions{DetectUTF8: true}, Sniffed{Windows1252, Tentative, FromDefault}},
		{"ascii", SniffOptions{DetectUTF8: true, Default: ShiftJIS}, Sniffed{ShiftJIS, Tentative, FromDefault}},
	} {
		if got := Sniff([]byte(c.in), c.opts); got != c.want {
			t.Errorf("Sniff(%q, %+v) = %+v, want %+v", c.in, c.opts, got, c.want)
		}
	}
}

func FuzzPrescan(f *testing.F) {
	for _, s := range []string{
		`<meta http-equiv=content-type content="text/html; charset='big5'">`,
		`<!-- --><a b='c' d="e"></a><?xml encoding="gbk"?>`, `<?xml version="1.0" encoding='utf-8'?>`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		e := Prescan(b)
		if e != nil && e.utf16() && len(b) > 1 && b[0] != 0 && b[1] != 0 {
			t.Fatalf("%q declares %v", b, e)
		}
		if Prescan(b[:min(len(b), PrescanLimit)]) != e {
			t.Fatalf("%q: reads past the limit", b)
		}
		MetaCharset(string(b))
		Sniff(b, SniffOptions{DetectUTF8: true})
	})
}
