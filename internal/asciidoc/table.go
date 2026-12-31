package asciidoc

import (
	"fmt"
	"math"
	"strings"
)

// Table は表の構造です。
type Table struct {
	Columns []*Column
	Head    [][]*Cell
	Body    [][]*Cell
	Foot    [][]*Cell
}

// Column は表の列です。
type Column struct {
	// Width は cols 指定の比率 (内容に合わせる列は autoWidth)、PcWidth は表の幅に対する百分率です。
	Width   int
	PcWidth float64
	Style   string
	HAlign  string
	VAlign  string
}

// autoWidth は、内容に合わせて幅を決める列の Width です。
const autoWidth = -1

// Cell は表のセルです。
type Cell struct {
	Column  *Column
	RawText string
	Colspan int
	Rowspan int
	// Style は "" "strong" "emphasis" "monospaced" "header" "literal" "asciidoc"
	Style  string
	HAlign string
	VAlign string
	// Inner は AsciiDoc 形式セルの入れ子文書
	Inner *Document
	Table *Block

	// spec は psv 形式のセルの指定です (それ以外の形式なら nil)。
	spec *cellSpec
	// raw は前後の空白を取り除く前の内容、inHeader はヘッダーの行として解析したことを示します。
	raw      string
	inHeader bool
	at       location
}

// Text は置換適用済みのセルテキストを返します。
func (c *Cell) Text() string {
	subs := NormalSubs
	if c.Style == "literal" && c.spec != nil {
		subs = BasicSubs
	}
	return c.Table.Doc.ApplySubs(c.RawText, subs, c.block())
}

// block はセルの内容を持つブロックです。
func (c *Cell) block() *Block { return NewBlock(c.Table, "table_cell") }

var blankLineRx = rx(`\n{2,}`)

// Paragraphs はセルの内容を段落ごとに分けて返します (asciidoc スタイル以外)。
func (c *Cell) Paragraphs() []string {
	rest := c.Text()
	if rest == "" {
		return nil
	}
	var paras []string
	if strings.Contains(c.RawText, "\n\n") {
		for m := blankLineRx.Match(rest); m != nil; m = blankLineRx.Match(rest) {
			paras = append(paras, m.Pre())
			rest = m.Post()
		}
	}
	return append(paras, rest)
}

// widthPrecision は列幅の百分率の小数点以下の桁数です。
const widthPrecision = 4

func truncate(v float64) float64 {
	f := math.Pow(10, widthPrecision)
	return math.Trunc(v*f) / f
}

// assignColumnWidths は、列の比率から幅の百分率を決めます。端数は最後の列に加えます。
func (d *Document) assignColumnWidths(cols []*Column) {
	base, autoCount := 0, 0
	for _, c := range cols {
		if c.Width == autoWidth {
			autoCount++
		} else {
			base += c.Width
		}
	}
	autoRatio := 0.0
	if autoCount > 0 {
		if base <= 100 {
			autoRatio = truncate(float64(100-base) / float64(autoCount))
			base = 100
		} else {
			d.Warn(fmt.Sprintf("total column width must not exceed 100%% when using autowidth columns; got %d%%", base))
		}
	}
	total, last := 0.0, 0.0
	for _, c := range cols {
		switch {
		case base == 0:
			last = truncate(100 / float64(len(cols)))
		case c.Width == autoWidth:
			last = truncate(autoRatio * 100 / float64(base))
		default:
			last = truncate(float64(c.Width) * 100 / float64(base))
		}
		c.PcWidth = last
		total += last
	}
	if total != 100 {
		f := math.Pow(10, widthPrecision)
		cols[len(cols)-1].PcWidth = math.Round((100-total+last)*f) / f
	}
}

// SourceLocation はセルの元の位置を返します (sourcemap が無効なら空)。
func (c *Cell) SourceLocation() string {
	doc := c.Table.Doc
	if !doc.sourcemap {
		return ""
	}
	return c.at.String()
}
