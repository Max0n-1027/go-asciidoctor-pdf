package converter

import (
	"errors"
	"slices"
)

// Asciidoctor PDF の arrange_block / dry_run に相当する、下書きによるブロック配置です。
// 下書きは同じ Converter の末尾に一時的なページを足して行い、終わったら状態を元に戻します。

var (
	// errNewPage は改ページを禁止した下書きで改ページが必要になったことを表します。
	errNewPage   = errors.New("new page required")
	errCannotFit = fatalError{"Cannot fit"}
)

type hookKind int

const (
	hookInhibit hookKind = iota
	hookDetectEmpty
	hookTare
)

type pageHook struct {
	kind hookKind
	fn   func()
}

// extent はブロックが占める範囲です。
type extent struct {
	fromPage   int
	fromCursor float64
	toPage     int
	toCursor   float64
}

func (e *extent) singlePage() bool { return e.fromPage == e.toPage }

// scratchExtent は下書きで測った範囲です。fromPage は現在のページから進むページ数です。
type scratchExtent extent

func (e *scratchExtent) singlePage() bool { return e.fromPage == e.toPage }

// height は 1 ページに収まる範囲の高さを返します。
func (e *scratchExtent) height() (float64, bool) {
	return e.fromCursor - e.toCursor, e.singlePage()
}

type snapshot struct {
	c        Converter
	numPages int
	pages    []pageState
	numerals []listNumeral
	bullets  []string
}

func (c *Converter) snapshot() *snapshot {
	return &snapshot{c: *c, numPages: len(c.pdf.Pages), pages: slices.Clone(c.pages),
		numerals: slices.Clone(c.listNumerals), bullets: slices.Clone(c.listBullets)}
}

func (c *Converter) restore(s *snapshot) {
	*c = s.c
	c.pdf.Pages = c.pdf.Pages[:s.numPages]
	c.pages = slices.Clone(s.pages)
	c.listNumerals = slices.Clone(s.numerals)
	c.listBullets = slices.Clone(s.bullets)
}

// catchNewPage は fn を実行し、改ページが必要で中断した場合に true を返します。
// 中断した場合は、フォントや字下げなどの設定を実行前に戻します (描画済みの内容は残ります)。
func (c *Converter) catchNewPage(hook *pageHook, fn func()) (interrupted bool) {
	saved := *c
	c.pageHook = hook
	defer func() {
		if r := recover(); r != nil {
			if r != errNewPage {
				panic(r)
			}
			pages := c.pages
			*c = saved
			c.pages = pages
			interrupted = true
		}
		c.pageHook = saved.pageHook
	}()
	fn()
	return false
}

// performOnSinglePage は fn を実行し、1 ページに収まらず中断した場合に true を返します。
func (c *Converter) performOnSinglePage(fn func()) bool {
	return c.catchNewPage(&pageHook{hookInhibit, func() {
		c.deleteCurrentPage()
		panic(errNewPage)
	}}, fn)
}

// stopIfFirstPageEmpty は fn を実行し、最初のページに何も描かないまま改ページした場合に中断して true を返します。
func (c *Converter) stopIfFirstPageEmpty(fn func()) bool {
	delegate := c.pageHook
	return c.catchNewPage(&pageHook{hookDetectEmpty, func() {
		if c.pages[c.page-1].ink == 0 {
			c.deleteCurrentPage()
			panic(errNewPage)
		}
		if c.pageHook = delegate; delegate != nil {
			delegate.fn()
		}
	}}, fn)
}

// tareFirstPage は fn の描画内容を、最初のページに何も描かれていないものとして扱います。
// 続く内容が同じページに収まるかどうかを調べ、見出しやキャプションと最初の内容を離さないために使います。
func (c *Converter) tareFirstPage(fn func()) {
	delegate := c.pageHook
	if delegate == nil || delegate.kind != hookDetectEmpty {
		fn()
		return
	}
	called := false
	c.pageHook = &pageHook{hookTare, func() {
		called = true
		c.pages[c.page-1].ink = 0
		delegate.fn()
	}}
	fn()
	if !called {
		c.pages[c.page].ink = 0
	}
	c.pageHook = delegate
}

// dryRunOpts は下書きの条件です。
type dryRunOpts struct {
	// keepTogether は 1 ページに収めることを試みます。
	keepTogether bool
	// singlePage は keepTogether で収まらなかったとき、測り直さずに 1 ページ分の範囲を返します。
	singlePage bool
	// enforce は keepTogether で収まらなかったとき、エラーにします。
	enforce       bool
	pagesAdvanced int
}

// dryRun は fn を下書きし、内容が占める範囲を測ります。
func (c *Converter) dryRun(o dryRunOpts, fn func()) scratchExtent {
	ext, restart := c.dryRunOnce(o, fn)
	for restart {
		advanced := o.pagesAdvanced
		if !o.keepTogether && !c.inhibitsNewPage() {
			advanced++
		}
		o = dryRunOpts{pagesAdvanced: advanced}
		ext, restart = c.dryRunOnce(o, fn)
	}
	return ext
}

