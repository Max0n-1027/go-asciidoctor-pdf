package asciidoc

import (
	"regexp"
	"strconv"
	"strings"
)

// Int は文字列の先頭にある整数を返します。数字で始まらなければ 0 です (Ruby の String#to_i と同じ)。
func Int(s string) int {
	start := 0
	for start < len(s) && (s[start] == ' ' || s[start] >= '\t' && s[start] <= '\r') {
		start++
	}
	end := start
	if end < len(s) && (s[end] == '-' || s[end] == '+') {
		end++
	}
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	n, _ := strconv.Atoi(s[start:end])
	return n
}

var floatRx = regexp.MustCompile(`^\s*[-+]?\d+(?:_\d+)*(?:\.\d+)?(?:[eE][-+]?\d+)?`)

// Float は文字列の先頭にある数値を返します。数字で始まらなければ 0 です (Ruby の String#to_f と同じ)。
func Float(s string) float64 {
	f, _ := strconv.ParseFloat(strings.ReplaceAll(strip(floatRx.FindString(s)), "_", ""), 64)
	return f
}
