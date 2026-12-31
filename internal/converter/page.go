package converter

import (
	"bytes"
	"math"
	"slices"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/theme"
)

var pageSizes = map[string][2]float64{
	"A0": {2383.94, 3370.39}, "A1": {1683.78, 2383.94}, "A2": {1190.55, 1683.78}, "A3": {841.89, 1190.55},
	"A4": {595.28, 841.89}, "A5": {419.53, 595.28}, "A6": {297.64, 419.53}, "A7": {209.76, 297.64}, "A8": {147.40, 209.76},
	"B0": {2834.65, 4008.19}, "B1": {2004.09, 2834.65}, "B2": {1417.32, 2004.09}, "B3": {1000.63, 1417.32},
	"B4": {708.66, 1000.63}, "B5": {498.90, 708.66}, "B6": {354.33, 498.90},
	"C4": {649.13, 918.43}, "C5": {459.21, 649.13}, "C6": {323.15, 459.21},
	"EXECUTIVE": {521.86, 756.0}, "FOLIO": {612.0, 936.0}, "LEGAL": {612.0, 1008.0}, "LETTER": {612.0, 792.0}, "TABLOID": {792.0, 1224.0},
}

func (c *Converter) resolvePageSize() (float64, float64) {
	w, h := pageSizes["A4"][0], pageSizes["A4"][1]
	parseDim := func(s string) (float64, bool) {
		s = strings.TrimSpace(s)
		if s == "" {
			return 0, false
		}
		v := math.Trunc(theme.StrToPt(s)*1e4) / 1e4
		return v, v > 0
	}
	apply := func(spec any) bool {
		switch x := spec.(type) {
		case string:
			if sz, ok := pageSizes[strings.ToUpper(x)]; ok {
				w, h = sz[0], sz[1]
				return true
			}
			parts := strings.FieldsFunc(strings.Trim(x, "[] "), func(r rune) bool { return r == 'x' || r == ',' })
			if len(parts) == 2 {
				a, ok1 := parseDim(parts[0])
				b, ok2 := parseDim(parts[1])
				if ok1 && ok2 {
					w, h = a, b
					return true
				}
			}
		case []any:
			if len(x) >= 1 {
				dim := func(v any) (float64, bool) {
					switch n := v.(type) {
					case float64:
						return n, n > 0
					case string:
						return parseDim(n)
					}
					return 0, false
				}
				a, ok1 := dim(x[0])
				b, ok2 := a, ok1
				if len(x) > 1 {
					b, ok2 = dim(x[1])
				}
				if ok1 && ok2 {
					w, h = a, b
					return true
				}
			}
		}
		return false
	}
	if v, ok := c.doc.Attributes["pdf-page-size"]; !ok || !apply(v) {
		apply(c.theme.Get("page_size"))
	}
	layout := c.doc.AttrOr("pdf-page-layout", c.theme.Str("page_layout"))
	if (layout == "landscape" && h > w) || (layout != "landscape" && layout != "" && w > h) {
		w, h = h, w
	}
	return w, h
}

func (c *Converter) resolvePageMargin(v any) ([4]float64, bool) {
	switch x := v.(type) {
	case nil:
		return [4]float64{}, false
	case []any:
		return expandPadding(x), len(x) > 0
	case string:
		list, ok := strings.CutPrefix(x, "[")
		if !ok || !strings.HasSuffix(list, "]") {
			return expandPadding(x), x != ""
		}
		if list = strings.TrimSpace(strings.TrimSuffix(list, "]")); list == "" {
			return [4]float64{}, false
		}
		var parts []any
		for _, p := range strings.Split(list, ",") {
			parts = append(parts, strings.TrimSpace(p))
		}
		return expandPadding(parts), true
	}
	return expandPadding(v), true
}

// pageMarginSetting は、文書属性 (なければテーマ) で指定した余白を返します。属性が空のときも、テーマの値は使いません。
func (c *Converter) pageMarginSetting(doc *asciidoc.Document, attr, key string) ([4]float64, bool) {
	if v, ok := doc.Attributes[attr]; ok {
		return c.resolvePageMargin(v)
	}
	return c.resolvePageMargin(c.theme.Get(key))
}

// prawnMargin は指定がないときの Prawn の余白 (0.5 インチ) です。
var prawnMargin = [4]float64{36, 36, 36, 36}

// pageState は 1 ページ分の状態です。
type pageState struct {
	// ink は描画した回数です。背景だけのページは 0 のままで、空のページとして扱います。
	ink    int
	margin [4]float64
}

// pageMargins はページの向きと左右 (0: recto, 1: verso) ごとの余白です。
type pageMargins struct {
	cover, portrait, landscape [2][4]float64
}

