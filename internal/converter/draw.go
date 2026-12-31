package converter

import "github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"

// fillRect は左上が (x, top) の矩形を塗ります。
func (c *Converter) fillRect(x, top, w, h float64, col clr) {
	if !col.set || h <= 0 {
		return
	}
	c.draw(pdf.NewG().FillColor(col.pdf()).Rect(x, top-h, w, h).Fill())
}

// strokeRule は (x1, y1) から (x2, y2) まで罫線を引きます。水平線か垂直線だけを想定しています。
func (c *Converter) strokeRule(col clr, width float64, style string, x1, y1, x2, y2 float64) {
	g := pdf.NewG()
	addRule(g, col, width, style, x1, y1, x2, y2)
	c.draw(g)
}

func addRule(g *pdf.G, col clr, width float64, style string, x1, y1, x2, y2 float64) {
	if width <= 0 || !col.set {
		return
	}
	g.Save().StrokeColor(col.pdf())
	if style == "double" {
		dx, dy := 0.0, width/3
		if x1 == x2 {
			dx, dy = width, 0
			g.LineWidth(width)
		} else {
			g.LineWidthReal(width / 3)
		}
		g.MoveTo(x1-dx, y1+dy).LineTo(x2-dx, y2+dy).Stroke()
		g.MoveTo(x1+dx, y1-dy).LineTo(x2+dx, y2-dy).Stroke()
	} else {
		g.LineWidth(width)
		applyLineStyle(g, style, width)
		g.MoveTo(x1, y1).LineTo(x2, y2).Stroke()
	}
	g.Restore()
}

func applyLineStyle(g *pdf.G, style string, width float64) {
	switch style {
	case "dashed":
		g.Dash(width*4, width*4)
	case "dotted":
		g.Dash(width, width)
	}
}

// fillAndStroke は矩形 (左上が x, top) を塗り、枠線を引きます。
// borderWidth は数値または [上, 右, 下, 左] の配列です。
func (c *Converter) fillAndStroke(x, top, w, h float64, fill, stroke clr, borderWidth any, style string, radius float64) {
	if h <= 0 || w <= 0 {
		return
	}
	widths, isArray := borderWidth.([]any)
	var sides [4]float64
	lineWidth := 0.0
	if isArray {
		radius = 0
		sides = expandPadding(widths)
		lineWidth = max(sides[0], sides[1], sides[2], sides[3])
	} else {
		lineWidth = toF(borderWidth)
	}
	hasStroke := stroke.set && lineWidth > 0
	if !fill.set && !hasStroke {
		return
	}
	bottom := top - h
	g := pdf.NewG().Save()
	if fill.set {
		g.FillColor(fill.pdf()).RoundedRect(x, bottom, w, h, radius).Fill()
	}
	switch {
	case !hasStroke:
	case isArray:
		addRule(g, stroke, sides[0], style, x-sides[3]/2, top, x+w-sides[1]/2, top)
		addRule(g, stroke, sides[1], style, x+w, top+sides[0]/2, x+w, bottom-sides[2]/2)
		addRule(g, stroke, sides[2], style, x-sides[3]/2, bottom, x+w-sides[1]/2, bottom)
		addRule(g, stroke, sides[3], style, x, top+sides[0]/2, x, bottom-sides[2]/2)
	case style == "double":
		single := lineWidth / 3
		off := single * 2
		g.StrokeColor(stroke.pdf()).LineWidthReal(single)
		g.RoundedRect(x, bottom, w, h, radius).Stroke()
		g.RoundedRect(x+off, bottom+off, w-off*2, h-off*2, radius).Stroke()
	default:
		g.StrokeColor(stroke.pdf()).LineWidth(lineWidth)
		applyLineStyle(g, style, lineWidth)
		g.RoundedRect(x, bottom, w, h, radius).Stroke()
	}
	c.draw(g.Restore())
}
