package asciidoc

import (
	"maps"
	"strings"
)

// Block はブロックレベルの要素です。
type Block struct {
	Context string
	Style   string
	ID      string
	Attrs   map[string]string
	Options map[string]bool
	Level   int
	Parent  *Block
	Doc     *Document
	Blocks  []*Block
	Lines   []string
	Subs    []string
	// ContentModel は "compound" "simple" "verbatim" "raw" "empty"
	ContentModel string

	RawTitle string
	Caption  string
	Numeral  string

	// セクション用
	Sectname string
	Numbered bool
	// NumberedChapter は special セクションを章として番号付けする場合に true
	NumberedChapter bool
	Special         bool
	Index           int

	// MarkerStyle は、順序付きリストの Style を先頭の項目の記号 (a. や I) など) から決めたことを示す
	MarkerStyle bool

	// リスト項目用
	Marker  string
	RawText string
	// Terms は説明リスト項目の用語 (dlist の list_item)
	Terms []*Block
	// Desc は説明リスト項目の説明部分
	Desc *Block

	// 表用
	Table *Table

	// AttrEntries はこのブロックの直前に定義された属性 (変換時に再生する)
	AttrEntries []AttrEntry

	// 位置情報
	at location

	titleCache *string

	nextSectionIndex   int
	nextSectionOrdinal int
}

// NewBlock はブロックを生成します。
func NewBlock(parent *Block, context string) *Block {
	b := &Block{Context: context, Parent: parent, Attrs: map[string]string{}, Options: map[string]bool{}, nextSectionOrdinal: 1}
	if parent != nil {
		b.Doc = parent.Doc
		if context != "section" {
			b.Level = parent.Level
		}
	}
	return b
}

// Attr は属性値を返します。fallback が true なら文書属性も参照します。
func (b *Block) Attr(name string) string { return b.Attrs[name] }

// HasAttr は属性の有無を返します。
func (b *Block) HasAttr(name string) bool {
	_, ok := b.Attrs[name]
	return ok
}

// AttrOr は属性値を返し、未定義なら def を返します。
func (b *Block) AttrOr(name, def string) string {
	if v, ok := b.Attrs[name]; ok {
		return v
	}
	return def
}

// AttrOrDocAttr はブロック属性、文書属性 docName、def の順に、最初に見つかった値を返します。
func (b *Block) AttrOrDocAttr(name, docName, def string) string {
	if v, ok := b.Attrs[name]; ok {
		return v
	}
	if v, ok := b.Doc.Attributes[docName]; ok {
		return v
	}
	return def
}

// AttrInherit はブロック属性、なければ文書属性を返します。
func (b *Block) AttrInherit(name string) (string, bool) {
	if v, ok := b.Attrs[name]; ok {
		return v, true
	}
	v, ok := b.Doc.Attributes[name]
	return v, ok
}

// Copy はブロックの写しを返します。属性とオプションは元のブロックと共有しません。
func (b *Block) Copy() *Block {
	dup := *b
	dup.Attrs, dup.Options = maps.Clone(b.Attrs), maps.Clone(b.Options)
	return &dup
}

// Option はオプションが設定されているかを返します。
func (b *Block) Option(name string) bool { return b.Options[name] }

// Roles は role の一覧を返します。
func (b *Block) Roles() []string { return fields(b.Attrs["role"]) }

// HasRole は指定の role を持つかを返します。
func (b *Block) HasRole(name string) bool {
	for _, r := range b.Roles() {
		if r == name {
			return true
		}
	}
	return false
}

// HasTitle はタイトルの有無を返します。
func (b *Block) HasTitle() bool { return b.RawTitle != "" }

// Title は置換適用済みのタイトルを返します。
func (b *Block) Title() string {
	if b.titleCache != nil {
		return *b.titleCache
	}
	t := ""
	if b.RawTitle != "" {
		t = b.Doc.ApplySubs(b.RawTitle, TitleSubs, b)
	}
	b.titleCache = &t
	return t
}

// SetTitle はタイトルを設定します。
func (b *Block) SetTitle(raw string) {
	b.RawTitle = raw
	b.titleCache = nil
}

// SetConvertedTitle は置換適用済みの文字列をタイトルに設定します。
func (b *Block) SetConvertedTitle(title string) {
	b.RawTitle, b.titleCache = title, &title
}

// CaptionedTitle はキャプション付きのタイトルを返します。
func (b *Block) CaptionedTitle() string { return b.Caption + b.Title() }

// HasText はリスト項目にテキストがあるかどうかを返します。
func (b *Block) HasText() bool { return b.RawText != "" }

// Text はリスト項目のテキスト (置換適用済み) を返します。
func (b *Block) Text() string {
	if !b.HasText() {
		return ""
	}
	subs := b.Subs
	if subs == nil {
		subs = NormalSubs
	}
	return b.Doc.ApplySubs(b.RawText, subs, b)
}

// Source は生の内容を返します。
func (b *Block) Source() string { return strings.Join(b.Lines, "\n") }

// Content は置換適用済みの内容を返します (simple / verbatim / raw 用)。
func (b *Block) Content() string {
	content := b.Doc.ApplySubs(b.Source(), b.Subs, b)
	if b.ContentModel == "simple" || len(b.Lines) < 2 {
		return content
	}
	// 前後の空行を取り除く
	lines := strings.Split(content, "\n")
	for len(lines) > 0 && strings.TrimRight(lines[0], whitespace) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimRight(lines[len(lines)-1], whitespace) == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}

// IsNested はリストが別のリストの中にあるかを返します。
func (b *Block) IsNested() bool {
	return b.Parent != nil && b.Parent.Context == "list_item"
}

// Sections は直下のセクションを返します。
func (b *Block) Sections() []*Block {
	var out []*Block
	for _, c := range b.Blocks {
		if c.Context == "section" {
			out = append(out, c)
		}
	}
	return out
}

// HasSections は、解析時に直下のセクションがあったかどうかを返します。後で種類を変えたセクションも数えます。
func (b *Block) HasSections() bool { return b.nextSectionIndex > 0 }

// SourceLocation はブロックの元の位置を返します (sourcemap が無効なら空)。
func (b *Block) SourceLocation() string {
	if !b.Doc.sourcemap || b.at.line == 0 {
		return ""
	}
	return b.at.String()
}
