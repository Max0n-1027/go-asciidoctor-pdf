package asciidoc

import (
	"cmp"
	"strings"
)

// conditional は開いている条件ディレクティブです。
type conditional struct {
	target   string
	skipping bool
}

// condition は条件ディレクティブの 1 行です。
type condition struct {
	keyword, target, delimiter string
	// text は角括弧の中のテキストです。
	text    string
	hasText bool
}

// preprocessConditional は条件ディレクティブを処理します。
// 今の行をそのまま読める状態なら true、行を消費したなら false を返します。
func (r *Reader) preprocessConditional(c condition) bool {
	c.target = Downcase(c.target)
	if c.keyword == "endif" {
		r.endConditional(c)
		r.shift()
		return false
	}
	met := true
	if !r.skipping {
		var problem string
		if met, problem = r.evaluate(c); problem != "" {
			r.malformed(c, problem)
			r.shift()
			return false
		}
	}
	if c.keyword == "ifeval" || !c.hasText {
		r.skipping = r.skipping || !met
		r.conditionals = append(r.conditionals, conditional{c.target, r.skipping})
		r.shift()
		return false
	}
	// 1 行で完結する条件ディレクティブ
	if r.skipping || !met {
		r.shift()
		return false
	}
	text := strings.TrimRight(c.text, whitespace)
	r.replaceNext(text)
	// 置き換えた行が include ディレクティブなら、もう一度前処理する
	return !strings.HasPrefix(text, "include::")
}

func (r *Reader) malformed(c condition, problem string) {
	r.error("malformed preprocessor directive - " + problem + ": " + c.keyword + "::" + c.target + "[" + c.text + "]")
}

// endConditional は、開いている条件ディレクティブを閉じます。
func (r *Reader) endConditional(c condition) {
	last := len(r.conditionals) - 1
	switch {
	case c.hasText:
		r.malformed(c, "text not permitted")
	case last < 0:
		r.error("unmatched preprocessor directive: endif::" + c.target + "[]")
	case c.target != "" && c.target != r.conditionals[last].target:
		r.error("mismatched preprocessor directive: endif::" + c.target + "[], expected endif::" + r.conditionals[last].target + "[]")
	default:
		r.conditionals = r.conditionals[:last]
		r.skipping = last > 0 && r.conditionals[last-1].skipping
	}
}

// evaluate は、条件を満たすかどうかを返します。書き方の誤りがあれば、その内容を problem に返します。
func (r *Reader) evaluate(c condition) (met bool, problem string) {
	if c.keyword == "ifeval" {
		if c.target != "" {
			return false, "target not permitted"
		}
		if !c.hasText {
			return false, "missing expression"
		}
		m := evalExpressionRx.Match(strip(c.text))
		if m == nil {
			return false, "invalid expression"
		}
		return compare(r.resolveExprVal(m.S(1)), m.S(2), r.resolveExprVal(m.S(3))), ""
	}
	if c.target == "" {
		return false, "missing target"
	}
	names := []string{c.target}
	if c.delimiter != "" {
		names = strings.Split(c.target, c.delimiter)
	}
	defined := 0
	for _, name := range names {
		if _, ok := r.doc.Attributes[name]; ok {
			defined++
		}
	}
	if c.delimiter == "+" {
		met = defined == len(names)
	} else {
		met = defined > 0
	}
	return met == (c.keyword == "ifdef"), ""
}

// resolveExprVal は条件式の項の値を返します。値は string、float64、bool、nil のいずれかです。
func (r *Reader) resolveExprVal(val string) any {
	quoted := false
	for _, q := range []string{`"`, `'`} {
		if strings.HasPrefix(val, q) && strings.HasSuffix(val, q) {
			// 閉じ引用符は残す。そのため、引用符の種類が異なる値どうしは等しくならない (本家と同じ)
			quoted, val = true, val[1:]
			break
		}
	}
	if strings.Contains(val, "{") {
		val = r.doc.subAttributesOpts(val, attrSubOpts{missing: "drop"})
	}
	switch {
	case quoted:
		return val
	case val == "":
		return nil
	case val == "true":
		return true
	case val == "false":
		return false
	case strings.TrimRight(val, whitespace) == "":
		return " "
	case strings.Contains(val, "."):
		return Float(val)
	}
	return float64(Int(val))
}

// compare は条件式を評価します。大小を比べられない値どうしの比較は偽です。
func compare(lhs any, op string, rhs any) bool {
	switch op {
	case "==":
		return lhs == rhs
	case "!=":
		return lhs != rhs
	}
	order := 0
	switch a := lhs.(type) {
	case float64:
		b, ok := rhs.(float64)
		if !ok {
			return false
		}
		order = cmp.Compare(a, b)
	case string:
		b, ok := rhs.(string)
		if !ok {
			return false
		}
		order = cmp.Compare(a, b)
	default:
		return false
	}
	switch op {
	case "<":
		return order < 0
	case "<=":
		return order <= 0
	case ">":
		return order > 0
	}
	return order >= 0
}
