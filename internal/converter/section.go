package converter

import (
	"strconv"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
)

type headingOpts struct {
	align string
	level int
	// outdent は、セクションの字下げの外に置くかどうかです。
	outdent bool
	// chapterlike は、章か部の見出しかどうかです。
	chapterlike bool
	margin      *float64
	lineHeight  float64
}

func (c *Converter) headingKey(level int, suffix string) any {
	if level > 0 {
		if v := c.theme.Get("heading_h" + strconv.Itoa(level) + suffix); v != nil {
			return v
		}
	}
	return c.theme.Get("heading" + suffix)
}

func (c *Converter) headingNum(level int, suffix string) float64 {
	if f, ok := c.headingKey(level, suffix).(float64); ok {
		return f
	}
	return 0
}

func (c *Converter) headingAlign(level int) string {
	if v, _ := c.headingKey(level, "_text_align").(string); v != "" {
		return v
	}
	return c.baseTextAlign
}

// inkHeading は見出しを配置します (theme_font :heading の中から呼びます)。
func (c *Converter) inkHeading(s string, o headingOpts) {
	t := c.theme
	hcat := "heading_h" + strconv.Itoa(o.level)
	var top float64
	if o.margin != nil {
		top = *o.margin
	} else if c.atPageTop() {
		if v := c.headingNum(o.level, "_margin_page_top"); v > 0 {
			c.moveDown(v)
		}
	} else {
		top = c.headingNum(o.level, "_margin_top")
	}
	bottom := c.headingNum(o.level, "_margin_bottom")
	if o.margin != nil {
		bottom = *o.margin
	}
	if c.textTransform != "" {
		s = transformText(s, c.textTransform)
	}
	c.outdentSection(o.outdent, func() {
		c.marginSpace(top)
		startY, startPage := c.y, c.page
		c.padBox(expandPadding(t.Get(hcat+"_padding")), nil, func() {
			po := prose{align: o.align, inheritStyles: true, noNormalize: true}
			po.decoration = textDecoration(func(suffix string) any { return c.headingKey(o.level, suffix) })
			lh := o.lineHeight
			if lh == 0 {
				lh = c.baseLineHeight
			}
			lm := c.calcLineMetrics(lh)
			c.typesetFragments(c.proseFrags(s, po), lm, po)
		})
		if t.Has(hcat+"_border_width") && (t.Has(hcat+"_border_color") || t.Has("base_border_color")) {
			if c.page != startPage {
				startY = c.frameTop()
			}
			c.themeFillAndStroke(hcat, startY, startY-c.y, clr{})
		}
		c.marginSpace(bottom)
	})
}

// arrangeHeading は見出しが孤立しないよう、必要なら改ページします。
func (c *Converter) arrangeHeading(node *Block, title string, o *headingOpts) {
	tooSmall := false
	c.themeFont("heading", o.level, func() { tooSmall = c.fontSize > c.cursor() })
	if tooSmall {
		c.advancePage()
		return
	}
	minAfter := c.theme.Get("heading_min_height_after")
	if minAfter == "auto" || node.Option("breakable") {
		if c.headingOrphaned(node, title, *o) {
			c.advancePage()
		}
		// 本家では下書きが字下げ解除の指定を使い切るので、章より下の見出しは本文と同じ位置に置かれる
		o.outdent = o.outdent && o.chapterlike
		return
	}
	fits := true
	c.themeFont("heading", o.level, func() {
		spaceBelow := 0.0
		if v, _ := minAfter.(float64); v > 0 {
			if node.Context == "section" && len(node.Blocks) > 0 || node.Context != "section" && !isLastChild(node) {
				spaceBelow = v + c.headingNum(o.level, "_margin_bottom")
			}
		}
		pad := expandPadding(c.theme.Get("heading_h" + strconv.Itoa(o.level) + "_padding"))
		c.indent(pad[3], pad[1], func() {
			h := c.heightOfTypesetText(title, prose{inheritStyles: true}) + pad[0] + pad[2] + c.headingNum(o.level, "_margin_top") + spaceBelow
			fits = c.cursor() >= h
		})
	})
	if !fits {
		c.advancePage()
	}
}

// headingOrphaned は見出しと続く内容を下書きし、見出しだけがページの末尾に残るかどうかを返します。
func (c *Converter) headingOrphaned(node *Block, title string, o headingOpts) (orphaned bool) {
	attempts := 0
	c.dryRun(dryRunOpts{singlePage: true}, func() {
		// 見出し自体が収まらなければ、次のページの先頭から下書きがやり直される
		if attempts++; attempts > 1 {
			orphaned = true
			return
		}
		c.scratchDoc(node, func() {
			startPage := c.page
			c.themeFont("heading", o.level, func() { c.inkHeading(title, o) })
			if orphaned = c.page != startPage; orphaned {
				return
			}
			c.pages[c.page].ink = 0
			orphaned = c.stopIfFirstPageEmpty(func() {
				if node.Context == "section" {
					c.traverse(node)
				} else if next := nextSibling(node); next != nil {
					c.convertBlock(next)
				}
			})
		})
	})
	return
}

// startFacingPage は章などのために新しいページを始めます。製本用の本では右ページから始めます。
func (c *Converter) startFacingPage(nonfacing bool) {
	if !c.atPageTop() {
		c.startNewPage()
	}
	if c.ppbook && !isRecto(c.pageNumber()) && !nonfacing {
		c.startNewPage()
	}
}

