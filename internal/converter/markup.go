package converter

import (
	"regexp"
	"strconv"
	"strings"
)

const (
	dummyText = "\x00"
	zwsp      = "\u200b"
	nbsp      = "\u00a0"
	shy       = "\u00ad"
)

var charEntities = map[string]string{"amp": "&", "apos": "'", "gt": ">", "lt": "<", "nbsp": nbsp, "quot": "\""}

// markupTags は書式付きテキストで使えるタグです (値が真なら閉じタグを持たない)。
var markupTags = map[string]bool{"a": false, "strong": false, "em": false, "code": false, "font": false, "span": false, "button": false,
	"kbd": false, "sup": false, "sub": false, "mark": false, "menu": false, "del": false, "br": true, "img": true}

type markupKind int

const (
	markupText markupKind = iota
	markupCharref
	markupElement
	markupVoid
)

// markupNode は書式付きテキストを解析した木の節点です。
type markupNode struct {
	kind     markupKind
	name     string
	attrs    map[string]string
	text     string
	children []*markupNode
}

var (
	markupTagRx     = regexp.MustCompile(`^<([a-z]+)((?: +[a-z_]+="[^"]*")*)( */)?>`)
	markupAttrRx    = regexp.MustCompile(` +([a-z_]+)="([^"]*)"`)
	markupCharrefRx = regexp.MustCompile(`^&(?:#([0-9]{2,6})|#x([0-9a-fA-F]{2,5})|(amp|apos|gt|lt|nbsp|quot));`)
	markupEndTagRx  = regexp.MustCompile(`^</([a-z]+)>`)
)

// parseMarkup は擬似 HTML を解析します。文法に合わない箇所があれば、その位置と偽を返します。
func parseMarkup(s string) (nodes []*markupNode, pos int, ok bool) {
	nodes, pos = parseMarkupNodes(s, 0)
	return nodes, pos, pos == len(s)
}

func parseMarkupNodes(s string, pos int) ([]*markupNode, int) {
	var nodes []*markupNode
	for pos < len(s) {
		rest := s[pos:]
		switch rest[0] {
		case '&':
			m := markupCharrefRx.FindStringSubmatch(rest)
			if m == nil {
				return nodes, pos
			}
			text := charEntities[m[3]]
			if m[3] == "" {
				n, _ := strconv.ParseInt(m[1], 10, 32)
				if m[2] != "" {
					n, _ = strconv.ParseInt(m[2], 16, 32)
				}
				text = string(rune(n))
			}
			nodes = append(nodes, &markupNode{kind: markupCharref, text: text})
			pos += len(m[0])
		case '<':
			m := markupTagRx.FindStringSubmatch(rest)
			if m == nil {
				return nodes, pos
			}
			void, known := markupTags[m[1]]
			if !known || !void && m[3] != "" {
				return nodes, pos
			}
			n := &markupNode{kind: markupVoid, name: m[1], attrs: map[string]string{}}
			for _, a := range markupAttrRx.FindAllStringSubmatch(m[2], -1) {
				n.attrs[a[1]] = a[2]
			}
			next := pos + len(m[0])
			if !void {
				n.kind = markupElement
				n.children, next = parseMarkupNodes(s, next)
				// 閉じタグの名前が開始タグと一致するかどうかは確かめない (本家と同じ)
				end := markupEndTagRx.FindStringSubmatch(s[next:])
				if end == nil {
					return nodes, pos
				}
				if void, known := markupTags[end[1]]; !known || void {
					return nodes, pos
				}
				next += len(end[0])
			}
			nodes = append(nodes, n)
			pos = next
		default:
			n := strings.IndexAny(rest, "<&")
			if n < 0 {
				n = len(rest)
			}
			nodes = append(nodes, &markupNode{kind: markupText, text: rest[:n]})
			pos += n
		}
	}
	return nodes, pos
}

