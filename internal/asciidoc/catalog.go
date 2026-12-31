package asciidoc

import (
	"strconv"
	"strings"
)

// catalogCallouts はソースコードに付けた番号を登録します。番号がなければ false を返します。
func (p *parser) catalogCallouts(text string) bool {
	if !strings.Contains(text, "<") {
		return false
	}
	found := false
	autonum := 0
	for _, m := range calloutScanRx.Scan(text) {
		if !strings.HasPrefix(m.All(), `\`) {
			number := m.S(2)
			if number == "." {
				autonum++
				number = strconv.Itoa(autonum)
			}
			p.doc.callouts.register(Int(number))
		}
		// エスケープされた番号も、エスケープを外すために置換が必要
		found = true
	}
	return found
}

// catalogInlineAnchors は文中のアンカーを参照先として登録します。at は text の先頭の位置です。
func (p *parser) catalogInlineAnchors(text string, block *Block, at location) {
	if !strings.Contains(text, "[[") && !strings.Contains(text, "or:") {
		return
	}
	for _, m := range inlineAnchorScanRx.Scan(text) {
		id, reftext := m.S(1), m.S(2)
		if m.Has(1) {
			if strings.Contains(reftext, "{") && p.doc.SubAttributes(reftext) == "" {
				continue
			}
		} else {
			id, reftext = m.S(3), strings.ReplaceAll(m.S(4), `\]`, "]")
		}
		where := at
		where.line += strings.Count(m.Pre(), "\n")
		if strings.HasPrefix(m.All(), "\n") {
			where.line++
		}
		p.registerInlineAnchor(id, reftext, block, "ref", where)
	}
}

// catalogLeadingAnchor は text の先頭にあるアンカーを参照先として登録します。
func (p *parser) catalogLeadingAnchor(text string, block *Block, at location) {
	if !strings.HasPrefix(text, "[[") {
		return
	}
	if m := leadingInlineAnchorRx.Match(text); m != nil {
		p.registerInlineAnchor(m.S(1), m.S(2), block, "ref", at)
	}
}

func (p *parser) registerInlineAnchor(id, reftext string, block *Block, typ string, at location) {
	kind := "anchor"
	if typ == "bibref" {
		kind = "bibliography anchor"
		if reftext != "" {
			reftext = "[" + reftext + "]"
		}
	} else {
		reftext = p.doc.SubAttributes(reftext)
	}
	if reftext != "" {
		reftext = p.doc.ApplySubs(reftext, ReftextSubs, block)
	}
	ref := &Ref{Inline: &Inline{Context: "anchor", Type: typ, ID: id, Text: reftext, Parent: block, Doc: p.doc}, Reftext: reftext}
	if !p.doc.Register(id, ref) {
		p.doc.Warn(at.at("id assigned to %s already in use: %s", kind, id))
	}
}
