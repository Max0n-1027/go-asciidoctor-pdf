package asciidoc

import (
	"maps"
	"slices"
	"time"
)

// Version は互換対象としている Asciidoctor のバージョンです ({asciidoctor-version} 属性に入ります)。
const Version = "2.0.23"

// セーフモード
const (
	SafeUnsafe = 0
	SafeSafe   = 1
	SafeServer = 10
	SafeSecure = 20
)

// Author は著者情報です。
type Author struct {
	Name, FirstName, MiddleName, LastName, Initials, Email string
}

// Footnote は脚注です。
type Footnote struct {
	Index int
	ID    string
	Text  string
	Label string
}

// AttrEntry は本文中の属性定義 (再生用) です。
type AttrEntry struct {
	Name   string
	Value  string
	Negate bool
}

// Logger は警告などのメッセージの出力先です。
type Logger interface {
	Log(severity, msg string)
}

// Document は AsciiDoc 文書全体です。
type Document struct {
	*Block
	Attributes map[string]string
	Authors    []Author
	Refs       map[string]*Ref
	Footnotes  []*Footnote
	Inline     InlineConverter
	Logger     Logger
	BaseDir    string
	Safe       int
	// ParentDoc は入れ子文書 (AsciiDoc 形式の表セル) の親文書です。
	ParentDoc *Document
	// header は文書のタイトルを持つレベル 0 のセクションです。
	header *Block
	// Compat は compat-mode かどうか
	Compat bool

	// refIDs は参照先の ID を登録順に並べたもの、reftexts は参照テキストから ID を引く表です。
	refIDs   []string
	counters map[string]string
	reftexts map[string]string
	doctype  string
	// highlighter は、ヘッダーの終わりでの source-highlighter 属性の値です。
	highlighter string
	// parsed は解析が終わったことを示します。
	parsed bool

	locked map[string]bool
	// modified は文書内で設定または解除された属性です。
	modified         map[string]bool
	headerAttributes map[string]string
	callouts         *callouts
	// includes は取り込んだ AsciiDoc ファイル (拡張子なしのパス) です。全体を取り込んだものだけ true になります。
	includes  map[string]bool
	nextIDs   map[string]int
	sourcemap bool
	// specified は API や CLI で指定された属性です。
	specified map[string]bool
	// maxAttrValueSize は属性の値の長さの上限 (バイト数) です。
	maxAttrValueSize *int
}

// Options はパース時のオプションです。
type Options struct {
	// Attributes は API / CLI から渡された属性 ("name" → 値。"name!" で未定義化、値末尾 "@" でソフト設定)
	Attributes map[string]string
	BaseDir    string
	Safe       int
	Doctype    string
	Backend    string
	// InputFile は入力ファイル、OutputFile は出力ファイルのパスです (標準入出力なら空)
	InputFile, OutputFile string
	// Embedded は、文書のタイトルを (showtitle を指定しないかぎり) 省くことを示します
	Embedded  bool
	Logger    Logger
	Inline    InlineConverter
	Sourcemap bool
	// Now は現在時刻 (テスト用に差し替え可能)
	Now time.Time
}

type nopLogger struct{}

func (nopLogger) Log(string, string) {}

func newDocument(opts Options) *Document {
	doc := &Document{
		Attributes: map[string]string{},
		Refs:       map[string]*Ref{},
		Inline:     opts.Inline,
		Logger:     opts.Logger,
		Safe:       opts.Safe,
		locked:     map[string]bool{},
		modified:   map[string]bool{},
		specified:  map[string]bool{},
		callouts:   newCallouts(),
		includes:   map[string]bool{},
		nextIDs:    map[string]int{},
		sourcemap:  opts.Sourcemap,
	}
	if doc.Logger == nil {
		doc.Logger = nopLogger{}
	}
	doc.Block = NewBlock(nil, "document")
	doc.Block.Doc = doc
	doc.ContentModel = "compound"
	return doc
}

// RegisterFootnote は脚注を登録します。
func (d *Document) RegisterFootnote(fn *Footnote) {
	if d.ParentDoc != nil {
		d.ParentDoc.RegisterFootnote(fn)
		return
	}
	d.Footnotes = append(d.Footnotes, fn)
}

// AllFootnotes は文書の脚注を返します。
func (d *Document) AllFootnotes() []*Footnote {
	if d.ParentDoc != nil {
		return d.ParentDoc.AllFootnotes()
	}
	return d.Footnotes
}

// Warn は警告を出力します。
func (d *Document) Warn(msg string) { d.Logger.Log("WARN", msg) }

// Error はエラーを出力します。
func (d *Document) Error(msg string) { d.Logger.Log("ERROR", msg) }

// Debug は開発者向けのメッセージを出力します。
func (d *Document) Debug(msg string) { d.Logger.Log("DEBUG", msg) }

// Info は情報メッセージを出力します。
func (d *Document) Info(msg string) { d.Logger.Log("INFO", msg) }

// Title は文書のタイトル (置換適用済み) を返します。title 属性、ヘッダー、最初のセクションの順に探します。
func (d *Document) Title() string {
	title, _ := d.findTitle()
	return title
}

func (d *Document) findTitle() (title string, ok bool) {
	if title, ok = d.Attributes["title"]; ok {
		return title, true
	}
	if d.header != nil {
		return d.header.Title(), true
	}
	if secs := d.Sections(); len(secs) > 0 {
		return secs[0].Title(), true
	}
	return "", false
}

// HasHeader は文書ヘッダー (タイトル) があるかどうかを返します。
func (d *Document) HasHeader() bool { return d.header != nil }

func (d *Document) setHeaderTitle(raw string) {
	if d.header == nil {
		d.header = NewBlock(d.Block, "section")
	}
	d.header.SetTitle(raw)
}

// SaveHeaderAttributes はヘッダー解析直後の属性を保存します。
func (d *Document) saveHeaderAttributes() {
	d.headerAttributes = maps.Clone(d.Attributes)
}

// RestoreAttributes は属性をヘッダー解析直後の状態に戻します (変換開始前に呼びます)。
func (d *Document) RestoreAttributes() {
	if d.headerAttributes == nil {
		return
	}
	if d.ParentDoc == nil {
		d.callouts.rewind()
	}
	d.Attributes = maps.Clone(d.headerAttributes)
	d.Compat = d.HasAttr("compat-mode")
}

// SaveState は文書の属性や脚注の状態を記録し、記録した時点の状態に戻す関数を返します (下書きの前後で使います)。
func (d *Document) SaveState() (restore func()) {
	root := d
	for root.ParentDoc != nil {
		root = root.ParentDoc
	}
	attributes, compat, footnotes := maps.Clone(d.Attributes), d.Compat, slices.Clone(root.Footnotes)
	rootAttributes := maps.Clone(root.Attributes)
	callouts := *d.callouts
	return func() {
		root.Attributes, root.Footnotes = rootAttributes, footnotes
		d.Attributes, d.Compat = attributes, compat
		*d.callouts = callouts
	}
}

// Playback はブロックに記録された属性定義を再生します。
func (d *Document) Playback(b *Block) {
	for _, e := range b.AttrEntries {
		if e.Negate {
			delete(d.Attributes, e.Name)
			if e.Name == "compat-mode" {
				d.Compat = false
			}
		} else {
			d.Attributes[e.Name] = e.Value
			if e.Name == "compat-mode" {
				d.Compat = true
			}
		}
	}
}
