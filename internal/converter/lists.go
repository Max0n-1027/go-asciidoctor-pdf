package converter

import (
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
)

func (c *Converter) convertOlist(node *Block) {
	c.addDestForBlock(node)
	num := firstNumeral(node.Style)
	if node.MarkerStyle {
		// 本家は、項目の記号から決まった形式を番号に反映せず、常に算用数字にする
		num = firstNumeral("")
	}
	start := 1
	if v, ok := node.Attrs["start"]; ok {
		start = asciidoc.Int(v)
	} else if node.Option("reversed") {
		start = len(node.Blocks)
	}
	switch num.kind {
	case "int", "roman":
		num.n = start
	case "text":
		for i := 1; i < start; i++ {
			num.advance(false)
		}
	}
	c.listNumerals = append(c.listNumerals, num)
	c.convertList(node)
	c.listNumerals = c.listNumerals[:len(c.listNumerals)-1]
}

func (c *Converter) convertUlist(node *Block) {
	c.addDestForBlock(node)
	bullet := ""
	if node.Option("checklist") {
		bullet = "checkbox"
	} else if node.Style != "" && node.Style != "ulist" {
		switch node.Style {
		case "bibliography":
			if c.theme.Has("ulist_marker_biblio_content") {
				if c.theme.Str("ulist_marker_biblio_content") != "" {
					bullet = "biblio"
				}
			} else {
				bullet = "square"
			}
		case "unstyled", "no-bullet":
		default:
			if _, ok := bullets[node.Style]; ok {
				bullet = node.Style
			} else {
				c.logf("WARN", "unknown unordered list style: %s", node.Style)
				bullet = "disc"
			}
		}
	} else {
		switch listLevel(node) {
		case 1:
			bullet = "disc"
		case 2:
			bullet = "circle"
		default:
			bullet = "square"
		}
	}
	c.listBullets = append(c.listBullets, bullet)
	c.convertList(node)
	c.listBullets = c.listBullets[:len(c.listBullets)-1]
}

func (c *Converter) convertList(node *Block) {
	t := c.theme
	if node.HasTitle() {
		c.inkCaption(node.Title(), captionOpts{category: "list"})
	}
	o := prose{}
	if a := resolveTextAlignFromRole(node.Roles()); a != "" {
		o.align = a
	} else if node.Style == "bibliography" {
		o.align = "left"
	} else if a := t.Str("list_text_align"); a != "" {
		o.align = a
	}
	lm := c.calcLineMetrics(c.baseLineHeight)
	listIndent := t.Float("list_indent", 0)
	noMarker := false
	switch node.Context {
	case "ulist":
		noMarker = c.listBullets[len(c.listBullets)-1] == ""
	case "olist":
		noMarker = c.listNumerals[len(c.listNumerals)-1].kind == "nil"
	case "dlist":
		noMarker = len(c.listNumerals) == 0
	}
	if noMarker {
		if node.Style == "unstyled" || (node.Style == "bibliography" && t.Has("ulist_marker_biblio_content") && t.Str("ulist_marker_biblio_content") == "") {
			listIndent = 0
		} else if listIndent > 0 {
			sample := "1.x"
			if node.Context == "ulist" {
				sample = "•x"
			}
			listIndent = max(listIndent-c.renderedWidthOfString(sample), 0)
		}
	}
	c.indent(listIndent, 0, func() {
		for _, item := range node.Blocks {
			c.allocateSpaceForListItem(lm)
			c.convertListItem(item, node, o)
		}
	})
	if !node.IsNested() {
		c.marginAfter("prose", node)
	}
}

func (c *Converter) allocateSpaceForListItem(lm lineMetrics) {
	if !c.atPageTop() && c.cursor() < lm.height+lm.leading+lm.padTop {
		c.advancePage()
	}
}

// isCompound はリスト項目が、入れ子のリスト 1 つだけの場合を除いて、ブロックを含むかどうかを返します。
func isCompound(item *Block) bool {
	switch len(item.Blocks) {
	case 0:
		return false
	case 1:
		return item.Blocks[0].Context != "ulist" && item.Blocks[0].Context != "olist"
	}
	return true
}

func (c *Converter) convertListItem(node, list *Block, o prose) {
	if m := c.itemMarker(node, list); m != nil {
		c.inkMarker(m)
	}
	o.marginBottom = fptr(0)
	o.normalizeLineHeight = true
	junction := node
	if list.Context == "dlist" {
		junction = node.Desc
	}
	if junction != nil {
		if isCompound(junction) {
			o.marginBottom = nil
		} else if nextEnclosedBlock(junction, true) != nil {
			o.marginBottom = fptr(c.theme.Float("list_item_spacing", 0))
		}
	}
	c.traverseListItem(node, list.Context, o)
}

func (c *Converter) traverseListItem(node *Block, listType string, o prose) {
	if listType == "dlist" {
		// qanda
		spacing := c.theme.Float("description_list_term_spacing", 0)
		for _, term := range node.Terms {
			to := o
			to.marginBottom = &spacing
			c.inkProse("<em>"+term.Text()+"</em>", to)
		}
		if desc := node.Desc; desc != nil {
			if desc.HasText() {
				o.hyphenate = true
				c.inkProse(desc.Text(), o)
			}
			c.traverse(desc)
		}
		return
	}
	if text := node.Text(); text == "" {
		if len(node.Blocks) == 0 {
			c.inkProse(dummyText, o)
		}
	} else {
		o.hyphenate = true
		c.inkProse(text, o)
	}
	c.traverse(node)
}
