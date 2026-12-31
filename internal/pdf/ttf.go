// Package pdf は依存ライブラリなしで PDF を書き出すための低レベルライターです。
// Prawn (Ruby) が担っている役割のうち、Asciidoctor PDF 互換の出力に必要な部分を実装します。
package pdf

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
)

// Font は解析済みの TrueType フォントを表します。
type Font struct {
	PSName             string
	UnitsPerEm         int
	Ascent             int // hhea.ascent
	Descent            int // hhea.descent (負値)
	LineGap            int // hhea.lineGap
	CapHeight          int
	XHeight            int
	BBox               [4]int
	ItalicAngle        float64
	Fixed              bool
	UnderlinePosition  int
	UnderlineThickness int
	StrikeoutPosition  int // OS/2.yStrikeoutPosition

	data        []byte
	tables      map[string]tableRec
	numGlyphs   int
	numHMetrics int
	locaLong    bool
	cmap        map[rune]uint16
	advances    []uint16
	kern        map[uint32]int16

	// builtin は標準 14 フォント、symbolic はそのうち記号用のフォントであることを示す
	builtin, symbolic bool
	// cff は OpenType (CFF) 形式のアウトラインであることを示す
	cff bool

	// PDF への埋め込み状態。used は使った文字の番号 (code を参照) と文字の対応
	used    map[uint16]rune
	resName string
	// shared はグリフを他の文字と共有する文字に割り当てた番号、sharedGlyphs はその順に並べたグリフ ID
	shared       map[rune]uint16
	sharedGlyphs []uint16
}

type tableRec struct{ off, length uint32 }

var be = binary.BigEndian

// requiredTables は、必須のテーブルと最小の長さです。
var requiredTables = map[string]uint32{"head": 54, "hhea": 36, "maxp": 6, "hmtx": 4, "cmap": 4}

// ParseFont は TrueType / OpenType フォントを解析します。
func ParseFont(data []byte) (*Font, error) {
	f := &Font{data: data, tables: map[string]tableRec{}, used: map[uint16]rune{}, shared: map[rune]uint16{}}
	if err := f.parseDirectory(); err != nil {
		return nil, err
	}
	head := f.table("head")
	f.UnitsPerEm = int(be.Uint16(head[18:]))
	for i := range f.BBox {
		f.BBox[i] = signed(head, 36+2*i)
	}
	f.locaLong = be.Uint16(head[50:]) != 0
	f.parseMetrics()
	f.parseName()
	if err := f.parseCmap(); err != nil {
		return nil, err
	}
	f.parseKern()
	return f, nil
}

// signed は位置 off の符号付き 16 ビット整数を返します。
func signed(b []byte, off int) int { return int(int16(be.Uint16(b[off:]))) }

// parseDirectory はテーブルの一覧を読み込みます。
func (f *Font) parseDirectory() error {
	data := f.data
	if len(data) < 12 {
		return errors.New("font data too short")
	}
	offset := 0
	if string(data[:4]) == "ttcf" {
		// TrueType Collection: 最初のフォントを使う
		if len(data) < 16 {
			return errors.New("invalid ttc")
		}
		offset = int(be.Uint32(data[12:]))
	}
	if offset+12 > len(data) {
		return errors.New("invalid font offset")
	}
	outlines := []string{"glyf", "loca"}
	switch version := be.Uint32(data[offset:]); version {
	case 0x00010000, 0x74727565:
	case 0x4F54544F:
		f.cff = true
		outlines = []string{"CFF "}
	default:
		return fmt.Errorf("unsupported font format %08x", version)
	}
	for i := range int(be.Uint16(data[offset+4:])) {
		p := offset + 12 + 16*i
		if p+16 > len(data) {
			return errors.New("truncated table directory")
		}
		rec := tableRec{be.Uint32(data[p+8:]), be.Uint32(data[p+12:])}
		if int(rec.off)+int(rec.length) > len(data) {
			return errors.New("table out of bounds")
		}
		f.tables[string(data[p:p+4])] = rec
	}
	for _, tag := range append([]string{"head", "hhea", "maxp", "hmtx", "cmap"}, outlines...) {
		rec, ok := f.tables[tag]
		if !ok {
			return fmt.Errorf("font is missing required table %q", tag)
		}
		if rec.length < requiredTables[tag] {
			return fmt.Errorf("font table %q is too short", tag)
		}
	}
	return nil
}

