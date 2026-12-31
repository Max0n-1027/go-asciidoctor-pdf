package pdf

import (
	"bytes"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Color は RGB もしくは CMYK の色です。
type Color struct {
	CMYK  bool
	V     [4]float64 // RGB は 0..1 の 3 要素、CMYK は 0..1 の 4 要素
	IsSet bool
}

// ParseColor は "RRGGBB" 形式の 16 進表記から色を生成します。
func ParseColor(hex string) Color {
	hex = strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	if len(hex) != 6 {
		return Color{}
	}
	v, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return Color{}
	}
	return Color{IsSet: true, V: [4]float64{float64(v>>16&0xFF) / 255, float64(v>>8&0xFF) / 255, float64(v&0xFF) / 255}}
}

// CMYKColor は 0..100 の CMYK 値から色を生成します。
func CMYKColor(c, m, y, k float64) Color {
	return Color{IsSet: true, CMYK: true, V: [4]float64{c / 100, m / 100, y / 100, k / 100}}
}

// Space は色空間の名前を返します。
func (c Color) Space() string {
	if c.CMYK {
		return "DeviceCMYK"
	}
	return "DeviceRGB"
}

// Operands は色の成分を実数の並びとして返します。
func (c Color) Operands() string { return c.operands() }

// operands は色の成分を scn / SCN 演算子の被演算子として書き出します。
func (c Color) operands() string {
	if c.CMYK {
		return reals(c.V[:]...)
	}
	return reals(c.V[:3]...)
}

// G は内容ストリームの断片を組み立てるビルダーです。
type G struct {
	b bytes.Buffer
}

// NewG は空のビルダーを返します。
func NewG() *G { return &G{} }

// Bytes は組み立てた内容を返します。
func (g *G) Bytes() []byte { return g.b.Bytes() }

// Len は現在のバイト数を返します。
func (g *G) Len() int { return g.b.Len() }

func (g *G) op(format string, args ...any) *G {
	fmt.Fprintf(&g.b, format, args...)
	g.b.WriteByte('\n')
	return g
}

func (g *G) Save() *G    { return g.op("q") }
func (g *G) Restore() *G { return g.op("Q") }

// FillColor と StrokeColor は色を設定します。色空間の宣言 (cs / CS) はページの書き出し時に補います。
func (g *G) FillColor(c Color) *G   { return g.op("%s scn", c.operands()) }
func (g *G) StrokeColor(c Color) *G { return g.op("%s SCN", c.operands()) }
func (g *G) LineWidth(w float64) *G { return g.op("%s w", num(w)) }

// LineWidthReal は線幅を常に小数点付きで書き出します (Prawn が計算で求めた線幅と同じ形式)。
func (g *G) LineWidthReal(w float64) *G { return g.op("%s w", reals(w)) }

// Dash は破線パターンを設定します。on が 0 以下なら実線に戻します。
func (g *G) Dash(on, off float64) *G {
	if on <= 0 {
		return g.op("[] 0 d")
	}
	return g.op("[%s] 0 d", reals(on, off))
}

// LineCap は線端の形状を設定します (0: butt, 1: round, 2: square)。
func (g *G) LineCap(style int) *G { return g.op("%d J", style) }

// LineJoin は線の角の形状を設定します (0: miter, 1: round, 2: bevel)。
func (g *G) LineJoin(style int) *G { return g.op("%d j", style) }

func (g *G) MoveTo(x, y float64) *G { return g.op("%s m", reals(x, y)) }
func (g *G) LineTo(x, y float64) *G { return g.op("%s l", reals(x, y)) }
func (g *G) CurveTo(x1, y1, x2, y2, x3, y3 float64) *G {
	return g.op("%s c", reals(x1, y1, x2, y2, x3, y3))
}
func (g *G) ClosePath() *G { return g.op("h") }

// Rect は左下 (x, y) 基準の矩形パスを追加します。
func (g *G) Rect(x, y, w, h float64) *G { return g.op("%s re", reals(x, y, w, h)) }

// kappa は 1/4 円をベジェ曲線で近似するときの制御点の係数です (Prawn と同じ値)。
const kappa = 4.0 * ((math.Sqrt2 - 1.0) / 3.0)

