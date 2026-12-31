package converter

import (
	"fmt"
	"time"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/hyphen"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/theme"
)

// Version は移植元の Asciidoctor PDF のバージョンです (main ブランチ 1973bab 時点)。
const Version = "3.0.0.alpha.0"

// Block は AsciiDoc のブロックです。
type Block = asciidoc.Block

// Converter は AsciiDoc 文書を PDF に変換します。
type Converter struct {
	doc       *asciidoc.Document
	theme     *theme.Theme
	themesDir string
	pdf       *pdf.Document
	fonts     *fontSet
	// Log はメッセージの出力先です。
	Log func(severity, msg string)
	// Verbose は、INFO 以下のメッセージも出力する設定のときに真にします。字形が見つからない文字の警告は、このときだけ出力します。
	Verbose bool

	tagStyles  map[string]textStyle
	roleStyles map[string]textStyle

	// ページ寸法と余白 (上・右・下・左)
	pageW, pageH float64
	margin       [4]float64
	pageMargins  pageMargins
	// 現在の描画領域
	left, width float64
	top, bottom float64
	y           float64
	page        int
	// pages はページごとの状態です (pdf.Pages と同じ並び)。
	pages []pageState

	// フォントの状態
	fontFamily          string
	fontSize            float64
	fontBold            bool
	fontItalic          bool
	fontColor           clr
	rootFontSize        float64
	fontScale           float64
	baseLineHeight      float64
	baseTextAlign       string
	textTransform       string
	textDecorationWidth optional
	kerning             bool
	fallbackFonts       []string
	cjkLineBreaks       bool
	// hyphenator は、単語の途中で改行できる位置を探します (ハイフネーションを使わないときは nil)。
	hyphenator *hyphen.Hyphenator

	scratch int
	// draftDepth は、scratch のうち dryRun の入れ子の深さです。
	draftDepth int
	// draftText は、下書きを始めるときの文字の設定 (文書全体の初期値) です。
	draftText textDefaults
	// normalUsed は、font_style の normal を適用済みの要素を示します (restyle を参照)。
	normalUsed map[styleKey]bool
	// scratchInline は、下書き中のブロックの中身を変換していることを示します。この間はインライン要素の記録を取りません。
	// 下書きの対象になったブロック自身のタイトルなどは、下書き中に変換した結果が本番でも使われるため記録します。
	scratchInline bool
	// rouge はソースコードの色付けの設定です (最初に使うときに決まる)。
	rouge *rougeFormatter
	// scratchDepth は同じ下書きの中で文書の状態を退避した回数です。
	scratchDepth int
	// pageHook は下書き中に改ページが起きたときの処理です。
	pageHook *pageHook
	// atTop はページ先頭から始まるブロックの集合です (pdf-at-top 属性相当)。
	atTop        map[*Block]bool
	missingChars map[rune]bool
	// scratchToc は、下書きの深さごとに、目次の領域を確保済みかどうかを示す
	scratchToc map[int]bool

	media            string
	ppbook           bool
	folioInverted    bool
	folioPhysical    bool
	pageBgColor      clr
	listNumerals     []listNumeral
	listBullets      []string
	bottomGutters    []map[*Block]float64
	renderedFootnote []*asciidoc.Footnote
	sectionIndent    [2]float64
	hasSectionIndent bool
	conumGlyphs      []rune
	tocMaxDigits     int
	sectInfo         map[*Block]*sectInfo
	numberedTitles   map[*Block][2]string
	images           map[string]*loadedImage
	bibrefRefs       map[string]bool
	resolvingXref    bool
	tocExtent        *extent
	tocDest          pdf.Dest
	index            *indexCatalog
	noRunning        map[string]map[int]bool
	jailDir          string
	now              time.Time
	floatBox         *floatBox
	columns          *columnBox
	// cell は表のセルの内容を配置している間の描画領域です。
	cell *cellBounds
	// strictWidth が true の間は、1 文字も入らない幅を誤りとして扱います。
	strictWidth bool
	// remote は取得済みのリモート画像 (取得できなかった URL の値は nil)
	remote      map[string][]byte
	iconLegends map[string]map[string]string
	pdfSources  map[string]*pdfSource
	// pageBg は用紙の向きごとの背景画像です。
	pageBg map[string]*[2]*areaImage
	// concealTop が true の間はページ先頭でも余白を入れる (conceal_page_top 相当)
	concealTop bool
}

// New はコンバーターを生成します。
func New(log func(severity, msg string)) *Converter {
	if log == nil {
		log = func(string, string) {}
	}
	return &Converter{Log: log, missingChars: map[rune]bool{}, scratchToc: map[int]bool{}, normalUsed: map[styleKey]bool{}, sectInfo: map[*Block]*sectInfo{}, numberedTitles: map[*Block][2]string{},
		images: map[string]*loadedImage{}, atTop: map[*Block]bool{}, pageBg: map[string]*[2]*areaImage{}, bibrefRefs: map[string]bool{}, remote: map[string][]byte{}, iconLegends: map[string]map[string]string{}, fontScale: 1, kerning: true,
		noRunning: map[string]map[int]bool{"header": {}, "footer": {}}}
}

func (c *Converter) logf(severity, format string, args ...any) {
	if c.scratch > 0 && severity != "ERROR" {
		return
	}
	c.Log(severity, fmt.Sprintf(format, args...))
}

// logAt は元のファイルの位置を付けてメッセージを出力します。下書き中は出力しません。
func (c *Converter) logAt(severity, location, format string, args ...any) {
	if c.scratch > 0 {
		return
	}
	msg := fmt.Sprintf(format, args...)
	if location != "" {
		msg = location + ": " + msg
	}
	c.Log(severity, msg)
}

// Convert は文書を PDF に変換します。
// fatalError は変換を続けられない誤りです。panic で伝え、Convert がエラーとして返します。
type fatalError struct{ msg string }

func (e fatalError) Error() string { return e.msg }

func (c *Converter) Convert(doc *asciidoc.Document) (out *pdf.Document, err error) {
	defer func() {
		switch r := recover().(type) {
		case nil:
		case fatalError:
			out, err = nil, r
		default:
			panic(r)
		}
	}()
	c.doc = doc
	c.initPDF(doc)
	if doc.HasAttr("optimize") {
		// 本家は Ghostscript を使って書き出した後の PDF を最適化する
		c.logf("WARN", "the optimize attribute is not supported; the PDF will not be optimized")
	}
	c.convertDocument(doc)
	return c.pdf, nil
}
