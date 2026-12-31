package theme

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

var (
	leadingFloatRx = regexp.MustCompile(`^\s*([-+]?(?:\d+(?:_\d+)*)?(?:\.\d+(?:_\d+)*)?(?:[eE][-+]?\d+)?)`)
	leadingIntRx   = regexp.MustCompile(`^\s*([-+]?\d+(?:_\d+)*)`)
)

// parseFloat は文字列の先頭にある数値を返します。数値がなければ 0 です (Ruby の String#to_f)。
func parseFloat(s string) float64 {
	number := strings.ReplaceAll(leadingFloatRx.FindStringSubmatch(s)[1], "_", "")
	if f, err := strconv.ParseFloat(number, 64); err == nil || math.IsInf(f, 0) {
		return f
	}
	// 「1e」のような途中までの指数
	return 0
}

// parseInt は文字列の先頭にある整数を返します (Ruby の String#to_i)。
func parseInt(s string) float64 {
	m := leadingIntRx.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	f, _ := strconv.ParseFloat(strings.ReplaceAll(m[1], "_", ""), 64)
	return f
}

// integral は、整数で表せる小数を int にします。
func integral(f float64) any {
	if f == math.Trunc(f) && math.Abs(f) < 1<<53 {
		return int(f)
	}
	return f
}

// FormatNumber は数値を文字列にします。整数で表せる値には小数点を付けません。
func FormatNumber(v float64) string {
	if v == math.Trunc(v) && math.Abs(v) < 1e15 {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// FormatFloat は小数を Ruby の Float#to_s と同じ形の文字列にします (整数で表せる値でも ".0" が付く)。
func FormatFloat(v float64) string {
	switch {
	case math.IsNaN(v):
		return "NaN"
	case math.IsInf(v, 1):
		return "Infinity"
	case math.IsInf(v, -1):
		return "-Infinity"
	}
	if a := math.Abs(v); a != 0 && (a < 1e-4 || a >= 1e16) {
		mantissa, exponent, _ := strings.Cut(strconv.FormatFloat(v, 'e', -1, 64), "e")
		if !strings.Contains(mantissa, ".") {
			mantissa += ".0"
		}
		return mantissa + "e" + exponent
	}
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}

// text は値を Ruby の to_s と同じ形の文字列にします。
func text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case cmyk:
		return x.String()
	}
	return inspect(v)
}

// inspect は値を Ruby の inspect と同じ形の文字列にします。
func inspect(v any) string {
	switch x := v.(type) {
	case nil:
		return "nil"
	case bool:
		return strconv.FormatBool(x)
	case int:
		return strconv.Itoa(x)
	case float64:
		return FormatFloat(x)
	case string:
		return strconv.Quote(x)
	case cmyk:
		return x.String()
	case []any:
		items := make([]string, len(x))
		for i, item := range x {
			items[i] = inspect(item)
		}
		return "[" + strings.Join(items, ", ") + "]"
	case *mapping:
		var items []string
		for _, key := range x.keys {
			items = append(items, strconv.Quote(key)+"=>"+inspect(x.values[key]))
		}
		return "{" + strings.Join(items, ", ") + "}"
	}
	return ""
}

// toFloat は値を数値にします (Ruby の to_f)。
func toFloat(v any) float64 {
	switch x := v.(type) {
	case int:
		return float64(x)
	case float64:
		return x
	case string:
		return parseFloat(x)
	}
	return 0
}
