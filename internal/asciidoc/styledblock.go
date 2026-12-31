package asciidoc

import (
	"cmp"
	"strings"
)

// stemAliases は stem ブロックの記法の別名です。どれにも当たらなければ asciimath になります。
var stemAliases = map[string]string{"latexmath": "latexmath", "latex": "latexmath", "tex": "latexmath"}

// parseStyledBlock は区切りブロックと、スタイルを指定した段落の中身を読み取ります。
func (p *parser) parseStyledBlock(s *blockStart) *Block {
	attrs, docAttrs := s.attrs, p.doc.Attributes
	switch s.context {
	case "listing", "source":
		p.resolveSource(s)
		return p.buildBlock(s, "listing", "verbatim")
	case "fenced_code":
		p.resolveFencedCode(s)
		return p.buildBlock(s, "listing", "verbatim")
	case "table":
		return p.parseTableBlock(s)
	case "admonition":
		p.setAdmonitionName(attrs, s.style)
		return p.buildBlock(s, "admonition", "compound")
	case "open", "abstract", "partintro":
		return p.buildBlock(s, "open", "compound")
	case "literal":
		return p.buildBlock(s, "literal", "verbatim")
	case "example":
		if _, ok := attrs["collapsible-option"]; ok {
			attrs["caption"] = ""
		}
		return p.buildBlock(s, "example", "compound")
	case "quote":
		rekey(attrs, "", "attribution", "citetitle")
		return p.buildBlock(s, "quote", "compound")
	case "verse":
		rekey(attrs, "", "attribution", "citetitle")
		return p.buildBlock(s, "verse", "verbatim")
	case "stem", "latexmath", "asciimath":
		if s.context == "stem" {
			attrs["style"] = cmp.Or(stemAliases[cmp.Or(attrs["2"], docAttrs["stem"])], "asciimath")
		}
		return p.buildBlock(s, "stem", "raw")
	case "pass":
		return p.buildBlock(s, "pass", "raw")
	case "comment":
		p.readBlockLines(s, "comment", true)
		s.meta.clear()
		return nil
	}
	return p.buildBlock(s, "sidebar", "compound")
}

// resolveSource はソースコードの言語などの属性を補います。
func (p *parser) resolveSource(s *blockStart) {
	attrs, docAttrs := s.attrs, p.doc.Attributes
	if s.context == "listing" {
		language := ""
		if attrs["1"] == "" {
			language = cmp.Or(attrs["2"], docAttrs["source-language"])
		}
		if language == "" {
			return
		}
		attrs["style"], attrs["language"] = "source", language
		rekey(attrs, "", "", "linenums")
	} else {
		rekey(attrs, "", "language", "linenums")
		inheritAttr(attrs, "language", docAttrs, "source-language")
		if s.cloaked != "listing" {
			attrs["cloaked-context"] = s.cloaked
		}
	}
	p.setSourceDefaults(attrs)
}

func (p *parser) setSourceDefaults(attrs map[string]string) {
	docAttrs := p.doc.Attributes
	if _, ok := attrs["linenums"]; !ok {
		_, onBlock := attrs["linenums-option"]
		_, onDoc := docAttrs["source-linenums-option"]
		if onBlock || onDoc {
			attrs["linenums"] = ""
		}
	}
	inheritAttr(attrs, "indent", docAttrs, "source-indent")
}

// inheritAttr は、name がなければ defaults の defaultName の値を設定します。
func inheritAttr(attrs map[string]string, name string, defaults map[string]string, defaultName string) {
	if _, ok := attrs[name]; ok {
		return
	}
	if v, ok := defaults[defaultName]; ok {
		attrs[name] = v
	}
}

// resolveFencedCode は Markdown 形式のコードブロックの開始行から言語と行番号の指定を読み取ります。
func (p *parser) resolveFencedCode(s *blockStart) {
	attrs := s.attrs
	attrs["style"], attrs["cloaked-context"] = "source", s.cloaked
	language := s.line[3:]
	switch comma := strings.Index(language, ","); {
	case comma > 0:
		if comma < len(language)-1 {
			attrs["linenums"] = ""
		}
		language = strip(language[:comma])
	case comma == 0:
		if len(language) > 1 {
			attrs["linenums"] = ""
		}
	default:
		language = strings.TrimLeft(language, " \t")
	}
	if language != "" {
		attrs["language"] = language
	} else if v, ok := p.doc.Attributes["source-language"]; ok {
		attrs["language"] = v
	}
	p.setSourceDefaults(attrs)
}

func (p *parser) parseTableBlock(s *blockStart) *Block {
	reader := s.reader
	at := reader.here()
	lines := reader.readLinesUntil(readOpts{terminator: s.terminator, skipLineComments: true, context: "table"})
	if _, ok := s.attrs["format"]; !ok {
		switch s.terminator[0] {
		case ',':
			s.attrs["format"] = "csv"
		case ':':
			s.attrs["format"] = "dsv"
		}
	}
	return p.parseTable(newBlockReader(p.doc, lines, at), s.parent, s.attrs)
}

// readBlockLines は、終わりの行までか、段落の終わりまでの行を読み取ります。
func (p *parser) readBlockLines(s *blockStart, context string, skipProcessing bool) []string {
	if s.terminator != "" {
		return s.reader.readLinesUntil(readOpts{terminator: s.terminator, skipProcessing: skipProcessing, context: context})
	}
	return readParagraphLines(s.reader, false, true, skipProcessing)
}

// buildBlock は中身を読み取ってブロックを作ります。
func (p *parser) buildBlock(s *blockStart, context, contentModel string) *Block {
	if contentModel == "compound" {
		if s.terminator == "" {
			return newLeaf(s.parent, context, "simple", p.readBlockLines(s, context, false))
		}
		at := s.reader.here()
		inner := newBlockReader(p.doc, p.readBlockLines(s, context, false), at)
		block := newLeaf(s.parent, context, contentModel, nil)
		p.parseBlocks(inner, block)
		return block
	}
	var lines []string
	if contentModel == "verbatim" && s.terminator == "" {
		lines = s.reader.readLinesUntil(readOpts{breakOnBlankLines: true, breakOnListContinuation: true})
	} else {
		lines = p.readBlockLines(s, context, false)
	}
	if contentModel == "verbatim" {
		tabSize := p.doc.tabSize()
		if v, ok := s.attrs["tabsize"]; ok {
			tabSize = Int(v)
		}
		indent := -1
		if v, ok := s.attrs["indent"]; ok {
			indent = Int(v)
		}
		if indent >= 0 || tabSize > 0 {
			lines = adjustIndentation(lines, indent, tabSize)
		}
	}
	return newLeaf(s.parent, context, contentModel, lines)
}
