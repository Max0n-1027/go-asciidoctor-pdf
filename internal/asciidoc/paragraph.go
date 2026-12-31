package asciidoc

import (
	"slices"
	"strings"
)

func isBlockAttributeLine(line string) bool {
	return strings.HasPrefix(line, "[") && blockAttributeLineRx.Test(line)
}

func startOfBlock(line string) bool {
	return isBlockAttributeLine(line) || isDelimitedBlock(line)
}

func startOfBlockOrList(line string) bool {
	return startOfBlock(line) || anyListRx.Test(line)
}

func readParagraphLines(reader *Reader, breakAtList, skipLineComments, skipProcessing bool) []string {
	breakIf := startOfBlock
	if breakAtList {
		breakIf = startOfBlockOrList
	}
	return reader.readLinesUntil(readOpts{
		breakOnBlankLines: true, breakOnListContinuation: true, preserveLastLine: true, breakIf: breakIf,
		skipLineComments: skipLineComments, skipProcessing: skipProcessing,
	})
}

// parseParagraph は段落とリテラル段落、段落の書き方で表す注記と引用を解析します。
func (p *parser) parseParagraph(s *blockStart, indented bool) *Block {
	parent := s.parent
	breakAtList := s.adjacent && s.opts.listType != ""
	if indented && s.style == "" {
		lines := adjustIndentation(readParagraphLines(s.reader, breakAtList, s.opts.textOnly, false), 0, 0)
		if s.opts.textOnly || s.adjacent && s.opts.listType == "dlist" {
			// リスト項目のテキストに取り込まれる
			return newLeaf(parent, "paragraph", "simple", lines)
		}
		return newLeaf(parent, "literal", "verbatim", lines)
	}
	lines := readParagraphLines(s.reader, breakAtList, true, false)
	if len(lines) == 0 {
		// ブロックの始まりに見えるが、どのブロックでもない行
		line, _ := s.reader.read()
		lines = []string{line}
	}
	if indented {
		lines = adjustIndentation(lines, 0, 0)
	}
	var block *Block
	if !s.opts.textOnly {
		if block = p.parseAdmonitionParagraph(s, lines); block == nil {
			block, lines = p.parseQuoteParagraph(s, lines)
		}
	}
	if block == nil {
		block = newLeaf(parent, "paragraph", "simple", lines)
	}
	p.catalogInlineAnchors(strings.Join(lines, "\n"), block, s.at)
	return block
}

// parseAdmonitionParagraph は「NOTE: 」のように始まる段落を注記として解析します。
func (p *parser) parseAdmonitionParagraph(s *blockStart, lines []string) *Block {
	m := admonitionParagraphRx.Match(s.line)
	if m == nil {
		return nil
	}
	lines[0] = m.Post()
	s.attrs["style"] = m.S(1)
	p.setAdmonitionName(s.attrs, m.S(1))
	return newLeaf(s.parent, "admonition", "simple", lines)
}

func (p *parser) setAdmonitionName(attrs map[string]string, style string) {
	name := strings.ToLower(style)
	attrs["name"] = name
	label, ok := attrs["caption"]
	delete(attrs, "caption")
	if !ok {
		label, ok = p.doc.Attributes[name+"-caption"]
	}
	if ok {
		attrs["textlabel"] = label
	}
}

// parseQuoteParagraph は Markdown 形式の引用と、引用符で囲んだ段落を引用として解析します。
// 引用でなければ block は nil です。body は出典の行を除いた内容です。
func (p *parser) parseQuoteParagraph(s *blockStart, lines []string) (block *Block, body []string) {
	last := len(lines) - 1
	markdown := strings.HasPrefix(s.line, "> ")
	if markdown {
		for i, line := range lines {
			if line == ">" {
				lines[i] = ""
			} else {
				lines[i] = strings.TrimPrefix(line, "> ")
			}
		}
	}
	credit, hasCredit := strings.CutPrefix(lines[last], "-- ")
	body = lines
	if hasCredit {
		for body = lines[:last]; len(body) > 0 && body[len(body)-1] == ""; {
			body = body[:len(body)-1]
		}
	}
	switch {
	case markdown:
		s.attrs["style"] = "quote"
		block = NewBlock(s.parent, "quote")
		block.ContentModel = "compound"
		p.parseBlocks(newBlockReader(p.doc, slices.Clone(body), location{dir: p.doc.BaseDir, line: 1}), block)
	case strings.HasPrefix(s.line, `"`) && hasCredit && last > 0 && strings.HasSuffix(lines[last-1], `"`):
		s.attrs["style"] = "quote"
		body[0] = body[0][1:]
		body[len(body)-1] = strings.TrimSuffix(body[len(body)-1], `"`)
		block = newLeaf(s.parent, "quote", "simple", body)
	default:
		return nil, lines
	}
	if !hasCredit {
		return block, body
	}
	if credit = p.doc.ApplySubs(credit, NormalSubs, block); credit != "" {
		attribution, citetitle, hasTitle := strings.Cut(credit, ", ")
		s.attrs["attribution"] = attribution
		if hasTitle {
			s.attrs["citetitle"] = citetitle
		}
	}
	return block, body
}

// parseFloatingTitle はセクションを作らない見出しを解析します。
func (p *parser) parseFloatingTitle(s *blockStart) *Block {
	id, reftext, title, level, _ := p.parseSectionTitle(s.reader, s.attrs["id"])
	if reftext != "" {
		s.attrs["reftext"] = reftext
	}
	block := newLeaf(s.parent, "floating_title", "empty", nil)
	block.SetTitle(title)
	delete(s.attrs, "title")
	block.ID, block.Level = id, level
	if id == "" && p.doc.HasAttr("sectids") {
		block.ID = GenerateSectionID(block.Title(), p.doc)
	}
	return block
}
