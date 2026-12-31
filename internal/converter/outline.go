package converter

import (
	"slices"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
)

func (c *Converter) addOutline(doc *asciidoc.Document, tocLevels int, tocPages []int, frontMatterPages int, hasFrontCover bool) {
	numLevels, expandLevels := tocLevels, tocLevels
	if v, ok := doc.Attributes["outlinelevels"]; ok {
		if a, b, found := strings.Cut(v, ":"); found {
			if a != "" {
				numLevels = asciidoc.Int(a)
			}
			expandLevels = asciidoc.Int(b)
		} else {
			numLevels = asciidoc.Int(v)
			expandLevels = numLevels
		}
	}
	for n := 0; n < c.pageCount(); n++ {
		c.pdf.PageLabels = append(c.pdf.PageLabels, pdf.PageLabel{Start: n, Prefix: pageLabel(n+1, frontMatterPages)})
	}
	if doc.HasAttr("outline") {
		initial := 0
		if hasFrontCover {
			initial = 1
		}
		if title, ok := doc.Attributes["outline-title"]; ok && c.pageCount() > initial {
			if title == "" {
				title = doctitle(doc)
			}
			if title != "" {
				c.pdf.Outline = append(c.pdf.Outline, &pdf.OutlineItem{Title: sanitize(title), Dest: c.pageTopDest(initial)})
			}
		}
		if len(tocPages) > 0 && doc.Attr("toc-title") != "" && len(doc.Sections()) > 0 {
			defer c.insertTocSection(doc, tocPages[0])()
		}
		c.pdf.Outline = append(c.pdf.Outline, c.outlineLevel(doc.Sections(), numLevels, expandLevels)...)
	}
	mode, set := doc.Attributes["pdf-page-mode"]
	if !set {
		mode = c.theme.Str("page_mode")
	}
	switch mode {
	case "fullscreen", "fullscreen outline":
		c.pdf.PageMode, c.pdf.NonFullScreenMode = "FullScreen", "UseOutlines"
	case "fullscreen none":
		c.pdf.PageMode, c.pdf.NonFullScreenMode = "FullScreen", "UseNone"
	case "fullscreen thumbs":
		c.pdf.PageMode, c.pdf.NonFullScreenMode = "FullScreen", "UseThumbs"
	case "none":
		c.pdf.PageMode = "UseNone"
	case "thumbs":
		c.pdf.PageMode = "UseThumbs"
	default:
		c.pdf.PageMode = "UseOutlines"
	}
}

// pageTopDest はページ (0 始まり) の上端への移動先を返します。
func (c *Converter) pageTopDest(page int) pdf.Dest {
	return pdf.Dest{Page: page, Y: c.pdf.Pages[page].H}
}

// insertTocSection は目次をしおりに載せるため、目次を表すセクションを文書に加え、取り除く関数を返します。
func (c *Converter) insertTocSection(doc *asciidoc.Document, tocPage int) (remove func()) {
	parent, index, level, dest := doc.Block, 0, doc.Sections()[0].Level, c.pageTopDest(tocPage)
	if doc.AttrIs("toc-placement", "macro") {
		if toc := findBlock(doc.Block, "toc"); toc != nil {
			dest = c.tocDest
			if sect := toc.Parent; sect.Context == "section" {
				parent, level = sect.Parent, sect.Level
				index = indexOf(parent.Blocks, sect) + 1
			}
		}
	}
	sect := asciidoc.NewBlock(parent, "section")
	sect.Level = level
	sect.SetTitle(doc.Attr("toc-title"))
	c.sectInfo[sect] = &sectInfo{dest: dest}
	parent.Blocks = slices.Insert(parent.Blocks, index, sect)
	return func() { parent.Blocks = slices.Delete(parent.Blocks, index, index+1) }
}

func findBlock(b *Block, context string) *Block {
	for _, child := range b.Blocks {
		if child.Context == context {
			return child
		}
		if found := findBlock(child, context); found != nil {
			return found
		}
	}
	return nil
}

// isTrailingBlankSection は見出しも内容もない末尾のセクションかどうかを返します (目次やしおりに載せません)。
func isTrailingBlankSection(sect *Block) bool {
	blocks := sect.Doc.Blocks
	return sect.Option("notitle") && len(sect.Blocks) == 0 && blocks[len(blocks)-1] == sect
}

func (c *Converter) outlineLevel(sections []*Block, numLevels, expandLevels int) []*pdf.OutlineItem {
	var items []*pdf.OutlineItem
	for _, sect := range sections {
		levels := numLevels
		if v, ok := sect.Attrs["outlinelevels"]; ok {
			levels = asciidoc.Int(v)
		}
		if levels < sect.Level || isTrailingBlankSection(sect) {
			continue
		}
		title := sanitize(c.numberedTitle(sect, true))
		si := c.sectInfo[sect]
		if title == "" || si == nil {
			continue
		}
		item := &pdf.OutlineItem{Title: title, Dest: si.dest}
		if subs := sect.Sections(); sect.Level < levels && len(subs) > 0 {
			item.Closed = expandLevels < 1
			item.Children = c.outlineLevel(subs, levels, expandLevels-1)
		}
		items = append(items, item)
	}
	return items
}
