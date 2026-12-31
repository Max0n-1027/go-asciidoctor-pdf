package svg

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
)

// call は描画命令です。引数は種類ごとに決まった並びの数値で持ちます。
type call struct {
	op   string
	args []float64
	// evenOdd は塗りやクリップに偶奇規則を使うことを示す
	evenOdd bool
	color   color
	phase   float64
	// data は数値で表せない引数 (グラデーション・パターン・文字など)
	data     any
	children callList
}

func (r *renderer) call(c *call) {
	a := c.args
	children := func() { r.run(c.children.items) }
	fillOp := "f"
	if c.evenOdd {
		fillOp = "f*"
	}
	x := func(i int) float64 { return r.left + a[i] }
	y := func(i int) float64 { return r.bottom + a[i] }
	switch c.op {
	case "save":
		r.save()
	case "restore":
		r.restore()
	case "group":
		r.save()
		children()
		r.restore()
	case "opacity":
		r.save()
		r.g.GState(r.pdf.Opacity(a[0], a[1]))
		children()
		r.restore()
	case "transform":
		if len(c.children.items) == 0 {
			r.transform(matrix(a))
			return
		}
		r.save()
		r.transform(matrix(a))
		children()
		r.restore()
	case "rotate":
		r.rotate(a[0], a[1], a[2], children)
	case "move":
		r.g.MoveTo(x(0), y(1))
	case "line":
		r.g.LineTo(x(0), y(1))
	case "curve":
		r.g.CurveTo(x(0), y(1), x(2), y(3), x(4), y(5))
	case "close":
		r.g.ClosePath()
	case "rect":
		r.g.Rect(x(0), y(1)-a[3], a[2], a[3])
	case "rounded_rect":
		r.g.RoundedRect(x(0), y(1)-a[3], a[2], a[3], a[4])
	case "circle":
		r.g.Ellipse(x(0), y(1), a[2], a[2])
	case "ellipse":
		r.g.Ellipse(x(0), y(1), a[2], a[3])
	case "clip":
		if c.evenOdd {
			r.g.Raw("W* n")
		} else {
			r.g.Clip()
		}
	case "fill":
		children()
		r.g.Raw(fillOp)
	case "stroke":
		children()
		r.g.Stroke()
	case "fill_and_stroke":
		children()
		r.g.Raw(fillOp)
		children()
		r.g.Stroke()
	case "end_path":
		children()
		r.g.Raw("n")
	case "fill_color", "stroke_color":
		r.setColor(strings.TrimSuffix(c.op, "_color"), c.color.c)
	case "fill_gradient", "stroke_gradient":
		r.setGradient(strings.TrimSuffix(c.op, "_gradient"), c.data.(*shading))
	case "fill_pattern", "stroke_pattern":
		r.setPattern(strings.TrimSuffix(c.op, "_pattern"), r.tiling(c.data.(*tile)))
	case "line_width":
		r.gs.lineWidth = a[0]
		r.g.LineWidthReal(a[0])
	case "line_cap":
		r.gs.lineCap = a[0]
		r.g.LineCap(int(a[0]))
	case "line_join":
		r.gs.lineJoin = a[0]
		r.g.Raw(fmt.Sprintf("%d j", int(a[0])))
	case "miter_limit":
		r.g.Raw(pdf.Reals(a[0]) + " M")
	case "dash":
		r.gs.dash = "[] 0 d"
		if len(a) > 0 {
			r.gs.dash = fmt.Sprintf("[%s] %s d", pdf.Reals(a...), pdf.Reals(c.phase))
		}
		r.g.Raw(r.gs.dash)
	case "image":
		img, err := r.pdf.AddImage(c.data.([]byte))
		if err != nil {
			r.d.issue(unparseableImage)
			return
		}
		r.g.Image(img, x(0), y(1)-a[3], a[2], a[3])
	case "document":
		sub := c.data.(nested)
		r.document(sub.d, r.left, r.bottom, func() []*call { return sub.calls })
	case "text":
		r.drawText(c.data.(*textComponent))
	case "yield":
		c.data.(func())()
	case "soft_mask":
		r.g.GState(r.softMask(c.children.items))
	case "link":
		r.link(c.data.(string), box{a[0], a[1], a[2], a[3]})
	}
}

type callList struct{ items []*call }

func (l *callList) add(c *call) { l.items = append(l.items, c) }

func duplicate(calls []*call) []*call {
	out := make([]*call, len(calls))
	for i, c := range calls {
		dup := *c
		dup.args = slices.Clone(c.args)
		dup.children.items = duplicate(c.children.items)
		out[i] = &dup
	}
	return out
}
