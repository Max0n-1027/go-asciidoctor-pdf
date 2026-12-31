package converter

import (
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
)

func isNotitle(doc *asciidoc.Document) bool { return doc.HasAttr("notitle") }

// doctitle は文書タイトルを返します。タイトルのない文書では untitled-label 属性の値になります。
func doctitle(doc *asciidoc.Document) string {
	if doc.HasHeader() {
		return doc.Title()
	}
	return doc.Attr("untitled-label")
}

// doctitleParts は文書タイトルを主題と副題に分けます。
func doctitleParts(doc *asciidoc.Document) (main, subtitle string) {
	title := doctitle(doc)
	sep := doc.AttrOr("title-separator", ":") + " "
	if i := strings.LastIndex(title, sep); i >= 0 {
		return title[:i], title[i+len(sep):]
	}
	return title, ""
}

// documentLayout は、文書全体の配置の途中経過です。
type documentLayout struct {
	hasFrontCover, hasTitlePage bool
	// titleAsPage は、文書タイトルを独立したページに置く文書かどうかです。
	titleAsPage bool
	// tocAtTop は、目次を本文の前に置くかどうかです。
	tocAtTop  bool
	tocLevels int
	tocPages  []int
	// bodyStartPage は本文が始まるページの番号です。
	bodyStartPage int
	frontMatter   frontMatter
}

// convertDocument は文書全体をページに配置します。
func (c *Converter) convertDocument(doc *asciidoc.Document) {
	c.inkCoverPage(doc, "front")
	l := &documentLayout{hasFrontCover: c.pageCount() > 0, titleAsPage: doc.Doctype() == "book" || doc.HasAttr("title-page")}
	c.startDocument(doc, l)
	placement := doc.Attr("toc-placement")
	l.tocAtTop = doc.HasAttr("toc") && placement != "macro" && placement != "preamble" && len(doc.Sections()) > 0
	l.tocLevels = c.resolveTocLevels(doc)
	c.indentSection(func() { c.convertBody(doc, l) })
	if c.pageCount() >= l.bodyStartPage {
		if !doc.HasAttr("noheader") && c.theme.Float("header_height", 0) != 0 {
			c.inkRunningContent("header", doc, l.frontMatter, l.bodyStartPage)
		}
		if !doc.HasAttr("nofooter") && c.theme.Float("footer_height", 0) != 0 {
			c.inkRunningContent("footer", doc, l.frontMatter, l.bodyStartPage)
		}
	}
	c.addOutline(doc, l.tocLevels, l.tocPages, l.frontMatter.numbering, l.hasFrontCover)
	c.stampForegroundImage(doc, l.hasFrontCover)
	c.inkCoverPage(doc, "back")
	c.addDestForTop(doc)
	c.pdf.DisplayDocTitle = true
	switch zoom := c.theme.Str("page_initial_zoom"); zoom {
	case "Fit", "FitV", "FitH":
		c.pdf.OpenAction = zoom
	}
	if lang := doc.Attr("lang"); lang != "" && !doc.HasAttr("nolang") {
		c.pdf.Lang = lang
	}
}

// startDocument は、表題ページか、本文の最初のページと文書タイトルを配置します。
func (c *Converter) startDocument(doc *asciidoc.Document, l *documentLayout) {
	l.hasTitlePage = l.titleAsPage && c.startTitlePage(doc)
	if l.hasTitlePage {
		if c.performOnSinglePage(func() { c.inkTitlePage(doc) }) {
			c.logf("WARN", "the title page contents has been truncated to prevent it from overrunning the bounds of a single page")
		}
		c.startNewPage()
	} else {
		if c.media == "prepress" && c.pageCount() == 0 {
			c.pageMargins.cover[0] = c.pageMargins.forLayout(c.pageLayout())[0]
		}
		if !c.pageEmpty() {
			c.startNewPage()
		}
	}
	if doc.Doctype() == "article" {
		// 記事の先頭の abstract セクションは目次に出さないよう、open ブロックとして扱う
		if sections := doc.Sections(); len(sections) > 0 && sections[0].Sectname == "abstract" {
			sections[0].Context, sections[0].Style = "open", "abstract"
		}
	}
	l.bodyStartPage = c.pageNumber()
	if !l.titleAsPage && doc.HasHeader() && !isNotitle(doc) {
		c.themeFont("heading", 1, func() {
			c.inkHeading(doc.Title(), headingOpts{align: c.theme.StrOr("heading_h1_text_align", "center"), level: 1})
		})
	}
}

