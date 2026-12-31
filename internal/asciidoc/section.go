package asciidoc

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// nextSection は、文書の冒頭か 1 つのセクションを、入れ子のセクションも含めて読み取ります。
// 末尾に残ったブロックのメタデータは、次のセクションに付けられるように返します。
func (p *parser) nextSection(reader *Reader, parent *Block, blockMeta *meta) (*Block, *meta) {
	book := p.doc.Doctype() == "book"
	section, intro := parent, (*Block)(nil)
	opening := p.atOpening(reader, parent, blockMeta)
	if opening {
		if p.doc.HasHeader() || book && blockMeta.style() != "abstract" {
			intro = p.openPreamble(book)
		}
	} else {
		section = p.initializeSection(reader, parent, blockMeta)
		// タイトルだけは、次のブロックに引き継ぐ
		title, ok := blockMeta.attrs["title"]
		if blockMeta = newMeta(); ok {
			blockMeta.attrs["title"] = title
		}
	}
	part := !opening && book && section.Level == 0
	reader.skipBlankLines()
	for reader.hasMore() {
		p.parseBlockMetadataLines(reader, blockMeta, false)
		if level, ok := p.isNextLineSection(reader, blockMeta); ok {
			level = p.doc.offsetLevel(level)
			if level <= section.Level && !(level == 0 && section == p.doc.Block) {
				break
			}
			p.checkSectionLevel(reader, section, level)
			var child *Block
			child, blockMeta = p.nextSection(reader, section, blockMeta)
			section.assignNumeral(child)
			section.Blocks = append(section.Blocks, child)
		} else {
			target := section
			if intro != nil {
				target = intro
			}
			at := reader.here()
			if block := p.nextBlock(reader, target, blockMeta, blockOpts{metadataParsed: true}); block != nil {
				if part {
					if wrapper := p.partIntro(section, intro, block, at); wrapper != nil {
						intro, target = wrapper, wrapper
					}
				}
				target.Blocks = append(target.Blocks, block)
				blockMeta.clear()
			}
		}
		if reader.atEnd() {
			break
		}
	}
	if opening {
		p.closePreamble(intro, book)
		return nil, blockMeta
	}
	if part && (len(section.Blocks) == 0 || section.Blocks[len(section.Blocks)-1].Context != "section") {
		p.doc.Error(reader.here().at("invalid part, must have at least one section (e.g., chapter, appendix, etc.)"))
	}
	return section, blockMeta
}

// atOpening は、文書のヘッダーの直後か、最初のセクションより前の内容を読み取るところかどうかを返します。
func (p *parser) atOpening(reader *Reader, parent *Block, blockMeta *meta) bool {
	_, invalidHeader := blockMeta.attrs["invalid-header"]
	delete(blockMeta.attrs, "invalid-header")
	if parent.Context != "document" || len(parent.Blocks) > 0 {
		return false
	}
	if p.doc.HasHeader() || invalidHeader {
		return true
	}
	_, isSection := p.isNextLineSection(reader, blockMeta)
	return !isSection
}

// openPreamble は、最初のセクションより前の内容を入れるブロックを作ります。
func (p *parser) openPreamble(book bool) *Block {
	preamble := NewBlock(p.doc.Block, "preamble")
	preamble.ContentModel = "compound"
	if title, ok := p.doc.Attributes["preface-title"]; ok && book {
		preamble.SetTitle(title)
	}
	p.doc.Blocks = append(p.doc.Blocks, preamble)
	return preamble
}

// closePreamble は、内容のない preamble を取り除きます。
// 書籍以外の文書にセクションがなければ、preamble の内容を文書の直下に移します。
func (p *parser) closePreamble(preamble *Block, book bool) {
	doc := p.doc
	if preamble == nil || len(preamble.Blocks) > 0 && (book || len(doc.Blocks) > 1) {
		return
	}
	for _, child := range preamble.Blocks {
		child.Parent = doc.Block
	}
	doc.Blocks = slices.Concat(preamble.Blocks, doc.Blocks[1:])
}

// checkSectionLevel は、セクションの中に置けないレベルのセクションが続いていれば報告します。
func (p *parser) checkSectionLevel(reader *Reader, section *Block, level int) {
	doc := p.doc
	book := doc.Doctype() == "book"
	atRoot := section == doc.Block
	expected := fmt.Sprintf("level %d", section.Level+1)
	if atRoot && book {
		expected = "levels 0 or 1"
	}
	switch {
	case level <= section.Level:
		if !book {
			doc.Error(reader.here().at("level 0 sections can only be used when doctype is book"))
		}
	case !atRoot && section.Level == 1 && section.Special && !slices.Contains([]string{"appendix", "preface", "abstract"}, section.Sectname):
		doc.Error(reader.here().at("%s sections do not support nested sections", section.Sectname))
	case level != section.Level+1 && !(atRoot && doc.HasAttr("fragment")):
		doc.Warn(reader.here().at("section title out of sequence: expected %s, got level %d", expected, level))
	}
}

