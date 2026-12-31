package asciidoc

import (
	"cmp"
	"net/url"
	"path"
	"slices"
	"strings"
)

// linkText はリンクのマクロに書かれた文字列と属性です。
type linkText struct {
	text  string
	attrs map[string]string
}

// openInNewWindow は文字列の末尾に ^ があれば取り除き、新しいウィンドウで開く指定に変えます。
func (l *linkText) openInNewWindow() {
	text, ok := strings.CutSuffix(l.text, "^")
	if !ok {
		return
	}
	l.text = text
	if _, ok := l.attrs["window"]; !ok {
		l.set("window", "_blank")
	}
}

// markBare は URL をそのまま表示するリンクであることを、role 属性に加えます。
func (l *linkText) markBare() {
	role := "bare"
	if v, ok := l.attrs["role"]; ok {
		role += " " + v
	}
	l.set("role", role)
}

// anchor はリンクを変換します。
func (c *subCtx) anchor(target string, l linkText) string {
	return c.inline(&Inline{Context: "anchor", Type: "link", ID: l.attrs["id"], Text: l.text, Target: target, Attrs: l.attrs})
}

// bareURL は URL をそのまま表示するときの文字列を返します。
func (c *subCtx) bareURL(target string) string {
	if c.doc.HasAttr("hide-uri-scheme") {
		return cmp.Or(uriSniffRx.Sub(target, func(*M) string { return "" }), target)
	}
	return target
}

// extractAttributesFromText は「文字列,名前=値」の形の指定を、文字列と属性に分けます。
func (c *subCtx) extractAttributesFromText(text string) (string, map[string]string) {
	attrlist := strings.ReplaceAll(text, "\n", " ")
	attrs := c.doc.ParseAttributes(attrlist, nil, c.node, nil)
	resolved, ok := attrs["1"]
	switch {
	case !ok:
		return "", attrs
	case resolved == attrlist:
		return text, map[string]string{}
	}
	return resolved, attrs
}

// autolink は URL を自動的にリンクにします。https://example.org[文字列] と <https://example.org> の形も扱います。
func (c *subCtx) autolink(m *M) string {
	all, prefix, scheme := m.All(), m.S(1), m.S(3)
	enclosed := m.Has(2) && !m.Has(5)
	if enclosed && strings.HasPrefix(prefix, `\`) {
		return all[1:]
	}
	if strings.HasPrefix(scheme, `\`) {
		return prefix + all[len(prefix)+1:]
	}
	if enclosed {
		if !m.Has(6) {
			return all
		}
		target := scheme + m.S(6)
		l := linkText{text: c.bareURL(target)}
		l.markBare()
		return c.anchor(target, l)
	}
	var l linkText
	if m.Has(5) {
		if prefix == "link:" {
			prefix = ""
		}
		l.text = unescapeBrackets(m.S(5))
		if !c.doc.Compat && strings.Contains(l.text, "=") {
			l.text, l.attrs = c.extractAttributesFromText(l.text)
		}
		l.openInNewWindow()
	}
	target, suffix := scheme+m.S(4), ""
	if !m.Has(4) {
		target = scheme + m.S(7)
	}
	if !m.Has(5) {
		if prefix == "link:" || prefix == `"` || prefix == "'" {
			return all
		}
		if last := m.S(8); last == ";" || last == ":" {
			target, suffix = target[:len(target)-1], last
			if rest, ok := strings.CutSuffix(target, ")"); ok {
				target, suffix = rest, ")"+last
			}
			if target == scheme {
				return all
			}
		}
	}
	if l.text == "" {
		l.text = c.bareURL(target)
		l.markBare()
	}
	return prefix + c.anchor(target, l) + suffix
}

