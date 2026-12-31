package converter

import (
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
)

// placedCell は現在のページに配置するセルです。
type placedCell struct {
	*tableCell
	left, top float64
}

// fitsOnPage は高さ needed が現在位置から描画領域の下端までに収まるかどうかを返します。
func (c *Converter) fitsOnPage(needed float64) bool { return needed < c.y-(c.bottom-floatPrecision) }

// heightWithSpans は行 from から to までの高さを、行をまたぐセルの全体も含めて返します。
func (t *tableLayout) heightWithSpans(from, to int) float64 {
	return t.aggregate(t.selectCells(cellRow, from, to), cellRow, t.spanHeight, false)
}

// startPage は最初の行の位置を決めます。見出しと最初の行が入らなければ次のページから始めます。
// 戻り値は行の背景色を数え始める行です。
func (t *tableLayout) startPage() int {
	c := t.c
	if c.fitsOnPage(c.boundsHeight()) {
		return 0
	}
	if c.fitsOnPage(t.heightWithSpans(0, t.headerRows)) {
		return -1
	}
	c.advancePage()
	return 0
}

// draw は現在位置から表を描画します。
func (t *tableLayout) draw() {
	c := t.c
	firstRow := t.startPage()
	offset := c.y
	// 繰り返す見出しは、背景色を割り当てる前の状態で控えておく
	var header []tableCell
	for _, cell := range t.cells {
		if cell.row < t.headerRows {
			header = append(header, *cell)
		}
	}
	var page []placedCell
	for _, cell := range t.cells {
		if cell.col == 0 && cell.row > 0 && t.heightWithSpans(cell.row, cell.row) >= cell.y+offset-c.bottom {
			if len(page) > len(header) || len(header) == 0 {
				t.inkCells(page)
			}
			c.advancePage()
			page = nil
			headerHeight := 0.0
			for i := range header {
				page = append(page, placedCell{&header[i], c.left + header[i].x, c.y + header[i].y})
			}
			for r := range t.headerRows {
				headerHeight += t.rowHeights[r]
			}
			offset = c.y - cell.y - headerHeight
			firstRow = cell.row
		}
		if cell.master == nil && !cell.background.set && len(t.rowColors) > 0 && (t.headerRows == 0 || cell.row > 0) {
			n := len(t.rowColors)
			index := cell.row - max(firstRow, t.headerRows)
			cell.background = t.rowColors[(index%n+n)%n]
		}
		page = append(page, placedCell{cell, c.left + cell.x, cell.y + offset})
	}
	t.inkCells(page)
	last := t.cells[len(t.cells)-1]
	c.y = last.y + offset - t.spanHeight(last)
}

// inkCells は 1 ページ分のセルを、背景、罫線と内容の順に描画します。
func (t *tableLayout) inkCells(cells []placedCell) {
	c := t.c
	g := pdf.NewG()
	for _, cell := range cells {
		background := cell.background
		if cell.master != nil {
			background = cell.master.background
		}
		if background.set {
			w, h := t.spanWidth(cell.tableCell), t.spanHeight(cell.tableCell)
			g.FillColor(background.pdf()).Rect(cell.left, cell.top-h, w, h).Fill()
		}
	}
	c.draw(g)
	for _, cell := range cells {
		if cell.master != nil {
			continue
		}
		t.inkBorders(cell)
		if cell.inner != nil {
			t.inkInner(cell)
		} else {
			t.inkText(cell)
		}
	}
}

