package asciidoc

// InlineConverter はインライン要素を出力形式 (擬似 HTML) に変換します。
type InlineConverter interface {
	ConvertInline(n *Inline) string
}

// Inline はインライン要素です。
type Inline struct {
	// Context は "quoted" "anchor" "footnote" "image" "break" "kbd" "button" "menu" "callout" "indexterm" のいずれか
	Context string
	// Type は種類 (例: quoted の "strong"、anchor の "xref"、image の "icon")
	Type string
	Text string
	// HasText は明示的なテキストが指定されたかどうか (xref 用)
	HasText bool
	Target  string
	ID      string
	Attrs   map[string]string
	// List は kbd のキー、menu のサブメニュー、indexterm の語句
	List   []string
	Parent *Block
	Doc    *Document
}

// Role は role 属性を返します。
func (n *Inline) Role() string { return n.Attrs["role"] }

// Attr は属性値を返します。
func (n *Inline) Attr(name string) string { return n.Attrs[name] }

// HasAttr は属性が存在するかを返します。
func (n *Inline) HasAttr(name string) bool {
	_, ok := n.Attrs[name]
	return ok
}
