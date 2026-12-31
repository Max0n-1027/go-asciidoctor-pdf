package converter

import (
	"slices"
	"strconv"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
)

type pdfSource struct {
	r   *pdf.Reader
	err error
}

// openPDF は取り込み元の PDF を開きます (ファイルごとに一度だけ解析します)。
func (c *Converter) openPDF(p string) (*pdf.Reader, error) {
	if c.pdfSources == nil {
		c.pdfSources = map[string]*pdfSource{}
	}
	if src, ok := c.pdfSources[p]; ok {
		return src.r, src.err
	}
	src := &pdfSource{}
	data, err := c.readImage(p)
	if err == nil {
		src.r, err = pdf.OpenReader(data)
	}
	src.err = err
	c.pdfSources[p] = src
	return src.r, err
}

type importOpts struct {
	page int // 1 始まり
	// replace は現在のページを取り込むページで置き換えます。
	replace bool
	// advance は取り込んだ後 (advanceIfMissing は指定のページがないとき) に次のページへ進みます。
	advance, advanceIfMissing bool
	onImported                func()
}

// importPage は PDF のページを現在のページの後ろに取り込みます (replace なら現在のページと置き換えます)。
// 指定のページが存在しない場合は false を返します (Asciidoctor PDF の import_page 相当)。
func (c *Converter) importPage(p string, o importOpts) (bool, error) {
	r, err := c.openPDF(p)
	if err != nil {
		return false, err
	}
	w, h, margin, columns := c.pageW, c.pageH, c.margin, c.columns
	advance := func() {
		// 取り込んだページの用紙と段組みの状態を次のページに引き継がない
		c.leaveColumns()
		c.advancePageWith(pageOpts{w: w, h: h, margin: &margin})
		c.resumeColumns(columns)
	}
	// 取り込んだページは直前のページの余白を引き継ぐ。直前のページがなければ Prawn の既定の余白になる。
	imported := margin
	if o.replace && c.pageCount() > 0 {
		c.deleteCurrentPage()
		imported = c.margin
	}
	if c.pageCount() == 0 {
		imported = prawnMargin
	}
	if o.page < 1 || o.page > r.NumPages() {
		if o.advanceIfMissing {
			advance()
		}
		return false, nil
	}
	page := &pdf.Page{W: w, H: h, Imported: true}
	if c.scratch == 0 {
		if page.Import, err = c.pdf.ImportPage(r, o.page-1); err != nil {
			return false, err
		}
		page.W, page.H = page.Import.Width(), page.Import.Height()
	}
	at := 0
	if c.pageCount() > 0 {
		at = c.page + 1
	}
	c.insertPage(at, page, pageState{ink: 1, margin: imported})
	c.enterPage(at, page.W, page.H, imported)
	if o.onImported != nil {
		o.onImported()
	}
	if o.advance {
		advance()
	}
	return true, nil
}

// insertPage はページを位置 at (0 始まり) に挿入し、ページ番号を記録している情報をずらします。
func (c *Converter) insertPage(at int, p *pdf.Page, state pageState) {
	last := at >= c.pageCount()
	c.pdf.InsertPage(at, p)
	c.pages = slices.Insert(c.pages, at, state)
	if last {
		return
	}
	for _, si := range c.sectInfo {
		if si.pageStart > at {
			si.pageStart++
		}
		if si.pageEnd > at {
			si.pageEnd++
		}
		if si.dest.Page >= at {
			si.dest.Page++
		}
	}
	for periphery, pages := range c.noRunning {
		shifted := map[int]bool{}
		for pg := range pages {
			if pg > at {
				pg++
			}
			shifted[pg] = true
		}
		c.noRunning[periphery] = shifted
	}
	if e := c.tocExtent; e != nil {
		if e.fromPage >= at {
			e.fromPage++
		}
		if e.toPage >= at {
			e.toPage++
		}
	}
}

// pageTop は現在のページの上端の y 座標 (移動先に使う) を返します。
func (c *Converter) pageTop() float64 {
	if ip := c.pdf.Pages[c.page].Import; ip != nil {
		return ip.MediaBox[3]
	}
	return c.pageH
}

// resolvePagenums は pages 属性 (例: "3,1..2" や "3;1..2") をページ番号の一覧にします。
func resolvePagenums(val string) []int {
	sep := ";"
	if strings.Contains(val, ",") {
		sep = ","
	}
	var out []int
	for _, entry := range strings.Split(val, sep) {
		entry = strings.TrimSpace(entry)
		if from, to, ok := strings.Cut(entry, ".."); ok {
			a, b := max(rubyToI(from), 1), max(rubyToI(to), 1)
			for n := a; n <= b; n++ {
				out = append(out, n)
			}
		} else {
			out = append(out, rubyToI(entry))
		}
	}
	return out
}

// rubyToI は Ruby の String#to_i と同じく先頭の整数部分だけを読み取ります (読めなければ 0)。
func rubyToI(s string) int {
	s = strings.TrimSpace(s)
	end := 0
	if end < len(s) && (s[end] == '-' || s[end] == '+') {
		end++
	}
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	n, _ := strconv.Atoi(s[:end])
	return n
}

// convertPDFImage は PDF を対象とする画像ブロックのページを取り込みます。
func (c *Converter) convertPDFImage(node *Block, target string, o imageOpts) {
	p := c.resolveImagePath(node, target, o.base)
	if !c.readable(p) {
		if p != "" {
			c.logf("WARN", "pdf to insert not found or not readable: %s", p)
		}
		c.onImageError(node, target, "left", o)
		return
	}
	replace := c.pageEmpty()
	var parentSect *Block
	if replace && node.Parent != nil {
		if si := c.sectInfo[node.Parent]; si != nil && si.pageStart == c.pageNumber() && si.anchor != "" {
			parentSect = node.Parent
		}
	}
	onImported := func() {
		dest := pdf.Dest{Page: c.page, Y: c.pageTop()}
		c.addDest(node.ID, dest)
		if parentSect != nil && c.scratch == 0 {
			si := c.sectInfo[parentSect]
			c.addDest(si.anchor, dest)
			si.dest = dest
		}
	}
	pages := []int{max(rubyToI(node.AttrOr("page", "1")), 1)}
	if v := node.Attr("pages"); v != "" {
		pages = resolvePagenums(v)
	}
	for idx, pg := range pages {
		opts := importOpts{page: pg, replace: replace || idx > 0, advance: true, advanceIfMissing: true}
		if idx == 0 {
			opts.onImported = onImported
		}
		if _, err := c.importPage(p, opts); err != nil {
			c.logf("WARN", "%s", imageErrorText(p, err))
			c.onImageError(node, target, "left", o)
			return
		}
	}
}