// RoundedRect は角丸矩形のパスを追加します (x, y は左下)。Prawn と同じく左上から時計回りに描きます。
func (g *G) RoundedRect(x, y, w, h, r float64) *G {
	c := r * kappa
	top, right := y+h, x+w
	g.MoveTo(x+r, top)
	g.LineTo(right-r, top)
	g.CurveTo(right-r+c, top, right, top-r+c, right, top-r)
	g.LineTo(right, y+r)
	g.CurveTo(right, y+r-c, right-r+c, y, right-r, y)
	g.LineTo(x+r, y)
	g.CurveTo(x+r-c, y, x, y+r-c, x, y+r)
	g.LineTo(x, top-r)
	g.CurveTo(x, top-r+c, x+r-c, top, x+r, top)
	return g.ClosePath()
}

// Circle は円のパスを追加します。
func (g *G) Circle(cx, cy, r float64) *G {
	c := r * kappa
	g.MoveTo(cx+r, cy)
	g.CurveTo(cx+r, cy+c, cx+c, cy+r, cx, cy+r)
	g.CurveTo(cx-c, cy+r, cx-r, cy+c, cx-r, cy)
	g.CurveTo(cx-r, cy-c, cx-c, cy-r, cx, cy-r)
	g.CurveTo(cx+c, cy-r, cx+r, cy-c, cx+r, cy)
	return g.ClosePath()
}

// Ellipse は楕円のパスを追加します。Prawn と同じく、最後に現在点を中心へ移します。
func (g *G) Ellipse(cx, cy, rx, ry float64) *G {
	lx, ly := rx*kappa, ry*kappa
	g.MoveTo(cx+rx, cy)
	g.CurveTo(cx+rx, cy+ly, cx+lx, cy+ry, cx, cy+ry)
	g.CurveTo(cx-lx, cy+ry, cx-rx, cy+ly, cx-rx, cy)
	g.CurveTo(cx-rx, cy-ly, cx-lx, cy-ry, cx, cy-ry)
	g.CurveTo(cx+lx, cy-ry, cx+rx, cy-ly, cx+rx, cy)
	return g.MoveTo(cx, cy)
}

func (g *G) Fill() *G   { return g.op("f") }
func (g *G) Stroke() *G { return g.op("S") }
func (g *G) Clip() *G   { return g.op("W n") }

// Transform は現在の変換行列に行列を連結します。
func (g *G) Transform(a, b, c, d, e, f float64) *G {
	return g.op("%s cm", reals(a, b, c, d, e, f))
}

// Raw は任意の演算子列をそのまま追加します。
func (g *G) Raw(ops string) *G { return g.op("%s", ops) }

// GState は ExtGState リソースを適用します。
func (g *G) GState(name string) *G { return g.op("/%s gs", name) }

// FillPattern と StrokePattern はパターンを塗りと線の色として設定します。
func (g *G) FillPattern(name string) *G   { return g.op("/%s scn", name) }
func (g *G) StrokePattern(name string) *G { return g.op("/%s SCN", name) }

// Image は画像を左下 (x, y)、幅 w、高さ h で描画します。
func (g *G) Image(img *Image, x, y, w, h float64) *G {
	g.Save()
	g.Transform(w, 0, 0, h, x, y)
	g.op("/%s Do", img.resName)
	return g.Restore()
}

// Glyph はテキスト描画時の 1 グリフです。
type Glyph struct {
	ID uint16
	// Kern は次のグリフとの間隔の調整量 (1/1000 em 単位) です。Kerned が真のときだけ有効です。
	Kern   float64
	Kerned bool
	// Space は単語間隔の調整対象になる空白かどうかを示す
	Space bool
}

// TextRun は 1 つのフォント・サイズで描画するグリフ列です。
type TextRun struct {
	Font   *Font
	Size   float64
	Color  Color
	Glyphs []Glyph
	// Kerning はカーニングを有効にして組んだテキストかどうかを示す
	Kerning bool
	// CharSpacing と WordSpacing は文字間隔・単語間隔への追加量 (pt)
	CharSpacing, WordSpacing float64
}

// Text はベースライン左端 (x, y) からテキストを描画します。
func (g *G) Text(x, y float64, run TextRun) *G {
	return g.FillColor(run.Color).StrokeColor(run.Color).PlainText(x, y, 0, run)
}