func (c *Converter) convertSection(sect *Block) {
	if sect.Sectname == "index" && c.index.empty() {
		// 目次にも出ないよう、見出しを空にする
		c.numberedTitles[sect] = [2]string{"", ""}
		return
	}
	title := c.sectionTitle(sect)
	part := sect.Sectname == "part"
	chapterlike := !part && (sect.Sectname == "chapter" || sect.Doc.Doctype() == "book" && sect.Level == 1)
	o := headingOpts{align: c.headingAlign(sect.Level + 1), level: sect.Level + 1, outdent: true, chapterlike: part || chapterlike}
	hidden := sect.Option("notitle")
	if part && c.theme.Str("heading_part_break_before") == "always" || chapterlike && c.chapterBreaks(sect) {
		c.startFacingPage(sect.Option("nonfacing"))
	} else if !hidden && !c.atPageTop() {
		c.arrangeHeading(sect, title, &o)
	}
	info := c.sectInfo[sect]
	if info == nil {
		info = &sectInfo{}
		c.sectInfo[sect] = info
	}
	info.pageStart = c.pageNumber()
	info.anchor = c.deriveAnchorFromID(sect.ID, strconv.Itoa(info.pageStart)+"-"+strconv.Itoa(int(c.y+0.9999)))
	info.dest = c.blockDest(c.atPageTop())
	c.addDest(info.anchor, info.dest)
	if !hidden {
		c.themeFont("heading", o.level, func() { c.inkHeading(title, o) })
	}
	if sect.Sectname == "index" {
		c.outdentSection(true, func() { c.convertIndexSection(sect) })
	} else {
		c.traverse(sect)
	}
	if chapterlike {
		c.outdentSection(true, func() { c.inkFootnotes(sect) })
	}
	info.pageEnd = c.pageNumber()
}

// sectionTitle は、番号と副題の書式を付けた見出しを返します。
func (c *Converter) sectionTitle(sect *Block) string {
	title := c.numberedTitle(sect, true)
	separator := sect.AttrOr("separator", sect.Doc.Attr("title-separator")) + " "
	if i := strings.LastIndex(title, separator); i >= 0 && separator != " " {
		return title[:i] + "\n<em class=\"subtitle\">" + title[i+len(separator):] + "</em>"
	}
	return title
}

// chapterBreaks は、章を新しいページから始めるかどうかを返します。部の直後の章は、部の設定に従います。
func (c *Converter) chapterBreaks(sect *Block) bool {
	afterPart := ""
	if part := sect.Parent; part != nil && part.Sectname == "part" && part.Blocks[0] == sect {
		afterPart = c.theme.Str("heading_part_break_after")
	}
	return afterPart == "always" || c.theme.Str("heading_chapter_break_before") == "always" && afterPart != "avoid"
}

func (c *Converter) convertFloatingTitle(node *Block) {
	hlevel := node.Level + 1
	align := resolveTextAlignFromRole(node.Roles())
	if align == "" {
		align = c.headingAlign(hlevel)
	}
	o := headingOpts{align: align, level: hlevel, outdent: node.Parent != nil && node.Parent.Context == "section"}
	title := node.Title()
	if !c.atPageTop() && nextSibling(node) != nil {
		c.arrangeHeading(node, title, &o)
	}
	c.addDestForBlock(node)
	c.themeFont("heading", hlevel, func() { c.inkHeading(title, o) })
}

// markLead は、役割の指定がない段落をリード文にします。
func markLead(node *Block) {
	if _, ok := node.Attrs["role"]; !ok && node.Context == "paragraph" {
		node.Attrs["role"] = "lead"
	}
}

func (c *Converter) convertPreamble(node *Block) {
	if len(node.Blocks) > 0 && node.Doc.HasSections() {
		markLead(node.Blocks[0])
	}
	c.traverse(node)
	c.marginAfter("block", node)
	c.convertToc(node, "preamble")
}

// numberedTitle はセクション番号付きのタイトルを返します。
func (c *Converter) numberedTitle(sect *Block, formal bool) string {
	if cached, ok := c.numberedTitles[sect]; ok {
		if formal {
			return cached[1]
		}
		return cached[0]
	}
	doc := sect.Doc
	title := sect.Title()
	var plain, formalTitle string
	sectnumlevels := asciidoc.Int(doc.AttrOr("sectnumlevels", "3"))
	switch {
	case sect.Numbered && sect.Caption == "" && sect.Level <= sectnumlevels:
		signify := func(attr, def string) string {
			sig, ok := doc.Attributes[attr]
			if !ok {
				if doc.AttrUnspecified(attr) {
					sig = def
				}
			}
			if sig == "" {
				return plain
			}
			return sig + " " + plain
		}
		if doc.Doctype() == "book" && sect.Level == 0 {
			colon := ":"
			plain = sect.Sectnum("", &colon) + " " + title
			formalTitle = signify("part-signifier", "Part")
		} else if doc.Doctype() == "book" && sect.Level == 1 {
			plain = sect.Sectnum(".", nil) + " " + title
			formalTitle = signify("chapter-signifier", "Chapter")
		} else {
			plain = sect.Sectnum(".", nil) + " " + title
			formalTitle = plain
		}
	case sect.Level == 0:
		plain, formalTitle = title, title
	default:
		plain = sect.CaptionedTitle()
		formalTitle = plain
	}
	c.numberedTitles[sect] = [2]string{plain, formalTitle}
	if formal {
		return formalTitle
	}
	return plain
}

type sectInfo struct {
	pageStart int // 1 始まり
	pageEnd   int
	anchor    string
	dest      pdf.Dest
}
