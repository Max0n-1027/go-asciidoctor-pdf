package converter

import (
	"slices"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
)

// 表の配置 (table*.go) は、prawn-table と、Asciidoctor PDF によるその拡張を移植したものです。

const (
	sideTop = iota
	sideRight
	sideBottom
	sideLeft
)

const (
	floatPrecision = 1e-9
	// cellTolerance はセルの内容を配置する領域を広げる量です。
	cellTolerance = 1.0
)

// cellBorder は罫線 1 辺の書式です。
type cellBorder struct {
	color clr
	style string
	width float64
}

// tableCell は表の 1 区画です。結合したセルは、先頭の区画 (master) と残りの区画に分けて扱います。
type tableCell struct {
	row, col         int
	colspan, rowspan int
	// master は結合したセルの 2 つ目以降の区画であるとき、先頭の区画を指します。
	master *tableCell
	others []*tableCell

	x, y                              float64
	width, minWidth, maxWidth, height optional

	pad           [4]float64
	borders       [4]cellBorder
	background    clr
	align, valign string
	font          fontState
	// inheritFont は表のフォントではなく、表の外側のフォントを使うことを示します。
	inheritFont bool

	// markup は文字列のセルの内容です。plain なら書式を解釈しません。
	markup           string
	plain, normalize bool
	leading          float64
	natural          optional

	// inner は AsciiDoc 形式のセルの内容です。
	inner       *asciidoc.Document
	innerHeight optional
	// location は警告に付ける元のファイルの位置です (分からなければ空)。
	location string
}

// cellFragments は文字列のセルの内容を解釈します。1 度目と 2 度目で結果の変わる書式 (restyle を参照) や警告が
// あるので、結果は使い回さず、本家と同じく測るときと描くときのそれぞれで解釈します。
func (c *Converter) cellFragments(t *tableCell) []frag {
	if t.plain {
		return []frag{{text: t.markup}}
	}
	return c.parseText(t.markup, t.normalize, nil)
}

func (t *tableCell) padX() float64 { return t.pad[sideLeft] + t.pad[sideRight] }

func (t *tableCell) padY() float64 { return t.pad[sideTop] + t.pad[sideBottom] }

// spanSum は結合したセルの大きさを、列または行ごとの最大値の合計として求めます。
func (t *tableCell) spanSum(key func(*tableCell) int, size func(*tableCell) float64) float64 {
	if len(t.others) == 0 {
		return size(t)
	}
	var order []int
	sizes := map[int]float64{}
	for _, part := range append(slices.Clone(t.others), t) {
		k := key(part)
		if _, ok := sizes[k]; !ok {
			order = append(order, k)
		}
		sizes[k] = max(sizes[k], size(part))
	}
	sum := 0.0
	for _, k := range order {
		sum += sizes[k]
	}
	return sum
}

func cellRow(t *tableCell) int { return t.row }

func cellCol(t *tableCell) int { return t.col }

// cellBounds は表のセルの中に配置しているときの描画領域です。
type cellBounds struct {
	// height は領域の高さ、outer は表を置いている領域の高さです。
	height, outer float64
	// text は文字列のセルであることを示します。bottom は AsciiDoc 形式のセルの下端です。
	text   bool
	bottom float64
}

// boundsHeight は現在の描画領域の高さを返します。
func (c *Converter) boundsHeight() float64 {
	if c.cell != nil {
		return c.cell.height
	}
	return c.frameTop() - c.bottom
}

// withCellFont は AsciiDoc 形式のセルの内容に適用するフォントで fn を実行します。
func (c *Converter) withCellFont(cell *tableCell, fn func()) {
	saved, scale, align := c.saveFont(), c.fontScale, c.baseTextAlign
	if !cell.inheritFont {
		f := cell.font
		c.fontFamily, c.fontSize, c.fontBold, c.fontItalic, c.fontColor = f.family, f.size, f.bold, f.italic, f.color
		c.fontScale = f.size / c.rootFontSize
	}
	if cell.align == "center" || cell.align == "right" {
		blocks := cell.inner.Blocks
		if len(blocks) > 0 && !slices.ContainsFunc(blocks, func(b *Block) bool { return b.Context != "paragraph" }) {
			c.baseTextAlign = cell.align
		}
	}
	fn()
	c.fontScale, c.baseTextAlign = scale, align
	c.restoreFont(saved)
}

// withStrictWidth は fn を実行し、1 文字も入らない幅のために中断した場合に true を返します。
func (c *Converter) withStrictWidth(fn func()) (failed bool) {
	saved := *c
	c.strictWidth = true
	defer func() {
		if r := recover(); r != nil {
			if r != errCannotFit {
				panic(r)
			}
			page, y, pages := c.page, c.y, c.pages
			*c = saved
			c.pages = pages
			if c.page != page {
				c.goToPage(page)
			}
			c.y = y
			failed = true
		}
		c.strictWidth = saved.strictWidth
	}()
	fn()
	return false
}
