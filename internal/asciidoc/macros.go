package asciidoc

import (
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// subMacros はインラインマクロを変換します。
func (c *subCtx) subMacros(text string) string {
	has := func(s string) bool { return strings.Contains(text, s) }
	bracket, colon := has("["), has(":")
	macro := bracket && colon
	shortMacro := macro && has(":[")
	if c.doc.HasAttr("experimental") {
		if shortMacro && (has("kbd:") || has("btn:")) {
			text = inlineKbdBtnMacroRx.Gsub(text, c.kbdOrButton)
		}
		if macro && has("menu:") {
			text = inlineMenuMacroRx.Gsub(text, c.menuMacro)
		}
		if has(`"`) && has("&gt;") {
			text = inlineMenuRx.Gsub(text, c.menuShorthand)
		}
	}
	if macro && (has("image:") || has("icon:")) {
		text = inlineImageMacroRx.Gsub(text, c.imageOrIcon)
	}
	if has("((") && has("))") || shortMacro && has("dexterm") {
		text = inlineIndextermMacroRx.Gsub(text, c.indexterm)
	}
	if colon && has("://") {
		text = inlineLinkRx.Gsub(text, c.autolink)
	}
	if macro && (has("link:") || has("ilto:")) {
		text = inlineLinkMacroRx.Gsub(text, c.linkOrMailto)
	}
	if has("@") {
		text = inlineEmailRx.Gsub(text, c.email)
	}
	if bracket && c.inBibliography() {
		text = inlineBiblioAnchorRx.Sub(text, func(m *M) string {
			return c.inline(&Inline{Context: "anchor", Type: "bibref", ID: m.S(1), Text: m.S(2)})
		})
	}
	if bracket && has("[[") || macro && has("or:") {
		text = inlineAnchorRx.Gsub(text, c.inlineAnchor)
	}
	if has("&") && has(";&l") || macro && has("xref:") {
		text = inlineXrefMacroRx.Gsub(text, c.xref)
	}
	if macro && has("tnote") {
		text = inlineFootnoteMacroRx.Gsub(text, c.footnote)
	}
	return text
}

// unescapeBrackets は \] を ] に戻します。
func unescapeBrackets(s string) string { return strings.ReplaceAll(s, `\]`, "]") }

// splitStripped は区切り文字で分け、それぞれの前後の空白を取り除きます。
func splitStripped(s, sep string) []string {
	parts := strings.Split(s, sep)
	for i := range parts {
		parts[i] = strip(parts[i])
	}
	return parts
}

// ---------------------------------------------------------------------------
// キー・ボタン・メニュー

func (c *subCtx) kbdOrButton(m *M) string {
	switch {
	case m.Has(1):
		return m.All()[1:]
	case m.S(2) == "kbd":
		return c.inline(&Inline{Context: "kbd", List: splitKeys(unescapeBrackets(strip(m.S(3))))})
	}
	return c.inline(&Inline{Context: "button", Text: normalizeText(m.S(3), true, true)})
}

// splitKeys はキーの組み合わせを、最初に現れた区切り (, または +) で分けます。末尾の区切り文字はキーとして扱います。
func splitKeys(keys string) []string {
	if len(keys) < 2 {
		return []string{keys}
	}
	i := strings.IndexAny(keys[1:], ",+")
	if i < 0 {
		return []string{keys}
	}
	delim := keys[i+1 : i+2]
	if rest, ok := strings.CutSuffix(keys, delim); ok {
		list := splitStripped(rest, delim)
		list[len(list)-1] += delim
		return list
	}
	return splitStripped(keys, delim)
}

func (c *subCtx) menuMacro(m *M) string {
	if rest, ok := strings.CutPrefix(m.All(), `\`); ok {
		return rest
	}
	path := []string{m.S(1)}
	if m.Has(2) {
		items := unescapeBrackets(m.S(2))
		switch {
		case strings.Contains(items, "&gt;"):
			path = append(path, splitStripped(items, "&gt;")...)
		case strings.Contains(items, ","):
			path = append(path, splitStripped(items, ",")...)
		default:
			path = append(path, strings.TrimRight(items, " \t\n"))
		}
	}
	return c.menu(path)
}

func (c *subCtx) menuShorthand(m *M) string {
	if rest, ok := strings.CutPrefix(m.All(), `\`); ok {
		return rest
	}
	return c.menu(splitStripped(m.S(1), "&gt;"))
}

// menu はメニューの階層 (先頭がメニュー、末尾が項目、間がサブメニュー) を変換します。
func (c *subCtx) menu(path []string) string {
	attrs := map[string]string{"menu": path[0]}
	submenus := path[1:]
	if last := len(submenus) - 1; last >= 0 {
		attrs["menuitem"], submenus = submenus[last], submenus[:last]
	}
	return c.inline(&Inline{Context: "menu", Attrs: attrs, List: submenus})
}

// ---------------------------------------------------------------------------
// 画像とアイコン

func (c *subCtx) imageOrIcon(m *M) string {
	all := m.All()
	if rest, ok := strings.CutPrefix(all, `\`); ok {
		return rest
	}
	kind, positional := "image", []string{"alt", "width", "height"}
	if strings.HasPrefix(all, "icon:") {
		kind, positional = "icon", []string{"size"}
	}
	target := m.S(1)
	attrs := c.doc.ParseAttributes(normalizeText(m.S(2), true, true), positional, nil, nil)
	if dir, ok := c.doc.Attributes["imagesdir"]; ok && kind == "image" {
		attrs["imagesdir"] = dir
	}
	if _, ok := attrs["alt"]; !ok {
		alt := strings.NewReplacer("_", " ", "-", " ").Replace(basenameNoExt(target))
		attrs["alt"], attrs["default-alt"] = alt, alt
	}
	return c.inline(&Inline{Context: "image", Type: kind, Target: target, Attrs: attrs})
}

// ---------------------------------------------------------------------------
// 索引語

// TermSeparator は索引語の see-also 属性で語を区切る文字です。
const TermSeparator = "\x1f"

func (c *subCtx) indexterm(m *M) string {
	name := m.S(1)
	if name == "" {
		return c.indextermShorthand(m)
	}
	if rest, ok := strings.CutPrefix(m.All(), `\`); ok {
		return rest
	}
	attrlist := normalizeText(m.S(2), true, true)
	n := &Inline{Context: "indexterm", Attrs: map[string]string{}}
	attrs := map[string]string{}
	if strings.Contains(attrlist, "=") {
		attrs = c.doc.ParseAttributes(attrlist, nil, c.node, nil)
	}
	primary, named := attrs["1"]
	if named {
		n.Attrs = attrs
		splitSeeAlso(attrs)
	}
	switch {
	case name == "indexterm2":
		n.Type, n.Text = "visible", attrlist
		if named {
			n.Text = primary
		}
	case named:
		n.List = []string{primary}
		for _, key := range []string{"2", "3"} {
			term, ok := attrs[key]
			if !ok {
				break
			}
			n.List = append(n.List, term)
		}
	case strings.Contains(attrlist, "="):
		n.List = []string{attrlist}
	default:
		n.List = splitSimpleCSV(attrlist)
	}
	return c.inline(n)
}

// indextermShorthand は ((語)) と (((語, 語, 語))) の形の索引語を変換します。
func (c *subCtx) indextermShorthand(m *M) string {
	text := m.S(3)
	visible := true
	before, after := "", ""
	open, closed := strings.HasPrefix(text, "("), strings.HasSuffix(text, ")")
	if rest, ok := strings.CutPrefix(m.All(), `\`); ok {
		if !open || !closed {
			return rest
		}
		text, before, after = text[1:len(text)-1], "(", ")"
	} else {
		switch {
		case open && closed:
			text, visible = text[1:len(text)-1], false
		case open:
			text, before = text[1:], "("
		case closed:
			text, after = text[:len(text)-1], ")"
		}
	}
	n := &Inline{Context: "indexterm", Attrs: map[string]string{}}
	terms := normalizeText(text, true, false)
	if rest, see, ok := strings.Cut(terms, " &gt;&gt; "); ok {
		terms, n.Attrs["see"] = rest, see
	} else if parts := strings.Split(terms, " &amp;&gt; "); len(parts) > 1 {
		terms, n.Attrs["see-also"] = parts[0], strings.Join(parts[1:], TermSeparator)
	}
	if visible {
		n.Type, n.Text = "visible", terms
	} else {
		n.List = splitSimpleCSV(terms)
	}
	return before + c.inline(n) + after
}

// splitSeeAlso はカンマで区切った see-also 属性を TermSeparator で区切った形にします。
func splitSeeAlso(attrs map[string]string) {
	if v, ok := attrs["see-also"]; ok {
		terms := strings.Split(v, ",")
		for i := range terms {
			terms[i] = strings.TrimLeft(terms[i], " \t\n")
		}
		attrs["see-also"] = strings.Join(terms, TermSeparator)
	}
}

// splitSimpleCSV は二重引用符で囲んだ値だけを考慮して、カンマ区切りの値を分けます。
func splitSimpleCSV(str string) []string {
	if str == "" {
		return nil
	}
	if !strings.Contains(str, `"`) {
		return splitStripped(str, ",")
	}
	var values []string
	var value strings.Builder
	quoted := false
	for _, ch := range str {
		switch {
		case ch == '"':
			quoted = !quoted
		case ch == ',' && !quoted:
			values = append(values, strip(value.String()))
			value.Reset()
		default:
			value.WriteRune(ch)
		}
	}
	return append(values, strip(value.String()))
}

// ---------------------------------------------------------------------------
// アンカーと脚注

func (c *subCtx) inBibliography() bool {
	return c.node != nil && c.node.Context == "list_item" && c.node.Parent != nil && c.node.Parent.Style == "bibliography"
}

func (c *subCtx) inlineAnchor(m *M) string {
	if m.Has(1) {
		return m.All()[1:]
	}
	id, reftext := m.S(2), m.S(3)
	if !m.Has(2) {
		id, reftext = m.S(4), unescapeBrackets(m.S(5))
	}
	return c.inline(&Inline{Context: "anchor", Type: "ref", ID: id, Text: reftext})
}

func (c *subCtx) footnote(m *M) string {
	all := m.All()
	if rest, ok := strings.CutPrefix(all, `\`); ok {
		return rest
	}
	id, content := m.S(2), m.S(3)
	if m.Has(1) {
		if !m.Has(3) {
			return all
		}
		id, content, _ = strings.Cut(m.S(3), ",")
		if !c.doc.Compat {
			c.doc.Warn("found deprecated footnoteref macro: " + all + "; use footnote macro with target instead")
		}
	}
	n := &Inline{Context: "footnote"}
	if existing := c.doc.footnote(id); existing != nil {
		n.Type, n.Target, n.Text = "xref", id, existing.Text
		n.Attrs = map[string]string{"index": strconv.Itoa(existing.Index)}
		return c.inline(n)
	}
	switch {
	case content != "":
		if id != "" {
			n.Type, n.ID = "ref", id
		}
	case id != "":
		c.doc.Warn("invalid footnote reference: " + id)
		n.Type, n.Target, n.Text, n.Attrs = "xref", id, id, map[string]string{}
		return c.inline(n)
	default:
		return all
	}
	n.Text = c.restorePassthroughs(normalizeText(content, true, true))
	index, _ := strconv.Atoi(c.doc.Counter("footnote-number"))
	c.doc.RegisterFootnote(&Footnote{Index: index, ID: id, Text: n.Text})
	n.Attrs = map[string]string{"index": strconv.Itoa(index)}
	return c.inline(n)
}

// footnote は ID が一致する登録済みの脚注を返します。
func (d *Document) footnote(id string) *Footnote {
	if id == "" {
		return nil
	}
	for _, fn := range d.AllFootnotes() {
		if fn.ID == id {
			return fn
		}
	}
	return nil
}

// basenameNoExt はパスの最後の要素から拡張子を除いたものを返します。
func basenameNoExt(target string) string {
	if target == "" {
		return ""
	}
	base := path.Base(filepath.ToSlash(target))
	if i := strings.LastIndex(base, "."); i > 0 {
		base = base[:i]
	}
	return base
}
