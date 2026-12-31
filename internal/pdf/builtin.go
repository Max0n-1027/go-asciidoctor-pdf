package pdf

import (
	"bufio"
	"bytes"
	"strconv"
	"strings"
	"unicode/utf8"
)

// builtinFonts は PDF の標準 14 フォントの名前です。
var builtinFonts = map[string]bool{
	"Courier": true, "Courier-Bold": true, "Courier-Oblique": true, "Courier-BoldOblique": true,
	"Helvetica": true, "Helvetica-Bold": true, "Helvetica-Oblique": true, "Helvetica-BoldOblique": true,
	"Times-Roman": true, "Times-Bold": true, "Times-Italic": true, "Times-BoldItalic": true,
	"Symbol": true, "ZapfDingbats": true,
}

// IsBuiltinFont は名前が標準 14 フォントのいずれかと一致するかどうかを返します。
func IsBuiltinFont(name string) bool { return builtinFonts[name] }

// win1252 は Windows-1252 の 0x80〜0x9F に対応する文字です (0 は未定義)。
var win1252 = [32]rune{
	0x20AC, 0, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021, 0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0, 0x017D, 0,
	0, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014, 0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0, 0x017E, 0x0178,
}

// winAnsiNames は WinAnsiEncoding の 0x20 以降のグリフ名です。同じ名前が重複する箇所も Prawn の表に合わせています。
var winAnsiNames = strings.Fields(`
space exclam quotedbl numbersign dollar percent ampersand quotesingle parenleft parenright asterisk plus comma hyphen period slash
zero one two three four five six seven eight nine colon semicolon less equal greater question
at A B C D E F G H I J K L M N O P Q R S T U V W X Y Z bracketleft backslash bracketright asciicircum underscore
grave a b c d e f g h i j k l m n o p q r s t u v w x y z braceleft bar braceright asciitilde .notdef
Euro .notdef quotesinglbase florin quotedblbase ellipsis dagger daggerdbl circumflex perthousand Scaron guilsinglleft OE .notdef Zcaron .notdef
.notdef quoteleft quoteright quotedblleft quotedblright bullet endash emdash tilde trademark scaron guilsinglright oe .notdef zcaron ydieresis
space exclamdown cent sterling currency yen brokenbar section dieresis copyright ordfeminine guillemotleft logicalnot hyphen registered macron
degree plusminus twosuperior threesuperior acute mu paragraph periodcentered cedilla onesuperior ordmasculine guillemotright onequarter onehalf threequarters questiondown
Agrave Aacute Acircumflex Atilde Adieresis Aring AE Ccedilla Egrave Eacute Ecircumflex Edieresis Igrave Iacute Icircumflex Idieresis
Eth Ntilde Ograve Oacute Ocircumflex Otilde Odieresis multiply Oslash Ugrave Uacute Ucircumflex Udieresis Yacute Thorn germandbls
agrave aacute acircumflex atilde adieresis aring ae ccedilla egrave eacute ecircumflex edieresis igrave iacute icircumflex idieresis
eth ntilde ograve oacute ocircumflex otilde odieresis divide oslash ugrave uacute ucircumflex udieresis yacute thorn ydieresis`)

// ParseAFM は標準 14 フォントのメトリクス (AFM) を解析します。文字コード (Windows-1252) をグリフ ID として扱います。
func ParseAFM(data []byte) *Font {
	f := &Font{UnitsPerEm: 1000, builtin: true, used: map[uint16]rune{}, cmap: map[rune]uint16{}, advances: make([]uint16, 256), kern: map[uint32]int16{}}
	for code := 0; code < 256; code++ {
		r := rune(code)
		if code >= 0x80 && code < 0xA0 {
			if r = win1252[code-0x80]; r == 0 {
				continue
			}
		}
		f.cmap[r] = uint16(code)
	}
	widths := map[string]uint16{}
	// カーニングの対象になるのは、同じ名前のグリフのうち最後の文字コードだけ (Prawn と同じ)
	codes := map[string]uint16{}
	for i, name := range winAnsiNames {
		codes[name] = uint16(i + 0x20)
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		num := func(i int) int {
			if i >= len(fields) {
				return 0
			}
			v, _ := strconv.Atoi(fields[i])
			return v
		}
		switch fields[0] {
		case "FontName":
			f.PSName = fields[1]
		case "CharacterSet":
			f.symbolic = fields[1] == "Special"
		case "FontBBox":
			f.BBox = [4]int{num(1), num(2), num(3), num(4)}
		case "Ascender":
			f.Ascent = num(1)
		case "Descender":
			f.Descent = num(1)
		case "C":
			// C 32 ; WX 278 ; N space ; B 0 0 0 0 ;
			if len(fields) > 7 && fields[3] == "WX" && fields[6] == "N" {
				widths[fields[7]] = uint16(num(4))
			}
		case "KPX":
			if len(fields) > 3 {
				l, okL := codes[fields[1]]
				r, okR := codes[fields[2]]
				if okL && okR {
					f.kern[uint32(l)<<16|uint32(r)] = int16(num(3))
				}
			}
		}
	}
	for i, name := range winAnsiNames {
		f.advances[i+0x20] = widths[name]
	}
	f.LineGap = f.BBox[3] - f.BBox[1] - (f.Ascent - f.Descent)
	return f
}

// Builtin は標準 14 フォントかどうかを返します。
func (f *Font) Builtin() bool { return f.builtin }

// win1252Fallbacks は Windows-1252 にない文字のうち、警告なしで置き換えるものです。
var win1252Fallbacks = map[rune]string{
	0x200B: "", 0x202F: "\u00A0", 0x2009: " ", 0x2063: "\u00AD", 0x25E6: "-", 0x25AA: "\u00B7",
}

// Normalize は標準 14 フォントで表せる文字だけになるようにテキストを置き換えます。
// 表せない文字があれば、代わりのある文字も含めてすべて「¬」にし、2 番目の戻り値を false にします。
func (f *Font) Normalize(text string) (string, bool) {
	if !f.builtin || isASCII(text) {
		return text, true
	}
	var b strings.Builder
	for _, r := range text {
		if _, ok := f.cmap[r]; ok {
			b.WriteRune(r)
		} else if s, ok := win1252Fallbacks[r]; ok {
			b.WriteString(s)
		} else {
			return f.replaceMissing(text), false
		}
	}
	return b.String(), true
}

func (f *Font) replaceMissing(text string) string {
	return strings.Map(func(r rune) rune {
		if _, ok := f.cmap[r]; ok {
			return r
		}
		return '¬'
	}, text)
}

func isASCII(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r >= utf8.RuneSelf }) < 0
}
