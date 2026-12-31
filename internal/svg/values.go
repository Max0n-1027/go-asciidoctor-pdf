package svg

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// em は 1em の既定の大きさです。
const em = 16.0

var numberRx = regexp.MustCompile(`(?i)^[+-]?(?:\d*\.\d+|\d+)(?:e[+-]?\d+)?$`)

func parseNumber(s string) (float64, bool) {
	if !numberRx.MatchString(s) {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.Abs(v) > math.MaxFloat32 {
		return 0, false
	}
	if math.Abs(v) < 1.17549435e-38 {
		v = 0
	}
	return v, true
}

// leadingFloat は先頭の数値部分だけを読み取ります (Ruby の String#to_f)。
var leadingFloatRx = regexp.MustCompile(`^\s*[+-]?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?`)

func leadingFloat(s string) float64 {
	v, _ := strconv.ParseFloat(strings.TrimSpace(leadingFloatRx.FindString(s)), 64)
	return v
}

// length は単位付きの長さ、percentage は百分率です。
type length struct {
	v    float64
	unit string
}

type percentage float64

var (
	lengthRx     = regexp.MustCompile(`(?i)^([+-]?\d*(?:\.\d+)?(?:e[+-]?\d+)?)(em|rem|ex|px|in|cm|mm|pt|pc)?$`)
	percentageRx = regexp.MustCompile(`(?i)^([+-]?\d*(?:\.\d+)?(?:e[+-]?\d+)?)%$`)
	angleRx      = regexp.MustCompile(`(?i)^([+-]?\d*(?:\.\d+)?(?:e[+-]?\d+)?)(deg|grad|rad)?$`)
	commaWspRx   = regexp.MustCompile(`\s+,?\s*|,\s*`)
)

func parseLength(s string) (length, bool) {
	m := lengthRx.FindStringSubmatch(s)
	if m == nil {
		return length{}, false
	}
	v, ok := parseNumber(m[1])
	return length{v, strings.ToLower(m[2])}, ok
}

func parsePercentage(s string) (percentage, bool) {
	m := percentageRx.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	v, ok := parseNumber(m[1])
	return percentage(v), ok
}

func parseAngle(s string) (float64, bool) {
	m := angleRx.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, false
	}
	v, ok := parseNumber(m[1])
	switch strings.ToLower(m[2]) {
	case "grad":
		v *= 0.9
	case "rad":
		v *= 180 / math.Pi
	}
	return v, ok
}

// inch と mm は、それぞれ 1 インチと 1 mm の長さ (pt) です。本家と同じ丸めになるよう、mm は実行時に計算します。
var (
	inch = 72.0
	mm   = inch / 25.4
)

func (l length) pixels(fontSize float64) float64 {
	switch l.unit {
	case "em":
		return l.v * fontSize
	case "rem":
		return l.v * em
	case "ex":
		return l.v * (fontSize / 2)
	case "pc":
		return l.v * 12
	case "in":
		return l.v * inch
	case "cm":
		return l.v * 10 * mm
	case "mm":
		return l.v * mm
	}
	return l.v
}

// toPixels は長さか百分率を数値に換算します (axis は百分率の基準)。解釈できなければ 0 を返します。
func toPixels(value any, axis, fontSize float64) float64 {
	switch v := value.(type) {
	case float64:
		return v
	case length:
		return v.pixels(fontSize)
	case percentage:
		return float64(v) * axis / 100
	case string:
		v = strings.TrimSpace(v)
		if l, ok := parseLength(v); ok {
			return l.pixels(fontSize)
		}
		if p, ok := parsePercentage(v); ok {
			return float64(p) * axis / 100
		}
	}
	return 0
}

// splitList は空白やカンマで区切られた値を分割します (末尾の空要素は捨てる)。
func splitList(s string) []string {
	if s == "" {
		return nil
	}
	parts := commaWspRx.Split(s, -1)
	for len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

func splitNumbers(s string) ([]float64, bool) {
	var out []float64
	for _, part := range splitList(s) {
		v, ok := parseNumber(part)
		if !ok {
			return nil, false
		}
		out = append(out, v)
	}
	return out, true
}

// parseViewBox は viewBox 属性を解析します。
func parseViewBox(s string) ([4]float64, bool) {
	vs, ok := splitNumbers(strings.TrimSpace(s))
	if !ok || len(vs) != 4 {
		return [4]float64{}, false
	}
	return [4]float64(vs), true
}

var preserveAspectRatioRx = regexp.MustCompile(`^(?:defer\s+)?(?:none|x(?:Min|Mid|Max)Y(?:Min|Mid|Max))(?:\s+(?:meet|slice))?$`)

// validAttr は属性値が type の書式に従っているかどうかを返します。
func validAttr(typ any, value string) bool {
	if list, ok := typ.([]string); ok {
		return slices.Contains(list, value)
	}
	value = strings.TrimSpace(value)
	isNumber := func(s string) bool { _, ok := parseNumber(s); return ok }
	isPercentage := func(s string) bool { _, ok := parsePercentage(s); return ok }
	isLength := func(s string) bool { _, ok := parseLength(s); return ok || isPercentage(s) }
	all := func(fn func(string) bool) bool {
		for _, item := range splitList(value) {
			if !fn(item) {
				return false
			}
		}
		return true
	}
	switch typ {
	case "length":
		return isLength(value)
	case "number_or_percentage":
		return isNumber(value) || isPercentage(value)
	case "length_list":
		return all(isLength)
	case "number_list":
		return all(isNumber)
	case "view_box":
		_, ok := parseViewBox(value)
		return ok
	case "preserve_aspect_ratio":
		return preserveAspectRatioRx.MatchString(value)
	case "orient":
		_, ok := parseAngle(value)
		return ok || value == "auto"
	}
	return true
}

// cssValue は CSS の値の 1 項目です。関数形式なら fn に関数名が入ります。
type cssValue struct {
	text string
	fn   string
	args []string
}

var cssFuncRx = regexp.MustCompile(`^(?i)([a-z-]+)\(\s*`)

func parseCSSValues(s string) []cssValue {
	var out []cssValue
	for {
		s = strings.TrimLeft(s, " \t\r\n\f\v")
		if s == "" {
			return out
		}
		if m := cssFuncRx.FindStringSubmatch(s); m != nil {
			args, rest := parseCSSArgs(s[len(m[0]):])
			out = append(out, cssValue{fn: strings.ToLower(m[1]), args: args})
			s = rest
			continue
		}
		end := strings.IndexAny(s, " \t\r\n\f\v")
		if end < 0 {
			end = len(s)
		}
		out = append(out, cssValue{text: s[:end]})
		s = s[end:]
	}
}

func parseCSSArgs(s string) (args []string, rest string) {
	var cur strings.Builder
	quote := rune(0)
	escaped := false
	for i, ch := range s {
		switch {
		case escaped:
			escaped = false
			cur.WriteRune(ch)
		case ch == '\\':
			escaped = true
		case ch == '"' || ch == '\'':
			switch quote {
			case ch:
				quote = 0
			case 0:
				quote = ch
			default:
				cur.WriteRune(ch)
			}
		case quote == 0 && ch == ',':
			args = append(args, strings.TrimSpace(cur.String()))
			cur.Reset()
		case quote == 0 && ch == ')':
			return append(args, strings.TrimSpace(cur.String())), s[i+1:]
		default:
			cur.WriteRune(ch)
		}
	}
	return append(args, strings.TrimSpace(cur.String())), ""
}
