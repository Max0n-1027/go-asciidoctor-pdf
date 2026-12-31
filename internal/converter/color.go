package converter

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/theme"
)

// clr はテーマで指定される色です。
type clr struct {
	hex         string
	cmyk        []float64
	set         bool
	transparent bool
}

func toClr(v any) clr {
	switch x := v.(type) {
	case string:
		if x == "transparent" {
			return clr{transparent: true}
		}
		if x == "" {
			return clr{}
		}
		return clr{hex: x, set: true}
	case []float64:
		return clr{cmyk: x, set: true}
	case float64:
		return clr{hex: fmt.Sprintf("%06d", int(x)), set: true}
	}
	return clr{}
}

func hexClr(s string) clr { return clr{hex: s, set: s != ""} }

func (c clr) pdf() pdf.Color {
	if c.cmyk != nil && len(c.cmyk) == 4 {
		return pdf.CMYKColor(c.cmyk[0], c.cmyk[1], c.cmyk[2], c.cmyk[3])
	}
	return pdf.ParseColor(c.hex)
}

func (c clr) String() string {
	if c.cmyk != nil {
		parts := make([]string, len(c.cmyk))
		for i, v := range c.cmyk {
			parts[i] = theme.FormatNumber(v)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	return c.hex
}

// parseHexColor は "#RRGGBB" か "#RGB" の形の色を読み取ります。
func parseHexColor(v string) (clr, bool) {
	digits, ok := strings.CutPrefix(v, "#")
	if !ok || strings.IndexFunc(digits, func(r rune) bool { return !unicode.Is(unicode.ASCII_Hex_Digit, r) }) >= 0 {
		return clr{}, false
	}
	switch len(digits) {
	case 3:
		digits = string([]byte{digits[0], digits[0], digits[1], digits[1], digits[2], digits[2]})
	case 6:
	default:
		return clr{}, false
	}
	return hexClr(strings.ToUpper(digits)), true
}

// parseFontColor は font タグの色を読み取ります。"#RRGGBB"、CMYK の "[C, M, Y, K]"、"RRGGBB" のどれかの形です。
func parseFontColor(v string) (clr, bool) {
	switch {
	case v == "":
		return clr{}, false
	case v[0] == '#':
		return parseHexColor(v)
	case v[0] != '[':
		return hexClr(v), true
	}
	color := clr{cmyk: make([]float64, 4), set: true}
	for i, part := range strings.SplitN(strings.Trim(v, "[]"), ",", 4) {
		color.cmyk[i], _ = strconv.ParseFloat(strings.TrimSpace(part), 64)
	}
	return color, true
}
