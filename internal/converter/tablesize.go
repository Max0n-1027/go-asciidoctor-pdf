package converter

import (
	"regexp"
	"slices"
	"strings"
)

func (t *tableLayout) ownWidth(cell *tableCell) float64 {
	switch {
	case cell.width.set:
		return cell.width.value
	case cell.master != nil:
		return 0
	}
	return t.naturalContentWidth(cell) + cell.padX()
}

func (t *tableLayout) spanWidth(cell *tableCell) float64 { return cell.spanSum(cellCol, t.ownWidth) }

func (t *tableLayout) ownMinWidth(cell *tableCell) float64 {
	if !cell.minWidth.set {
		w := 0.0
		if cell.master == nil {
			w = cell.padX()
			if cell.inner == nil {
				w += min(t.naturalContentWidth(cell), t.c.cellMarkupWidth(cell, "M"))
			}
		}
		cell.minWidth = some(w)
	}
	return cell.minWidth.value
}

// averageMinWidth は最小の幅を結合した列の数で割った値です。
func (t *tableLayout) averageMinWidth(cell *tableCell) float64 {
	if cell.master != nil {
		cell = cell.master
	}
	w := t.ownMinWidth(cell)
	if cell.colspan > 1 {
		w = cell.spanSum(cellCol, t.ownMinWidth)
	}
	return w / float64(cell.colspan)
}

func (t *tableLayout) ownMaxWidth(cell *tableCell) float64 {
	if !cell.maxWidth.set {
		cell.maxWidth = some(t.c.width)
	}
	return cell.maxWidth.value
}

// naturalContentWidth は折り返さずに配置したときの内容の幅を返します。
func (t *tableLayout) naturalContentWidth(cell *tableCell) float64 {
	if !cell.natural.set {
		w := t.c.width
		if cell.inner != nil {
			w -= cell.padX()
		} else {
			w = min(t.c.cellMarkupWidth(cell, cell.markup), w)
		}
		cell.natural = some(w)
	}
	return cell.natural.value
}

func sum(values []float64) float64 {
	total := 0.0
	for _, v := range values {
		total += v
	}
	return total
}

// rowsWithSpans は結合したセルの 2 つ目以降の区画を含む行を返します。
func rowsWithSpans(cells []*tableCell) map[int]bool {
	rows := map[int]bool{}
	for _, cell := range cells {
		if cell.master != nil {
			rows[cell.row] = true
		}
	}
	return rows
}

// sizeList は列か行ごとの大きさです。本家は結果が値の決まった順序にも左右されるので、順序も記録します。
type sizeList struct {
	order []int
	size  map[int]float64
}

func newSizeList() *sizeList { return &sizeList{size: map[int]float64{}} }

func (l *sizeList) has(i int) bool { _, ok := l.size[i]; return ok }

func (l *sizeList) set(i int, size float64) {
	if !l.has(i) {
		l.order = append(l.order, i)
	}
	l.size[i] = size
}

func (l *sizeList) grow(i int, size float64) {
	if l.has(i) {
		size = max(l.size[i], size)
	}
	l.set(i, size)
}

// sum は i から count 個の合計を返します。
func (l *sizeList) sum(i, count int) (total float64) {
	for ; count > 0; count-- {
		total += l.size[i]
		i++
	}
	return total
}

// missing は i から count 個のうち、値が決まっていない番号を返します。
func (l *sizeList) missing(i, count int) (out []int) {
	for ; count > 0; count-- {
		if !l.has(i) {
			out = append(out, i)
		}
		i++
	}
	return out
}