// parseMetrics は字幅と、行や装飾の位置の情報を読み込みます。
func (f *Font) parseMetrics() {
	hhea := f.table("hhea")
	f.Ascent, f.Descent, f.LineGap = signed(hhea, 4), signed(hhea, 6), signed(hhea, 8)
	f.numHMetrics = int(be.Uint16(hhea[34:]))
	f.numGlyphs = int(be.Uint16(f.table("maxp")[4:]))
	hmtx := f.table("hmtx")
	f.advances = make([]uint16, f.numGlyphs)
	var last uint16
	for i := range f.advances {
		if i < f.numHMetrics && 4*i+2 <= len(hmtx) {
			last = be.Uint16(hmtx[4*i:])
		}
		f.advances[i] = last
	}
	f.CapHeight = f.Ascent
	if os2 := f.table("OS/2"); len(os2) >= 78 {
		// ttfunk (Prawn) と同じく、OS/2 の typo メトリクスが 0 でなければ hhea より優先する
		f.Ascent = cmp.Or(signed(os2, 68), f.Ascent)
		f.Descent = cmp.Or(signed(os2, 70), f.Descent)
		f.LineGap = cmp.Or(signed(os2, 72), f.LineGap)
		f.StrikeoutPosition = signed(os2, 28)
		if version := be.Uint16(os2); version >= 2 && len(os2) >= 90 {
			f.XHeight, f.CapHeight = signed(os2, 86), signed(os2, 88)
		}
	}
	if post := f.table("post"); len(post) >= 16 {
		f.ItalicAngle = float64(int32(be.Uint32(post[4:]))) / 65536
		f.UnderlinePosition, f.UnderlineThickness = signed(post, 8), signed(post, 10)
		f.Fixed = be.Uint32(post[12:]) != 0
	}
}

func (f *Font) table(tag string) []byte {
	rec, ok := f.tables[tag]
	if !ok {
		return nil
	}
	return f.data[rec.off : rec.off+rec.length]
}

// parseName は PostScript 名を読み込みます。
func (f *Font) parseName() {
	f.PSName = "Font"
	t := f.table("name")
	if len(t) < 6 {
		return
	}
	stringsAt := int(be.Uint16(t[4:]))
	for i := range int(be.Uint16(t[2:])) {
		p := 6 + 12*i
		if p+12 > len(t) {
			return
		}
		platform, nameID := be.Uint16(t[p:]), be.Uint16(t[p+6:])
		start := stringsAt + int(be.Uint16(t[p+10:]))
		end := start + int(be.Uint16(t[p+8:]))
		if nameID != 6 || end > len(t) {
			continue
		}
		name := t[start:end]
		if platform == 3 || platform == 0 {
			// UTF-16BE の下位バイトだけを取り出す
			ascii := make([]byte, len(name)/2)
			for j := range ascii {
				ascii[j] = name[2*j+1]
			}
			name = ascii
		}
		clean := strings.Map(func(r rune) rune {
			if r <= 32 || r >= 127 || strings.ContainsRune("/()[]<>%", r) {
				return -1
			}
			return r
		}, string(name))
		if clean != "" {
			f.PSName = clean
			return
		}
	}
}

// parseKern は kern テーブルを読み込みます。Prawn (ttfunk) と同じく、最初の format 0 のサブテーブルだけを使います。
func (f *Font) parseKern() {
	t := f.table("kern")
	if len(t) < 4 || be.Uint16(t) != 0 {
		return
	}
	tables := int(be.Uint16(t[2:]))
	for p := 4; tables > 0 && p+6 <= len(t); tables-- {
		length, format := int(be.Uint16(t[p+2:])), t[p+4]
		if format != 0 || p+14 > len(t) {
			if length == 0 {
				return
			}
			p += length
			continue
		}
		pairs := int(be.Uint16(t[p+6:]))
		f.kern = make(map[uint32]int16, pairs)
		for q := p + 14; pairs > 0 && q+6 <= len(t); pairs-- {
			// 左右のグリフ ID を 1 つの 32 ビット整数として扱う
			f.kern[be.Uint32(t[q:])] = int16(be.Uint16(t[q+4:]))
			q += 6
		}
		return
	}
}

