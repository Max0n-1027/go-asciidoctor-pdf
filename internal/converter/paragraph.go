package converter

func (c *Converter) convertParagraph(node *Block, base *prose) {
	c.addDestForBlock(node)
	t := c.theme
	o := prose{marginBottom: fptr(0), hyphenate: true}
	if base != nil {
		o = *base
	}
	roles := node.Roles()
	align := c.baseTextAlign
	if a := resolveTextAlignFromRole(roles); a != "" {
		o.align, align = a, a
	} else {
		for i := len(roles) - 1; i >= 0; i-- {
			if a := t.Str("role_" + roles[i] + "_text_align"); a != "" {
				o.align, align = a, a
				break
			}
		}
	}
	if align == "left" || align == "justify" {
		if indent := t.Float("prose_text_indent", 0); indent > 0 {
			o.indentParagraphs = indent
		} else if indent := t.Float("prose_text_indent_inner", 0); indent > 0 {
			if prev := prevSibling(node); prev != nil && prev.Context == "paragraph" {
				o.indentParagraphs = indent
			}
		}
	}
	o.bottomGutter = c.bottomGutter(node)
	next := nextEnclosedBlock(node, false)
	var cats []fontCat
	for _, r := range roles {
		if textAlignRoles[r] == "" {
			cats = append(cats, fontCat{"role_" + r, -1})
		}
	}
	insertMarginBottom := func() {
		if inner, ok := t.Num("prose_margin_inner"); ok && next != nil && next.Context == "paragraph" {
			c.marginSpace(inner)
		} else {
			c.marginAfter("prose", node)
		}
	}
	if fb := c.floatBox; fb != nil {
		if prev := prevSibling(node); prev != nil && prev.Context == "open" && prev.HasRole("float-group") {
			c.y = fb.bottom
			c.floatBox = nil
		} else {
			c.inkParagraphInFloatBox(node, fb, o, cats, next, insertMarginBottom)
			return
		}
	}
	if node.HasTitle() {
		c.inkCaption(node.Title(), captionOpts{})
	}
	ink := func() { c.inkProse(node.Content(), o) }
	if len(cats) > 0 {
		c.themeFontCascade(cats, ink)
	} else {
		ink()
	}
	insertMarginBottom()
}

func resolveTextAlignFromRole(roles []string) string {
	for i := len(roles) - 1; i >= 0; i-- {
		if align, ok := textAlignRoles[roles[i]]; ok {
			return align
		}
	}
	return ""
}
