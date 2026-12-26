package encoding

import (
	"strings"

	"golang.org/x/text/encoding/charmap"
)

// The single-byte encodings.
var (
	IBM866      = legacy("IBM866", charmap.CodePage866)
	ISO88592    = legacy("ISO-8859-2", charmap.ISO8859_2)
	ISO88593    = legacy("ISO-8859-3", charmap.ISO8859_3)
	ISO88594    = legacy("ISO-8859-4", charmap.ISO8859_4)
	ISO88595    = legacy("ISO-8859-5", charmap.ISO8859_5)
	ISO88596    = legacy("ISO-8859-6", charmap.ISO8859_6)
	ISO88597    = legacy("ISO-8859-7", charmap.ISO8859_7)
	ISO88598    = legacy("ISO-8859-8", charmap.ISO8859_8)
	ISO88598I   = legacy("ISO-8859-8-I", charmap.ISO8859_8)
	ISO885910   = legacy("ISO-8859-10", charmap.ISO8859_10)
	ISO885913   = legacy("ISO-8859-13", charmap.ISO8859_13)
	ISO885914   = legacy("ISO-8859-14", charmap.ISO8859_14)
	ISO885915   = legacy("ISO-8859-15", charmap.ISO8859_15)
	ISO885916   = legacy("ISO-8859-16", charmap.ISO8859_16)
	KOI8R       = legacy("KOI8-R", charmap.KOI8R)
	KOI8U       = legacy("KOI8-U", charmap.KOI8U)
	Macintosh   = legacy("macintosh", charmap.Macintosh)
	Windows874  = legacy("windows-874", charmap.Windows874)
	Windows1250 = legacy("windows-1250", charmap.Windows1250)
	Windows1251 = legacy("windows-1251", charmap.Windows1251)
	Windows1252 = legacy("windows-1252", charmap.Windows1252)
	Windows1253 = legacy("windows-1253", charmap.Windows1253)
	Windows1254 = legacy("windows-1254", charmap.Windows1254)
	Windows1255 = legacy("windows-1255", charmap.Windows1255)
	Windows1256 = legacy("windows-1256", charmap.Windows1256)
	Windows1257 = legacy("windows-1257", charmap.Windows1257)
	Windows1258 = legacy("windows-1258", charmap.Windows1258)
	MacCyrillic = legacy("x-mac-cyrillic", charmap.MacintoshCyrillic)
)

