package converter

import (
	"strings"
)

// traverse はブロックの子要素 (または内容) を変換します。
func (c *Converter) traverse(node *Block) {
	c.traverseOpts(node, prose{})
}

func (c *Converter) traverseOpts(node *Block, o prose) {
	concealed := c.scratchInline
	c.scratchInline = c.scratch > 0
	defer func() { c.scratchInline = concealed }()
	if len(node.Blocks) > 0 {
		for _, child := range node.Blocks {
			c.convertBlock(child)
		}
		return
	}
	if node.ContentModel != "compound" && node.ContentModel != "empty" && len(node.Lines) > 0 {
		o.marginBottom = fptr(0)
		if a := resolveTextAlignFromRole(node.Roles()); a != "" {
			o.align = a
		}
		o.bottomGutter = c.bottomGutter(node)
		o.hyphenate = true
		c.inkProse(node.Content(), o)
	}
}

// textAlignRoles は行揃えを指定する組み込みのロールです。
var textAlignRoles = map[string]string{"text-left": "left", "text-center": "center", "text-right": "right", "text-justify": "justify"}

func (c *Converter) convertBlock(node *Block) {
	node.Doc.Playback(node)
	switch node.Context {
	case "section":
		c.convertSection(node)
	case "preamble":
		c.convertPreamble(node)
	case "paragraph":
		c.convertParagraph(node, nil)
	case "admonition":
		c.convertAdmonition(node)
	case "listing", "literal":
		c.convertCode(node)
	case "example":
		c.convertExample(node)
	case "open":
		c.convertOpen(node)
	case "quote", "verse":
		c.convertQuoteOrVerse(node)
	case "sidebar":
		c.convertSidebar(node)
	case "ulist":
		c.convertUlist(node)
	case "olist":
		c.convertOlist(node)
	case "dlist":
		c.convertDlist(node)
	case "colist":
		c.convertColist(node)
	case "image":
		c.convertImage(node, imageOpts{base: imageBase{imagesdir: true}})
	case "table":
		c.convertTable(node)
	case "page_break":
		c.convertPageBreak(node)
	case "thematic_break":
		c.convertThematicBreak(node)
	case "toc":
		c.convertToc(node, "macro")
	case "floating_title":
		c.convertFloatingTitle(node)
	case "pass":
		c.themeFont("code", -1, func() {
			c.typesetFragments([]frag{{text: guardIndentation(node.Content()), color: c.themeClr("base_font_color")}}, c.calcLineMetrics(c.baseLineHeight), prose{})
		})
		c.marginAfter("block", node)
	case "stem":
		c.convertStem(node)
	case "video":
		c.convertVideo(node)
	case "audio":
		c.convertAudio(node)
	default:
		c.logf("WARN", "missing convert handler for %s node in pdf backend", node.Context)
	}
}

func (c *Converter) convertExample(node *Block) {
	if node.Option("collapsible") {
		c.convertCollapsible(node)
		return
	}
	captionBottom := c.theme.Str("example_caption_end") == "bottom"
	c.arrangeBlock(node, func(ext *extent) {
		c.addDestForBlock(node)
		capNode := node
		if captionBottom {
			capNode = nil
		}
		c.tareFirstPage(func() { c.inkBox("example", ext, boxOpts{caption: capNode}) })
		c.padBox(c.themePadding("example_padding"), node, func() {
			c.themeFont("example", -1, func() { c.traverse(node) })
		})
	})
	if captionBottom {
		// タイトルがなくても、キャプションの余白は付く
		c.inkCaption(node.CaptionedTitle(), captionOpts{category: "example", bottom: true})
	}
	c.marginAfter("block", node)
}

func (c *Converter) convertCollapsible(node *Block) {
	marker := "▼ "
	title := marker + "Details"
	if node.HasTitle() {
		title = marker + node.Title()
	}
	var indentBy float64
	c.themeFont("caption", -1, func() { indentBy = c.renderedWidthOfString(marker) })
	body := func() {
		c.addDestForBlock(node)
		c.tareFirstPage(func() { c.inkCaption(title, captionOpts{}) })
		c.indent(indentBy, 0, func() { c.traverse(node) })
	}
	if !c.atPageTop() && (node.ID != "" || node.Option("unbreakable")) {
		c.arrangeBlock(node, func(*extent) { body() })
	} else {
		body()
	}
	c.marginAfter("block", node)
}

