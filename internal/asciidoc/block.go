package asciidoc

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// blockOpts はブロックを読み取る場面ごとの違いです。
type blockOpts struct {
	// metadataParsed は、ブロックの前にある属性リストやタイトルを読み終えていることを示します。
	metadataParsed bool
	// textOnly が true のとき、リスト項目のテキストだけを探します (ブロックの構文を解釈しない)。
	textOnly bool
	// listType は、読み取ったブロックを加えるリストの種類です (リスト項目の中でなければ空)。
	listType string
}

var (
	admonitionStyles = set("NOTE", "TIP", "IMPORTANT", "WARNING", "CAUTION")
	paragraphStyles  = set("abstract", "partintro", "comment", "example", "literal", "listing", "normal", "open", "pass", "quote", "sidebar", "source", "verse")
	verbatimStyles   = set("literal", "listing", "source", "verse")
)

// rekey は位置属性を名前付き属性に割り当てます。
func rekey(attrs map[string]string, names ...string) {
	for i, name := range names {
		if v, ok := attrs[strconv.Itoa(i+1)]; ok && name != "" {
			attrs[name] = v
		}
	}
}

func newLeaf(parent *Block, context, contentModel string, lines []string) *Block {
	b := NewBlock(parent, context)
	b.ContentModel = contentModel
	b.Lines = lines
	return b
}

// parseBlocks はリーダーが尽きるまでブロックを解析して parent に追加します。
func (p *parser) parseBlocks(reader *Reader, parent *Block) {
	for {
		if block := p.nextBlock(reader, parent, newMeta(), blockOpts{}); block != nil {
			parent.Blocks = append(parent.Blocks, block)
		}
		if !reader.hasMore() {
			return
		}
	}
}

// blockStart は解析中のブロックの始まりを表します。
type blockStart struct {
	reader *Reader
	parent *Block
	meta   *meta
	attrs  map[string]string
	opts   blockOpts
	// at は最初の行の位置、line はその内容です。
	at    location
	line  string
	style string
	// adjacent は、直前に空行がないことを示します。
	adjacent bool

	// context は、行に続く内容を読み取って作るブロックの種類です。
	context string
	// cloaked は、スタイルで種類を変える前の種類です。
	cloaked string
	// terminator は区切りブロックの終わりの行です (段落なら空)。
	terminator string
}

// nextBlock は次のブロックを解析します。ブロックがなければ nil を返します。
func (p *parser) nextBlock(reader *Reader, parent *Block, blockMeta *meta, opts blockOpts) *Block {
	skipped, more := reader.skipBlankLines()
	if !more {
		return nil
	}
	if skipped > 0 {
		// 空行があれば、リスト項目に連結されたブロックとみなす
		opts.textOnly = false
	}
	if !opts.metadataParsed {
		for p.parseBlockMetadataLine(reader, blockMeta, opts.textOnly) {
			reader.shift()
			if reader.atEnd() {
				return nil
			}
		}
	}
	s := &blockStart{reader: reader, parent: parent, meta: blockMeta, attrs: blockMeta.attrs, opts: opts, adjacent: skipped == 0}
	s.at = reader.here()
	s.line, _ = reader.read()
	s.style = s.attrs["1"]

	var block *Block
	if delimited, terminator, ok := matchDelimitedBlock(s.line); ok {
		p.resolveDelimitedStyle(s, delimited, terminator)
	} else if block, ok = p.parseUndelimited(s); !ok {
		return nil
	}
	if block == nil {
		if block = p.parseStyledBlock(s); block == nil {
			return nil
		}
	}
	p.finishBlock(s, block)
	return block
}

// parseUndelimited は区切りブロック以外 (マクロ、リスト、段落など) を解析します。続きを parseStyledBlock に
// 委ねるときは block が nil になり、s.context が設定されます。行を捨てるときは ok が false になります。
func (p *parser) parseUndelimited(s *blockStart) (block *Block, ok bool) {
	reader, line := s.reader, s.line
	// styled は、行を戻して指定されたスタイルのブロックとして解析する
	styled := func(context string) (*Block, bool) {
		s.context, s.cloaked = context, "paragraph"
		reader.unshift(line)
		return nil, true
	}
	if verbatimStyles[s.style] {
		return styled(s.style)
	}
	indented := strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")
	if !s.opts.textOnly {
		if context := layoutBreak(line); context != "" {
			return newLeaf(s.parent, context, "empty", nil), true
		}
		if !indented && strings.HasSuffix(line, "]") && strings.Contains(line, "::") {
			if block, matched := p.parseBlockMacro(s); matched {
				return block, block != nil
			}
		}
	}

	if block := p.parseAnyList(s); block != nil {
		return block, true
	}
	switch style := s.style; {
	case style == "float" || style == "discrete":
		next, _ := reader.peek()
		if _, isTitle := sectionTitleLevel(line, next); isTitle {
			reader.unshift(line)
			return p.parseFloatingTitle(s), true
		}
		p.doc.Debug(s.at.at("unknown style for paragraph: %s", style))
		s.style = ""
	case style == "" || style == "normal":
	case paragraphStyles[style]:
		return styled(style)
	case admonitionStyles[style]:
		return styled("admonition")
	default:
		p.doc.Debug(s.at.at("unknown style for paragraph: %s", style))
		s.style = ""
	}

	reader.unshift(line)
	return p.parseParagraph(s, indented), true
}