// The labels of https://encoding.spec.whatwg.org/#names-and-labels. The
// index in x/text is older than the standard, so this one is complete.
var labels = func() map[string]*Encoding {
	m := map[string]*Encoding{}
	for _, l := range []struct {
		enc    *Encoding
		labels string
	}{
		{UTF8, "unicode-1-1-utf-8 unicode11utf8 unicode20utf8 utf-8 utf8 x-unicode20utf8"},
		{IBM866, "866 cp866 csibm866 ibm866"},
		{ISO88592, "csisolatin2 iso-8859-2 iso-ir-101 iso8859-2 iso88592 iso_8859-2 iso_8859-2:1987 l2 latin2"},
		{ISO88593, "csisolatin3 iso-8859-3 iso-ir-109 iso8859-3 iso88593 iso_8859-3 iso_8859-3:1988 l3 latin3"},
		{ISO88594, "csisolatin4 iso-8859-4 iso-ir-110 iso8859-4 iso88594 iso_8859-4 iso_8859-4:1988 l4 latin4"},
		{ISO88595, "csisolatincyrillic cyrillic iso-8859-5 iso-ir-144 iso8859-5 iso88595 iso_8859-5 iso_8859-5:1988"},
		{ISO88596, "arabic asmo-708 csiso88596e csiso88596i csisolatinarabic ecma-114 iso-8859-6 iso-8859-6-e iso-8859-6-i iso-ir-127 iso8859-6 iso88596 iso_8859-6 iso_8859-6:1987"},
		{ISO88597, "csisolatingreek ecma-118 elot_928 greek greek8 iso-8859-7 iso-ir-126 iso8859-7 iso88597 iso_8859-7 iso_8859-7:1987 sun_eu_greek"},
		{ISO88598, "csiso88598e csisolatinhebrew hebrew iso-8859-8 iso-8859-8-e iso-ir-138 iso8859-8 iso88598 iso_8859-8 iso_8859-8:1988 visual"},
		{ISO88598I, "csiso88598i iso-8859-8-i logical"},
		{ISO885910, "csisolatin6 iso-8859-10 iso-ir-157 iso8859-10 iso885910 l6 latin6"},
		{ISO885913, "iso-8859-13 iso8859-13 iso885913"},
		{ISO885914, "iso-8859-14 iso8859-14 iso885914"},
		{ISO885915, "csisolatin9 iso-8859-15 iso8859-15 iso885915 iso_8859-15 l9"},
		{ISO885916, "iso-8859-16"},
		{KOI8R, "cskoi8r koi koi8 koi8-r koi8_r"},
		{KOI8U, "koi8-ru koi8-u"},
		{Macintosh, "csmacintosh mac macintosh x-mac-roman"},
		{Windows874, "dos-874 iso-8859-11 iso8859-11 iso885911 tis-620 windows-874"},
		{Windows1250, "cp1250 windows-1250 x-cp1250"},
		{Windows1251, "cp1251 windows-1251 x-cp1251"},
		{Windows1252, "ansi_x3.4-1968 ascii cp1252 cp819 csisolatin1 ibm819 iso-8859-1 iso-ir-100 iso8859-1 iso88591 iso_8859-1 iso_8859-1:1987 l1 latin1 us-ascii windows-1252 x-cp1252"},
		{Windows1253, "cp1253 windows-1253 x-cp1253"},
		{Windows1254, "cp1254 csisolatin5 iso-8859-9 iso-ir-148 iso8859-9 iso88599 iso_8859-9 iso_8859-9:1989 l5 latin5 windows-1254 x-cp1254"},
		{Windows1255, "cp1255 windows-1255 x-cp1255"},
		{Windows1256, "cp1256 windows-1256 x-cp1256"},
		{Windows1257, "cp1257 windows-1257 x-cp1257"},
		{Windows1258, "cp1258 windows-1258 x-cp1258"},
		{MacCyrillic, "x-mac-cyrillic x-mac-ukrainian"},
		{GBK, "chinese csgb2312 csiso58gb231280 gb2312 gb_2312 gb_2312-80 gbk iso-ir-58 x-gbk"},
		{GB18030, "gb18030"},
		{Big5, "big5 big5-hkscs cn-big5 csbig5 x-x-big5"},
		{EUCJP, "cseucpkdfmtjapanese euc-jp x-euc-jp"},
		{ISO2022JP, "csiso2022jp iso-2022-jp"},
		{ShiftJIS, "csshiftjis ms932 ms_kanji shift-jis shift_jis sjis windows-31j x-sjis"},
		{EUCKR, "cseuckr csksc56011987 euc-kr iso-ir-149 korean ks_c_5601-1987 ks_c_5601-1989 ksc5601 ksc_5601 windows-949"},
		{Replacement, "csiso2022kr hz-gb-2312 iso-2022-cn iso-2022-cn-ext iso-2022-kr replacement"},
		{UTF16BE, "unicodefffe utf-16be"},
		{UTF16LE, "csunicode iso-10646-ucs-2 ucs-2 unicode unicodefeff utf-16 utf-16le"},
		{UserDefined, "x-user-defined"},
	} {
		for _, label := range strings.Fields(l.labels) {
			m[label] = l.enc
		}
	}
	return m
}()

// Lookup is the standard's "get an encoding" from a label. It ignores ASCII
// case and surrounding ASCII whitespace.
func Lookup(label string) (*Encoding, bool) {
	label = strings.Trim(label, "\t\n\f\r ")
	// The longest label is shorter than this.
	if len(label) > 32 {
		return nil, false
	}
	b := []byte(label)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	e, ok := labels[string(b)]
	return e, ok
}