// parseText は擬似 HTML を書式付き断片の列に変換します。inherited は全体に適用する書式です。
func (c *Converter) parseText(s string, normalize bool, inherited *frag) []frag {
	base := frag{}
	if inherited != nil {
		base = *inherited
	}
	if strings.ContainsAny(s, "<&") {
		if normalize {
			s = strings.NewReplacer("\t", " ", "\n", " ").Replace(s)
		}
		nodes, pos, ok := parseMarkup(s)
		if ok {
			m := markupTransform{c: c, normalize: normalize}
			m.apply(nodes, base)
			return m.out
		}
		if c.scratch == 0 {
			c.logf("ERROR", "failed to parse formatted text: %s (reason: unexpected markup at byte %d)", strings.ReplaceAll(s, shy, ""), pos)
		}
	} else if normalize {
		s = squeezeWhitespace(s)
	}
	base.text = s
	return []frag{base}
}

func squeezeWhitespace(s string) string {
	var b strings.Builder
	prev := false
	for _, r := range s {
		space := r == ' ' || r == '\t' || r == '\n'
		if !space {
			b.WriteRune(r)
		} else if !prev {
			b.WriteByte(' ')
		}
		prev = space
	}
	return b.String()
}

// markupTransform は解析した木を書式付き断片の列に変換します。
type markupTransform struct {
	c         *Converter
	normalize bool
	out       []frag
}

func (m *markupTransform) apply(nodes []*markupNode, inherited frag) {
	// 隣り合うテキストは 1 つの断片にまとめる
	afterText, afterSpace := false, false
	add := func(text string) {
		if afterText {
			last := len(m.out) - 1
			text = m.out[last].text + text
			m.out = m.out[:last]
		}
		if m.normalize && !inherited.preserveSpace && strings.Contains(text, "  ") {
			text = squeezeSpaces(text)
		}
		f := inherited
		f.text = text
		m.out = append(m.out, f)
		afterText = true
	}
	for _, n := range nodes {
		switch n.kind {
		case markupText:
			text := n.text
			if afterSpace && m.normalize && !inherited.preserveSpace {
				text = strings.TrimLeft(text, rubySpace)
			}
			if text == "" {
				continue
			}
			add(text)
			afterSpace = strings.HasSuffix(m.out[len(m.out)-1].text, " ")
		case markupCharref:
			if afterText {
				m.out[len(m.out)-1].text += n.text
			} else {
				f := inherited
				f.text = n.text
				m.out = append(m.out, f)
			}
			afterText, afterSpace = true, false
		case markupElement:
			if len(n.children) == 0 {
				continue
			}
			child := m.c.buildFragment(inherited, n.name, n.attrs)
			if n.name == "a" && len(n.children) == 1 && n.children[0].text == dummyText {
				child.text = dummyText
				m.out = append(m.out, child)
			} else {
				if child.transform != "" {
					transformNodes(n.children, child.transform)
					child.transform = ""
				}
				m.apply(n.children, child)
				afterSpace = false
			}
			afterText = false
		case markupVoid:
			if n.name == "img" {
				m.out = append(m.out, m.c.imageFragment(inherited, n.attrs))
				afterText, afterSpace = false, false
				continue
			}
			// 後ろに文字が続かない改行では、代替フォントを使うと行の高さが変わってしまう
			text := "\n" + zwsp
			if last := nodes[len(nodes)-1]; last.kind == markupVoid && last.name == "br" {
				text = "\n"
			}
			if afterText {
				m.out[len(m.out)-1].text += text
			} else {
				f := inherited
				f.text = text
				m.out = append(m.out, f)
			}
			afterText, afterSpace = true, true
		}
	}
}

func squeezeSpaces(s string) string {
	var b strings.Builder
	prev := false
	for i := 0; i < len(s); i++ {
		if s[i] != ' ' || !prev {
			b.WriteByte(s[i])
		}
		prev = s[i] == ' '
	}
	return b.String()
}

// imageFragment はインライン画像の断片を作ります。
func (c *Converter) imageFragment(inherited frag, attrs map[string]string) frag {
	f := frag{text: "[" + strings.ReplaceAll(attrs["alt"], zwsp, "") + "]", link: inherited.link, anchor: inherited.anchor,
		image: &inlineImage{path: attrs["src"], format: attrs["format"], width: attrs["width"], fit: attrs["fit"]}}
	if inherited.boxed() {
		f.box = inherited.box
	}
	c.applyRoles(&f, attrs["class"], false)
	return f
}