// parseAnyList は、行がリストの項目で始まっていればリストを解析します。
func (p *parser) parseAnyList(s *blockStart) (block *Block) {
	reader, line := s.reader, s.line
	if callout := calloutListRx.Match(line); callout != nil {
		reader.unshift(line)
		block = p.parseCalloutList(reader, callout, s.parent)
		s.attrs["style"] = "arabic"
		return block
	}
	if unorderedListRx.Test(line) {
		reader.unshift(line)
		if s.style == "" && s.parent.Context == "section" && s.parent.Sectname == "bibliography" {
			s.style = "bibliography"
			s.attrs["style"] = s.style
		}
		return p.parseList(reader, "ulist", s.parent, s.style)
	}
	if orderedListRx.Test(line) {
		reader.unshift(line)
		block = p.parseList(reader, "olist", s.parent, s.style)
		if block.Style != "" {
			s.attrs["style"] = block.Style
		}
		return block
	}
	if strings.Contains(line, "::") || strings.Contains(line, ";;") {
		if term := descriptionListRx.Match(line); term != nil {
			reader.unshift(line)
			return p.parseDescriptionList(reader, term, s.parent)
		}
	}
	return nil
}

// layoutBreak は、行が水平線か改ページならその種類を返します。
func layoutBreak(line string) string {
	trimmed := strings.TrimLeft(line, " ")
	if len(trimmed) < 3 {
		return ""
	}
	switch trimmed[0] {
	case '-', '*', '_':
		if markdownThematicBreakRx.Test(line) {
			return "thematic_break"
		}
	case '\'':
		if uniform(line, '\'') {
			return "thematic_break"
		}
	case '<':
		if uniform(line, '<') {
			return "page_break"
		}
	}
	return ""
}

var markdownThematicBreakRx = rx(`^ {0,3}([-*_])( *)\1\2\1$`)

// assignTitle は属性で指定されたタイトルとキャプションをブロックに移します。
func (p *parser) assignTitle(block *Block, attrs map[string]string) {
	title := attrs["title"]
	if title == "" {
		return
	}
	block.SetTitle(title)
	delete(attrs, "title")
	if captionAttributeNames[block.captionContext()] != "" {
		caption, ok := attrs["caption"]
		delete(attrs, "caption")
		block.assignCaption(caption, ok)
	}
}

// finishBlock は属性をブロックに移し、参照先として登録します。
func (p *parser) finishBlock(s *blockStart, block *Block) {
	attrs := s.attrs
	block.at = s.at
	entries := s.meta.entries
	s.meta.entries = nil
	if block.Context == "image" || block.Context == "table" {
		p.assignTitle(block, attrs)
		if len(entries) > 0 {
			// 本家と同じく、直前に属性定義があればキャプションの番号は記録に残らない
			block.AttrEntries = entries
		}
	} else {
		block.AttrEntries = entries
		p.assignTitle(block, attrs)
	}
	block.Style = attrs["style"]
	block.ID = cmp.Or(block.ID, attrs["id"])
	if block.ID != "" {
		if strings.Contains(block.RawTitle, "{") {
			// 属性の値が変わる前にタイトルを変換しておく
			block.Title()
		}
		if !p.doc.Register(block.ID, &Ref{Block: block}) {
			p.doc.Warn(s.at.at("id assigned to block already in use: %s", block.ID))
		}
	}
	p.updateAttributes(block, attrs)
	p.commitSubs(block)
	if slices.Contains(block.Subs, "callouts") && !p.catalogCallouts(block.Source()) {
		block.Subs = removeSub(block.Subs, "callouts")
	}
}

// updateAttributes はメタデータの属性をブロックに反映します。
func (p *parser) updateAttributes(b *Block, attrs map[string]string) {
	for k, v := range attrs {
		b.Attrs[k] = v
		if option, ok := strings.CutSuffix(k, "-option"); ok {
			b.Options[option] = true
		}
	}
}

func removeSub(subs []string, name string) []string {
	out := make([]string, 0, len(subs))
	for _, s := range subs {
		if s != name {
			out = append(out, s)
		}
	}
	return out
}

// commitSubs はブロックの内容に適用する置換を決めます。
func (p *parser) commitSubs(b *Block) {
	var defaults []string
	switch {
	case b.ContentModel == "simple" || b.Context == "verse":
		defaults = NormalSubs
	case b.ContentModel == "verbatim":
		defaults = VerbatimSubs
	case b.Context == "stem":
		defaults = BasicSubs
	case b.ContentModel == "raw":
		defaults = NoSubs
	default:
		return
	}
	if custom, ok := b.Attrs["subs"]; ok {
		b.Subs = append([]string{}, p.doc.resolveSubs(custom, false, defaults, b.Context)...)
	} else {
		b.Subs = append([]string{}, defaults...)
	}
	if b.Context == "listing" && b.Style == "source" && p.doc.SyntaxHighlighter() != "" {
		if i := slices.Index(b.Subs, "specialcharacters"); i >= 0 {
			b.Subs[i] = "highlight"
		}
	}
}