func (m *pageMargins) forLayout(layout string) *[2][4]float64 {
	if layout == "landscape" {
		return &m.landscape
	}
	return &m.portrait
}

// initPageMargins は文書とテーマの設定からページの余白を決め、最初の描画領域を設定します。
func (c *Converter) initPageMargins(doc *asciidoc.Document, m [4]float64) {
	pm := &c.pageMargins
	pm.cover = [2][4]float64{m, m}
	sides := [2][4]float64{m, m}
	if c.media == "prepress" {
		c.ppbook = doc.Doctype() == "book"
		if v, ok := c.theme.Num("page_margin_outer"); ok {
			sides[0][1], sides[1][3] = v, v
		}
		if v, ok := c.theme.Num("page_margin_inner"); ok {
			sides[0][3], sides[1][1] = v, v
		}
	}
	pm.portrait, pm.landscape = sides, sides
	if rotated, ok := c.pageMarginSetting(doc, "pdf-page-margin-rotated", "page_margin_rotated"); ok {
		other := "landscape"
		if c.pageLayout() == "landscape" {
			other = "portrait"
		}
		*pm.forLayout(other) = [2][4]float64{rotated, rotated}
	}
	c.margin = m
	c.left, c.width = c.frame()
	c.top, c.bottom = c.pageH-m[0], m[2]
	c.y = c.top
}

func (c *Converter) pageLayout() string {
	if c.pageW > c.pageH {
		return "landscape"
	}
	return "portrait"
}

// isRecto は 1 始まりのページ番号が右ページ (奇数ページ) かどうかを返します。
func isRecto(pgnum int) bool { return pgnum%2 != 0 }

// pageSide はページの左右を pdf-folio-placement の指定 (inverted) も考慮して返します (0: recto, 1: verso)。
func (c *Converter) pageSide(pgnum int) int {
	if isRecto(pgnum) != c.folioInverted {
		return 0
	}
	return 1
}

func (c *Converter) pageNumber() int { return c.page + 1 }

func (c *Converter) pageCount() int { return len(c.pdf.Pages) }

// ---------------------------------------------------------------------------
// 描画領域

// columnBox は段組みの領域です。値を変えるときは複製して差し替えます (下書きの前後で共有されるため)。
type columnBox struct {
	count, cur  int
	left, width float64 // 段組み全体の左端と幅
	gap, top    float64
	// indent はページの余白から段組み全体までの左右の字下げ。段の中の字下げには含めない
	indent [2]float64
}

func (b *columnBox) columnWidth() float64 {
	return (b.width - b.gap*float64(b.count-1)) / float64(b.count)
}

// frame は字下げを除いた基準の領域 (段またはページの余白の内側) の左端と幅を返します。
func (c *Converter) frame() (left, width float64) {
	if b := c.columns; b != nil {
		w := b.columnWidth()
		return b.left + float64(b.cur)*(w+b.gap), w
	}
	return c.margin[3], c.pageW - c.margin[1] - c.margin[3]
}

// reframe は fn で基準の領域が変わったとき、字下げを保ったまま現在の描画領域を移します。
func (c *Converter) reframe(fn func()) {
	left, width := c.frame()
	fn()
	newLeft, newWidth := c.frame()
	c.left += newLeft - left
	c.width += newWidth - width
}

func (c *Converter) setColumn(cur int, top float64) {
	c.reframe(func() {
		b := *c.columns
		b.cur, b.top = cur, top
		c.columns = &b
	})
	c.y = top
}

// withColumns は現在位置から段組みで fn を実行します。最初の段で終わった場合は、終了時のカーソル位置と true を返します。
func (c *Converter) withColumns(count int, gap float64, fn func()) (endCursor float64, firstColumn bool) {
	left, width := c.frame()
	indent := [2]float64{c.left - left, left + width - c.left - c.width}
	c.columns = &columnBox{count: count, left: c.left, width: c.width, gap: gap, top: c.y, indent: indent}
	c.left, c.width = c.frame()
	fn()
	endCursor, firstColumn = c.cursor(), c.columns == nil || c.columns.cur == 0
	if c.columns != nil {
		c.leaveColumns()
		c.y = c.bottom
	}
	return
}

// leaveColumns は段組みを終え、描画領域をページの幅に戻します。
func (c *Converter) leaveColumns() {
	if b := c.columns; b != nil {
		c.reframe(func() { c.columns = nil })
		c.left += b.indent[0]
		c.width -= b.indent[0] + b.indent[1]
	}
}

