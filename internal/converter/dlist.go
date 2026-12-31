package converter

import (
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
)

func (c *Converter) convertDlist(node *Block) {
	t := c.theme
	c.addDestForBlock(node)
	switch node.Style {
	case "unordered", "ordered":
		c.convertDlistAsList(node)
		return
	case "qanda":
		c.listNumerals = append(c.listNumerals, listNumeral{kind: "int", n: 1})
		c.convertList(node)
		c.listNumerals = c.listNumerals[:len(c.listNumerals)-1]
		return
	case "horizontal":
		c.convertHorizontalDlist(node)
		return
	}
	if node.HasTitle() {
		c.inkCaption(node.Title(), captionOpts{category: "description_list"})
	}
	termSpacing := t.Float("description_list_term_spacing", 0)
	var termHeight float64
	c.themeFont("description_list_term", -1, func() { termHeight = c.heightOfTypesetText("A", prose{}) })
	proseHeight := c.heightOfTypesetText("A", prose{})
	for _, item := range node.Blocks {
		desc := item.Desc
		nlines := float64(len(item.Terms))
		if desc != nil && desc.HasText() {
			nlines++
		}
		need := nlines*termHeight + (nlines-1)*termSpacing
		if desc != nil && !desc.HasText() && len(desc.Blocks) > 0 {
			need += termSpacing + proseHeight
		}
		if !c.atPageTop() && c.cursor() < need {
			c.advancePage()
		}
		c.themeFont("description_list_term", -1, func() {
			for i, term := range item.Terms {
				top := 0.0
				if i > 0 {
					top = termSpacing
				}
				c.inkProse(term.Text(), prose{marginTop: &top, marginBottom: fptr(0), align: "left", normalizeLineHeight: true, inheritStyles: true})
			}
		})
		if desc != nil {
			c.indent(t.Float("description_list_description_indent", 0), 0, func() {
				c.marginSpace(termSpacing)
				o := prose{normalizeLineHeight: true}
				if nextEnclosedBlock(desc, true) == nil {
					o.marginBottom = fptr(0)
				}
				c.traverseListItem(desc, "dlist_desc", o)
			})
		}
	}
	if !node.IsNested() {
		c.marginAfter("prose", node)
	}
}

// convertDlistAsList は [unordered] / [ordered] スタイルの説明リストを通常のリストとして描画します。
func (c *Converter) convertDlistAsList(node *Block) {
	ctx := "ulist"
	if node.Style == "ordered" {
		ctx = "olist"
		c.listNumerals = append(c.listNumerals, listNumeral{kind: "int", n: 1})
	} else {
		c.listBullets = append(c.listBullets, "disc")
	}
	list := asciidoc.NewBlock(node.Parent, ctx)
	list.Doc = node.Doc
	stack := node.HasRole("stack")
	stop := ":"
	if stack {
		stop = ""
	}
	if v, ok := node.Attrs["subject-stop"]; ok {
		stop = v
	}
	for _, it := range node.Blocks {
		subject := ""
		if len(it.Terms) > 0 {
			subject = it.Terms[0].Text()
		}
		item := asciidoc.NewBlock(list, "list_item")
		item.Doc = node.Doc
		item.Subs = []string{}
		if dd := it.Desc; dd != nil {
			plain := sanitize(subject)
			s := stop
			if plain != "" && strings.ContainsRune(".!?;:", rune(plain[len(plain)-1])) {
				s = ""
			}
			text := "<strong>" + subject + s + "</strong>"
			if dd.HasText() {
				if stack {
					text += "<br>"
				} else {
					text += " "
				}
				text += dd.Text()
			}
			item.RawText = text
			for _, b := range dd.Blocks {
				b.Parent = item
				item.Blocks = append(item.Blocks, b)
			}
		} else {
			item.RawText = "<strong>" + subject + "</strong>"
		}
		list.Blocks = append(list.Blocks, item)
	}
	c.convertList(list)
	if ctx == "olist" {
		c.listNumerals = c.listNumerals[:len(c.listNumerals)-1]
	} else {
		c.listBullets = c.listBullets[:len(c.listBullets)-1]
	}
}

func (c *Converter) convertHorizontalDlist(node *Block) {
	t := c.theme
	if node.HasTitle() {
		c.inkCaption(node.Title(), captionOpts{category: "description_list"})
	}
	var termPad [4]float64
	var style prose
	termHeight, maxTermWidth, transform, termKerning := 0.0, 0.0, "", false
	c.themeFont("description_list_term", -1, func() {
		termHeight = c.heightOfTypesetText("A", prose{})
		lm := c.calcLineMetrics(c.baseLineHeight)
		termPad = [4]float64{lm.padTop, 10, lm.padBottom, 10}
		style.bold, style.italic, transform, termKerning = c.fontBold, c.fontItalic, c.textTransform, c.kerning
	})
	// 本家は用語の幅を、用語のスタイルを付けた本文のフォントで測る
	kerning := c.kerning
	c.kerning = termKerning
	for _, item := range node.Blocks {
		for _, term := range item.Terms {
			text := term.Text()
			if transform != "" {
				text = transformText(text, transform)
			}
			maxTermWidth = max(maxTermWidth, c.widthOfFragments(c.proseFrags(text, style)))
		}
	}
	c.kerning = kerning
	proseHeight := c.heightOfTypesetText("A", prose{})
	sidePad := termPad[1] + termPad[3]
	maxTermWidth += sidePad
	termColWidth := min(maxTermWidth, c.width*0.5-sidePad)
	termSpacing := t.Float("description_list_term_spacing", 0)
	for _, item := range node.Blocks {
		need := (termSpacing+termHeight)*float64(len(item.Terms)) - termSpacing
		if item.Desc != nil && proseHeight > need {
			need = proseHeight
		}
		if !c.atPageTop() && c.cursor() < need {
			c.advancePage()
		}
		initialY, initialPage := c.y, c.page
		c.indent(termPad[3], c.width-termColWidth, func() {
			c.themeFont("description_list_term", -1, func() {
				for i, term := range item.Terms {
					top := 0.0
					if i > 0 {
						top = termSpacing
					}
					c.inkProse(term.Text(), prose{marginTop: &top, marginBottom: fptr(0), align: "left", normalizeLineHeight: true, inheritStyles: true})
				}
			})
		})
		if desc := item.Desc; desc != nil {
			afterY, afterPage := c.y, c.page
			if c.page > initialPage {
				c.goToPage(initialPage)
			}
			c.y = initialY
			c.indent(termColWidth+10, 10, func() {
				o := prose{normalizeLineHeight: true}
				if nextEnclosedBlock(desc, true) == nil {
					o.marginBottom = fptr(0)
				}
				c.traverseListItem(desc, "dlist_desc", o)
			})
			if c.page < afterPage {
				c.goToPage(afterPage)
				c.y = afterY
			} else if c.page == afterPage && c.y > afterY {
				c.y = afterY
			}
		}
	}
	if !node.IsNested() {
		c.marginAfter("prose", node)
	}
}
