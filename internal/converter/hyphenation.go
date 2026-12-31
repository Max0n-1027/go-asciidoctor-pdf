package converter

import (
	"cmp"
	"regexp"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/hyphen"
)

const softHyphen = "\u00ad"

var (
	wordRx = regexp.MustCompile(`[\p{L}\p{M}\p{Nd}\p{Pc}]+`)
	// pcdataRx は、文字参照やタグ (1) と、その間のテキスト (2) に一致します。
	pcdataRx = regexp.MustCompile(`(&#?[a-z\d]+;|<[^>]+>)|([^&<]+)`)
)

// initHyphenation は、hyphens 属性とテーマに従ってハイフネーションの辞書を読み込みます。
func (c *Converter) initHyphenation(doc *asciidoc.Document) {
	c.hyphenator = nil
	language, ok := doc.Attributes["hyphens"]
	if !ok {
		if !doc.AttrUnspecified("hyphens") {
			return
		}
		switch v := c.theme.Get("base_hyphens").(type) {
		case nil:
			return
		case bool:
			if !v {
				return
			}
		case string:
			language = v
		}
	}
	language = cmp.Or(language, doc.Attr("lang"), "en_us")
	if language == "en" {
		language = "en_us"
	}
	hyphenator, err := hyphen.New(strings.ToLower(strings.ReplaceAll(language, "-", "_")))
	if err != nil {
		c.logf("WARN", "hyphenation is not available: %v", err)
		return
	}
	c.hyphenator = hyphenator
}

// hyphenateText は、単語の区切れる位置にソフトハイフンを挿入します。タグや、URL をそのまま表示するリンクの中は対象にしません。
func (c *Converter) hyphenateText(s string) string {
	if c.hyphenator == nil {
		return s
	}
	hyphenate := func(text string) string {
		return wordRx.ReplaceAllStringFunc(text, func(word string) string { return c.hyphenator.Hyphenate(word, softHyphen) })
	}
	if !strings.ContainsAny(s, "<&") {
		return hyphenate(s)
	}
	inBareLink := false
	return pcdataRx.ReplaceAllStringFunc(s, func(part string) string {
		switch {
		case part[0] != '<' && part[0] != '&':
			if inBareLink {
				return part
			}
			return hyphenate(part)
		case inBareLink:
			inBareLink = part != "</a>"
		case strings.HasPrefix(part, "<a "):
			inBareLink = strings.Contains(part, ` class="bare"`) || strings.Contains(part, ` class="bare `)
		}
		return part
	})
}
