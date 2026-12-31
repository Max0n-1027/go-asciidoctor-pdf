package converter

import (
	"strconv"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
)

func (c *Converter) convertColist(node *Block) {
	t := c.theme
	if !c.atPageTop() {
		if prev := prevSibling(node); prev != nil && (prev.Context == "listing" || prev.Context == "literal") {
			c.marginSpace(t.Float("callout_list_margin_top_after_code", 0))
		}
	}
	c.addDestForBlock(node)
	c.listNumerals = append(c.listNumerals, listNumeral{kind: "int", n: 1})
	spacing := t.Float("list_item_spacing", 0)
	if v, ok := t.Num("callout_list_item_spacing"); ok {
		spacing = v
	}
	o := prose{normalizeLineHeight: true}
	if a := resolveTextAlignFromRole(node.Roles()); a != "" {
		o.align = a
	} else if a := t.Str("list_text_align"); a != "" {
		o.align = a
	}
	c.themeFont("callout_list", -1, func() {
		var lm lineMetrics
		c.themeFont("conum", -1, func() { lm = c.calcLineMetrics(c.baseLineHeight) })
		for i, item := range node.Blocks {
			c.allocateSpaceForListItem(lm)
			io := o
			io.marginBottom = &spacing
			if i == len(node.Blocks)-1 {
				io.marginBottom = fptr(0)
			}
			c.convertColistItem(item, io)
		}
	})
	c.listNumerals = c.listNumerals[:len(c.listNumerals)-1]
	c.marginAfter("prose", node)
}

func (c *Converter) convertColistItem(node *Block, o prose) {
	idx := c.listNumerals[len(c.listNumerals)-1].n
	c.listNumerals[len(c.listNumerals)-1].n++
	var markerWidth float64
	c.themeFont("conum", -1, func() {
		marker := c.conumGlyph(idx)
		markerWidth = c.renderedWidthOfString(marker + "x")
		color := c.fontColor
		if v := c.theme.Get("callout_list_marker_font_color"); v != nil {
			color = toClr(v)
		}
		c.float(func() {
			lm := c.calcLineMetrics(c.baseLineHeight)
			c.drawMarker([]frag{{text: marker, color: color}}, 0, markerWidth, lm, textOpts{align: "center", leading: lm.leading})
		})
	})
	c.indent(markerWidth, 0, func() { c.traverseListItem(node, "colist", o) })
}

// conumGlyphs は、吹き出し番号の字形の並びを返します。spec は circled、filled、または「A-Z, \u2460」のような文字の範囲の並びです。
func conumGlyphs(spec string) (glyphs []rune) {
	switch spec {
	case "circled":
		spec = "①-⑳"
	case "filled":
		spec = "❶-❿, ⓫-⓴"
	}
	char := func(s string) rune {
		if code, ok := strings.CutPrefix(s, `\u`); ok {
			n, _ := strconv.ParseInt(code, 16, 32)
			return rune(n)
		}
		for _, r := range s {
			return r
		}
		return 0
	}
	for part := range strings.SplitSeq(spec, ",") {
		from, to, isRange := strings.Cut(strings.TrimSpace(part), "-")
		first := char(from)
		last := first
		if isRange {
			last = char(to)
		}
		for r := first; r <= last && r != 0; r++ {
			glyphs = append(glyphs, r)
		}
	}
	return glyphs
}

func (c *Converter) conumGlyph(n int) string {
	if n >= 1 && n <= len(c.conumGlyphs) {
		return string(c.conumGlyphs[n-1])
	}
	return "(" + strconv.Itoa(n) + ")"
}

func (c *Converter) conumGlyphSafe(n int) string {
	if c.conumGlyphs == nil {
		// 変換開始前 (パース中) に呼ばれた場合の既定値
		if n >= 1 && n <= 20 {
			return string(rune(0x2460 + n - 1))
		}
		return "(" + strconv.Itoa(n) + ")"
	}
	return c.conumGlyph(n)
}

func (c *Converter) inlineCallout(n *asciidoc.Inline) string {
	num, _ := strconv.Atoi(n.Text)
	result := c.conumGlyphSafe(num)
	if family := c.theme.Str("conum_font_family"); family != "" && family != c.fontFamily {
		result = `<font name="` + family + `">` + result + "</font>"
	}
	if color := c.themeClr("conum_font_color"); color.set {
		result = `<font color="` + color.String() + `">` + result + "</font>"
	}
	return result
}
