package pdf

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Document は 1 つの PDF 文書を表します。
type Document struct {
	Pages      []*Page
	Info       []InfoEntry
	Outline    []*OutlineItem
	PageLabels []PageLabel
	Compress   bool
	Version    string // 例: "1.4"
	PageMode   string // 例: "UseOutlines"
	// OpenAction: "FitH" / "Fit" / "FitV" (空なら出力しない)
	OpenAction        string
	DisplayDocTitle   bool
	Lang              string
	PageLayout        string
	NonFullScreenMode string

	fonts []*Font
	// images は登録した画像のデータ、placed は配置した画像 (添字がリソース名に対応する) です。
	images []*imageData
	placed []*imageData
	dests  map[string]Dest
	// resources は AddResource で登録したリソース、gstates は不透明度ごとの ExtGState のリソース名です。
	resources     map[string]*resource
	resourceCount map[string]int
	gstates       map[string]string

	importCache map[importKey]*ImportedPage
}

// InfoEntry は文書情報辞書の 1 項目です。
type InfoEntry struct {
	Key   string
	Value string
	Raw   bool // true のとき Value を PDF 構文としてそのまま書く
}

// Dest は文書内の移動先です。
type Dest struct {
	Page int // 0 始まり
	X, Y float64
	Fit  bool
}

// OutlineItem はしおり (アウトライン) の 1 項目です。
type OutlineItem struct {
	Title    string
	Dest     Dest
	Closed   bool
	Children []*OutlineItem
}

// PageLabel はページラベルの範囲定義です。
type PageLabel struct {
	Start  int    // 0 始まりのページ番号
	Style  string // "D" (10 進), "r" (ローマ数字小文字), "" (ラベルなし)
	First  int    // ラベルの開始番号
	Prefix string
}

// Page は 1 ページ分の内容です。
type Page struct {
	W, H   float64
	Chunks [][]byte
	Annots []Annot
	// TrimBox / BleedBox など追加のボックス
	Boxes map[string][4]float64
	// Import は取り込んだ PDF のページです。設定されている場合、その内容を最初に描画し、ページの寸法も元のページに合わせます。
	Import *ImportedPage
	// Imported は取り込んだページかどうかです (ランニングコンテンツを描画しない判定に使います)。
	Imported bool
}

// Annot はリンク注釈です。
type Annot struct {
	Rect [4]float64
	URI  string
	Dest string
}

// New は空の文書を生成します。
func New() *Document {
	return &Document{Version: "1.4", dests: map[string]Dest{}, resources: map[string]*resource{}, gstates: map[string]string{}}
}

// AddPage はページを末尾に追加します。
func (d *Document) AddPage(w, h float64) *Page {
	p := &Page{W: w, H: h}
	d.Pages = append(d.Pages, p)
	return p
}

// InsertPage はページを位置 at (0 始まり) に挿入し、以降のページを指す移動先をずらします。
func (d *Document) InsertPage(at int, p *Page) {
	if at >= len(d.Pages) {
		d.Pages = append(d.Pages, p)
		return
	}
	d.Pages = append(d.Pages, nil)
	copy(d.Pages[at+1:], d.Pages[at:])
	d.Pages[at] = p
	for name, dst := range d.dests {
		if dst.Page >= at {
			dst.Page++
			d.dests[name] = dst
		}
	}
}

// Add は内容ストリームの断片を追加します。
func (p *Page) Add(chunk []byte) {
	if len(chunk) > 0 {
		p.Chunks = append(p.Chunks, chunk)
	}
}

// InsertAt は指定位置に断片を挿入します (背景を内容の下に描くために使います)。
func (p *Page) InsertAt(idx int, chunk []byte) {
	if len(chunk) == 0 {
		return
	}
	if idx >= len(p.Chunks) {
		p.Chunks = append(p.Chunks, chunk)
		return
	}
	if idx < 0 {
		idx = 0
	}
	p.Chunks = append(p.Chunks, nil)
	copy(p.Chunks[idx+1:], p.Chunks[idx:])
	p.Chunks[idx] = chunk
}

