package pdf

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf16"
)

// MarkKind は Mark の種類です。
type MarkKind string

const (
	MarkText   MarkKind = "text"
	MarkFill   MarkKind = "fill"
	MarkStroke MarkKind = "stroke"
	MarkImage  MarkKind = "image"
)

// Mark はページに描かれた文字列・図形・画像の 1 つです。位置と大きさはページの座標 (pt) で表します。
type Mark struct {
	Kind MarkKind
	// X と Y は、文字列では書き始めのベースライン、それ以外では外接する長方形の左下です。
	X, Y float64
	// W は幅です。H は文字列ではフォントサイズ、それ以外では高さです。
	W, H float64
	// Color は塗りまたは線の色 (16 進数の RGB、または "c m y k") です。画像では空です。
	Color string
	// Line は線の幅です (線だけ)。
	Line float64
	// Font と Text は文字列のフォント名 (サブセットの接頭辞は除く) と内容です。
	Font, Text string
}

// matrix は PDF の変換行列 [a b c d e f] です。
type matrix [6]float64

var identity = matrix{1, 0, 0, 1, 0, 0}

// mul は、m を適用した後に n を適用する行列を返します。
func (m matrix) mul(n matrix) matrix {
	return matrix{
		m[0]*n[0] + m[1]*n[2], m[0]*n[1] + m[1]*n[3],
		m[2]*n[0] + m[3]*n[2], m[2]*n[1] + m[3]*n[3],
		m[4]*n[0] + m[5]*n[2] + n[4], m[4]*n[1] + m[5]*n[3] + n[5],
	}
}

func (m matrix) apply(x, y float64) (float64, float64) {
	return m[0]*x + m[2]*y + m[4], m[1]*x + m[3]*y + m[5]
}

// scale は行列による長さの倍率です。
func (m matrix) scale() float64 { return math.Sqrt(math.Abs(m[0]*m[3] - m[1]*m[2])) }

// markFont は文字列を読み取るためのフォントの情報です。
type markFont struct {
	name string
	// wide は文字コードが 2 バイトであることを示します。
	wide    bool
	widths  map[int]float64
	missing float64
	unicode map[int]string
}

// markState は q と Q で保存・復元される描画の状態です。
type markState struct {
	ctm                          matrix
	fill, stroke                 string
	line                         float64
	font                         *markFont
	size                         float64
	charSpace, wordSpace, hscale float64
	leading, rise                float64
}

// markScanner はページの内容を順に解釈します。
type markScanner struct {
	r     *Reader
	marks []Mark
	fonts map[Ref]*markFont
	state markState
	stack []markState
	// text と lineStart は文字列の現在位置と、行の先頭の行列です。
	text, lineStart matrix
	// path は、これまでに加えたパスの点を囲む長方形です。
	path  [4]float64
	empty bool
}

// Marks は index 番目 (0 始まり) のページに描かれた内容を、描かれた順に返します。
// 本家の出力と比べるためのもので、クリッピング・透明度・シェーディングは区別しません。
func (r *Reader) Marks(index int) ([]Mark, error) {
	pages := r.pageDicts()
	if index < 0 || index >= len(pages) {
		return nil, fmt.Errorf("page %d does not exist", index+1)
	}
	page := pages[index]
	content, err := r.pageContent(page)
	if err != nil {
		return nil, err
	}
	s := &markScanner{r: r, empty: true, fonts: map[Ref]*markFont{}, state: markState{ctm: identity, fill: "000000", stroke: "000000", line: 1, hscale: 1}}
	err = s.run(content, r.dict(page["Resources"]), 0)
	return s.marks, err
}

// PageSize は index 番目 (0 始まり) のページの幅と高さを返します。
func (r *Reader) PageSize(index int) (w, h float64) {
	box, _ := r.rect(r.pageDicts()[index]["MediaBox"])
	return box[2] - box[0], box[3] - box[1]
}

// run は内容ストリームの命令を順に実行します。
func (s *markScanner) run(content []byte, resources Dict, depth int) error {
	if depth > 16 {
		return errors.New("forms are nested too deeply")
	}
	l := &lexer{b: content}
	var args []any
	for {
		l.skip()
		if l.pos >= len(l.b) {
			return nil
		}
		v, err := l.object(0)
		if err != nil {
			return err
		}
		op, ok := v.(keyword)
		if !ok {
			args = append(args, v)
			continue
		}
		if op == "BI" {
			return errors.New("inline images are not supported")
		}
		if err := s.exec(string(op), args, resources, depth); err != nil {
			return err
		}
		args = args[:0]
	}
}

