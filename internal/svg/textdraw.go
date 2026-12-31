package svg

import (
	"math"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
)

// drawText は text 要素を描画します。
func (r *renderer) drawText(t *textComponent) {
	if !t.built || t.e.d.opts.Fonts == nil {
		return
	}
	t.layOut()
	if t.e.st.insideClip {
		r.setColor("fill", pdf.ParseColor("ffffff"))
	}
	width := 0.0
	t.eachNode(func(n *textNode) {
		for _, c := range n.chunks {
			width += c.advance + c.offset
		}
	})
	shift := 0.0
	switch t.e.cp().str(pTextAnchor) {
	case "middle":
		shift = -width / 2
	case "end":
		shift = -width
	}
	cursor := &point{0, r.d.size.outHeight}
	draw := func() { r.drawComponent(t, cursor, shift, 0) }
	switch t.e.cp().str(pWritingMode) {
	case "vertical-rl", "vertical-lr", "tb-rl", "tb":
		origin := *cursor
		if len(t.given.x) > 0 {
			origin.x = t.given.x[0]
		}
		if len(t.given.y) > 0 {
			origin.y = t.given.y[0]
		}
		r.rotate(-90, origin.x, origin.y, draw)
	default:
		draw()
	}
}

// drawComponent は部品の色や不透明度の命令を書き出し、その内側に文字を描画します。
func (r *renderer) drawComponent(t *textComponent, cursor *point, shift, baseline float64) {
	target := t.e.cur
	target.add(&call{op: "yield", data: func() {
		if shift != 0 {
			r.transform(matrix{1, 0, 0, 1, shift, 0})
		}
		baseline := baseline + t.baselineShift()
		if t.path != nil {
			r.drawAlongPath(t, t, t.baselineOffset()+baseline, t.start)
			return
		}
		for _, c := range t.children {
			if c.node != nil {
				r.drawNode(c.node, cursor, t.baselineOffset()+baseline)
				continue
			}
			r.save()
			r.drawComponent(c.component, cursor, 0, baseline)
			r.restore()
		}
	}})
	r.run(t.e.base.items)
	target.items = target.items[:len(target.items)-1]
}

func (r *renderer) drawNode(n *textNode, cursor *point, offset float64) {
	t := n.owner
	size := t.e.cp().fontSize
	for _, c := range n.chunks {
		if c.x != nil {
			cursor.x = *c.x
		}
		if c.dx != nil {
			cursor.x += *c.dx
		}
		if c.y != nil {
			cursor.y = *c.y
		}
		if c.dy != nil {
			cursor.y -= *c.dy
		}
		base := cursor.y + offset
		if !t.e.st.insideClip {
			r.drawDecoration(t, cursor.x, base, c.advance)
			if t.e.st.anchor != "" {
				bottom := base - t.face.descender()*size
				r.link(t.e.st.anchor, box{cursor.x, bottom + t.face.height()*size, cursor.x + c.advance, bottom})
			}
		}
		// textLength による調整は、文字を引き伸ばすか、文字の間隔を変えることで行う
		scaling, spacing := 100.0, t.glyphSpacing()
		extra := 0.0
		if c.fixed && t.stretchesGlyphs() {
			scaling = c.advance * 100 / c.width
		} else if c.fixed && c.count > 1 {
			gaps := c.count - 1
			if t.length == nil {
				gaps = c.count
			}
			spacing += (c.advance - c.width) / float64(gaps)
			if t.length == nil {
				extra = spacing
			}
		}
		word, _ := t.spacing(pWordSpacing)
		x := cursor.x
		r.withTextState(t, scaling, func() {
			for _, run := range c.runs {
				r.g.PlainText(r.left+x, r.bottom+base, c.rotate, pdf.TextRun{Font: run.face.font, Size: size, Kerning: t.kerned(),
					Glyphs: run.face.font.Shape(run.text, t.kerned()), CharSpacing: spacing, WordSpacing: word})
				x += run.face.width(run.text, size, t.kerned()) + spacing*float64(len([]rune(run.text)))
			}
		})
		cursor.x += c.advance + extra
	}
}

// withTextState は文字の描画モードと水平方向の拡大率を設定して fn を呼びます。
func (r *renderer) withTextState(t *textComponent, scaling float64, fn func()) {
	mode := "0"
	if !t.e.st.insideClip {
		fill, stroke := !t.e.cp().paint(pFill).none(), t.e.stroked()
		switch {
		case fill && stroke:
			mode = "2"
		case !fill && stroke:
			mode = "1"
		case !fill:
			mode = "3"
		}
	}
	if scaling != 100 {
		r.g.Raw("\n" + pdf.Reals(scaling) + " Tz")
		defer r.g.Raw("\n100.0 Tz")
	}
	if mode != "0" {
		r.g.Raw("\n" + mode + " Tr")
	}
	fn()
	if mode != "0" {
		r.g.Raw("\n0 Tr")
	}
}

func (r *renderer) drawDecoration(t *textComponent, x, y, width float64) {
	size := t.e.cp().fontSize
	underline, thickness := t.face.underline(size)
	decoration := t.e.cp().str(pTextDecoration)
	for _, line := range []struct {
		name   string
		offset float64
	}{{"underline", underline}, {"overline", size}, {"line-through", t.face.strikeout(size)}} {
		if strings.Contains(decoration, line.name) {
			r.g.Rect(r.left+x, r.bottom+y+line.offset+thickness/2-thickness, width, thickness).Fill()
		}
	}
}

// drawAlongPath は文字を 1 つずつパスに沿って描画し、描き終えた位置 (パスの始点からの距離) を返します。
func (r *renderer) drawAlongPath(path, t *textComponent, offset, distance float64) float64 {
	size := t.e.cp().fontSize
	for _, child := range t.children {
		if child.component != nil {
			r.save()
			distance = r.drawAlongPath(path, child.component, child.component.baselineOffset(), distance)
			r.restore()
			continue
		}
		for _, c := range child.node.chunks {
			for _, run := range c.runs {
				chars := []rune(run.text)
				for i, ch := range chars {
					width := run.face.width(string(ch), size, false)
					p, angle, ok := path.path.at(distance + width/2)
					if !ok {
						return distance
					}
					sin, cos := math.Sincos(angle * math.Pi / 180)
					x := p.x - width/2*cos
					y := t.e.d.size.outHeight - (p.y - width/2*sin) + offset
					r.withTextState(t, 100, func() {
						r.g.PlainText(r.left+x, r.bottom+y, -angle, pdf.TextRun{Font: run.face.font, Size: size, Glyphs: run.face.font.Shape(string(ch), false)})
					})
					distance += width
					if i+1 < len(chars) {
						next := string(chars[i+1])
						distance += run.face.width(string(ch)+next, size, true) - width - run.face.width(next, size, false)
					}
				}
			}
		}
	}
	return distance
}
