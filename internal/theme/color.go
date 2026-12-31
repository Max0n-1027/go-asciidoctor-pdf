package theme

import (
	"fmt"
	"slices"
	"strings"
)

// cmyk は CMYK の色です。各成分は 0〜100 です。
type cmyk []float64

func (c cmyk) String() string {
	parts := make([]string, len(c))
	for i, v := range c {
		parts[i] = FormatNumber(v)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// toColor は色の値を "RRGGBB"、"transparent"、CMYK、nil のどれかにそろえます。
func toColor(v any) any {
	switch x := v.(type) {
	case nil, cmyk:
		return v
	case string:
		if x == "transparent" {
			return x
		}
	case []any:
		switch len(x) {
		case 4:
			return cmykColor(x)
		case 3:
			return fmt.Sprintf("%02X%02X%02X", int(toFloat(x[0])), int(toFloat(x[1])), int(toFloat(x[2])))
		}
		return hexColor(joinText(x))
	}
	return hexColor(text(v))
}

// cmykColor は 4 つの成分から色を作ります。1 以下の数値は割合とみなします。
func cmykColor(parts []any) any {
	color := make(cmyk, len(parts))
	for i, part := range parts {
		switch part.(type) {
		case int, float64:
			color[i] = toFloat(part)
			if color[i] <= 1 {
				color[i] *= 100
			}
		default:
			color[i] = parseFloat(text(part))
		}
	}
	switch {
	case slices.Equal(color, cmyk{0, 0, 0, 0}):
		return "FFFFFF"
	case slices.Equal(color, cmyk{100, 100, 100, 100}):
		return "000000"
	}
	return color
}

// hexColor は 3 桁の色を 6 桁に広げ、それ以外は 6 桁になるよう切り詰めるか先頭に 0 を補います。
func hexColor(s string) string {
	digits := []rune(s)
	switch n := len(digits); {
	case n == 3:
		digits = []rune{digits[0], digits[0], digits[1], digits[1], digits[2], digits[2]}
	case n > 6:
		digits = digits[:6]
	case n < 6:
		digits = append([]rune(strings.Repeat("0", 6-n)), digits...)
	}
	return strings.ToUpper(string(digits))
}

func joinText(list []any) string {
	var b strings.Builder
	for _, item := range list {
		if nested, ok := item.([]any); ok {
			b.WriteString(joinText(nested))
		} else {
			b.WriteString(text(item))
		}
	}
	return b.String()
}