// GlyphHeight は文字の輪郭の高さをフォント単位で返します (輪郭の情報がなければ 0)。
func (f *Font) GlyphHeight(r rune) int {
	start, end := f.glyphRange(int(f.cmap[r]))
	glyf := f.table("glyf")
	if end-start < 10 || end > len(glyf) {
		return 0
	}
	g := glyf[start:]
	return int(int16(be.Uint16(g[8:10]))) - int(int16(be.Uint16(g[4:6])))
}

// HasGlyph はフォントが文字のグリフを持つかどうかを返します。標準 14 フォントでは代わりの文字を使うため、常に真です。
func (f *Font) HasGlyph(r rune) bool { return f.builtin || f.cmap[r] > 0 }

// HasKerning はカーニング情報を持つかどうかを返します。
func (f *Font) HasKerning() bool { return len(f.kern) > 0 }

// scaleFactor はフォント単位を 1/1000 em 単位に換算する係数です。
func (f *Font) scaleFactor() float64 { return 1000 / float64(f.UnitsPerEm) }

// Scaled1000 はフォント単位の値を 1/1000 em 単位の整数 (0 方向へ切り捨て) に変換します。
func (f *Font) Scaled1000(v int) int { return int(float64(v) * f.scaleFactor()) }

// width1000 はグリフの送り幅を 1/1000 em 単位の整数で返します。
// Prawn と同じ丸め方で、レイアウトと PDF の幅テーブルの両方に使います。
func (f *Font) width1000(gid uint16) int {
	if int(gid) >= len(f.advances) {
		return 0
	}
	return f.Scaled1000(int(f.advances[gid]))
}

// charWidth は文字の送り幅を 1/1000 em 単位で返します。
func (f *Font) charWidth(r rune) float64 {
	if !f.builtin && (r == 0 || r == '\n') {
		return 0
	}
	return float64(f.width1000(f.cmap[r]))
}

// kernBetween は隣り合う 2 文字のカーニング量を 1/1000 em 単位で返します。
func (f *Font) kernBetween(l, r rune) (float64, bool) {
	k, ok := f.kern[uint32(f.cmap[l])<<16|uint32(f.cmap[r])]
	return float64(k) * f.scaleFactor(), ok
}

// Measure はテキストの幅を 1/1000 em 単位で返します。
func (f *Font) Measure(text string, kerning bool) float64 {
	width := 0.0
	prev := rune(-1)
	for _, r := range text {
		if kerning && prev >= 0 {
			if k, ok := f.kernBetween(prev, r); ok {
				width += k
			}
		}
		width += f.charWidth(r)
		prev = r
	}
	return width
}

// Shape はテキストを描画用のグリフ列に変換し、使ったグリフを記録します。
func (f *Font) Shape(text string, kerning bool) []Glyph {
	glyphs := make([]Glyph, 0, len(text))
	prev := rune(-1)
	for _, r := range text {
		if kerning && prev >= 0 {
			if k, ok := f.kernBetween(prev, r); ok {
				glyphs[len(glyphs)-1].Kern, glyphs[len(glyphs)-1].Kerned = k, true
			}
		}
		glyphs = append(glyphs, Glyph{ID: f.code(r), Space: r == ' '})
		prev = r
	}
	return glyphs
}

// code は、文字を PDF に書くときの番号 (CID) を返し、埋め込み対象として記録します。
// 番号は普段はグリフ ID と同じです。グリフを共有する文字やグリフのない文字には、テキストを取り出したときに
// 元の文字に戻せるように、グリフ ID の後ろの番号を割り当てます。
func (f *Font) code(r rune) uint16 {
	gid := f.cmap[r]
	owner, taken := f.used[gid]
	switch {
	case f.builtin || f.cff || r == 0:
		// 番号の割り当てを変えられない
	case taken && owner != r || gid == 0:
		if code, ok := f.shared[r]; ok {
			return code
		}
		if code := f.numGlyphs + len(f.sharedGlyphs); code <= math.MaxUint16 {
			f.sharedGlyphs = append(f.sharedGlyphs, gid)
			f.shared[r] = uint16(code)
			f.used[uint16(code)] = r
			return uint16(code)
		}
	}
	if !taken {
		f.used[gid] = r
	}
	return gid
}

// glyphOf は、code が返した番号のグリフ ID を返します。
func (f *Font) glyphOf(code int) uint16 {
	if code >= f.numGlyphs {
		return f.sharedGlyphs[code-f.numGlyphs]
	}
	return uint16(code)
}