func (s *markScanner) exec(op string, args []any, resources Dict, depth int) error {
	n := make([]float64, 0, 6)
	for _, a := range args {
		if v, ok := s.r.number(a); ok {
			n = append(n, v)
		}
	}
	if len(n) < operandCount[op] {
		return fmt.Errorf("too few operands for %s", op)
	}
	st := &s.state
	switch op {
	case "q":
		s.stack = append(s.stack, *st)
	case "Q":
		if k := len(s.stack) - 1; k >= 0 {
			*st, s.stack = s.stack[k], s.stack[:k]
		}
	case "cm":
		st.ctm = matrix(n[:6]).mul(st.ctm)
	case "w":
		st.line = n[0]
	case "g", "rg", "k", "sc", "scn":
		st.fill = markColor(n)
	case "G", "RG", "K", "SC", "SCN":
		st.stroke = markColor(n)
	case "m", "l":
		s.point(n[0], n[1])
	case "c":
		s.point(n[0], n[1])
		s.point(n[2], n[3])
		s.point(n[4], n[5])
	case "v", "y":
		s.point(n[0], n[1])
		s.point(n[2], n[3])
	case "re":
		s.point(n[0], n[1])
		s.point(n[0]+n[2], n[1]+n[3])
	case "f", "F", "f*":
		s.paint(true, false)
	case "S", "s":
		s.paint(false, true)
	case "B", "B*", "b", "b*":
		s.paint(true, true)
	case "n":
		s.paint(false, false)
	case "Do":
		return s.object(args, resources, depth)
	default:
		return s.textOp(op, args, n, resources)
	}
	return nil
}

// operandCount は、足りないと実行できない命令の数値の引数の数です。
var operandCount = map[string]int{
	"cm": 6, "w": 1, "m": 2, "l": 2, "c": 6, "v": 4, "y": 4, "re": 4,
	"Tf": 1, "Td": 2, "TD": 2, "Tm": 6, "TL": 1, "Tc": 1, "Tw": 1, "Tz": 1, "Ts": 1, `"`: 2,
}

// textOp は文字列に関する命令を実行します。それ以外の命令は無視します。
func (s *markScanner) textOp(op string, args []any, n []float64, resources Dict) error {
	st := &s.state
	switch op {
	case "BT":
		s.text, s.lineStart = identity, identity
	case "Tf":
		name, _ := args[0].(Name)
		font, err := s.font(s.r.dict(resources["Font"])[name])
		if err != nil {
			return err
		}
		st.font, st.size = font, n[0]
	case "Td":
		s.nextLine(n[0], n[1])
	case "TD":
		st.leading = -n[1]
		s.nextLine(n[0], n[1])
	case "T*":
		s.nextLine(0, -st.leading)
	case "Tm":
		s.text, s.lineStart = matrix(n[:6]), matrix(n[:6])
	case "TL":
		st.leading = n[0]
	case "Tc":
		st.charSpace = n[0]
	case "Tw":
		st.wordSpace = n[0]
	case "Tz":
		st.hscale = n[0] / 100
	case "Ts":
		st.rise = n[0]
	case "Tj", "TJ":
		if len(args) > 0 {
			s.show(args[0])
		}
	case "'", `"`:
		if op == `"` {
			st.wordSpace, st.charSpace = n[0], n[1]
		}
		s.nextLine(0, -st.leading)
		if len(args) > 0 {
			s.show(args[len(args)-1])
		}
	}
	return nil
}

func (s *markScanner) nextLine(x, y float64) {
	s.lineStart = matrix{1, 0, 0, 1, x, y}.mul(s.lineStart)
	s.text = s.lineStart
}

// point はパスの点を加えます。
func (s *markScanner) point(x, y float64) {
	x, y = s.state.ctm.apply(x, y)
	if s.empty {
		s.path, s.empty = [4]float64{x, y, x, y}, false
		return
	}
	p := &s.path
	p[0], p[1], p[2], p[3] = min(p[0], x), min(p[1], y), max(p[2], x), max(p[3], y)
}