// naturalColumnWidths は内容に応じた各列の幅を返します。
func (t *tableLayout) naturalColumnWidths() []float64 {
	if t.naturalWidths != nil {
		return t.naturalWidths
	}
	spans := rowsWithSpans(t.cells)
	widths := newSizeList()
	for _, cell := range t.cells {
		if !spans[cell.row] {
			widths.grow(cell.col, t.spanWidth(cell))
		}
	}
	for _, cell := range t.cells {
		if !spans[cell.row] || cell.master != nil {
			continue
		}
		width := t.spanWidth(cell)
		if cell.colspan == 1 {
			widths.grow(cell.col, width)
			continue
		}
		// 結合したセルは、値が決まった順に数えた列の幅と比べる
		current := 0.0
		for i := cell.col; i < min(cell.col+cell.colspan, len(widths.order)); i++ {
			current += widths.size[widths.order[i]]
		}
		if width-current > floatPrecision {
			for i := range cell.colspan {
				widths.set(cell.col+i, width/float64(cell.colspan))
			}
		}
	}
	t.naturalWidths = make([]float64, 0, len(widths.order))
	for _, col := range slices.Sorted(slices.Values(widths.order)) {
		t.naturalWidths = append(t.naturalWidths, widths.size[col])
	}
	return t.naturalWidths
}

// aggregate は列または行ごとの最大値を合計します。
func (t *tableLayout) aggregate(cells []*tableCell, key func(*tableCell) int, size func(*tableCell) float64, columns bool) (total float64) {
	list := newSizeList()
	for _, cell := range cells {
		if cell.colspan == 1 && cell.master == nil {
			list.grow(key(cell), size(cell))
		}
	}
	spans := rowsWithSpans(cells)
	// widened は、直前の結合したセルのために大きさを広げたかどうか
	widened := true
	for _, cell := range cells {
		index := key(cell)
		if cell.colspan == 1 {
			if widened && cell.master != nil {
				list.grow(index, size(cell))
			}
			continue
		}
		needed := size(cell) * float64(cell.colspan)
		if missing := list.missing(index, cell.colspan); columns && spans[cell.row] && len(missing) > 0 && len(missing) < cell.colspan {
			rest := needed
			for i := range cell.colspan {
				rest -= list.size[index+i]
			}
			for _, i := range missing {
				list.set(i, rest/float64(len(missing)))
			}
		}
		if widened = needed-list.sum(index, cell.colspan) > floatPrecision; widened {
			list.grow(index, size(cell))
			if len(list.missing(index, cell.colspan)) == 0 {
				for i := range cell.colspan {
					list.set(index+i, size(cell))
				}
			}
		}
	}
	for _, i := range list.order {
		total += list.size[i]
	}
	return total
}

func (t *tableLayout) columnMinWidth(cells []*tableCell) float64 {
	return t.aggregate(cells, cellCol, t.averageMinWidth, true)
}

func (t *tableLayout) columnMaxWidth(cells []*tableCell) float64 {
	return t.aggregate(cells, cellCol, t.ownMaxWidth, true)
}

// resolveColumnWidths は表の幅に合わせて各列の幅を決めます。
func (t *tableLayout) resolveColumnWidths() []float64 {
	if t.columnWidths != nil {
		return t.columnWidths
	}
	width, natural := t.tableWidth(), t.naturalColumnWidths()
	minimum, maximum, total := t.columnMinWidth(t.cells), t.columnMaxWidth(t.cells), sum(natural)
	if width-minimum < -floatPrecision || width-maximum > floatPrecision {
		panic(errCannotFit)
	}
	widths := slices.Clone(natural)
	switch {
	case width-total < -floatPrecision:
		f := (width - minimum) / (total - minimum)
		for i, w := range natural {
			low := t.columnMinWidth(t.column(i))
			widths[i] = f*(w-low) + low
		}
	case width-total > floatPrecision:
		f := (width - total) / (maximum - total)
		for i, w := range natural {
			widths[i] = f*(t.columnMaxWidth(t.column(i))-w) + w
		}
	}
	return widths
}

var imageTagRx = regexp.MustCompile(`<img(?: [^>]+ )?width="([^"]+)"[^>]*>`)

