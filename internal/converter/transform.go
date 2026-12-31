package converter

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
)

var smallCaps = []rune("ᴀʙᴄᴅᴇғɢʜɪᴊᴋʟᴍɴoᴘǫʀsᴛᴜᴠᴡxʏᴢ")

// transformPlain はタグや文字参照を含まない文字列に文字変換を適用します。
func transformPlain(s, transform string) string {
	switch transform {
	case "uppercase":
		return cases.Upper(language.Und).String(s)
	case "lowercase":
		return asciidoc.Downcase(s)
	case "capitalize":
		var b strings.Builder
		start := true
		for _, r := range s {
			switch {
			case unicode.IsSpace(r):
				start = true
			case start:
				r, start = unicode.ToTitle(r), false
			default:
				r = unicode.ToLower(r)
			}
			b.WriteRune(r)
		}
		return b.String()
	case "smallcaps":
		// 合成済みの文字は基底文字と結合文字に分けてから変換する
		return strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' {
				return smallCaps[r-'a']
			}
			return r
		}, norm.NFD.String(s))
	}
	return s
}

// transformText は擬似 HTML のテキスト部分だけに文字変換を適用します。
func transformText(s, transform string) string {
	if transform == "" || transform == "none" {
		return s
	}
	if !strings.ContainsAny(s, "<&") {
		return transformPlain(s, transform)
	}
	var b strings.Builder
	i := 0
	for i < len(s) {
		switch s[i] {
		case '<':
			end := strings.IndexByte(s[i:], '>')
			if end < 0 {
				b.WriteString(transformPlain(s[i:], transform))
				return b.String()
			}
			b.WriteString(s[i : i+end+1])
			i += end + 1
		case '&':
			end := strings.IndexByte(s[i:], ';')
			if end > 0 && end <= 10 && transform != "lowercase" {
				b.WriteString(s[i : i+end+1])
				i += end + 1
			} else {
				b.WriteByte('&')
				i++
			}
		default:
			j := strings.IndexAny(s[i:], "<&")
			if j < 0 {
				j = len(s) - i
			}
			b.WriteString(transformPlain(s[i:i+j], transform))
			i += j
		}
	}
	return b.String()
}

// transformNodes は節点以下のテキストをつなげた文字列に文字変換を適用し、元の区切りに従って書き戻します。
func transformNodes(nodes []*markupNode, transform string) {
	var texts []*markupNode
	var collect func([]*markupNode)
	collect = func(nodes []*markupNode) {
		for _, n := range nodes {
			if n.kind == markupText {
				texts = append(texts, n)
			}
			collect(n.children)
		}
	}
	collect(nodes)
	var all strings.Builder
	for _, n := range texts {
		all.WriteString(n.text)
	}
	runes := []rune(transformPlain(all.String(), transform))
	for i, n := range texts {
		size := min(utf8.RuneCountInString(n.text), len(runes))
		if i == len(texts)-1 {
			size = len(runes)
		}
		n.text = string(runes[:size])
		runes = runes[size:]
	}
}