// convertBody は、本文と目次を配置します。目次は、ページ番号が決まってから、確保しておいた場所に配置します。
func (c *Converter) convertBody(doc *asciidoc.Document, l *documentLayout) {
	if l.tocAtTop {
		if c.ppbook && !isRecto(c.pageNumber()) {
			c.startNewPage()
		}
		c.addDest("toc", c.blockDest(c.atPageTop()))
		c.tocExtent = c.allocateToc(doc, l.tocLevels, l.titleAsPage && c.theme.Str("toc_break_after") != "auto")
	}
	minStartAt := 1
	if c.ppbook && !isRecto(c.pageNumber()) && !firstBlockNonfacing(doc) {
		minStartAt = 0
		c.startNewPage()
	}
	if l.titleAsPage {
		l.bodyStartPage = c.pageNumber()
		l.frontMatter = c.frontMatterOfBook(l.bodyStartPage-1, minStartAt, l.hasFrontCover, l.hasTitlePage, l.tocAtTop)
	} else {
		l.frontMatter = c.frontMatterOfArticle(l.bodyStartPage-1, l.hasFrontCover)
	}
	c.index.startPageNumber = l.frontMatter.numbering + 1
	c.sectInfo[doc.Block] = &sectInfo{anchor: c.deriveAnchorFromID(doc.ID, "top"), pageStart: c.pageNumber()}

	blocks := func() {
		if doc.Doctype() == "manpage" && doc.HasAttr("manpurpose") {
			c.convertSection(mannameSection(doc))
		}
		c.traverse(doc.Block)
		// 本では章に属さない残りの脚注、記事ではすべての脚注になる
		c.outdentSection(true, func() { c.inkFootnotes(doc.Block) })
	}
	if columns := int(c.theme.Float("page_columns", 1)); doc.Doctype() != "book" && columns > 1 {
		c.withColumns(columns, c.theme.Float("page_column_gap", c.fontSize), blocks)
	} else {
		blocks()
	}

	if toc := c.tocExtent; toc != nil {
		if l.titleAsPage && !l.tocAtTop {
			c.startAtToc(&l.frontMatter, toc)
		}
		l.tocPages = c.inkToc(doc, l.tocLevels, toc.fromPage, toc.fromCursor, l.frontMatter.numbering)
	}
	// 内容のない末尾のページを取り除く
	if c.pageCount() > 1 && c.pageEmpty() {
		c.deleteCurrentPage()
	}
}

// mannameSection は man ページの NAME セクションを、文書属性から組み立てます。
func mannameSection(doc *asciidoc.Document) *Block {
	title := doc.AttrOr("manname-title", "Name")
	if secs := doc.Sections(); len(secs) > 0 {
		if next := secs[0].Title(); strings.ToUpper(next) == next {
			title = strings.ToUpper(title)
		}
	}
	sect := asciidoc.NewBlock(doc.Block, "section")
	sect.Level, sect.Sectname, sect.ContentModel, sect.ID = 1, "section", "compound", doc.Attr("manname-id")
	sect.SetTitle(title)
	para := asciidoc.NewBlock(sect, "paragraph")
	para.ContentModel, para.Subs = "simple", asciidoc.NormalSubs
	para.Lines = []string{doc.Attr("manname") + " - " + doc.Attr("manpurpose")}
	sect.Blocks = append(sect.Blocks, para)
	return sect
}

func firstBlockNonfacing(doc *asciidoc.Document) bool {
	if len(doc.Blocks) == 0 {
		return false
	}
	first := doc.Blocks[0]
	if first.Context == "preamble" {
		if len(first.Blocks) == 0 {
			return false
		}
		first = first.Blocks[0]
	}
	return first.Option("nonfacing")
}

// frontMatter はランニングコンテンツとページ番号を始めるまでに飛ばすページ数です。
type frontMatter struct {
	running, numbering int
}

func (c *Converter) frontMatterOfArticle(bodyOffset int, hasFrontCover bool) frontMatter {
	skip := frontMatter{bodyOffset, bodyOffset}
	if n, ok := c.theme.Num("running_content_start_at"); ok {
		skip.running += max(int(n)-1, 0)
	}
	if n, ok := c.theme.Num("page_numbering_start_at"); ok {
		skip.numbering += max(int(n)-1, 0)
	} else if c.theme.Str("page_numbering_start_at") == "cover" && hasFrontCover {
		skip.numbering = 0
	}
	return skip
}

func (c *Converter) frontMatterOfBook(bodyOffset, minStartAt int, hasFrontCover, hasTitlePage, tocAtTop bool) frontMatter {
	titleOffset := 0
	if hasFrontCover {
		titleOffset = 1
	}
	tocOffset := titleOffset
	if hasTitlePage {
		tocOffset++
	}
	resolve := func(key string) (offset int, ok bool) {
		if n, isNum := c.theme.Num(key); isNum {
			return bodyOffset + max(int(n)-1, minStartAt-1), true
		}
		startAt := c.theme.Str(key)
		if startAt == "cover" && key == "page_numbering_start_at" {
			if hasFrontCover {
				return 0, true
			}
			startAt = "title"
			if !hasTitlePage {
				return titleOffset, true
			}
		}
		if startAt == "title" && !hasTitlePage {
			return tocOffset, true
		}
		switch startAt {
		case "title":
			return titleOffset, true
		case "toc":
			if tocAtTop {
				return tocOffset, true
			}
			return bodyOffset, true
		case "body", "after-toc":
			return bodyOffset, true
		}
		return bodyOffset, false
	}
	running, ok1 := resolve("running_content_start_at")
	numbering, ok2 := resolve("page_numbering_start_at")
	if !ok1 || !ok2 {
		// 未知の指定がある場合は、もう一方の指定も本文の先頭からとして扱う
		return frontMatter{bodyOffset, bodyOffset}
	}
	return frontMatter{running, numbering}
}

// startAtToc は本文の途中に置かれた目次を基準に、ランニングコンテンツとページ番号の開始位置を決め直します。
func (c *Converter) startAtToc(skip *frontMatter, toc *extent) {
	afterToc := toc.toPage + 1
	if c.ppbook && isRecto(afterToc) {
		afterToc++
	}
	for key, offset := range map[string]*int{"running_content_start_at": &skip.running, "page_numbering_start_at": &skip.numbering} {
		switch c.theme.Str(key) {
		case "toc":
			*offset = toc.fromPage
		case "after-toc":
			*offset = afterToc
		}
	}
}
