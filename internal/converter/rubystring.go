package converter

import (
	"strconv"
	"strings"
)

const rubySpace = "\x00\t\n\v\f\r "

func isBlank(s string) bool { return strings.Trim(s, rubySpace) == "" }

// fields は空白で区切られた語を返します。全角空白などは区切りとして扱いません (Ruby の String#split 相当)。
func fields(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(rubySpace, r) })
}

// leadingFloat は文字列の先頭にある数値を返します (Ruby の String#to_f 相当)。
func leadingFloat(s string) float64 {
	end := 0
	for end < len(s) && (s[end] >= '0' && s[end] <= '9' || s[end] == '.' || (s[end] == '-' || s[end] == '+') && end == 0) {
		end++
	}
	v, _ := strconv.ParseFloat(strings.TrimSuffix(s[:end], "."), 64)
	return v
}
