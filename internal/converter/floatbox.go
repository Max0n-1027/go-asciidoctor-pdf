package converter

import (
	"cmp"
)

// resolveAssetPath はテーマや文書からの相対パスを解決します。
// floatBox は回り込み画像の横にある、文章を流し込める領域です。
type floatBox struct {
	page                int
	top, bottom         float64
	left, width, height float64
	gapY                float64
}

func (c *Converter) initFloatBox(blockWidth, blockHeight float64, floatTo string) {
	gap := [2]float64{12, 6}
	if list := c.theme.List("image_float_gap"); len(list) > 0 {
		gap[0], gap[1] = toF(list[0]), toF(list[0])
		if len(list) > 1 {
			gap[1] = toF(list[1])
		}
	}
	floatW, floatH := blockWidth+gap[0], blockHeight+gap[1]
	left := c.left
	if floatTo != "right" {
		left += floatW
	}
	top := c.y + blockHeight
	height := min(top-c.bottom, floatH)
	c.y = top
	c.floatBox = &floatBox{page: c.page, top: top, bottom: top - height, left: left, width: c.width - floatW, height: height, gapY: gap[1]}
}

// inkParagraphInFloatBox は回り込み画像の横に段落を流し込みます。
func (c *Converter) inkParagraphInFloatBox(node *Block, fb *floatBox, o prose, cats []fontCat, next *Block, insertMarginBottom func()) {
	c.floatBox = nil
	o.align = cmp.Or(o.align, c.baseTextAlign)
	var lm lineMetrics
	var overflow []frag
	var to textOpts
	startY := c.y
	startPage := fb.page
	blockBottom := fb.bottom + fb.gapY
	endY, drawn := 0.0, false
	boxHeight := 0.0
	run := func(fn func()) {
		if len(cats) > 0 {
			c.themeFontCascade(cats, fn)
		} else {
			fn()
		}
	}
	run(func() {
		lm = c.calcLineMetrics(c.baseLineHeight)
		finalGap := descender(c.currentFont(), c.fontSize) + lm.padBottom
		lineHeightLength := lm.height + lm.leading + lm.padTop
		boxHeight = min(c.cursor(), fb.height-(fb.top-startY)+lineHeightLength)
		transform := c.textTransform
		text := node.Content()
		if transform != "" {
			text = transformText(text, transform)
		}
		if o.hyphenate {
			text = c.hyphenateText(text)
		}
		frags := c.proseFrags(text, o)
		to = c.proseTextOpts(o, lm)
		indentFirst := to.indentFirst
		to.indentFirst = 0
		box := c.newTextBox(frags, fb.left, startY-lm.padTop, fb.width, boxHeight, to)
		box.indent = indentFirst
		overflow = box.render(true)
		if box.lines > 0 {
			drawn = true
			endY = box.lastBaseline - finalGap
			c.y = endY
		}
	})
	if len(overflow) == 0 {
		switch {
		case next != nil && next.Context == "paragraph":
			insertMarginBottom()
			if c.page == startPage && c.y > startY-boxHeight {
				c.floatBox = fb
			}
		case endY > blockBottom:
			c.y = blockBottom
			c.themeMargin("block", "bottom", next != nil)
		default:
			insertMarginBottom()
		}
		return
	}
	oo := prose{align: o.align}
	if !drawn {
		oo.indentParagraphs = o.indentParagraphs
		if startY > fb.bottom {
			c.y = fb.bottom
		}
	}
	run(func() { c.typesetFragments(overflow, lm, oo) })
	insertMarginBottom()
}
