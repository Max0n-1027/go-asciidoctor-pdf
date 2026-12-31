package asciidoc

import (
	"slices"
	"strconv"
	"strings"
)

// 取り出したパススルーの代わりに本文へ入れる目印です。
const (
	passStart = "\u0096"
	passEnd   = "\u0097"
)

// passthru は取り出したパススルーです。typ があれば、戻すときにその書式を付けます。
type passthru struct {
	text  string
	subs  []string
	typ   string
	attrs map[string]string
}

func (c *subCtx) addPass(p passthru) string {
	c.passes = append(c.passes, p)
	return passStart + strconv.Itoa(len(c.passes)-1) + passEnd
}

// extractPassthroughs は置換の対象にしない部分を取り出し、目印に置き換えます。
func (c *subCtx) extractPassthroughs(text string) string {
	has := func(s string) bool { return strings.Contains(text, s) }
	if has("++") || has("$$") || has("ss:") {
		text = inlinePassMacroRx.Gsub(text, func(m *M) string {
			if m.Has(4) {
				return c.extractDelimitedPass(m)
			}
			return c.extractPassMacro(m)
		})
	}
	if c.doc.Compat {
		if has("`") {
			text = inlinePassCompatRx.Gsub(text, c.extractInlinePass)
		}
	} else if has("+") || has("-]") {
		text = inlinePassRx.Gsub(text, c.extractInlinePass)
	}
	if has("stem:") || has("math:") {
		text = inlineStemMacroRx.Gsub(text, c.extractStem)
	}
	return text
}

// extractDelimitedPass は +++text+++、++text++、$$text$$ の形のパススルーを取り出します。
func (c *subCtx) extractDelimitedPass(m *M) string {
	before, attrlist, escapes, mark, content := m.S(1), m.S(2), m.S(3), m.S(4), m.S(5)
	bracketed := ""
	if m.Has(2) {
		bracketed = "[" + attrlist + "]"
	}
	if c.doc.Compat && mark == "++" {
		return before + bracketed + escapes + mark + c.extractPassthroughs(content) + mark
	}
	if escapes != "" {
		return before + bracketed + escapes[1:] + mark + content + mark
	}
	p := passthru{text: content, subs: BasicSubs}
	if mark == "+++" {
		p.subs = NoSubs
	}
	if !m.Has(2) {
		return c.addPass(p)
	}
	if before == `\` {
		return bracketed + c.addPass(p)
	}
	p.typ = "unquoted"
	if roles, ok := legacyRoles(attrlist); ok && mark == "++" {
		p.typ, p.subs, attrlist = "monospaced", NormalSubs, roles
	}
	p.attrs = c.parseQuotedTextAttributes(attrlist)
	return c.addPass(p)
}

// legacyRoles は、以前の書き方を使うことを示す x- を属性の指定から取り除きます。
func legacyRoles(attrlist string) (roles string, ok bool) {
	if attrlist == "x-" {
		return "", true
	}
	return strings.CutSuffix(attrlist, " x-")
}

func (c *subCtx) extractPassMacro(m *M) string {
	if m.S(6) == `\` {
		return m.All()[1:]
	}
	p := passthru{text: normalizeText(m.S(8), false, true)}
	if m.Has(7) {
		p.subs = c.doc.resolvePassSubs(m.S(7))
	}
	return c.addPass(p)
}

// extractInlinePass は +text+ や [x-]`text` の形のパススルーを取り出します。compat モードでは `text` も対象です。
func (c *subCtx) extractInlinePass(m *M) string {
	before, quoted, mark := m.S(1), m.S(6), m.S(7)
	escaped, compat := m.Has(5), c.doc.Compat
	attrlist := m.S(4)
	if !m.Has(4) {
		attrlist = m.S(3)
	}
	roles, legacy := legacyRoles(attrlist)
	legacy = legacy && !compat
	p := passthru{text: m.S(8), subs: BasicSubs}
	switch {
	case attrlist != "" && escaped:
		return before + "[" + attrlist + "]" + quoted[1:]
	case attrlist != "" && before == `\`:
		if legacy && mark == "`" {
			return before + "[" + attrlist + "]" + quoted
		}
		before = "[" + attrlist + "]"
	case attrlist != "":
		if legacy {
			attrlist = roles
		}
		p.attrs = c.parseQuotedTextAttributes(attrlist)
	case escaped:
		return before + quoted[1:]
	case compat && before == `\`:
		return quoted
	}
	switch {
	case compat:
		p.typ = "monospaced"
	case p.attrs == nil:
	case legacy:
		p.typ = "monospaced"
		if mark != "`" {
			p.subs = NormalSubs
		}
	default:
		p.typ = "unquoted"
	}
	return before + c.addPass(p)
}

func (c *subCtx) extractStem(m *M) string {
	if rest, ok := strings.CutPrefix(m.All(), `\`); ok {
		return rest
	}
	p := passthru{text: normalizeText(m.S(3), false, true), subs: BasicSubs, typ: m.S(1)}
	if p.typ == "stem" {
		p.typ = "asciimath"
		if slices.Contains([]string{"latexmath", "latex", "tex"}, c.doc.Attr("stem")) {
			p.typ = "latexmath"
		}
	}
	if n := len(p.text); p.typ == "latexmath" && n > 1 && p.text[0] == '$' && p.text[n-1] == '$' {
		p.text = p.text[1 : n-1]
	}
	if m.Has(2) {
		p.subs = c.doc.resolvePassSubs(m.S(2))
	}
	return c.addPass(p)
}

// restorePassthroughs は目印を、取り出しておいた内容に戻します。
func (c *subCtx) restorePassthroughs(text string) string {
	if !strings.Contains(text, passStart) {
		return text
	}
	return passSlotRx.Gsub(text, func(m *M) string {
		i, err := strconv.Atoi(m.S(1))
		if err != nil || i >= len(c.passes) {
			c.doc.Error("unresolved passthrough detected: " + text)
			return "??pass??"
		}
		p := c.passes[i]
		subbed := c.apply(p.text, p.subs)
		if p.typ != "" {
			subbed = c.inline(&Inline{Context: "quoted", Type: p.typ, Text: subbed, ID: p.attrs["id"], Attrs: p.attrs})
		}
		return c.restorePassthroughs(subbed)
	})
}