// RegisterFont はフォントを文書に登録します。
func (d *Document) RegisterFont(f *Font) {
	if f.resName != "" {
		return
	}
	d.fonts = append(d.fonts, f)
	f.resName = fmt.Sprintf("F%d", len(d.fonts))
}

// SetDest は名前付き移動先を登録します。
func (d *Document) SetDest(name string, dest Dest) { d.dests[name] = dest }

// GetDest は名前付き移動先を取得します。
func (d *Document) GetDest(name string) (Dest, bool) {
	v, ok := d.dests[name]
	return v, ok
}

// resource は内容ストリームから名前で参照する追加のリソースです。
type resource struct {
	kind  string
	build func(*Builder) int
	id    int // 書き出したオブジェクトの番号 (未使用なら 0)
}

// AddResource は種類 kind (ExtGState / Pattern / XObject) のリソースを登録し、prefix に番号を付けた名前を返します。
// build は、書き出す内容ストリームが実際に使っている場合に一度だけ呼ばれ、オブジェクトの番号を返します。
func (d *Document) AddResource(kind, prefix string, build func(*Builder) int) string {
	if d.resourceCount == nil {
		d.resourceCount = map[string]int{}
	}
	d.resourceCount[prefix]++
	name := prefix + strconv.Itoa(d.resourceCount[prefix])
	d.resources[name] = &resource{kind: kind, build: build}
	return name
}

// AddStamp は何度でも配置できる内容 (Form XObject) を登録し、その名前を返します。大きさは w × h です。
func (d *Document) AddStamp(w, h float64, content []byte) string {
	dict := fmt.Sprintf("/Type /XObject /Subtype /Form /BBox [0 0 %s %s]", num(w), num(h))
	return d.AddResource("XObject", "Stamp", func(b *Builder) int { return b.Content(dict, content) })
}

// Opacity は塗り・線の不透明度を指定する ExtGState のリソース名を返します。
func (d *Document) Opacity(fill, stroke float64) string {
	dict := fmt.Sprintf("<< /Type /ExtGState /ca %s /CA %s >>", num(fill), num(stroke))
	name, ok := d.gstates[dict]
	if !ok {
		name = d.AddResource("ExtGState", "GS", func(b *Builder) int { return b.Add(dict) })
		d.gstates[dict] = name
	}
	return name
}

func num(v float64) string {
	if v != v || v > 1e15 || v < -1e15 {
		return "0"
	}
	s := strconv.FormatFloat(v, 'f', 5, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(s, "0")
		s = strings.TrimSuffix(s, ".")
	}
	if s == "-0" {
		return "0"
	}
	return s
}

// utf16String は BOM 付き UTF-16BE のテキスト文字列を生成します。
func utf16String(s string) string {
	var b strings.Builder
	b.WriteString("<feff")
	for _, u := range utf16.Encode([]rune(s)) {
		fmt.Fprintf(&b, "%04x", u)
	}
	b.WriteString(">")
	return b.String()
}

// TextString は ASCII だけならリテラル文字列、それ以外を含むなら UTF-16BE のテキスト文字列を生成します。
func TextString(s string) string {
	ascii := true
	for _, r := range s {
		if r > 126 || r < 32 {
			ascii = false
			break
		}
	}
	if ascii {
		return literalString(s)
	}
	return utf16String(s)
}

func literalString(s string) string {
	var b strings.Builder
	b.WriteByte('(')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '(', ')', '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case '\n':
			b.WriteString("\\n")
		case '\r':
			b.WriteString("\\r")
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte(')')
	return b.String()
}

// RemoveLastPage は末尾のページと、そのページを指す移動先を取り除きます。
func (d *Document) RemoveLastPage() {
	last := len(d.Pages) - 1
	d.Pages = d.Pages[:last]
	for name, dst := range d.dests {
		if dst.Page == last {
			delete(d.dests, name)
		}
	}
}