// resumeColumns は中断した段組みを、現在のページの先頭の段から再開します (columns が nil なら何もしません)。
func (c *Converter) resumeColumns(columns *columnBox) {
	if columns == nil {
		return
	}
	c.reframe(func() {
		b := *columns
		b.cur, b.top = 0, c.top
		c.columns = &b
	})
	c.left -= columns.indent[0]
	c.width += columns.indent[0] + columns.indent[1]
	c.y = c.top
}

func (c *Converter) cursor() float64 { return c.y - c.bottom }

func (c *Converter) moveCursorTo(cursor float64) { c.y = c.bottom + cursor }

func (c *Converter) moveDown(n float64) { c.y -= n }

func (c *Converter) atPageTop() bool {
	return !c.concealTop && math.Abs(c.y-c.frameTop()) < 1e-6
}

func (c *Converter) frameTop() float64 {
	if c.columns != nil {
		return c.columns.top
	}
	return c.top
}

// concealPageTop は fn の実行中、ページ先頭でも余白を入れるようにします。
func (c *Converter) concealPageTop(fn func()) {
	saved := c.concealTop
	c.concealTop = true
	fn()
	c.concealTop = saved
}

// marginSpace は余白を挿入します。ページ先頭では挿入せず、収まらなければ改ページします。
func (c *Converter) marginSpace(amount float64) {
	switch {
	case amount == 0 || c.atPageTop():
	case c.cursor() > amount:
		c.moveDown(amount)
	default:
		c.advancePage()
	}
}

// marginAfter はブロックの後ろの余白を、同じ囲みの中に続くブロックがあるときだけ挿入します。
func (c *Converter) marginAfter(category string, node *Block) {
	if next := nextEnclosedBlock(node, false); next != nil {
		if next.Context == "section" {
			category = "block"
		}
		c.themeMargin(category, "bottom", true)
	}
}

func (c *Converter) themeMargin(category, side string, next bool) {
	if next {
		c.marginSpace(c.theme.Float(category+"_margin_"+side, 0))
	}
}

func (c *Converter) indent(left, right float64, fn func()) {
	c.left += left
	c.width -= left + right
	fn()
	c.left -= left
	c.width += left + right
}

// float は実行後に位置 (ページ・段・カーソル) を元に戻します。
func (c *Converter) float(fn func()) {
	page, y, columns := c.page, c.y, c.columns
	fn()
	if c.page != page {
		c.goToPage(page)
	}
	if c.columns != columns {
		c.reframe(func() { c.columns = columns })
	}
	c.y = y
}

func (c *Converter) indentSection(fn func()) {
	if c.hasSectionIndent {
		c.indent(c.sectionIndent[0], c.sectionIndent[1], fn)
	} else {
		fn()
	}
}

func (c *Converter) outdentSection(enabled bool, fn func()) {
	if enabled && c.hasSectionIndent {
		c.indent(-c.sectionIndent[0], -c.sectionIndent[1], fn)
	} else {
		fn()
	}
}

// ---------------------------------------------------------------------------
// ページの作成と移動

// pageOpts は新しいページの設定です。省略した項目は現在のページから引き継ぎます。
type pageOpts struct {
	layout string
	margin *[4]float64
	w, h   float64
}

// goToPage は既存のページ (0 始まり) の先頭へ移動します。
func (c *Converter) goToPage(idx int) {
	p := c.pdf.Pages[idx]
	c.enterPage(idx, p.W, p.H, c.pages[idx].margin)
}

func (c *Converter) enterPage(idx int, w, h float64, margin [4]float64) {
	if c.pageW != w || c.pageH != h {
		// 用紙の向きや大きさが変わると段組みは終わる
		c.leaveColumns()
	}
	c.reframe(func() {
		moved := c.margin != margin
		c.page, c.pageW, c.pageH, c.margin = idx, w, h, margin
		if c.columns != nil && moved {
			b := *c.columns
			b.left = margin[3] + b.indent[0]
			b.width = w - margin[1] - b.indent[1] - b.left
			c.columns = &b
		}
	})
	c.top, c.bottom = h-margin[0], margin[2]
	c.y = c.frameTop()
	if cell := c.cell; cell != nil && !cell.text {
		// セルの内容を配置している間は、次のページでもセルと同じ高さから始まる
		c.y, c.bottom = cell.bottom+cell.height, cell.bottom
	}
}

// addPage は末尾に新しいページを追加して移動します。背景の描画や下書き中の改ページ処理は行いません。
func (c *Converter) addPage(o pageOpts) {
	w, h, margin := c.pageW, c.pageH, c.margin
	if o.w > 0 {
		w, h = o.w, o.h
	}
	if o.layout != "" && (o.layout == "landscape") != (w > h) {
		w, h = h, w
	}
	if o.margin != nil {
		margin = *o.margin
	}
	c.pdf.AddPage(w, h)
	c.pages = append(c.pages, pageState{margin: margin})
	c.enterPage(len(c.pdf.Pages)-1, w, h, margin)
}