// paint はこれまでのパスを描き、パスを空にします。
func (s *markScanner) paint(fill, stroke bool) {
	if !s.empty {
		m := Mark{X: s.path[0], Y: s.path[1], W: s.path[2] - s.path[0], H: s.path[3] - s.path[1]}
		if fill {
			m.Kind, m.Color = MarkFill, s.state.fill
			s.marks = append(s.marks, m)
		}
		if stroke {
			m.Kind, m.Color, m.Line = MarkStroke, s.state.stroke, s.state.line*s.state.ctm.scale()
			s.marks = append(s.marks, m)
		}
	}
	s.empty = true
}

// object は画像を記録し、フォームの内容を解釈します。
func (s *markScanner) object(args []any, resources Dict, depth int) error {
	if len(args) == 0 {
		return nil
	}
	name, _ := args[0].(Name)
	x, ok := s.r.resolve(s.r.dict(resources["XObject"])[name]).(*Stream)
	if !ok {
		return fmt.Errorf("the object %s does not exist", name)
	}
	if x.Dict["Subtype"] != Name("Form") {
		s.point(0, 0)
		s.point(1, 1)
		s.marks = append(s.marks, Mark{Kind: MarkImage, X: s.path[0], Y: s.path[1], W: s.path[2] - s.path[0], H: s.path[3] - s.path[1]})
		s.empty = true
		return nil
	}
	content, err := s.r.Decode(x)
	if err != nil {
		return err
	}
	if own := s.r.dict(x.Dict["Resources"]); own != nil {
		resources = own
	}
	saved, stack := s.state, s.stack
	defer func() { s.state, s.stack = saved, stack }()
	if m, ok := s.r.resolve(x.Dict["Matrix"]).(Array); ok && len(m) == 6 {
		var form matrix
		for i := range form {
			form[i], _ = s.r.number(m[i])
		}
		s.state.ctm = form.mul(s.state.ctm)
	}
	s.stack = nil
	return s.run(content, resources, depth+1)
}

// show は Tj と TJ の引数の文字列を記録し、現在位置を進めます。
func (s *markScanner) show(arg any) {
	st := &s.state
	if st.font == nil {
		return
	}
	parts, ok := arg.(Array)
	if !ok {
		parts = Array{arg}
	}
	var text strings.Builder
	width := 0.0
	for _, part := range parts {
		str, ok := part.(String)
		if !ok {
			adjust, _ := s.r.number(part)
			width -= adjust / 1000 * st.size * st.hscale
			continue
		}
		for len(str) > 0 {
			code, size := int(str[0]), 1
			if st.font.wide && len(str) > 1 {
				code, size = code<<8|int(str[1]), 2
			}
			str = str[size:]
			w := st.font.width(code)/1000*st.size + st.charSpace
			if size == 1 && code == ' ' {
				w += st.wordSpace
			}
			width += w * st.hscale
			text.WriteString(st.font.text(code))
		}
	}
	m := s.text.mul(st.ctm)
	x, y := m.apply(0, st.rise)
	s.marks = append(s.marks, Mark{Kind: MarkText, X: x, Y: y, W: width * m.scale(), H: st.size * m.scale(), Color: st.fill, Font: st.font.name, Text: text.String()})
	s.text = matrix{1, 0, 0, 1, width, 0}.mul(s.text)
}

// markColor は色の成分を文字列にします。
func markColor(n []float64) string {
	hex := func(v float64) int { return int(math.Round(min(max(v, 0), 1) * 255)) }
	switch len(n) {
	case 1:
		return fmt.Sprintf("%02X%02X%02X", hex(n[0]), hex(n[0]), hex(n[0]))
	case 3:
		return fmt.Sprintf("%02X%02X%02X", hex(n[0]), hex(n[1]), hex(n[2]))
	case 4:
		return fmt.Sprintf("%g %g %g %g", n[0], n[1], n[2], n[3])
	}
	return "pattern"
}

func (f *markFont) width(code int) float64 {
	if w, ok := f.widths[code]; ok {
		return w
	}
	return f.missing
}

func (f *markFont) text(code int) string {
	if s, ok := f.unicode[code]; ok {
		return s
	}
	if f.wide || f.unicode != nil {
		return "\uFFFD"
	}
	return string(rune(code))
}