func (c *subCtx) linkOrMailto(m *M) string {
	if rest, ok := strings.CutPrefix(m.All(), `\`); ok {
		return rest
	}
	mailto, target := m.Has(1), m.S(2)
	l := linkText{text: unescapeBrackets(m.S(3))}
	delim, fallback := "=", ""
	if mailto {
		delim, fallback = ",", target
		target = "mailto:" + target
	}
	if !c.doc.Compat && strings.Contains(l.text, delim) {
		l.text, l.attrs = c.extractAttributesFromText(l.text)
	}
	if subject, ok := l.attrs["2"]; mailto && ok {
		target += "?subject=" + url.PathEscape(subject)
		if body, ok := l.attrs["3"]; ok {
			target += "&amp;body=" + url.PathEscape(body)
		}
	}
	l.openInNewWindow()
	if l.text == "" {
		if l.text = fallback; !mailto {
			l.text = c.bareURL(target)
			l.markBare()
		}
	}
	return c.anchor(target, l)
}

func (c *subCtx) email(m *M) string {
	all := m.All()
	switch {
	case m.S(1) == `\`:
		return all[1:]
	case m.Has(1):
		return all
	}
	return c.anchor("mailto:"+all, linkText{text: all})
}

// xrefTarget は相互参照の指定を解決した結果です。
type xrefTarget struct {
	refid, target  string
	path, fragment string
	// internal は #id の形で同じ文書内を指すことを示します。
	internal bool
}

func (c *subCtx) xref(m *M) string {
	if rest, ok := strings.CutPrefix(m.All(), `\`); ok {
		return rest
	}
	n := &Inline{Context: "anchor", Type: "xref", Attrs: map[string]string{}}
	macro := !m.Has(1)
	refid := m.S(1)
	if macro {
		refid, n.Text, n.HasText = m.S(2), unescapeBrackets(m.S(3)), m.Has(3)
		if !c.doc.Compat && strings.Contains(n.Text, "=") {
			n.Text, n.Attrs = c.extractAttributesFromText(n.Text)
			n.HasText = n.Text != ""
		}
	} else {
		refid, n.Text, _ = strings.Cut(refid, ",")
		n.Text = strings.TrimLeft(n.Text, " \t\n")
		n.HasText = n.Text != ""
	}
	t := c.resolveXref(refid, macro)
	n.Target = t.target
	if t.path != "" {
		n.Attrs["path"] = t.path
	}
	if t.fragment != "" || t.internal {
		n.Attrs["fragment"] = t.fragment
	}
	if t.refid != "" || t.internal {
		n.Attrs["refid"] = t.refid
	}
	return c.inline(n)
}

// resolveXref は相互参照の指定を、文書内の ID または別の文書の場所に解決します。
func (c *subCtx) resolveXref(ref string, macro bool) xrefTarget {
	file, fragment, isSource, ok := c.splitXref(ref, macro)
	if !ok {
		if rest, ok := strings.CutPrefix(ref, "#"); ok && !c.doc.Compat {
			c.checkReference(rest)
			return xrefTarget{refid: rest, target: ref, fragment: rest, internal: true}
		}
		if c.doc.Ref(fragment) == nil && !c.doc.Compat && (strings.Contains(fragment, " ") || Downcase(fragment) != fragment) {
			fragment = cmp.Or(c.doc.ResolveRefID(fragment), fragment)
		}
		c.checkReference(fragment)
		return xrefTarget{refid: fragment, target: "#" + fragment, fragment: fragment}
	}
	if isSource && (c.doc.Attr("docname") == file || c.doc.includes[file]) {
		// 取り込み済みの文書への参照は、同じ文書内への参照になる
		if fragment != "" {
			c.checkReference(fragment)
		}
		return xrefTarget{refid: fragment, target: "#" + fragment, fragment: fragment}
	}
	t := xrefTarget{refid: file, path: c.doc.Attr("relfileprefix") + file, fragment: fragment}
	if isSource {
		t.path += c.doc.AttrOr("relfilesuffix", c.doc.AttrOr("outfilesuffix", ".pdf"))
	}
	t.target = t.path
	if fragment != "" {
		t.refid += "#" + fragment
		t.target += "#" + fragment
	}
	return t
}

var sourceExtensions = []string{".adoc", ".asciidoc", ".asc", ".ad", ".txt"}

// splitXref は相互参照の指定を、ファイルと文書内の ID に分けます。ファイルの指定がなければ ok は false です。
// isSource は AsciiDoc の文書を指すことを示し、そのときファイルは拡張子を除いた名前です。
func (c *subCtx) splitXref(ref string, macro bool) (file, fragment string, isSource, ok bool) {
	hash := strings.Index(ref, "#")
	switch {
	case c.doc.Compat, hash == 0:
		return "", ref, false, false
	case hash > 0 && ref[hash-1] != '&':
		file, fragment = ref[:hash], ref[hash+1:]
		ext := path.Ext(file)
		if ext == ".adoc" || !macro && slices.Contains(sourceExtensions, ext) {
			return strings.TrimSuffix(file, ext), fragment, true, true
		}
		return file, fragment, !macro || ext == "", true
	case !macro:
		return "", ref, false, false
	}
	if file, ok := strings.CutSuffix(ref, ".adoc"); ok {
		return file, "", true, true
	}
	if ext := path.Ext(ref); ext != "" && !strings.Contains(ext, " ") {
		return ref, "", false, true
	}
	return "", ref, false, false
}

// checkReference は参照先が見つからない相互参照を報告します。
func (c *subCtx) checkReference(id string) {
	if c.doc.Ref(id) == nil {
		c.doc.Info("possible invalid reference: " + id)
	}
}

func (l *linkText) set(name, value string) {
	if l.attrs == nil {
		l.attrs = map[string]string{}
	}
	l.attrs[name] = value
}
