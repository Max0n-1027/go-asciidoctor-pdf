package svg

import (
	"maps"
	"slices"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
)

// Fonts は SVG 内の文字に使うフォントを提供します。
type Fonts interface {
	// Families は使えるファミリーの名前を返します。
	Families() []string
	// Styles はファミリーで使えるスタイル (normal / bold / italic / bold_italic など) を返します。
	Styles(family string) []string
	Font(family, style string) *pdf.Font
	// Load はフォントのデータを読み込みます。
	Load(data []byte) (*pdf.Font, error)
	// Encode はテキストをフォントで表せる文字に置き換えます。
	Encode(f *pdf.Font, text string) string
}

// typeface は選ばれたフォントです。
type typeface struct {
	family, style string
	font          *pdf.Font
}

// 1/1000 em 単位の整数に丸めた値を em に対する比率で返す (Prawn と同じ)
func (t *typeface) ascender() float64  { return float64(t.font.Scaled1000(t.font.Ascent)) / 1000 }
func (t *typeface) descender() float64 { return -float64(t.font.Scaled1000(t.font.Descent)) / 1000 }
func (t *typeface) height() float64 {
	return t.ascender() + t.descender() + float64(t.font.Scaled1000(t.font.LineGap))/1000
}

func (t *typeface) width(text string, size float64, kerning bool) float64 {
	return t.font.Measure(text, kerning) / 1000 * size
}

func (t *typeface) xHeight(size float64) float64 {
	if h := t.font.GlyphHeight('x'); h > 0 {
		return float64(h) / float64(t.font.UnitsPerEm) * size
	}
	return 0.5 * size
}

// underline は下線の位置と太さを返します。
func (t *typeface) underline(size float64) (offset, thickness float64) {
	offset, thickness = -0.12*size, size*0.07
	if !t.font.Builtin() {
		scale := size / float64(t.font.UnitsPerEm)
		if v := float64(t.font.UnderlineThickness) * scale; v > 0 {
			thickness = v
		}
		if top := float64(t.font.UnderlinePosition) * scale; top < 0 {
			offset = top - max(thickness, 1)/2
		}
	}
	return offset, max(thickness, 1)
}

func (t *typeface) strikeout(size float64) float64 {
	if t.font.Builtin() {
		return 0.3 * size
	}
	return float64(t.font.StrikeoutPosition) * size / float64(t.font.UnitsPerEm)
}

// genericFamilies は CSS の総称ファミリー名に対応する標準 14 フォントです。
var genericFamilies = map[string]string{
	"serif": "Times-Roman", "sans-serif": "Helvetica", "cursive": "Times-Roman", "fantasy": "Times-Roman", "monospace": "Courier",
}

// weightNames は太さの名前を細い順に並べたものです。weightFallbacks は、その太さがないときに代わりに使う太さです。
var (
	weightNames     = words("thin extralight light normal medium semibold bold extrabold black")
	weightFallbacks = map[string]string{
		"thin": "extralight", "extralight": "light", "light": "normal", "medium": "normal",
		"semibold": "bold", "bold": "normal", "extrabold": "bold", "black": "extrabold",
	}
	weightAliases = map[string][]string{
		"thin": {"hairline"}, "extralight": {"ultralight", "ultra_light", "extra_light"},
		"semibold": {"semi_bold", "demi_bold", "demibold"}, "extrabold": {"extra_bold", "ultra_bold", "ultrabold"}, "black": {"heavy"},
	}
)

// weightName は CSS の font-weight を太さの名前にします。
func weightName(css string) string {
	if css == "bold" {
		return "bold"
	}
	if len(css) == 3 && css[0] >= '1' && css[0] <= '9' && css[1:] == "00" {
		return weightNames[css[0]-'1']
	}
	return "normal"
}

// subfamily は太さと斜体の組み合わせをスタイルの名前にします。
func subfamily(weight string, italic bool) string {
	switch {
	case !italic:
		return weight
	case weight == "normal":
		return "italic"
	}
	return weight + "_italic"
}

func (d *Document) familyStyles(family string) []string {
	var out []string
	if d.opts.Fonts != nil {
		out = slices.Clone(d.opts.Fonts.Styles(family))
	}
	for _, style := range slices.Sorted(maps.Keys(d.faces[family])) {
		if !slices.Contains(out, style) {
			out = append(out, style)
		}
	}
	return out
}

func (d *Document) typeface(family, style string) *typeface {
	f := d.faces[family][style]
	if f == nil {
		f = d.opts.Fonts.Font(family, style)
	}
	return &typeface{family, style, f}
}

// findFont は指定に最も近いフォントを返します。ファミリーが見つからなければ nil を返します。
func (d *Document) findFont(name, weight string, italic bool) *typeface {
	name = strings.Join(strings.Fields(name), " ")
	families := slices.Collect(maps.Keys(d.faces))
	if d.opts.Fonts != nil {
		families = append(families, d.opts.Fonts.Families()...)
	}
	slices.Sort(families)
	if i := slices.IndexFunc(families, func(f string) bool { return strings.EqualFold(f, name) }); i >= 0 {
		name = families[i]
	} else if generic, ok := genericFamilies[strings.ToLower(name)]; ok {
		name = generic
	} else {
		return nil
	}
	styles := d.familyStyles(name)
	if len(styles) == 0 {
		return nil
	}
	for _, italic := range []bool{italic, false} {
		for w := weight; w != ""; w = weightFallbacks[w] {
			for _, candidate := range append([]string{w}, weightAliases[w]...) {
				if style := subfamily(candidate, italic); slices.Contains(styles, style) {
					return d.typeface(name, style)
				}
			}
		}
	}
	return d.typeface(name, styles[0])
}