// cellMarkupWidth は折り返さずに並べた文字列の幅を、画像と改行を考慮して返します。
func (c *Converter) cellMarkupWidth(cell *tableCell, text string) float64 {
	width := func(s string) (w float64) {
		saved := c.saveFont()
		defer c.restoreFont(saved)
		size := c.fontSize
		c.restoreFont(cell.font)
		kerning := c.kerning && c.currentFont().HasKerning()
		frags := []frag{{text: s}}
		if !cell.plain {
			// 書式付きの文字列の幅は、セルのフォントサイズではなく表の外側のサイズで測られる
			c.fontSize = size
			frags = c.parseText(s, cell.normalize, nil)
		}
		c.measuring(func() {
			box := c.newTextBox(nil, 0, 0, 0, 0, textOpts{})
			box.kerning = kerning
			q := arranger{b: box, consumed: frags}
			line := q.finalize()
			w = line.width
		})
		return w
	}
	if cell.plain {
		return width(text)
	}
	images := 0.0
	if strings.Contains(text, "<img ") {
		placeholder := width("M")
		text = imageTagRx.ReplaceAllStringFunc(text, func(tag string) string {
			spec := imageTagRx.FindStringSubmatch(tag)[1]
			if _, intrinsic, percent := strings.Cut(spec, "%"); percent {
				if intrinsic == "" {
					return ""
				}
				spec = intrinsic
			}
			images += leadingFloat(spec) - placeholder
			return "M"
		})
	}
	if len(text) <= 3 || !strings.Contains(text, "<br>") {
		return width(text) + images
	}
	widest := 0.0
	for _, line := range strings.Split(strings.TrimRight(text, "<br>"), "<br>") {
		if line = strings.Trim(line, rubySpace); line != "" {
			widest = max(widest, width(line))
		}
	}
	return widest + images
}

func (t *tableLayout) ownHeight(cell *tableCell) float64 {
	switch {
	case cell.height.set:
		return cell.height.value
	case cell.master != nil:
		return 0
	case cell.inner != nil:
		return t.naturalInnerHeight(cell) + cell.padY()
	}
	return t.naturalTextHeight(cell) + cell.padY()
}

func (t *tableLayout) spanHeight(cell *tableCell) float64 { return cell.spanSum(cellRow, t.ownHeight) }

// naturalTextHeight は文字列のセルの内容の高さを返します。1 ページに収まらない分は数えません。
func (t *tableLayout) naturalTextHeight(cell *tableCell) (h float64) {
	c := t.c
	saved := c.saveFont()
	c.restoreFont(cell.font)
	frags := c.cellFragments(cell)
	c.measuring(func() {
		box := c.newTextBox(frags, 0, 0, t.spanWidth(cell)-cell.padX()+cellTolerance, c.boundsHeight(), textOpts{align: cell.align, leading: cell.leading})
		box.render(false)
		h = box.textHeight() + box.lineGap()
	})
	c.restoreFont(saved)
	return h
}

// naturalInnerHeight は AsciiDoc 形式のセルの内容の高さを返します。
func (t *tableLayout) naturalInnerHeight(cell *tableCell) float64 {
	if cell.innerHeight.set {
		return cell.innerHeight.value
	}
	c := t.c
	limit := c.boundsHeight()
	var ext scratchExtent
	c.withCellFont(cell, func() {
		ext = c.dryRun(dryRunOpts{keepTogether: true, singlePage: true}, func() {
			c.scratchDoc(t.node, func() {
				c.indent(cell.pad[sideLeft], c.width-t.spanWidth(cell)+cell.pad[sideRight], func() {
					c.moveDown(cell.padY())
					c.concealPageTop(func() { c.traverse(cell.inner.Block) })
				})
			})
		})
	})
	height, single := ext.height()
	if !single {
		height = limit
	}
	cell.innerHeight = some(height - cell.padY())
	return cell.innerHeight.value
}
