package converter

// tableLayout は表の配置です。
type tableLayout struct {
	c     *Converter
	node  *Block
	cells []*tableCell
	grid  map[[2]int]*tableCell
	cols  int
	// headerRows は改ページのたびに繰り返す行数です。
	headerRows int
	// rowColors は背景の指定がない行に順に適用する背景色です。
	rowColors     []clr
	width         optional
	columnWidths  []float64
	naturalWidths []float64
	rowHeights    []float64
}

// newTableLayout は行ごとのセルを、結合を考慮して格子に割り当てます。
func (c *Converter) newTableLayout(node *Block, rows [][]*tableCell) *tableLayout {
	t := &tableLayout{c: c, node: node, grid: map[[2]int]*tableCell{}}
	put := func(cell *tableCell, row, col int) {
		cell.row, cell.col = row, col
		t.grid[[2]int{row, col}] = cell
		t.cells = append(t.cells, cell)
		t.cols = max(t.cols, col+1)
	}
	for r, row := range rows {
		col := 0
		for _, cell := range row {
			for t.grid[[2]int{r, col}] != nil {
				col++
			}
			put(cell, r, col)
			for i := range cell.rowspan {
				for j := range cell.colspan {
					if t.grid[[2]int{r + i, col + j}] != nil {
						continue
					}
					part := &tableCell{colspan: 1, rowspan: 1, master: cell}
					put(part, r+i, col+j)
					cell.others = append(cell.others, part)
				}
			}
			col += cell.colspan
		}
	}
	return t
}

// rowCount は結合したセルがはみ出す分も含めた行数を返します。
func (t *tableLayout) rowCount() int {
	n := 0
	for _, cell := range t.cells {
		n = max(n, cell.row+cell.rowspan)
	}
	return n
}

func (t *tableLayout) row(r int) []*tableCell { return t.selectCells(cellRow, r, r) }

func (t *tableLayout) column(i int) []*tableCell { return t.selectCells(cellCol, i, i) }

func (t *tableLayout) selectCells(key func(*tableCell) int, from, to int) []*tableCell {
	var out []*tableCell
	for _, cell := range t.cells {
		if k := key(cell); k >= from && k <= to {
			out = append(out, cell)
		}
	}
	return out
}

// setBorder はセルの side 側の罫線を設定します。結合したセルでは、その辺にある区画への指定が全体に及びます。
func setBorder(cells []*tableCell, side int, b cellBorder) {
	for _, cell := range cells {
		m := cell.master
		switch {
		case m == nil:
			cell.borders[side] = b
		case side == sideRight && cell.col == m.col+m.colspan-1, side == sideBottom && cell.row == m.row+m.rowspan-1:
			// 線の種類は結合したセルには反映されない
			m.borders[side].color, m.borders[side].width = b.color, b.width
		}
	}
}

// setColumnWidth は列の幅を固定します。
func (t *tableLayout) setColumnWidth(col int, w float64) {
	for _, cell := range t.column(col) {
		cell.width, cell.minWidth, cell.maxWidth = some(w), some(w), some(w)
	}
}

// fixColumnWidths はすべての列の幅を指定どおりに固定します。
func (t *tableLayout) fixColumnWidths(widths []float64) {
	for i, w := range widths {
		t.setColumnWidth(i, w)
	}
	t.columnWidths = widths
}

// tableWidth は表全体の幅を返します。
func (t *tableLayout) tableWidth() float64 {
	if !t.width.set {
		t.width = some(min(sum(t.naturalColumnWidths()), t.c.width))
	}
	return t.width.value
}

// arrange は列幅と行の高さを確定し、セルの位置を決めます。
func (t *tableLayout) arrange() {
	t.columnWidths = t.resolveColumnWidths()
	// 指定された列数を超える列 (行の結合で押し出されたセル) は、本家と同じく左端に重なる
	x := make([]float64, max(t.cols, len(t.columnWidths)))
	left := 0.0
	for i, w := range t.columnWidths {
		t.setColumnWidth(i, w)
		x[i] = left
		left += w
	}
	heights := make([]float64, t.rowCount())
	for _, cell := range t.cells {
		if cell.master != nil {
			continue
		}
		h := t.spanHeight(cell) / float64(cell.rowspan)
		for i := range cell.rowspan {
			heights[cell.row+i] = max(heights[cell.row+i], h)
		}
	}
	t.rowHeights = heights
	y := make([]float64, len(heights)+1)
	for r, h := range heights {
		y[r+1] = y[r] - h
	}
	for _, cell := range t.cells {
		cell.height = some(heights[cell.row])
		cell.x, cell.y = x[cell.col], y[cell.row]
	}
}