func (c *Converter) convertOpen(node *Block) {
	if node.Style == "abstract" {
		c.convertAbstract(node)
		return
	}
	category := ""
	if node.Style == "table-container" {
		category = "table"
	}
	body := func() {
		c.addDestForBlock(node)
		if node.HasTitle() {
			c.tareFirstPage(func() { c.inkCaption(node.Title(), captionOpts{category: category}) })
		}
		c.traverse(node)
	}
	if !c.atPageTop() && (node.HasTitle() || node.ID != "" || node.Option("unbreakable")) {
		c.arrangeBlock(node, func(*extent) { body() })
	} else {
		body()
	}
}

func (c *Converter) convertAbstract(node *Block) {
	t := c.theme
	c.addDestForBlock(node)
	c.outdentSection(true, func() {
		c.padBox(c.themePadding("abstract_padding"), nil, func() {
			if node.HasTitle() {
				c.themeFont("abstract_title", -1, func() {
					top, bottom := t.Float("heading_margin_top", 0), t.Float("heading_margin_bottom", 0)
					c.inkProse(node.Title(), prose{align: t.StrOr("abstract_title_text_align", c.baseTextAlign), marginTop: &top, marginBottom: &bottom,
						lineHeight: t.Float("heading_line_height", t.Float("base_line_height", 1))})
				})
			}
			c.themeFont("abstract", -1, func() {
				o := prose{align: t.StrOr("abstract_text_align", c.baseTextAlign), marginBottom: fptr(0), hyphenate: true}
				var fl *firstLineOpts
				if style := t.Str("abstract_first_line_font_style"); style != "" && style != styleName(c.fontBold, c.fontItalic) {
					fl = &firstLineOpts{hasStyle: true}
					switch style {
					case "normal":
					case "normal_italic":
						fl.italic = true
					default:
						fl.bold = c.fontBold || strings.Contains(style, "bold")
						fl.italic = c.fontItalic || strings.Contains(style, "italic")
					}
				}
				if v := t.Get("abstract_first_line_font_color"); v != nil {
					if fl == nil {
						fl = &firstLineOpts{}
					}
					fl.color = toClr(v)
				}
				if v := t.Str("abstract_first_line_text_transform"); v != "" {
					if fl == nil {
						fl = &firstLineOpts{}
					}
					fl.transform = v
				}
				o.firstLine = fl
				if len(node.Blocks) > 0 {
					for _, child := range node.Blocks {
						if child.Context == "paragraph" {
							child.Doc.Playback(child)
							po := o
							c.convertParagraph(child, &po)
							o.firstLine = nil
						} else {
							c.convertBlock(child)
						}
					}
				} else if len(node.Lines) > 0 {
					if a := resolveTextAlignFromRole(node.Roles()); a != "" {
						o.align = a
					}
					if o.align == "left" || o.align == "justify" {
						o.indentParagraphs = t.Float("prose_text_indent", 0)
					}
					c.inkProse(node.Content(), o)
				}
			})
		})
	})
	c.marginAfter("block", node)
}

func (c *Converter) convertSidebar(node *Block) {
	t := c.theme
	c.arrangeBlock(node, func(ext *extent) {
		c.addDestForBlock(node)
		c.inkBox("sidebar", ext, boxOpts{})
		c.padBox(c.themePadding("sidebar_padding"), node, func() {
			if node.HasTitle() {
				c.tareFirstPage(func() {
					c.themeFont("sidebar_title", -1, func() {
						align := t.StrOr("sidebar_title_text_align", t.StrOr("heading_text_align", c.baseTextAlign))
						bottom := t.Float("heading_margin_bottom", 0)
						c.inkProse(node.Title(), prose{align: align, marginBottom: &bottom, lineHeight: t.Float("heading_line_height", t.Float("base_line_height", 1))})
					})
				})
			}
			c.themeFont("sidebar", -1, func() { c.traverse(node) })
		})
	})
	c.marginAfter("block", node)
}

