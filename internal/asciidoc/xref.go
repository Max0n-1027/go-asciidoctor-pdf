package asciidoc

import (
	"strings"
)

// Ref は相互参照の対象です。
type Ref struct {
	Block   *Block
	Inline  *Inline
	Reftext string
}

// Reftext は reftext 属性 (置換適用済み) を返します。
func (b *Block) Reftext() string {
	if v, ok := b.Attrs["reftext"]; ok && v != "" {
		return b.Doc.ApplySubs(v, ReftextSubs, b)
	}
	return ""
}

// Sectnum はセクション番号を返します (例: "1.2.")。
func (b *Block) Sectnum(delimiter string, appendStr *string) string {
	app := delimiter
	if appendStr != nil {
		app = *appendStr
	}
	if b.Level > 1 && b.Parent != nil && b.Parent.Context == "section" {
		return b.Parent.Sectnum(delimiter, &delimiter) + b.Numeral + app
	}
	return b.Numeral + app
}

// Xreftext は相互参照で使う表示テキストを返します。
func (b *Block) Xreftext(xrefstyle string) string {
	if v := b.Reftext(); v != "" {
		return v
	}
	doc := b.Doc
	switch {
	case b == doc.Block:
		if v := doc.Attributes["reftext"]; v != "" {
			return doc.ApplySubs(v, ReftextSubs, b)
		}
		return doc.Title()
	case xrefstyle == "":
		return b.Title()
	case b.Context == "section":
		return b.sectionXreftext(xrefstyle)
	case b.RawTitle != "" && b.Caption != "":
		return b.captionedXreftext(xrefstyle)
	}
	return b.Title()
}

// sectionXreftext は、セクションへの相互参照で xrefstyle に応じて表示するテキストを返します。
func (b *Block) sectionXreftext(xrefstyle string) string {
	chapterlike := b.Sectname == "chapter" || b.Sectname == "appendix"
	signifier, suffix, title := "", "", ""
	switch {
	case b.Numbered && xrefstyle == "full":
		if chapterlike {
			title = " " + b.emphasizedTitle()
		} else {
			title = " " + b.quotedTitle()
		}
		suffix = ","
	case b.Numbered && xrefstyle == "short":
	case chapterlike:
		return b.emphasizedTitle()
	default:
		return b.Title()
	}
	if v, ok := b.Doc.Attributes[b.Sectname+"-refsig"]; ok {
		signifier = v + " "
	}
	return signifier + b.Sectnum(".", &suffix) + title
}

// captionedXreftext は、番号などのキャプションが付くブロックへの相互参照で表示するテキストを返します。
func (b *Block) captionedXreftext(xrefstyle string) string {
	label := strings.TrimSuffix(b.Caption, ". ")
	if prefix, ok := b.Doc.Attributes[captionAttributeNames[b.Context]]; ok && b.Numeral != "" {
		label = prefix + " " + b.Numeral
	}
	switch xrefstyle {
	case "full":
		return label + ", " + b.quotedTitle()
	case "short":
		return label
	}
	return b.Title()
}

func (b *Block) quotedTitle() string {
	if b.Doc.Compat {
		return b.formatTitle("``%s''")
	}
	return b.formatTitle("\"`%s`\"")
}

func (b *Block) emphasizedTitle() string { return b.formatTitle("_%s_") }

// formatTitle は format の書式を適用し、%s の位置にタイトルを入れます。
func (b *Block) formatTitle(format string) string {
	formatted := (&subCtx{doc: b.Doc, node: b}).subQuotes(format)
	return strings.Replace(formatted, "%s", b.Title(), 1)
}

// Register は ID を参照カタログに登録します。既に登録済みなら false を返します。
func (d *Document) Register(id string, ref *Ref) bool {
	if d.ParentDoc != nil {
		return d.ParentDoc.Register(id, ref)
	}
	if _, exists := d.Refs[id]; exists {
		return false
	}
	d.Refs[id] = ref
	d.refIDs = append(d.refIDs, id)
	return true
}

// Ref は ID に対応する参照対象を返します。
func (d *Document) Ref(id string) *Ref {
	if d.ParentDoc != nil {
		return d.ParentDoc.Ref(id)
	}
	return d.Refs[id]
}

// ResolveRefID は参照テキスト (セクションのタイトルなど) に対応する ID を返します。なければ空文字列を返します。
func (d *Document) ResolveRefID(text string) string {
	if d.ParentDoc != nil {
		return d.ParentDoc.ResolveRefID(text)
	}
	if d.reftexts != nil {
		return d.reftexts[text]
	}
	// タイトルの変換中にここへ戻ってきても無限に繰り返さないよう、作成中の表を先に設定しておく
	reftexts := map[string]string{}
	d.reftexts = reftexts
	for _, id := range d.refIDs {
		reftext := d.Refs[id].reftext()
		if !d.parsed && reftext == text {
			reftexts[text] = id
			break
		}
		if _, ok := reftexts[reftext]; !ok {
			reftexts[reftext] = id
		}
	}
	if !d.parsed {
		// 解析中はまだ参照先が増えるため、表を残さない
		d.reftexts = nil
	}
	return reftexts[text]
}

// reftext は参照先を表すテキストを返します。
func (r *Ref) reftext() string {
	if r.Block == nil {
		return r.Reftext
	}
	if doc := r.Block.Doc; r.Block == doc.Block && r.Block.Reftext() == "" {
		return doc.Title()
	}
	return r.Block.Xreftext("")
}
