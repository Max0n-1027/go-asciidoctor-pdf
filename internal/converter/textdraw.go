package converter

import (
	"strings"
	"unicode/utf8"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
)

// visibleText は行末の空白と、行の途中のソフトハイフンを取り除いた文字列を返します。
func (f *lineFrag) visibleText() string {
	s := strings.ReplaceAll(f.text, zwsp, "")
	if f.excludeTrailing {
		s = strings.TrimRight(s, rubySpace)
		if f.hyphenated && s != "" {
			_, n := utf8.DecodeLastRuneInString(s)
			return strings.ReplaceAll(s[:len(s)-n], shy, "") + s[len(s)-n:]
		}
		return s
	}
	if f.hyphenated {
		s = strings.ReplaceAll(s, shy, "")
	}
	return s
}

// drawLine は 1 行を描画します。
func (b *textBox) drawLine(line *textLine, x, width float64) {
	c := b.c
	c.inked()
	switch b.o.align {
	case "center":
		x += width*0.5 - line.width*0.5
	case "right":
		x += width - line.width
	}
	wordSpacing := 0.0
	if b.o.align == "justify" && line.spaces > 0 && (b.o.forceJustify || !line.paraEnd) {
		wordSpacing = (width - line.width) / float64(line.spaces)
	}
	baseline := b.top + b.baseline
	b.lastBaseline = baseline
	g := pdf.NewG()
	for i := range line.frags {
		f := &line.frags[i]
		if f.text == "\n" {
			break
		}
		f.left, f.baseline = x, baseline
		switch {
		case f.sub:
			f.baseline -= f.desc
		case f.sup:
			f.baseline += 0.85 * f.asc
		}
		f.end = x + f.width
		if wordSpacing != 0 {
			f.end += wordSpacing * float64(strings.Count(f.shown, " "))
		}
		if f.pos != nil {
			*f.pos = fragPos{page: c.page, right: f.end, top: f.baseline + f.asc, set: true}
		}
		if c.scratch == 0 {
			b.drawFrag(g, f, wordSpacing)
		}
		x = f.end
	}
	if c.scratch == 0 {
		c.pdf.Pages[c.page].Add(g.Bytes())
	}
}

// fragPos は描画した断片の位置です。
type fragPos struct {
	page       int
	right, top float64
	set        bool
}

// drawFrag は断片を背景・文字・装飾の順に描画します。
func (b *textBox) drawFrag(g *pdf.G, f *lineFrag, wordSpacing float64) {
	c := b.c
	top, bottom := f.baseline+f.asc, f.baseline-f.desc
	if f.boxed() {
		b.drawFragBox(g, f, top, bottom)
	}
	switch {
	case f.name != "":
		c.addInlineDest(f.frag, f.left, top)
		return
	case f.image != nil && f.image.placed:
		color := c.fragColor(f.frag).pdf()
		g.FillColor(color).StrokeColor(color)
		c.drawInlineImage(g, f, top, bottom)
	case f.shown != "" && f.text != dummyText:
		x := f.left
		if f.align == "center" || f.align == "right" {
			gap := f.borderOffset.value * 2
			if f.frag.width != "" {
				gap = f.end - f.left - measureText(f.font, f.size, f.spacing, f.shown, false)
			}
			if gap > 0 {
				if f.align == "center" {
					gap *= 0.5
				}
				x += gap
			}
		}
		g.Text(x, f.baseline, pdf.TextRun{Font: f.font, Size: f.size, Color: c.fragColor(f.frag).pdf(), Glyphs: f.font.Shape(f.shown, b.kerning),
			Kerning: b.kerning, CharSpacing: f.spacing, WordSpacing: wordSpacing})
	}
	if f.decoration.active() {
		g.Save()
		if width := f.lineWidth; width.set {
			g.LineWidth(width.value)
		} else if width = c.textDecorationWidth; width.set {
			g.LineWidth(width.value)
		}
		color := f.lineColor
		if !color.set {
			color = c.fragColor(f.frag)
			if c.cell != nil && c.cell.text && !f.color.set {
				// 表のセルの文字色は線には適用されず、既定の黒になる
				color = hexClr("000000")
			}
		}
		y := f.baseline - 1.25
		if !f.underline {
			y = f.baseline + f.asc*0.3
		}
		g.StrokeColor(color.pdf()).MoveTo(f.left, y).LineTo(f.end, y).Stroke().Restore()
	}
	if f.link != "" || f.anchor != "" {
		page := c.pdf.Pages[c.page]
		page.Annots = append(page.Annots, pdf.Annot{Rect: [4]float64{f.left, bottom, f.end, top}, URI: f.link, Dest: f.anchor})
	}
}

// drawFragBox は断片の背景と枠線を描画します。
func (b *textBox) drawFragBox(g *pdf.G, f *lineFrag, top, bottom float64) {
	x, width := f.left, f.end-f.left
	switch {
	case f.lineBg:
		// ソースコードの行全体の背景
		gap := f.lineGap
		top, bottom = top+gap*0.5, bottom-gap*0.5
		if f.extend {
			width = b.x + b.width - f.left
		}
	case f.borderOffset.set:
		top, bottom = top+f.borderOffset.value, bottom-f.borderOffset.value
	}
	outline := func() *pdf.G {
		if f.borderRadius > 0 {
			return g.RoundedRect(x, bottom, width, top-bottom, f.borderRadius)
		}
		return g.Rect(x, bottom, width, top-bottom)
	}
	if f.bg.set {
		g.FillColor(f.bg.pdf())
		outline().Fill()
	}
	if f.bordered() {
		// 線の太さを元に戻さないと、後に続く下線などの太さが変わる
		g.Save().StrokeColor(f.borderColor.pdf()).LineWidth(f.borderWidth.value)
		outline().Stroke().Restore()
	}
}

func (c *Converter) fragColor(f *frag) clr {
	if f.color.set {
		return f.color
	}
	return c.fontColor
}
