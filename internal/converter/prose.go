package converter

import (
	"cmp"
	"strings"
)

type prose struct {
	margin, marginTop, marginBottom *float64
	align                           string
	lineHeight                      float64
	transform                       *string
	anchor                          string
	anchorSelf                      bool
	noNormalize                     bool
	// styles は現在のフォントスタイルを断片に継承させるか
	inheritStyles bool
	bold, italic  bool
	decoration
	color               clr
	hangingIndent       float64
	indentParagraphs    float64
	bottomGutter        float64
	normalizeLineHeight bool
	singleLine          bool
	plain               bool
	hyphenate           bool
	charSpacing         float64
	noKerning           bool
	firstLine           *firstLineOpts
	// size は配置時だけ適用するフォントサイズ (autofit 用)
	size float64
}

func fptr(v float64) *float64 { return &v }

func (c *Converter) proseFrags(s string, o prose) []frag {
	var inherited *frag
	if o.inheritStyles || o.bold || o.italic || o.decoration.active() {
		inherited = &frag{bold: o.bold, italic: o.italic, decoration: o.decoration}
		if o.inheritStyles {
			inherited.bold = inherited.bold || c.fontBold
			inherited.italic = inherited.italic || c.fontItalic
		}
	}
	if c.cjkLineBreaks {
		s = insertCJKBreaks(s)
	}
	if o.plain {
		f := frag{text: s}
		if inherited != nil {
			f = *inherited
			f.text = s
		}
		return []frag{f}
	}
	return c.parseText(s, !o.noNormalize, inherited)
}

func isCJK(r rune) bool {
	return r == 0x3000 || (r >= 0x30a0 && r <= 0x30ff) || (r >= 0x3040 && r <= 0x309f) || (r >= 0x4e00 && r <= 0x9fff) ||
		(r >= 0x3400 && r <= 0x4dbf) || (r >= 0xf900 && r <= 0xfaff) || (r >= 0xff00 && r <= 0xffef) || (r >= 0x20000 && r <= 0x2ffff)
}

// insertCJKBreaks は CJK 文字の前にゼロ幅スペースを挿入します (scripts=cjk)。
func insertCJKBreaks(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag && isCJK(r):
			b.WriteString(zwsp)
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (c *Converter) proseTextOpts(o prose, lm lineMetrics) textOpts {
	return textOpts{align: o.align, leading: lm.leading, normalizeLineHeight: o.normalizeLineHeight, charSpacing: o.charSpacing,
		singleLine: o.singleLine, bottomGutter: o.bottomGutter, indentFirst: o.indentParagraphs, noKerning: o.noKerning}
}

// inkProse は文章を現在位置に配置します (Asciidoctor PDF の ink_prose 相当)。
func (c *Converter) inkProse(s string, o prose) {
	top, bottom := 0.0, c.theme.Float("prose_margin_bottom", 0)
	if o.margin != nil {
		top, bottom = *o.margin, *o.margin
	} else {
		if o.marginTop != nil {
			top = *o.marginTop
		}
		if o.marginBottom != nil {
			bottom = *o.marginBottom
		}
	}
	transform := c.textTransform
	if o.transform != nil {
		transform = *o.transform
	}
	if transform != "" && transform != "none" {
		s = transformText(s, transform)
	}
	if o.hyphenate {
		s = c.hyphenateText(s)
	}
	if o.anchorSelf {
		s = "<a>" + s + "</a>"
	} else if o.anchor != "" {
		s = `<a anchor="` + o.anchor + `">` + s + "</a>"
	}
	c.marginSpace(top)
	lh := o.lineHeight
	if lh == 0 {
		lh = c.baseLineHeight
	}
	lm := c.calcLineMetrics(lh)
	o.align = cmp.Or(o.align, c.baseTextAlign)
	frags := c.proseFrags(s, o)
	c.typesetFragments(frags, lm, o)
	c.marginSpace(bottom)
}

// typesetFragments は断片を現在位置に配置します。行揃えの指定がなければ左揃えにします。
func (c *Converter) typesetFragments(frags []frag, lm lineMetrics, o prose) {
	to := c.proseTextOpts(o, lm)
	saved := c.fontColor
	if o.color.set {
		c.fontColor = o.color
	}
	savedSize := c.fontSize
	if o.size > 0 {
		c.fontSize = o.size
	}
	to.initialGap = lm.padTop
	switch {
	case o.hangingIndent > 0:
		to.indentFirst = -o.hangingIndent
		c.indent(o.hangingIndent, 0, func() { c.fillText(frags, to) })
	case o.firstLine != nil:
		c.fillTextFirstLine(frags, to, *o.firstLine)
	default:
		c.fillText(frags, to)
	}
	c.fontSize = savedSize
	c.fontColor = saved
	c.moveDown(lm.padBottom)
}

// heightOfTypesetText は文章を配置したときの高さを返します。
func (c *Converter) heightOfTypesetText(s string, o prose) float64 {
	lh := o.lineHeight
	if lh == 0 {
		lh = c.baseLineHeight
	}
	lm := c.calcLineMetrics(lh)
	transform := c.textTransform
	if o.transform != nil {
		transform = *o.transform
	}
	if transform != "" && transform != "none" {
		s = transformText(s, transform)
	}
	h := lm.padTop
	if s != "" {
		h += c.heightOfFragments(c.proseFrags(s, o), c.width, c.proseTextOpts(o, lm))
	}
	if !o.singleLine {
		h += lm.padBottom
	}
	return h
}