// offsetLevel は、見出しのレベルに leveloffset の値を加えます。
func (d *Document) offsetLevel(level int) int {
	return max(level+Int(d.Attributes["leveloffset"]), 0)
}

// partIntro は部 (part) の直下にあるブロックを partintro の open ブロックにまとめます。
// 新しいブロックの入れ物を作ったときはそれを返します。
func (p *parser) partIntro(section, intro, block *Block, at location) *Block {
	wrap := func() *Block {
		open := NewBlock(section, "open")
		open.ContentModel, open.Style = "compound", "partintro"
		block.Parent = open
		return open
	}
	switch len(section.Blocks) {
	case 0:
		switch {
		case block.Style == "partintro" && block.ContentModel == "simple":
			// [partintro] を付けた段落は、段落 1 つを含む open ブロックにする
			child := NewBlock(block, "paragraph")
			child.ContentModel, child.Lines, child.Subs = "simple", block.Lines, block.Subs
			block.ContentModel, block.Lines, block.Subs = "compound", nil, nil
			block.Blocks = append(block.Blocks, child)
		case block.Style == "partintro":
		case block.Context == "open" && (block.Style == "open" || block.Style == ""):
			block.Style = "partintro"
		default:
			intro = wrap()
			section.Blocks = append(section.Blocks, intro)
			return intro
		}
	case 1:
		first := section.Blocks[0]
		if first.ContentModel == "compound" {
			if intro == nil {
				p.doc.Error(at.at("illegal block content outside of partintro block"))
			}
			return nil
		}
		intro = wrap()
		if first.Style == "partintro" {
			first.Context, first.Style = "paragraph", ""
		}
		first.Parent = intro
		intro.Blocks = append(intro.Blocks, first)
		section.Blocks[0] = intro
		return intro
	}
	return nil
}

// initializeSection は見出しを読み取り、セクションを作ります。
func (p *parser) initializeSection(reader *Reader, parent *Block, blockMeta *meta) *Block {
	doc, attrs, at := p.doc, blockMeta.attrs, reader.here()
	id, reftext, title, level, _ := p.parseSectionTitle(reader, attrs["id"])
	if reftext != "" {
		attrs["reftext"] = reftext
	}
	section := NewBlock(parent, "section")
	section.Level = level
	section.ContentModel = "compound"
	section.ID = id
	section.RawTitle = title
	section.at = at
	section.setSectname(attrs["1"], doc.Doctype())
	section.setNumbering()
	generated := section.ID == "" && doc.HasAttr("sectids")
	if generated {
		section.ID = GenerateSectionID(section.Title(), doc)
	}
	if section.ID != "" {
		if !generated && strings.Contains(title, "{") {
			// 今の属性の値でタイトルを確定させる
			section.Title()
		}
		if !doc.Register(section.ID, &Ref{Block: section}) {
			doc.Warn(at.at("id assigned to section already in use: %s", section.ID))
		}
	}
	p.updateAttributes(section, attrs)
	section.AttrEntries = blockMeta.entries
	reader.skipBlankLines()
	return section
}

// setSectname は、スタイルと文書の種類からセクションの種類を決めます。
func (b *Block) setSectname(style, doctype string) {
	book := doctype == "book"
	b.Sectname = "section"
	switch {
	case book && style == "abstract":
		b.Sectname, b.Level = "chapter", 1
	case strings.HasPrefix(style, "sect") && sectionLevelStyleRx.Test(style):
	case style != "":
		b.Sectname, b.Special, b.Level = style, true, max(b.Level, 1)
	case book && b.Level == 0:
		b.Sectname = "part"
	case book && b.Level == 1:
		b.Sectname = "chapter"
	case doctype == "manpage" && strings.EqualFold(b.RawTitle, "synopsis"):
		b.Sectname, b.Special = "synopsis", true
	}
}

// setNumbering は、セクションに番号を付けるかどうかを決めます。
func (b *Block) setNumbering() {
	book := b.Doc.Doctype() == "book"
	sectnums, enabled := b.Doc.Attributes["sectnums"]
	nested := b.Parent.Context == "section" && b.Parent.Special
	switch {
	case b.Special && b.Sectname == "appendix":
		b.Numbered = true
	case b.Special:
		b.Numbered = sectnums == "all"
		b.NumberedChapter = b.Numbered && book && b.Level == 1
	case enabled && b.Level > 0:
		b.Numbered = !nested || b.Parent.Numbered
	case book && b.Level == 0:
		b.Numbered = b.Doc.HasAttr("partnums")
	}
	b.Special = b.Special || nested
}

