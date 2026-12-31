package converter

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/theme"
)

// ConvertInline はインライン要素を擬似 HTML に変換します (asciidoc.InlineConverter の実装)。
func (c *Converter) ConvertInline(n *asciidoc.Inline) string {
	c.loadTheme(n.Doc)
	switch n.Context {
	case "quoted":
		return c.inlineQuoted(n)
	case "anchor":
		return c.inlineAnchor(n)
	case "footnote":
		return c.inlineFootnote(n)
	case "image":
		return c.inlineImage(n)
	case "break":
		return n.Text + "<br>"
	case "button":
		content := c.theme.StrOr("button_content", "%s")
		return "<button>" + strings.Replace(content, "%s", n.Text, 1) + "</button>"
	case "kbd":
		return "<kbd>" + strings.Join(n.List, "</kbd>"+c.theme.Str("kbd_separator_content")+"<kbd>") + "</kbd>"
	case "menu":
		parts := append([]string{n.Attrs["menu"]}, n.List...)
		if item, ok := n.Attrs["menuitem"]; ok {
			parts = append(parts, item)
		}
		return "<menu>" + strings.Join(parts, c.theme.Str("menu_caret_content")) + "</menu>"
	case "callout":
		return c.inlineCallout(n)
	case "indexterm":
		return c.inlineIndexterm(n)
	}
	return n.Text
}

// quotedTags は、書式の種類に対応するタグです。
var quotedTags = map[string]string{"emphasis": "em", "strong": "strong", "monospaced": "code", "asciimath": "code", "latexmath": "code",
	"superscript": "sup", "subscript": "sub", "mark": "mark"}

