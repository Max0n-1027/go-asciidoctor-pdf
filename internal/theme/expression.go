package theme

import (
	"fmt"
	"math"
	"regexp"
	"strings"
)

var (
	variableRx         = regexp.MustCompile(`\$([a-z0-9_-]+)`)
	loneVariableRx     = regexp.MustCompile(`(?m)^\$([a-z0-9_-]+)$`)
	multiplyDivideOpRx = regexp.MustCompile(`(-?\d+(?:\.\d+)?) +([*/^]) +(-?\d+(?:\.\d+)?)`)
	addSubtractOpRx    = regexp.MustCompile(`(-?\d+(?:\.\d+)?) +([+-]) +(-?\d+(?:\.\d+)?)`)
	precisionFuncRx    = regexp.MustCompile(`(?m)^(round|floor|ceil)\(`)
	relativeUnitsRx    = regexp.MustCompile(`\d(r?em) `)
)

// evaluate は文字列の変数参照を展開し、数式を計算します。配列は要素ごとに処理します。
func (l *loader) evaluate(v any) (any, error) {
	return l.mapText(v, func(s string) (any, error) {
		expanded, err := l.expand(s)
		if s, ok := expanded.(string); ok {
			return calculate(s), err
		}
		return expanded, err
	})
}

// expandAll は文字列の変数参照だけを展開します。配列は要素ごとに処理します。
func (l *loader) expandAll(v any) (any, error) { return l.mapText(v, l.expand) }

func (l *loader) mapText(v any, fn func(string) (any, error)) (any, error) {
	switch x := v.(type) {
	case string:
		return fn(x)
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			var err error
			if out[i], err = l.mapText(item, fn); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	return v, nil
}

// expand は $name 形式の変数参照を展開します。値が変数 1 つだけなら、元の型のまま返します。
func (l *loader) expand(s string) (any, error) {
	switch strings.IndexByte(s, '$') {
	case -1:
		return s, nil
	case 0:
		if m := loneVariableRx.FindStringSubmatch(s); m != nil {
			return l.variable(s, m[1]), nil
		}
	case 1:
		if s[0] != '-' {
			break
		}
		if m := loneVariableRx.FindStringSubmatch(s[1:]); m != nil {
			return negate(l.variable(s[1:], m[1]))
		}
	}
	return variableRx.ReplaceAllStringFunc(s, func(ref string) string {
		return text(l.variable(ref, ref[1:]))
	}), nil
}

func negate(v any) (any, error) {
	switch x := v.(type) {
	case int:
		return -x, nil
	case float64:
		return -x, nil
	case string:
		return "-" + x, nil
	}
	return nil, fmt.Errorf("no implicit conversion of %s into String", inspect(v))
}

// variable は変数の値を返します。古い名前で参照されていれば、今の名前の値を返します。
func (l *loader) variable(ref, name string) any {
	name = strings.ReplaceAll(name, "-", "_")
	if v, ok := l.vars[name]; ok {
		return v
	}
	for old, category := range deprecatedCategoryKeys {
		if rest, ok := strings.CutPrefix(name, old+"_"); ok {
			if v, ok := l.vars[category+"_"+rest]; ok {
				return v
			}
		}
	}
	if key, ok := deprecatedKeys[name]; ok {
		if v, ok := l.vars[key]; ok {
			return v
		}
	}
	l.warn("unknown variable reference in PDF theme: " + ref)
	return ref
}

// calculate は数式を計算します。計算するものがなければ、元の文字列を返します。
func calculate(original string) any {
	expr := resolveMeasurements(original)
	units := ""
	if m := relativeUnitsRx.FindStringSubmatchIndex(expr); m != nil {
		units = expr[m[2]:m[3]]
		expr = expr[:m[2]] + expr[m[3]:]
	}
	expr = reduce(expr, "*/^", multiplyDivideOpRx)
	expr = reduce(expr, "+-", addSubtractOpRx)
	var result any
	if m := precisionFuncRx.FindStringSubmatch(expr); m != nil && strings.HasSuffix(expr, ")") {
		result = integral(roundWith(m[1], parseFloat(expr[len(m[1])+1:len(expr)-1])))
	} else if expr == original {
		return original
	} else if f := parseFloat(expr); f == parseInt(expr) {
		result = integral(f)
	} else {
		result = f
	}
	if units != "" {
		return text(result) + units
	}
	return result
}

// reduce は rx に一致する二項演算を、計算できるものがなくなるまで左から計算します。
func reduce(expr, operators string, rx *regexp.Regexp) string {
	for strings.ContainsAny(expr, operators) {
		result := rx.ReplaceAllStringFunc(expr, func(operation string) string {
			m := rx.FindStringSubmatch(operation)
			return FormatFloat(operate(parseFloat(m[1]), m[2], parseFloat(m[3])))
		})
		if result == expr {
			break
		}
		expr = result
	}
	return expr
}

func operate(a float64, operator string, b float64) float64 {
	switch operator {
	case "*":
		return a * b
	case "/":
		return a / b
	case "^":
		return math.Pow(a, b)
	case "+":
		return a + b
	}
	return a - b
}

func roundWith(function string, v float64) float64 {
	switch function {
	case "round":
		return math.Round(v)
	case "floor":
		return math.Floor(v)
	}
	return math.Ceil(v)
}
