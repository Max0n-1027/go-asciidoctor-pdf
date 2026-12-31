package asciidoc

import (
	"strconv"
	"strings"
)

var captionAttributeNames = map[string]string{"example": "example-caption", "figure": "figure-caption", "listing": "listing-caption", "table": "table-caption"}

func (b *Block) captionContext() string {
	if b.Context == "image" {
		return "figure"
	}
	return b.Context
}

// assignCaption は必要に応じてキャプション (例: "Figure 1. ") を割り当てます。
func (b *Block) assignCaption(value string, hasValue bool) {
	if b.Caption != "" || b.RawTitle == "" {
		return
	}
	if hasValue {
		b.Caption = value
		return
	}
	if v, ok := b.Doc.Attributes["caption"]; ok {
		b.Caption = v
		return
	}
	ctx := b.captionContext()
	if attrName := captionAttributeNames[ctx]; attrName != "" {
		if prefix, ok := b.Doc.Attributes[attrName]; ok {
			counter := ctx + "-number"
			b.Numeral = b.Doc.Counter(counter)
			// 変換時にも番号を参照できるように、属性定義として記録する
			b.AttrEntries = append(b.AttrEntries, AttrEntry{Name: counter, Value: b.Numeral})
			b.Caption = prefix + " " + b.Numeral + ". "
		}
	}
}

// assignNumeral はセクションに番号を割り当てます。
func (b *Block) assignNumeral(section *Block) {
	section.Index = b.nextSectionIndex
	b.nextSectionIndex++
	if !section.Numbered {
		return
	}
	doc := b.Doc
	switch {
	case section.Sectname == "appendix":
		section.Numeral = doc.Counter("appendix-number", "A")
		if caption, ok := doc.Attributes["appendix-caption"]; ok {
			section.Caption = caption + " " + section.Numeral + ": "
		} else {
			section.Caption = section.Numeral + ". "
		}
	case section.Sectname == "chapter" || section.NumberedChapter:
		section.Numeral = doc.Counter("chapter-number", "1")
	default:
		if section.Sectname == "part" {
			section.Numeral = intToRoman(b.nextSectionOrdinal)
		} else {
			section.Numeral = strconv.Itoa(b.nextSectionOrdinal)
		}
		b.nextSectionOrdinal++
	}
}

func intToRoman(n int) string {
	vals := []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1}
	syms := []string{"M", "CM", "D", "CD", "C", "XC", "L", "XL", "X", "IX", "V", "IV", "I"}
	var b strings.Builder
	for i, v := range vals {
		for n >= v {
			b.WriteString(syms[i])
			n -= v
		}
	}
	return b.String()
}