func (c *Converter) inlineQuoted(n *asciidoc.Inline) string {
	class := ""
	if roles := n.Role(); roles != "" {
		class = ` class="` + roles + `"`
	}
	text := n.Text
	if tag, ok := quotedTags[n.Type]; ok {
		text = "<" + tag + class + ">" + text + "</" + tag + ">"
	} else {
		if n.Type == "double" || n.Type == "single" {
			quotes := c.quotes()
			open, close := quotes[0], quotes[1]
			if n.Type == "single" {
				open, close = quotes[2], quotes[3]
			}
			if rest, ok := strings.CutSuffix(text, "..."); ok && rest != "" && !strings.HasSuffix(rest, `\`) {
				text = rest + "&#8230;"
			}
			text = open + text + close
		}
		if class != "" {
			text = "<span" + class + ">" + text + "</span>"
		}
	}
	if n.ID != "" {
		return c.anchorElement(n.ID) + text
	}
	return text
}

var uriBreakCharsRx = regexp.MustCompile(`/|\?|&amp;|#`)

// breakableURI は URI の区切り文字の後ろに改行可能位置 (ゼロ幅スペース) を挿入します。
func breakableURI(uri string) string {
	scheme, address := "", uri
	if i := strings.Index(uri, "://"); i >= 0 {
		scheme, address = uri[:i+3], uri[i+3:]
	}
	if address == "" {
		return uri
	}
	var b strings.Builder
	pos := 0
	for _, m := range uriBreakCharsRx.FindAllStringIndex(address, -1) {
		b.WriteString(address[pos:m[1]])
		// 区切りの後ろに 2 文字以上残るときだけ改行できるようにする
		if utf8.RuneCountInString(address[m[1]:]) > 1 && address[m[1]] != '\n' {
			b.WriteString(zwsp)
		}
		pos = m[1]
	}
	return scheme + b.String() + address[pos:]
}

func (c *Converter) inlineAnchor(n *asciidoc.Inline) string {
	switch n.Type {
	case "link":
		return c.inlineLink(n)
	case "xref":
		return c.inlineXref(n)
	case "ref":
		return c.anchorElement(n.ID)
	case "bibref":
		reftext := "[" + cmp.Or(n.Text, n.ID) + "]"
		if c.bibrefRefs[n.ID] {
			reftext = `<a anchor="` + c.deriveAnchorFromID(bibrefBacklink(n.ID), "") + `">` + reftext + "</a>"
		}
		return c.anchorElement(n.ID) + reftext
	}
	c.logf("WARN", "unknown anchor type: %s", n.Type)
	return ""
}

// anchorElement は、移動先を示す要素を返します。
func (c *Converter) anchorElement(id string) string {
	return `<a id="` + c.deriveAnchorFromID(id, "") + `">` + dummyText + "</a>"
}

// bibrefBacklink は、参考文献を最初に参照した場所の ID です。
func bibrefBacklink(id string) string { return "_bibref_ref_" + id }

// inlineLink は URL などへのリンクを変換します。印刷用の媒体では、リンク先を後ろに表示します。
func (c *Converter) inlineLink(n *asciidoc.Inline) string {
	doc, text, uri := n.Doc, n.Text, n.Target
	anchor, class := "", ""
	if n.ID != "" {
		anchor = c.anchorElement(n.ID)
	}
	if role := n.Role(); role != "" {
		class = ` class="` + role + `"`
	}
	roles := fields(n.Role())
	bare := slices.Contains(roles, "bare")
	printed := doc.AttrOr("media", "screen") != "screen"
	hideScheme := doc.HasAttr("hide-uri-scheme")
	if address, ok := strings.CutPrefix(n.Target, "mailto:"); ok && printed {
		bare = bare || address == text
		if hideScheme {
			uri = address
		}
	}
	suffix := ""
	if bare {
		if !slices.Contains(roles, "nobreak") {
			text = breakableURI(text)
		}
	} else if doc.HasAttr("show-link-uri") || printed && doc.AttrUnspecified("show-link-uri") {
		if hideScheme {
			if _, address, ok := strings.Cut(uri, "://"); ok {
				uri = address
			}
		}
		suffix = ` [<font size="0.85em">` + breakableURI(uri) + "</font>&#93;"
	}
	return anchor + `<a href="` + n.Target + `"` + class + ">" + text + "</a>" + suffix
}

// inlineXref は相互参照を変換します。
func (c *Converter) inlineXref(n *asciidoc.Inline) string {
	if path, ok := n.Attrs["path"]; ok {
		text := n.Text
		if !n.HasText {
			text = path
		}
		return `<a href="` + n.Target + `">` + text + "</a>"
	}
	refid, ok := n.Attrs["refid"]
	if !ok {
		return c.linkToTop(n)
	}
	text, hasText, anchor := n.Text, n.HasText, ""
	if ref := n.Doc.Ref(refid); ref != nil && !hasText && !c.resolvingXref {
		c.resolvingXref = true
		text = c.referenceText(ref, cmp.Or(n.Attrs["xrefstyle"], n.Doc.Attr("xrefstyle")))
		c.resolvingXref = false
		hasText = text != ""
		if ref.Inline != nil && ref.Inline.Type == "bibref" && c.scratch == 0 && !c.bibrefRefs[refid] {
			c.bibrefRefs[refid] = true
			anchor = c.anchorElement(bibrefBacklink(refid))
		}
	}
	if !hasText {
		text = "[" + refid + "]"
	}
	link := anchor + `<a anchor="` + c.deriveAnchorFromID(refid, "") + `">` + text + "</a>"
	return strings.ReplaceAll(link, "]", "&#93;")
}

// referenceText は、参照先を表すテキストを、含まれるリンクを取り除いて返します。
func (c *Converter) referenceText(ref *asciidoc.Ref, xrefstyle string) string {
	text := ref.Reftext
	if ref.Block != nil {
		text = ref.Block.Xreftext(xrefstyle)
	}
	return dropAnchorRx.ReplaceAllString(text, "")
}

// linkToTop は文書の先頭へのリンクです。
func (c *Converter) linkToTop(n *asciidoc.Inline) string {
	text, top := n.Text, ""
	if !n.HasText {
		text = "[^top&#93;"
	}
	if info := c.sectInfo[n.Doc.Block]; info != nil {
		top = info.anchor
	}
	return `<a anchor="` + top + `">` + text + "</a>"
}

func (c *Converter) rootDoc(doc *asciidoc.Document) *asciidoc.Document {
	for doc.ParentDoc != nil {
		doc = doc.ParentDoc
	}
	return doc
}

func encodeQuotes(s string) string { return strings.ReplaceAll(s, `"`, "&quot;") }

// inlineImage はインライン画像を、書式付きテキストの img 要素に変換します。使えない画像は代替テキストになります。
func (c *Converter) inlineImage(n *asciidoc.Inline) string {
	var img string
	if n.Type == "icon" {
		img = c.inlineIcon(n)
	} else {
		format := imageFormat(n.Target, n.Attrs)
		path := c.resolveImagePath(n.Parent, n.Target, imageBase{imagesdir: true})
		if c.readable(path) {
			img = c.imageElement(n, path, format)
		} else {
			if path != "" {
				c.logf("WARN", "image to embed not found or not readable: %s", path)
			}
			img = "[" + n.Attrs["alt"] + "&#93;"
		}
	}
	link := n.Attrs["link"]
	if link == "" {
		return img
	}
	if anchor, ok := strings.CutPrefix(link, "#"); ok {
		return `<a anchor="` + anchor + `">` + img + "</a>"
	}
	return `<a href="` + link + `">` + img + "</a>"
}

func (c *Converter) imageElement(n *asciidoc.Inline, path, format string) string {
	width := "auto"
	if w, ok := c.explicitImageWidth(n.Attrs, widthOpts{}); ok {
		switch {
		case w.unit == "iw" && c.fonts == nil:
			// 変換を始める前なので、画像固有の幅に対する倍率として渡し、配置するときに計算する
			width = "auto*" + theme.FormatNumber(w.value)
		case w.unit == "iw":
			width = theme.FormatFloat(w.of(c.intrinsicWidth(path, format)))
		case w.unit == "%" && n.Parent != nil && n.Parent.Context == "table_cell":
			width = theme.FormatNumber(w.value) + "%" + theme.FormatFloat(c.intrinsicWidth(path, format))
		case w.unit != "":
			width = theme.FormatNumber(w.value) + w.unit
		default:
			width = theme.FormatFloat(w.value)
		}
	} else if c.fonts != nil {
		width = theme.FormatFloat(c.intrinsicWidth(path, format))
	}
	attrs := ""
	if role := n.Role(); role != "" {
		attrs += ` class="` + role + `"`
	}
	if fit := n.Attrs["fit"]; fit != "" {
		attrs += ` fit="` + fit + `"`
	}
	return `<img src="` + path + `" format="` + format + `" alt="` + encodeQuotes(n.Attrs["alt"]) + `" width="` + width + `"` + attrs + ">"
}
