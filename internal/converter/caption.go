package converter

import (
	"cmp"
	"strings"
)

type captionOpts struct {
	category   string
	bottom     bool
	blockAlign string
	blockWidth float64
	maxWidth   any
}

func (c *Converter) captionKey(category, suffix string) any {
	if category != "" {
		if v := c.theme.Get(category + "_caption" + suffix); v != nil {
			return v
		}
	}
	return c.theme.Get("caption" + suffix)
}

// inkCaption はキャプションを配置します。
func (c *Converter) inkCaption(s string, o captionOpts) {
	top, _ := c.captionKey(o.category, "_margin_outside").(float64)
	bottom, _ := c.captionKey(o.category, "_margin_inside").(float64)
	if o.bottom {
		top, bottom = bottom, top
	}
	container := c.width
	indent, align := c.captionLayout(o)
	cats := []fontCat{{"caption", -1}}
	if o.category != "" {
		cats = append(cats, fontCat{o.category + "_caption", -1})
	}
	c.themeFontCascade(cats, func() {
		po := prose{marginTop: &top, marginBottom: &bottom, align: align, noNormalize: true, normalizeLineHeight: true, hyphenate: true}
		po.decoration = textDecoration(func(suffix string) any { return c.theme.Get("caption" + suffix) })
		if bg := toClr(c.captionKey(o.category, "_background_color")); bg.set && c.scratch == 0 {
			h := c.heightOfTypesetText(s, po)
			y := c.y
			if !c.atPageTop() {
				y -= top
			}
			c.fillRect(c.left, y, container, h, bg)
		}
		c.indent(indent[0], indent[1], func() { c.inkProse(s, po) })
	})
}

// captionLayout は、キャプションの左右の字下げと、文字の配置を決めます。
func (c *Converter) captionLayout(o captionOpts) (indent [2]float64, textAlign string) {
	align := c.baseTextAlign
	switch v, _ := c.captionKey(o.category, "_align").(string); v {
	case "":
	case "inherit":
		align = cmp.Or(o.blockAlign, align)
	default:
		align = v
	}
	textAlign = align
	if v, _ := c.captionKey(o.category, "_text_align").(string); v != "" && v != "inherit" {
		textAlign = v
	}

	limit, _ := o.maxWidth.(string)
	if o.maxWidth == nil || limit == "none" {
		return indent, textAlign
	}
	ratio, isFit := strings.CutPrefix(limit, "fit-content")
	if !isFit {
		width := toF(o.maxWidth)
		if percent, ok := strings.CutSuffix(limit, "%"); ok {
			width = leadingFloat(percent) / 100 * c.width
		}
		return alignmentIndent(align, c.width-width), textAlign
	}
	// ブロックの幅に合わせる。fit-content(50%) のように、その幅に対する割合も指定できる
	width := cmp.Or(o.blockWidth, c.width)
	indent = alignmentIndent(o.blockAlign, c.width-width)
	if percent, ok := strings.CutSuffix(ratio, "%)"); ok {
		inner := alignmentIndent(align, width-width*leadingFloat(percent[1:])/100)
		indent[0] += inner[0]
		indent[1] += inner[1]
	}
	return indent, textAlign
}

// alignmentIndent は、余った幅 rest を配置に応じて左右に振り分けます。
func alignmentIndent(align string, rest float64) [2]float64 {
	switch {
	case rest <= 0:
		return [2]float64{}
	case align == "right":
		return [2]float64{rest, 0}
	case align == "center":
		return [2]float64{rest / 2, rest / 2}
	}
	return [2]float64{0, rest}
}

// captionHeight はキャプションの高さを、上下の余白も含めて返します。
func (c *Converter) captionHeight(s string, o captionOpts) float64 {
	ext := c.dryRun(dryRunOpts{keepTogether: true, enforce: true}, func() {
		if o.bottom {
			c.concealPageTop(func() { c.inkCaption(s, o) })
		} else {
			c.inkCaption(s, o)
		}
	})
	height, _ := ext.height()
	return height
}
