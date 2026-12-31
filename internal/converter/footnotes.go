package converter

import (
	"strconv"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
)

func (c *Converter) inkFootnotes(node *Block) {
	doc := c.doc
	all := doc.AllFootnotes()
	if len(all) <= len(c.renderedFootnote) {
		return
	}
	fns := all[len(c.renderedFootnote):]
	t := c.theme
	if node.Context == "document" || (len(doc.Blocks) > 0 && node == doc.Blocks[len(doc.Blocks)-1]) {
		c.themeMargin("block", "bottom", true)
	}
	valignBottom := t.Str("footnotes_margin_top") == "auto"
	if !valignBottom {
		c.themeMargin("footnotes", "top", true)
	}
	offset := len(c.renderedFootnote)
	sectXref := ""
	if node.Context == "section" {
		sectXref = node.Xreftext(doc.Attr("xrefstyle"))
	}
	body := func() {
		c.themeFont("footnotes", -1, func() {
			if title := doc.Attr("footnotes-title"); title != "" {
				c.inkCaption(title, captionOpts{category: "footnotes"})
			}
			spacing := t.Float("footnotes_item_spacing", 0)
			for _, fn := range fns {
				label := strconv.Itoa(fn.Index - offset)
				if sectXref != "" {
					fn.Label = label + " - " + sectXref
				}
				idx := strconv.Itoa(fn.Index)
				c.inkProse(`<a id="_footnotedef_`+idx+`">`+dummyText+`</a><strong><a anchor="_footnoteref_`+idx+`">`+label+`.</a></strong> `+fn.Text, prose{marginBottom: &spacing, hyphenate: true})
			}
		})
	}
	ext := c.positionOnto(c.dryRun(dryRunOpts{}, body), false)
	if valignBottom && ext.singlePage() {
		if delta := c.cursor() - (ext.fromCursor - ext.toCursor) - 0.0001; delta > 0 {
			c.moveDown(delta)
		}
	}
	body()
	c.renderedFootnote = append(c.renderedFootnote, fns...)
}

func (c *Converter) inlineFootnote(n *asciidoc.Inline) string {
	if idxStr, ok := n.Attrs["index"]; ok {
		index, _ := strconv.Atoi(idxStr)
		var fn *asciidoc.Footnote
		for _, cand := range n.Doc.AllFootnotes() {
			if cand.Index == index {
				fn = cand
				break
			}
		}
		if fn != nil {
			anchor := ""
			if n.Type != "xref" {
				anchor = `<a id="_footnoteref_` + idxStr + `">` + dummyText + "</a>"
			}
			label := strconv.Itoa(index - len(c.renderedFootnote))
			for _, r := range c.renderedFootnote {
				if r == fn {
					label = fn.Label
					if label == "" {
						label = idxStr
					}
					break
				}
			}
			return `<sup class="wj">` + anchor + `<a anchor="_footnotedef_` + idxStr + `">[` + label + "]</a></sup>"
		}
	}
	if n.Type == "xref" {
		return `<sup class="wj"><font color="` + c.theme.Str("role_unresolved_font_color") + `">[` + n.Text + "]</font></sup>"
	}
	c.logf("WARN", "unknown footnote type: %s", n.Type)
	return ""
}