func (c *Converter) convertQuoteOrVerse(node *Block) {
	t := c.theme
	category := node.Context
	leftWidth := t.Float(category+"_border_left_width", 0)
	// 左の罫線と枠線は同時には使えない
	noBorder := leftWidth > 0
	borderColor := c.resolveThemeColor(category+"_border_color", c.themeClr("base_border_color"), clr{})
	attribution, citetitle := escapeAmp(node.Attr("attribution")), escapeAmp(node.Attr("citetitle"))
	c.arrangeBlock(node, func(ext *extent) {
		c.addDestForBlock(node)
		c.tareFirstPage(func() { c.inkBox(category, ext, boxOpts{caption: node, noBorder: noBorder}) })
		if ext != nil && leftWidth > 0 && borderColor.set {
			c.eachPage(ext, func(top, height float64, _, _ bool) {
				x := c.left + leftWidth*0.5
				c.strokeRule(borderColor, leftWidth, "solid", x, top, x, top-height)
			})
		}
		gutterNode := node
		if attribution != "" {
			gutterNode = nil
		}
		c.padBox(c.themePadding(category+"_padding"), gutterNode, func() {
			c.themeFont(category, -1, func() {
				if category == "quote" {
					c.traverse(node)
				} else {
					align := resolveTextAlignFromRole(node.Roles())
					if align == "" {
						align = "left"
					}
					o := prose{noNormalize: true, align: align, marginBottom: fptr(0), hyphenate: true}
					if attribution == "" {
						o.bottomGutter = c.bottomGutter(node)
					}
					c.inkProse(guardIndentation(node.Content()), o)
				}
			})
			if attribution != "" {
				c.themeMargin("block", "bottom", true)
				c.themeFont(category+"_cite", -1, func() {
					text := "— " + attribution
					if citetitle != "" {
						text += ", " + citetitle
					}
					c.inkProse(text, prose{align: "left", noNormalize: true, marginBottom: fptr(0)})
				})
			}
		})
	})
	c.marginAfter("block", node)
}

func (c *Converter) convertStem(node *Block) {
	c.arrangeBlock(node, func(ext *extent) {
		c.addDestForBlock(node)
		c.tareFirstPage(func() { c.inkBox("code", ext, boxOpts{caption: node}) })
		c.padBox(c.themePadding("code_padding"), node, func() {
			c.themeFont("code", -1, func() {
				frags := c.parseText(guardIndentation(node.Content()), false, nil)
				c.typesetFragments(frags, c.calcLineMetrics(c.baseLineHeight), prose{align: "left", bottomGutter: c.bottomGutter(node)})
			})
		})
	})
	c.marginAfter("block", node)
}

func (c *Converter) convertPageBreak(node *Block) {
	next := pageOpts{layout: pageBreakLayout(node)}
	if next.layout != "" {
		next.margin = &c.pageMargins.forLayout(next.layout)[c.pageSide(c.pageNumber())]
	}
	if c.atPageTop() && !node.Option("always") {
		if next.layout != "" && next.layout != c.pageLayout() && c.pageEmpty() {
			c.deleteCurrentPage()
			c.advancePageWith(next)
		}
		return
	}
	if c.columns != nil && !node.HasRole("column") {
		c.reframe(func() {
			box := *c.columns
			box.cur = box.count - 1
			c.columns = &box
		})
	}
	if next.layout != "" {
		c.advancePageWith(next)
	} else {
		c.advancePage()
	}
}

// pageBreakLayout は改ページ後の用紙の向きの指定を返します (指定がなければ空文字列)。
func pageBreakLayout(node *Block) string {
	isLayout := func(s string) bool { return s == "portrait" || s == "landscape" }
	if layout := node.Attr("page-layout"); layout != "" {
		if isLayout(layout) {
			return layout
		}
		return ""
	}
	roles := node.Roles()
	for i := len(roles) - 1; i >= 0; i-- {
		if isLayout(roles[i]) {
			return roles[i]
		}
	}
	return ""
}

func (c *Converter) convertThematicBreak(node *Block) {
	t := c.theme
	pad := c.themePadding("thematic_break_padding")
	if t.Get("thematic_break_padding") == nil {
		m := t.Float("thematic_break_margin_top", 0)
		pad = [4]float64{m, 0, m, 0}
	}
	c.padBox(pad, nil, func() {
		if col := c.resolveThemeColor("thematic_break_border_color", clr{}, clr{}); col.set {
			c.strokeRule(col, t.Float("thematic_break_border_width", 0.5), t.Str("thematic_break_border_style"), c.left, c.y, c.left+c.width, c.y)
		}
	})
	c.concealPageTop(func() { c.marginAfter("block", node) })
}
