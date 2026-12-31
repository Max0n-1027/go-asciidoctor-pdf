package converter

import (
	"regexp"
	"strconv"
	"strings"
)

const charRefPattern = `&(?:amp;)?(?:([a-z][a-z]+\d{0,2})|#(?:(\d\d\d{0,4})|x([0-9a-fA-F]{2,5})));`

var (
	tagRx         = regexp.MustCompile(`<[^>]+>\x00?`)
	charRefRx     = regexp.MustCompile(charRefPattern)
	leadCharRefRx = regexp.MustCompile(`^&(?:[a-z][a-z]+\d{0,2}|#(?:\d\d\d{0,4}|x[0-9a-fA-F]{2,5}));`)
	spacesRx      = regexp.MustCompile(` {2,}`)
)

var namedEntities = map[string]string{"amp": "&", "apos": "'", "gt": ">", "lt": "<", "nbsp": " ", "quot": `"`}

// sanitize は擬似 HTML からタグを取り除き、文字参照を展開して空白を詰めた文字列を返します。
func sanitize(s string) string {
	return strings.Trim(spacesRx.ReplaceAllString(stripMarkup(s), " "), rubySpace)
}

// stripMarkup はタグを取り除き、文字参照を展開します。空白はそのまま残します。
func stripMarkup(s string) string {
	if strings.Contains(s, "<") {
		s = tagRx.ReplaceAllString(s, "")
	}
	if !strings.Contains(s, "&") {
		return s
	}
	return charRefRx.ReplaceAllStringFunc(s, func(ref string) string {
		m := charRefRx.FindStringSubmatch(ref)
		if m[1] != "" {
			if text, ok := namedEntities[m[1]]; ok {
				return text
			}
			return "?"
		}
		return decodeCharCode(m[2], m[3])
	})
}

// decodeCharCode は 10 進または 16 進で書かれた文字コードを文字にします。
func decodeCharCode(decimal, hex string) string {
	digits, base := decimal, 10
	if digits == "" {
		digits, base = hex, 16
	}
	code, _ := strconv.ParseInt(digits, base, 32)
	return string(rune(code))
}

var unescapeXMLReplacer = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&")

// unescapeXML は特殊文字のエスケープを元に戻します。
func unescapeXML(s string) string { return unescapeXMLReplacer.Replace(s) }

// escapeAmp は文字参照の始まりではない & をエスケープします。
func escapeAmp(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		b.WriteByte(s[i])
		if s[i] == '&' && !leadCharRefRx.MatchString(s[i:]) {
			b.WriteString("amp;")
		}
	}
	return b.String()
}