func (t *tableLayout) inkBorders(cell placedCell) {
	x, y := cell.left, cell.top
	right, bottom := x+t.spanWidth(cell.tableCell), y-t.spanHeight(cell.tableCell)
	// 左右の罫線は、角が四角くなるよう上下の罫線の太さの半分だけ伸ばす
	above, below := y+cell.borders[sideTop].width/2, bottom-cell.borders[sideBottom].width/2
	g := pdf.NewG()
	for _, line := range []struct {
		side           int
		x1, y1, x2, y2 float64
	}{
		{sideTop, x, y, right, y},
		{sideBottom, x, bottom, right, bottom},
		{sideLeft, x, above, x, below},
		{sideRight, right, above, right, below},
	} {
		b := cell.borders[line.side]
		if b.width <= 0 {
			continue
		}
		switch b.style {
		case "dashed", "dotted", "solid":
		default:
			panic(fatalError{"border_line must be :solid, :dotted or :dashed"})
		}
		color := b.color
		if !color.set {
			color = hexClr("000000")
		}
		g.Save()
		applyLineStyle(g, b.style, b.width)
		g.LineWidth(b.width).StrokeColor(color.pdf())
		if !b.color.set {
			g.GState(t.c.pdf.Opacity(0, 0))
		}
		g.MoveTo(line.x1, line.y1).LineTo(line.x2, line.y2).Stroke().Restore()
	}
	t.c.draw(g)
}

func (t *tableLayout) reportTruncation(cell *tableCell, page int) {
	t.c.logAt("ERROR", cell.location, "the table cell on page %d has been truncated; Asciidoctor PDF does not support table cell content that exceeds the height of a single page", page)
}

func (t *tableLayout) inkText(cell placedCell) {
	c := t.c
	o := textOpts{align: cell.align, leading: cell.leading, valign: cell.valign}
	saved := c.saveFont()
	size := c.fontSize
	c.restoreFont(cell.font)
	if cell.valign == "center" {
		// ディセンダーは表の外側のフォントサイズで測られる
		o.valignOffset = -descender(c.currentFont(), size) * 0.5
	}
	height := t.spanHeight(cell.tableCell) - cell.padY() + cellTolerance
	outer := c.cell
	c.cell = &cellBounds{height: height, outer: c.boundsHeight(), text: true}
	box := c.newTextBox(c.cellFragments(cell.tableCell), cell.left+cell.pad[sideLeft], cell.top-cell.pad[sideTop], t.spanWidth(cell.tableCell)-cell.padX()+cellTolerance, height, o)
	if rest := box.render(true); len(rest) > 0 {
		t.reportTruncation(cell.tableCell, c.pageNumber())
	}
	c.cell = outer
	c.restoreFont(saved)
}

func (t *tableLayout) inkInner(cell placedCell) {
	c := t.c
	if c.scratch > 0 {
		// 下書きでは、行の高さとして反映済みの高さが分かればよい
		return
	}
	excess := t.spanHeight(cell.tableCell) - cell.padY() - t.naturalInnerHeight(cell.tableCell)
	saved, start := *c, c.page
	// 場所は確保してあるので、下端は 1 ページに収まる限界まで広げておく
	top, height := cell.top-cell.pad[sideTop], c.top-c.margin[2]-cell.padY()
	c.cell = &cellBounds{height: height, outer: c.boundsHeight(), bottom: top - height}
	c.columns = nil
	c.left, c.width = cell.left+cell.pad[sideLeft], t.spanWidth(cell.tableCell)-cell.padX()
	c.y, c.bottom = top, top-height
	c.bottomGutters = []map[*Block]float64{{}}
	if excess > 0 && cell.valign != "top" {
		if cell.valign == "center" {
			excess /= 2
		}
		c.y -= excess
	}
	c.withCellFont(cell.tableCell, func() { c.traverse(cell.inner.Block) })
	if extra := c.page - start; extra > 0 {
		if extra > 1 || !c.pageEmpty() {
			t.reportTruncation(cell.tableCell, start+1)
		}
		for range extra {
			c.deleteCurrentPage()
		}
	}
	if c.page != saved.page {
		c.goToPage(saved.page)
	}
	c.cell, c.columns, c.bottomGutters = saved.cell, saved.columns, saved.bottomGutters
	c.left, c.width, c.y, c.top, c.bottom = saved.left, saved.width, saved.y, saved.top, saved.bottom
}
