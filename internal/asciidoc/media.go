package asciidoc

import (
	"cmp"
	"strings"
)

// parseBlockMacro はブロックマクロを解析します。マクロでなければ matched は false です。
// 対象の属性参照が未定義で行ごと捨てるときは block が nil になります。
func (p *parser) parseBlockMacro(s *blockStart) (block *Block, matched bool) {
	if m := blockMediaMacroRx.Match(s.line); m != nil {
		return p.parseMediaMacro(s, m.S(1), m.S(2), m.S(3)), true
	}
	if m := blockTocMacroRx.Match(s.line); m != nil {
		p.doc.ParseAttributes(m.S(1), nil, nil, s.attrs)
		return newLeaf(s.parent, "toc", "empty", nil), true
	}
	if m := customBlockMacroRx.Match(s.line); m != nil {
		p.doc.Debug(s.at.at("unknown name for block macro: %s", m.S(1)))
	}
	return nil, false
}

// mediaPosattrs はメディアのマクロの位置属性です。
var mediaPosattrs = map[string][]string{"image": {"alt", "width", "height"}, "video": {"poster", "width", "height"}}

func (p *parser) parseMediaMacro(s *blockStart, context, target, attrlist string) *Block {
	doc, attrs := p.doc, s.attrs
	block := newLeaf(s.parent, context, "empty", nil)
	if strings.Contains(attrlist, "{") {
		attrlist = doc.SubAttributes(attrlist)
	}
	doc.ParseAttributes(attrlist, mediaPosattrs[context], nil, attrs)
	delete(attrs, "style")
	if strings.Contains(target, "{") {
		expanded := doc.SubAttributes(target)
		if expanded == "" && doc.Attributes["attribute-missing"] == "drop-line" &&
			doc.subAttributesOpts(target+" ", attrSubOpts{missing: "drop-line", quiet: true}) == "" {
			s.meta.clear()
			return nil
		}
		target = expanded
	}
	attrs["target"] = target
	if context != "image" {
		return block
	}
	if v, ok := doc.Attributes["imagesdir"]; ok {
		attrs["imagesdir"] = v
	}
	if _, ok := attrs["alt"]; !ok {
		if s.style == "" {
			attrs["default-alt"] = strings.NewReplacer("_", " ", "-", " ").Replace(basenameNoExt(target))
		}
		attrs["alt"] = cmp.Or(s.style, attrs["default-alt"])
	}
	if width, ok := attrs["scaledwidth"]; ok {
		switch {
		case width == "":
			delete(attrs, "scaledwidth")
		case width[len(width)-1] >= '0' && width[len(width)-1] <= '9':
			attrs["scaledwidth"] = width + "%"
		}
	}
	return block
}