// setextSectionLevels は、下線の文字が表す見出しのレベルです。
var setextSectionLevels = map[byte]int{'=': 0, '-': 1, '~': 2, '^': 3, '+': 4}

// uniform は、s が ch だけでできているかどうかを返します。
func uniform(s string, ch byte) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] != ch {
			return false
		}
	}
	return true
}

// atxSectionLevel は、「=」か「#」で始まる見出しのレベルを返します。
func atxSectionLevel(line string) (int, bool) {
	if line == "" || (line[0] != '=' && line[0] != '#') {
		return 0, false
	}
	if m := atxSectionTitleRx.Match(line); m != nil {
		return len(m.S(1)) - 1, true
	}
	return 0, false
}

// setextSectionLevel は、下線で書かれた見出しのレベルを返します。
func setextSectionLevel(line1, line2 string) (int, bool) {
	if line2 == "" {
		return 0, false
	}
	level, ok := setextSectionLevels[line2[0]]
	if !ok || !uniform(line2, line2[0]) || !setextSectionTitleRx.Test(line1) {
		return 0, false
	}
	diff := len([]rune(line1)) - len(line2)
	if diff < -1 || diff > 1 {
		return 0, false
	}
	return level, true
}

// isNextLineSection は、次の行が見出しならそのレベルを返します。
func (p *parser) isNextLineSection(reader *Reader, blockMeta *meta) (int, bool) {
	style := blockMeta.style()
	if style == "discrete" || style == "float" {
		return 0, false
	}
	line1, ok := reader.peek()
	if !ok || line1 == "" {
		return 0, false
	}
	if style == "comment" {
		// コメントの 2 行目は前処理しない
		return sectionTitleLevel(line1, reader.rawSecondLine())
	}
	reader.shift()
	line2, _ := reader.peek()
	reader.unshift(line1)
	return sectionTitleLevel(line1, line2)
}

// sectionTitleLevel は、1 行または 2 行で書かれた見出しならそのレベルを返します。
func sectionTitleLevel(line1, line2 string) (level int, ok bool) {
	if level, ok = atxSectionLevel(line1); ok {
		return level, true
	}
	return setextSectionLevel(line1, line2)
}

// parseSectionTitle は見出しを読み取ります。atx は「=」か「#」で始まる書き方かどうかです。
func (p *parser) parseSectionTitle(reader *Reader, sectID string) (id, reftext, title string, level int, atx bool) {
	id = sectID
	line, _ := reader.read()
	if m := atxSectionTitleRx.Match(line); m != nil && (line[0] == '=' || line[0] == '#') {
		level, title, atx = len(m.S(1))-1, m.S(2), true
	} else {
		underline, _ := reader.read()
		level, _ = setextSectionLevel(line, underline)
		title = line
	}
	if id == "" && strings.HasSuffix(title, "]]") {
		if m := inlineSectionAnchorRx.Match(title); m != nil && !m.Has(1) {
			title = strings.TrimSuffix(title, m.All())
			id, reftext = m.S(2), m.S(3)
		}
	}
	return id, reftext, title, p.doc.offsetLevel(level), atx
}

// GenerateSectionID はタイトルからセクションの ID を作ります。同じ ID があれば、末尾に番号を付けます。
func GenerateSectionID(title string, doc *Document) string {
	prefix, separator, replaced := "_", "_", " _.-"
	if v, ok := doc.Attributes["idprefix"]; ok {
		prefix = v
	}
	if v, ok := doc.Attributes["idseparator"]; ok {
		if separator = firstChar(v); separator == "-" || separator == "." {
			replaced = " .-"
		} else {
			replaced = " " + separator + ".-"
		}
	}
	id := prefix + invalidSectionIDCharsRx.Gsub(Downcase(title), func(*M) string { return "" })
	if separator == "" {
		id = strings.ReplaceAll(id, " ", "")
	} else {
		id = strings.TrimSuffix(squeezeReplace(id, replaced, separator), separator)
		if prefix == "" {
			id = strings.TrimPrefix(id, separator)
		}
	}
	unique := id
	for i := 2; doc.Ref(unique) != nil; i++ {
		unique = id + separator + strconv.Itoa(i)
	}
	return unique
}

// squeezeReplace は、chars に含まれる文字の並びをそれぞれ 1 つの to に置き換えます (Ruby の String#tr_s)。
func squeezeReplace(s, chars, to string) string {
	var b strings.Builder
	replacing := false
	for _, r := range s {
		if !strings.ContainsRune(chars, r) {
			b.WriteRune(r)
			replacing = false
		} else if !replacing {
			b.WriteString(to)
			replacing = true
		}
	}
	return b.String()
}