// startNewPage は新しいページを追加してそこへ移動します。
func (c *Converter) startNewPage() { c.startNewPageWith(pageOpts{}) }

func (c *Converter) startNewPageWith(o pageOpts) {
	c.addPage(o)
	switch {
	case c.pageHook != nil:
		c.pageHook.fn()
	case c.scratch == 0:
		c.initPage()
	}
}

// initPage は新しいページの余白を左右に合わせ、背景を描きます (背景だけのページは空として扱います)。
func (c *Converter) initPage() {
	side := c.pageSide(c.pageNumber())
	if c.media == "prepress" {
		margin := c.pageMargins.forLayout(c.pageLayout())[side]
		if c.page == 0 {
			margin = c.pageMargins.cover[0]
		}
		if margin != c.margin {
			c.pages[c.page].margin = margin
			c.enterPage(c.page, c.pageW, c.pageH, margin)
		}
	}
	if c.pageBgColor.set && c.pageBgColor.hex != "FFFFFF" {
		g := pdf.NewG().FillColor(c.pageBgColor.pdf()).Rect(0, 0, c.pageW, c.pageH).Fill()
		c.pdf.Pages[c.page].Add(g.Bytes())
	}
	c.drawPageBackground(side)
}

// deleteCurrentPage は現在 (末尾) のページを取り除き、前のページへ移動します。
func (c *Converter) deleteCurrentPage() {
	c.pdf.RemoveLastPage()
	c.pages = c.pages[:len(c.pages)-1]
	if len(c.pages) > 0 {
		c.goToPage(len(c.pages) - 1)
	}
}

// advancePage は次の段またはページへ進みます (最終ページなら新しいページを作ります)。
func (c *Converter) advancePage() {
	if b := c.columns; b != nil {
		if b.cur < b.count-1 {
			c.setColumn(b.cur+1, b.top)
			return
		}
		c.setColumn(0, c.top)
	}
	if c.page < c.pageCount()-1 {
		c.goToPage(c.page + 1)
	} else {
		c.startNewPage()
	}
}

// advancePageWith は用紙の向きや余白を変えて次のページへ進みます。
func (c *Converter) advancePageWith(o pageOpts) {
	if c.page < c.pageCount()-1 {
		c.advancePage()
	} else {
		c.startNewPageWith(o)
	}
}

func (c *Converter) inked() {
	if c.page < len(c.pages) {
		c.pages[c.page].ink++
	}
}

// markPageEmpty は現在のページを、まだ何も描かれていないものとして扱うようにします。
func (c *Converter) markPageEmpty() {
	if c.page < len(c.pages) {
		c.pages[c.page].ink = 0
	}
}

// pageEmpty は現在のページに背景以外のものが描かれていないかを返します。ページがまだない場合は false です。
func (c *Converter) pageEmpty() bool { return len(c.pages) > 0 && c.pages[c.page].ink == 0 }

// draw は現在のページに描画内容を追加します (下書き中は記録のみ)。
func (c *Converter) draw(g *pdf.G) {
	if g.Len() == 0 {
		return
	}
	c.inked()
	if c.scratch == 0 {
		c.pdf.Pages[c.page].Add(g.Bytes())
	}
}

// stamp は複数のページに同じ内容を配置するための部品です。
type stamp struct {
	name   string
	annots []pdf.Annot
}

// newStamp は fn が現在のページに描く内容を、ページには描かずにスタンプとして登録します。
func (c *Converter) newStamp(fn func()) *stamp {
	page, ink := c.pdf.Pages[c.page], c.pages[c.page].ink
	chunks, annots := page.Chunks, page.Annots
	page.Chunks, page.Annots = nil, nil
	fn()
	content := slices.Concat([]byte("q\n"), graphicsReset, bytes.Join(page.Chunks, nil), []byte("Q\n"))
	s := &stamp{c.pdf.AddStamp(c.pageW, c.pageH, content), page.Annots}
	page.Chunks, page.Annots = chunks, annots
	c.pages[c.page].ink = ink
	return s
}

// graphicsReset は色や線の設定を初期値に戻す演算子です。
var graphicsReset = pdf.NewG().FillColor(black).StrokeColor(black).LineWidth(1).LineCap(0).LineJoin(0).Dash(0, 0).Bytes()

var black = pdf.ParseColor("000000")

func (c *Converter) inkStamp(s *stamp) {
	page := c.pdf.Pages[c.page]
	page.Add([]byte("/" + s.name + " Do\n"))
	page.Annots = append(page.Annots, s.annots...)
}