var linkCharRefRx = regexp.MustCompile(`&(?:(amp|apos|gt|lt|nbsp|quot)|#(?:(\d\d\d{0,4})|x([0-9a-fA-F]{2,5})));`)

// decodeLink はリンク先に含まれる文字参照を文字に戻します。
func decodeLink(s string) string {
	return linkCharRefRx.ReplaceAllStringFunc(s, func(ref string) string {
		m := linkCharRefRx.FindStringSubmatch(ref)
		if m[1] != "" {
			return charEntities[m[1]]
		}
		return decodeCharCode(m[2], m[3])
	})
}

// buildFragment はタグと属性から断片の書式を決めます。
func (c *Converter) buildFragment(inherited frag, tag string, attrs map[string]string) frag {
	f := inherited
	f.text = ""
	switch tag {
	case "strong":
		f.bold = true
	case "em":
		f.italic = true
	case "sub":
		f.sub = true
	case "sup":
		f.sup = true
	case "del":
		f.strike = true
	case "button", "code", "kbd", "mark", "menu":
		f.apply(c.tagStyle(tag))
	case "font":
		f.applyFontAttributes(attrs)
	case "a":
		if anchor, ok := attrs["anchor"]; ok {
			f.anchor = anchor
		} else if href, ok := attrs["href"]; ok {
			f.link = decodeLink(href)
		} else if id, ok := attrs["id"]; ok {
			f = frag{name: id, destType: attrs["type"], wj: inherited.wj}
			break
		}
		f.apply(c.tagStyle("link"))
	case "span":
		f.applyCSS(attrs["style"])
	}
	c.applyRoles(&f, attrs["class"], true)
	return f
}

// applyRoles は、ロールに設定された書式を断片に適用します。text は、断片がテキストかどうかです。
func (c *Converter) applyRoles(f *frag, class string, text bool) {
	for _, role := range fields(class) {
		if text {
			switch role {
			case "nobreak", "nowrap":
				f.singleToken = true
			case "wj":
				f.wj = true
			case "pre-wrap":
				f.preserveSpace = true
			}
		}
		style, ok := c.roleStyle(role)
		if !ok {
			continue
		}
		f.apply(style)
		if text && f.borderOffset.set && f.boxed() {
			f.align = "center"
		}
	}
}

// applyFontAttributes は font タグの属性を断片に適用します。
func (f *frag) applyFontAttributes(attrs map[string]string) {
	if name, ok := attrs["name"]; ok {
		f.family = name
	}
	if size, ok := attrs["size"]; ok && size != "1em" {
		if strings.HasSuffix(size, "em") {
			f.size, f.sizeRel = 0, size
		} else if f.size, f.sizeRel = leadingFloat(size), ""; f.size == 0 {
			// size の 0 は指定なしを表すため、文字列のまま渡す
			f.sizeRel = "0"
		}
	}
	if width, ok := attrs["width"]; ok {
		// フォントで描くアイコンの幅
		f.width, f.align = width, "center"
	}
	if color, ok := parseFontColor(attrs["color"]); ok {
		f.color = color
	}
}

// applyCSS は style 属性の宣言を断片に適用します。
func (f *frag) applyCSS(style string) {
	for declaration := range strings.SplitSeq(strings.ReplaceAll(style, " ", ""), ";") {
		name, value, _ := strings.Cut(declaration, ":")
		switch name {
		case "color":
			if color, ok := parseHexColor(value); ok {
				f.color = color
			}
		case "background-color":
			if color, ok := parseHexColor(value); ok {
				f.bg = color
			}
		case "font-weight":
			f.bold = f.bold || value == "bold"
		case "font-style":
			f.italic = f.italic || value == "italic"
		case "align", "text-align":
			f.align = value
		case "width":
			f.width = value
		}
	}
}