// PlainText は色を変えずにテキストを描画します。angle は反時計回りの回転角 (度) です。
func (g *G) PlainText(x, y, angle float64, run TextRun) *G {
	if run.CharSpacing != 0 {
		g.op("\n%s Tc", real(run.CharSpacing))
	}
	wordOp := run.WordSpacing != 0 && run.Font.builtin
	if wordOp {
		g.op("\n%s Tw", real(run.WordSpacing))
	}
	if angle == 0 {
		g.op("\nBT\n%s Td", reals(x, y))
	} else {
		rad := angle * math.Pi / 180
		g.op("\nBT\n%s Tm", reals(math.Cos(rad), math.Sin(rad), -math.Sin(rad), math.Cos(rad), x, y))
	}
	if len(run.Glyphs) > 0 {
		g.op("/%s %s Tf", run.Font.resName, num(run.Size))
		g.showGlyphs(run)
	}
	g.op("ET\n")
	if wordOp {
		g.op("\n0.0 Tw")
	}
	if run.CharSpacing != 0 {
		g.op("\n0.0 Tc")
	}
	return g
}

func (g *G) showGlyphs(run TextRun) {
	builtin := run.Font.builtin
	// Tw 演算子で指定した場合と同じ精度に丸める
	wordSpacing := math.Round(run.WordSpacing*1e5) / 1e5
	format := "%04x"
	if builtin {
		format = "%02x"
	}
	var chunk strings.Builder
	// 標準 14 フォントでは、カーニングが有効なら調整箇所がなくても TJ を使う (Prawn と同じ)
	positioned := builtin && run.Kerning
	for i, gl := range run.Glyphs {
		fmt.Fprintf(&chunk, format, gl.ID)
		if i == len(run.Glyphs)-1 {
			break
		}
		// TJ の調整値は 1/1000 em 単位で、正の値が左方向への移動
		adjust, adjusted := 0.0, false
		if gl.Kerned {
			adjust, adjusted = -gl.Kern, true
		}
		if run.WordSpacing != 0 && gl.Space && !builtin {
			// Tw は 2 バイトの文字コードには効かない
			adjust, adjusted = adjust-wordSpacing*1000/run.Size, true
		}
		if adjusted {
			value := real(adjust)
			if builtin {
				value = num(adjust)
			}
			chunk.WriteString("> " + value + " <")
			positioned = true
		}
	}
	if positioned {
		g.op("[<%s>] TJ", chunk.String())
	} else {
		g.op("<%s> Tj", chunk.String())
	}
}

// real は座標や色の値を Prawn と同じ書式 (小数点以下 5 桁まで、整数値にも ".0" を付ける) で書き出します。
func real(v float64) string {
	s := num(v)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}

// Reals は数値を空白区切りの実数として書き出します。
func Reals(vs ...float64) string { return reals(vs...) }

func reals(vs ...float64) string {
	parts := make([]string, len(vs))
	for i, v := range vs {
		parts[i] = real(v)
	}
	return strings.Join(parts, " ")
}

// finishContent は色を設定する演算子 (scn / SCN) の前に、必要なときだけ色空間の宣言を補います。
// あわせて、内容ストリームが使うリソースの名前を出現順に返します。
func finishContent(content []byte) (out []byte, used []string) {
	type state struct{ fill, stroke string }
	var cur state
	var stack []state
	out = make([]byte, 0, len(content)+64)
	use := func(line []byte) {
		name, _, _ := bytes.Cut(line[1:], []byte{' '})
		if !slices.Contains(used, string(name)) {
			used = append(used, string(name))
		}
	}
	declare := func(line []byte, current *string, op string) {
		space := "DeviceRGB"
		if line[0] == '/' {
			space = "Pattern"
		} else if bytes.Count(line, []byte{' '}) == 4 {
			space = "DeviceCMYK"
		}
		if *current != space {
			*current = space
			out = append(out, "/"+space+" "+op+"\n"...)
		}
		if space == "Pattern" {
			use(line)
		}
	}
	for len(content) > 0 {
		line, rest, _ := bytes.Cut(content, []byte{'\n'})
		content = rest
		switch {
		case len(line) == 1 && line[0] == 'q':
			stack = append(stack, cur)
		case len(line) == 1 && line[0] == 'Q' && len(stack) > 0:
			cur, stack = stack[len(stack)-1], stack[:len(stack)-1]
		case bytes.HasSuffix(line, []byte(" scn")):
			declare(line, &cur.fill, "cs")
		case bytes.HasSuffix(line, []byte(" SCN")):
			declare(line, &cur.stroke, "CS")
		case bytes.HasSuffix(line, []byte(" Tf")), bytes.HasSuffix(line, []byte(" Do")), bytes.HasSuffix(line, []byte(" gs")):
			use(line)
		}
		out = append(append(out, line...), '\n')
	}
	return out, used
}