// font はフォントの情報を返します。間接参照のフォントは 1 度だけ読み取ります。
func (s *markScanner) font(v any) (*markFont, error) {
	ref, shared := v.(Ref)
	if f := s.fonts[ref]; shared && f != nil {
		return f, nil
	}
	f, err := s.r.markFont(v)
	if shared && err == nil {
		s.fonts[ref] = f
	}
	return f, err
}

// markFont はフォントの辞書から、文字コードごとの幅と文字を読み取ります。
func (r *Reader) markFont(v any) (*markFont, error) {
	d := r.dict(v)
	if d == nil {
		return nil, errors.New("the font does not exist")
	}
	base, _ := r.resolve(d["BaseFont"]).(Name)
	f := &markFont{name: string(base), widths: map[int]float64{}}
	if i := strings.IndexByte(f.name, '+'); i == 6 {
		f.name = f.name[7:]
	}
	if d["Subtype"] == Name("Type0") {
		f.wide, f.missing = true, 1000
		if list, ok := r.resolve(d["DescendantFonts"]).(Array); ok && len(list) > 0 {
			cid := r.dict(list[0])
			if dw, ok := r.number(cid["DW"]); ok {
				f.missing = dw
			}
			f.cidWidths(r, cid["W"])
		}
	} else if widths, ok := r.resolve(d["Widths"]).(Array); ok {
		first := r.intOf(d["FirstChar"], 0)
		for i, w := range widths {
			f.widths[first+i], _ = r.number(w)
		}
	}
	if cmap, ok := r.resolve(d["ToUnicode"]).(*Stream); ok {
		data, err := r.Decode(cmap)
		if err != nil {
			return nil, err
		}
		f.unicode = parseToUnicode(data)
	}
	return f, nil
}

// cidWidths は W の配列 (c [w1 w2 …] または c1 c2 w の並び) を読み取ります。
func (f *markFont) cidWidths(r *Reader, v any) {
	list, _ := r.resolve(v).(Array)
	for i := 0; i+1 < len(list); {
		first := r.intOf(list[i], 0)
		if widths, ok := r.resolve(list[i+1]).(Array); ok {
			for k, w := range widths {
				f.widths[first+k], _ = r.number(w)
			}
			i += 2
			continue
		}
		if i+2 >= len(list) {
			return
		}
		w, _ := r.number(list[i+2])
		for code := first; code <= r.intOf(list[i+1], 0) && code <= 0xFFFF; code++ {
			f.widths[code] = w
		}
		i += 3
	}
}

// parseToUnicode は ToUnicode の CMap から、文字コードと文字列の対応を読み取ります。
func parseToUnicode(data []byte) map[int]string {
	out := map[int]string{}
	l := &lexer{b: data}
	var args []any
	for {
		l.skip()
		if l.pos >= len(l.b) {
			return out
		}
		v, err := l.object(0)
		if err != nil {
			return out
		}
		op, ok := v.(keyword)
		if !ok {
			args = append(args, v)
			continue
		}
		switch op {
		case "endbfchar":
			for i := 0; i+1 < len(args); i += 2 {
				if to, ok := args[i+1].(String); ok {
					out[codeOf(args[i])] = utf16Text(to)
				}
			}
		case "endbfrange":
			for i := 0; i+2 < len(args); i += 3 {
				bfRange(out, codeOf(args[i]), codeOf(args[i+1]), args[i+2])
			}
		}
		args = args[:0]
	}
}

// bfRange は連続する文字コードの対応を加えます。
func bfRange(out map[int]string, first, last int, to any) {
	for code := first; code <= min(last, 0xFFFF); code++ {
		switch to := to.(type) {
		case Array:
			if code-first < len(to) {
				if s, ok := to[code-first].(String); ok {
					out[code] = utf16Text(s)
				}
			}
		case String:
			if len(to) > 1 {
				units := append(String(nil), to...)
				low := int(units[len(units)-2])<<8 | int(units[len(units)-1]) + (code - first)
				units[len(units)-2], units[len(units)-1] = byte(low>>8), byte(low)
				out[code] = utf16Text(units)
			}
		}
	}
}

func codeOf(v any) int {
	s, _ := v.(String)
	code := 0
	for _, b := range s {
		code = code<<8 | int(b)
	}
	return code
}

func utf16Text(s String) string {
	units := make([]uint16, len(s)/2)
	for i := range units {
		units[i] = uint16(s[2*i])<<8 | uint16(s[2*i+1])
	}
	return string(utf16.Decode(units))
}