func (c *Converter) inhibitsNewPage() bool {
	return c.pageHook != nil && c.pageHook.kind == hookInhibit
}

func (c *Converter) dryRunOnce(o dryRunOpts, fn func()) (ext scratchExtent, restart bool) {
	defer c.restore(c.snapshot())
	inhibit := c.inhibitsNewPage()
	fromTop := o.keepTogether || o.pagesAdvanced > 0 || c.atPageTop()
	cursor := c.cursor()
	c.scratch++
	c.draftDepth++
	c.scratchDepth, c.pageHook, c.concealTop = 0, nil, false
	// 本家は下書き用の文書を別に持ち、フォント以外の文字の設定を引き継がない
	d := c.draftText
	c.baseLineHeight, c.textTransform, c.baseTextAlign, c.kerning = d.lineHeight, d.transform, d.align, d.kerning
	c.bottomGutters = []map[*Block]float64{{}}
	if b := c.columns; b != nil {
		// 段を縦 1 列に並べたものとして測る
		left, width := c.frame()
		c.columns = &columnBox{count: 1, left: left, width: width, top: b.top, indent: b.indent}
	}
	c.addPage(pageOpts{})
	if !fromTop {
		c.moveCursorTo(cursor)
	}
	startCursor, startPage := c.cursor(), c.page
	switch {
	case o.keepTogether || inhibit:
		if c.performOnSinglePage(fn) {
			switch {
			case inhibit:
				panic(errNewPage)
			case o.enforce:
				panic(errCannotFit)
			case o.singlePage:
				return scratchExtent{fromCursor: startCursor}, false
			}
			return ext, true
		}
	case fromTop:
		fn()
	default:
		if c.stopIfFirstPageEmpty(fn) {
			return ext, true
		}
	}
	ext = scratchExtent{fromPage: o.pagesAdvanced, fromCursor: startCursor, toPage: o.pagesAdvanced + c.page - startPage, toCursor: c.cursor()}
	if ext.toPage > ext.fromPage && c.atPageTop() {
		// 末尾の空のページは数えない
		ext.toPage--
		ext.toCursor = 0
	}
	return ext, false
}

// positionOnto は下書きで測った範囲を現在の位置に当てはめます。必要なら次のページへ進みます。
func (c *Converter) positionOnto(s scratchExtent, keepTogether bool) *extent {
	if s.fromPage > 0 {
		for range s.fromPage {
			c.advancePage()
		}
	} else if keepTogether && s.singlePage() {
		if height, _ := s.height(); height <= c.cursor() {
			s.fromCursor, s.toCursor = c.cursor(), c.cursor()-height
		} else {
			c.advancePage()
		}
	}
	return &extent{fromPage: c.page, fromCursor: s.fromCursor, toPage: c.page + s.toPage - s.fromPage, toCursor: s.toCursor}
}

// arrangeBlock はブロックの占有範囲を測って開始位置を決めてから fn を実行します。
// 下書き中は範囲 (extent) なしで実行されます。
func (c *Converter) arrangeBlock(node *Block, fn func(ext *extent)) {
	keepTogether := false
	if c.atPageTop() {
		c.atTop[node] = true
	} else {
		if isFirstChild(node) && c.atTop[node.Parent] {
			c.atTop[node] = true
		}
		keepTogether = node.Option("unbreakable")
	}
	defer delete(c.atTop, node)
	draft := func() {
		if c.atPageTop() {
			c.atTop[node] = true
		}
		c.scratchDoc(node, func() { fn(nil) })
	}
	ext := c.positionOnto(c.dryRun(dryRunOpts{keepTogether: keepTogether}, draft), keepTogether)
	if c.scratch > 0 {
		draft()
	} else {
		fn(ext)
	}
}

// scratchDoc は fn の実行中に変わった文書の属性や脚注を元に戻します。
func (c *Converter) scratchDoc(node *Block, fn func()) {
	if c.scratchDepth == 0 {
		defer node.Doc.SaveState()()
	}
	c.scratchDepth++
	fn()
	c.scratchDepth--
}

func isFirstChild(node *Block) bool {
	return node.Parent != nil && len(node.Parent.Blocks) > 0 && node.Parent.Blocks[0] == node
}

func isLastChild(node *Block) bool {
	p := node.Parent
	return p != nil && len(p.Blocks) > 0 && p.Blocks[len(p.Blocks)-1] == node
}

// eachPage は範囲に含まれる各ページで fn を呼びます (top と height はそのページでの範囲)。
func (c *Converter) eachPage(ext *extent, fn func(top, height float64, first, last bool)) {
	c.float(func() {
		for p := ext.fromPage; p <= ext.toPage; p++ {
			first, last := p == ext.fromPage, p == ext.toPage
			if !first {
				c.advancePage()
			}
			height := c.cursor()
			if last {
				height -= ext.toCursor
			}
			fn(c.y, height, first, last)
		}
	})
}
