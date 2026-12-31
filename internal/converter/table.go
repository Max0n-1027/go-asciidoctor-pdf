package converter

import (
	"regexp"
	"slices"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
)

var blockAlignments = []string{"left", "center", "right"}

// expandRect は 1〜4 要素の省略記法を上・右・下・左の値に展開します。
func expandRect(v, def any) (out [4]any) {
	list, ok := v.([]any)
	if !ok {
		list = []any{v}
	}
	index := [4]int{0, 1, 2, 3}
	switch len(list) {
	case 0:
		return [4]any{def, def, def, def}
	case 1:
		index = [4]int{}
	case 2:
		index = [4]int{0, 1, 0, 1}
	case 3:
		index = [4]int{0, 1, 2, 1}
	}
	for i, from := range index {
		if out[i] = list[from]; out[i] == nil {
			out[i] = def
		}
	}
	return out
}

// expandGrid は 1〜2 要素の省略記法を行と列の値に展開します。
func expandGrid(v, def any) [2]any {
	all := expandRect(v, def)
	return [2]any{all[0], all[1]}
}

func (c *Converter) convertTable(node *Block) {
	if node.Table == nil {
		return
	}
	if !c.atPageTop() && (node.Option("unbreakable") || node.Option("breakable") && (node.ID != "" || node.HasTitle())) {
		c.convertOpen(c.tableContainer(node))
		return
	}
	c.addDestForBlock(node)
	if node.Doc.IsNested() {
		scale := c.fontScale
		c.fontScale = 1
		defer func() { c.fontScale = scale }()
	}
	if c.withStrictWidth(func() { c.withTableExtent(node, func() { c.inkTable(node) }) }) {
		c.logAt("ERROR", node.SourceLocation(), "cannot fit contents of table cell into specified column width")
		return
	}
	c.marginAfter("block", node)
}

// tableContainer は表を、キャプションや ID とまとめて配置するためのブロックで包みます。
func (c *Converter) tableContainer(node *Block) *Block {
	table := node.Copy()
	// 文書の構造をたどれるように、元の表を親とする
	container := asciidoc.NewBlock(node, "open")
	container.Style = "table-container"
	container.Blocks = []*Block{table}
	table.Parent = container
	if node.Option("unbreakable") {
		delete(table.Options, "unbreakable")
		container.Options["unbreakable"] = true
	} else {
		delete(table.Options, "breakable")
	}
	container.ID, table.ID = table.ID, ""
	if c.tableCaptionEnd() == "top" && table.HasTitle() {
		container.SetConvertedTitle(table.CaptionedTitle())
		table.SetTitle("")
	}
	return container
}

func (c *Converter) tableCaptionEnd() string { return c.theme.StrOr("table_caption_end", "top") }

// withTableExtent は extent 属性で指定された幅に領域を広げて fn を実行します。
func (c *Converter) withTableExtent(node *Block, fn func()) {
	extent := node.Attr("extent")
	if parent := node.Parent.Context; parent != "section" && parent != "document" || node.Doc.IsNested() {
		extent = ""
	}
	c.outdentSection(extent != "" && extent != "container", func() {
		if extent == "page" {
			c.spanPageWidth(fn)
		} else {
			fn()
		}
	})
}

// tableColors は表の部位ごとの背景色です。
type tableColors struct{ head, body, stripe, foot clr }

func (c *Converter) tableColors() tableColors {
	base := c.resolveThemeColor("table_background_color", clr{}, clr{})
	color := func(key string) clr { return c.resolveThemeColor(key, base, clr{}) }
	return tableColors{
		head:   color("table_head_background_color"),
		body:   color("table_body_background_color"),
		stripe: color("table_body_stripe_background_color"),
		foot:   color("table_foot_background_color"),
	}
}

func (c *Converter) inkTable(node *Block) {
	colors := c.tableColors()
	t := c.newTableLayout(node, c.tableRows(node, colors))
	t.headerRows = len(node.Table.Head)
	switch node.AttrOrDocAttr("stripes", "table-stripes", "") {
	case "all":
		t.rowColors = []clr{colors.stripe}
	case "even":
		t.rowColors = []clr{colors.body, colors.stripe}
	case "odd":
		t.rowColors = []clr{colors.stripe, colors.body}
	default:
		t.rowColors = []clr{colors.body}
	}
	percent := toF(node.AttrOr("tablepcwidth", "100"))
	if node.Option("autowidth") {
		if node.HasAttr("width") {
			t.width = some(c.width * (percent / 100))
		} else if node.HasRole("stretch") {
			t.width = some(c.width)
		}
	} else {
		width := c.width * (percent / 100)
		widths := make([]float64, len(node.Table.Columns))
		for i, col := range node.Table.Columns {
			widths[i] = col.PcWidth * width / 100
		}
		t.width = some(width)
		if len(widths) > 0 {
			t.fixColumnWidths(widths)
		}
	}
	width := t.tableWidth()
	alignment := c.tableAlignment(node)
	caption := func(end string) {
		if c.tableCaptionEnd() != end || !node.HasTitle() {
			return
		}
		var maxWidth any = "fit-content"
		if v := c.theme.Get("table_caption_max_width"); v != nil {
			maxWidth = v
		}
		c.inkCaption(node.CaptionedTitle(), captionOpts{category: "table", bottom: end == "bottom", blockAlign: alignment, blockWidth: width, maxWidth: maxWidth})
	}
	caption("top")
	left, right := 0.0, 0.0
	if width != c.width {
		switch alignment {
		case "center":
			left = (c.width - width) * 0.5
			right = left
		case "right":
			left = c.width - width
		}
	}
	c.indent(left, right, func() {
		c.setTableBorders(node, t)
		c.styleFootRow(node, t, colors)
		t.arrange()
		t.draw()
	})
	caption("bottom")
}

func (c *Converter) tableAlignment(node *Block) string {
	if align := node.Attr("align"); slices.Contains(blockAlignments, align) {
		return align
	}
	align := c.theme.StrOr("table_align", "left")
	for _, role := range node.Roles() {
		if slices.Contains(blockAlignments, role) {
			align = role
		}
	}
	return align
}

// ---------------------------------------------------------------------------
// セルの作成

var hexColorRx = regexp.MustCompile(`^#[a-fA-F0-9]{6}$`)

// tableRows は表の内容を、書式を決めたセルの並びに変換します。
func (c *Converter) tableRows(node *Block, colors tableColors) [][]*tableCell {
	table := node.Table
	var rows [][]*tableCell
	outer := c.saveFont()
	c.themeFont("table", -1, func() {
		padding := c.themePadding("table_cell_padding")
		if len(table.Head) > 0 {
			c.themeFont("table_head", -1, func() { rows = c.headRows(table.Head, padding, colors) })
		}
		body := &bodyCells{c: c, doc: node.Doc, outer: outer, padding: padding, colors: colors}
		body.metrics = c.calcLineMetrics(c.theme.Float("table_cell_line_height", c.baseLineHeight))
		for _, row := range slices.Concat(table.Body, table.Foot) {
			cells := make([]*tableCell, len(row))
			for i, cell := range row {
				cells[i] = body.convert(cell)
			}
			rows = append(rows, cells)
		}
	})
	if len(rows) == 0 {
		c.logAt("WARN", node.SourceLocation(), "no rows found in table")
		empty := make([]*tableCell, max(len(table.Columns), 1))
		for i := range empty {
			// prawn-table が既定で使うセルの余白
			empty[i] = &tableCell{colspan: 1, rowspan: 1, font: outer, pad: [4]float64{5, 5, 5, 5}, plain: true}
		}
		rows = append(rows, empty)
	}
	return rows
}

func newTableCell(cell *asciidoc.Cell, font fontState) *tableCell {
	valign := cell.VAlign
	if valign == "middle" {
		valign = "center"
	}
	return &tableCell{colspan: max(cell.Colspan, 1), rowspan: max(cell.Rowspan, 1), align: cell.HAlign, valign: valign,
		font: font, location: cell.SourceLocation()}
}

// setMetrics は行の高さの指定を、余白と行間としてセルに設定します。
func (t *tableCell) setMetrics(padding [4]float64, lm lineMetrics) {
	t.pad = padding
	t.pad[sideTop] += lm.padTop
	t.pad[sideBottom] += lm.padBottom
	t.leading = lm.leading
}

// setText はセルの内容を書式付きの文字列にします。
func (t *tableCell) setText(text string) {
	t.markup, t.normalize = text, true
	if strings.Contains(text, "\n\n") {
		// 段落の区切りは改行として残す
		paras := paragraphBreakRx.Split(text, -1)
		for i, para := range paras {
			paras[i] = squeezeWhitespace(para)
		}
		t.markup, t.normalize = strings.Join(paras, "\n\n"), false
	}
}

var paragraphBreakRx = regexp.MustCompile(`\n{2,}`)

func (c *Converter) headRows(head [][]*asciidoc.Cell, padding [4]float64, colors tableColors) [][]*tableCell {
	t := c.theme
	metrics := c.calcLineMetrics(t.Float("table_head_line_height", t.Float("table_cell_line_height", c.baseLineHeight)))
	if t.Get("table_head_cell_padding") != nil {
		padding = c.themePadding("table_head_cell_padding")
	}
	rows := make([][]*tableCell, len(head))
	for i, row := range head {
		for _, src := range row {
			cell := newTableCell(src, c.saveFont())
			cell.rowspan = 1
			cell.background = colors.head
			cell.setMetrics(padding, metrics)
			text := strings.Trim(src.Text(), rubySpace)
			if transform := t.Str("table_head_text_transform"); transform != "" {
				text = transformText(text, transform)
			}
			text = c.hyphenateText(text)
			cell.markup, cell.normalize = text, true
			rows[i] = append(rows[i], cell)
		}
	}
	return rows
}

// bodyCells は見出し以外の行のセルを作ります。
type bodyCells struct {
	c   *Converter
	doc *asciidoc.Document
	// outer は表の外側のフォントです。
	outer   fontState
	padding [4]float64
	metrics lineMetrics
	colors  tableColors
}

func (b *bodyCells) convert(src *asciidoc.Cell) *tableCell {
	c := b.c
	cell := newTableCell(src, c.saveFont())
	metrics, transform := b.metrics, ""
	switch src.Style {
	case "asciidoc":
		cell.inner, cell.pad = src.Inner, b.padding
		cell.inheritFont = c.theme.Str("table_asciidoc_cell_style") == "initial"
		return cell
	case "emphasis":
		cell.font.bold, cell.font.italic = false, true
	case "strong":
		cell.font.bold, cell.font.italic = true, false
	case "header":
		kerning := c.kerning
		c.themeFontCascade([]fontCat{{"table_head", -1}, {"table_header_cell", -1}}, func() {
			cell.font, transform = c.saveFont(), c.textTransform
			metrics = c.calcLineMetrics(c.baseLineHeight)
		})
		cell.font.kerning = kerning
		cell.background = c.resolveThemeColor("table_header_cell_background_color", b.colors.head, clr{})
	case "monospaced":
		lineHeight := c.baseLineHeight
		c.themeFont("codespan", -1, func() {
			b.setMonospace(cell, c.fontSize)
			metrics = c.calcLineMetrics(lineHeight)
		})
	case "literal":
		size := c.fontSize
		c.themeFont("code", -1, func() {
			b.setMonospace(cell, c.fontSize*(size/c.rootFontSize))
			metrics = c.calcLineMetrics(c.baseLineHeight)
		})
		cell.plain, cell.markup = true, guardIndentation(src.RawText)
	}
	cell.setMetrics(b.padding, metrics)
	if !cell.plain {
		text := strings.Trim(src.Text(), rubySpace)
		if transform != "" {
			text = transformText(text, transform)
		}
		text = c.hyphenateText(text)
		if c.cjkLineBreaks {
			text = insertCJKBreaks(text)
		}
		cell.setText(text)
	}
	switch color, ok := b.doc.Attributes["cellbgcolor"]; {
	case !ok:
	case color == "transparent":
		cell.background = b.colors.body
	case hexColorRx.MatchString(color):
		cell.background = hexClr(color[1:])
	}
	return cell
}

// setMonospace は現在のフォントと文字色をセルに設定します。スタイルは表の外側のものになります。
func (b *bodyCells) setMonospace(cell *tableCell, size float64) {
	cell.font.family, cell.font.size, cell.font.color = b.c.fontFamily, size, b.c.fontColor
	cell.font.bold, cell.font.italic = b.outer.bold, b.outer.italic
}

// styleFootRow はフッター行の書式を設定します。
func (c *Converter) styleFootRow(node *Block, t *tableLayout, colors tableColors) {
	if len(node.Table.Foot) == 0 {
		return
	}
	th := c.theme
	for _, cell := range t.row(len(node.Table.Head) + len(node.Table.Body)) {
		if cell.master != nil {
			continue
		}
		cell.background = colors.foot
		if v := th.Get("table_foot_font_color"); v != nil {
			cell.font.color = toClr(v)
		}
		if v := th.Get("table_foot_font_size"); v != nil {
			cell.font.size = c.resolveSize(v, cell.font.size)
		}
		if v := th.Str("table_foot_font_family"); v != "" {
			cell.font.family = v
		}
		if v := th.Str("table_foot_font_style"); v != "" {
			cell.font.bold, cell.font.italic = strings.Contains(v, "bold"), strings.Contains(v, "italic")
		}
	}
}

// ---------------------------------------------------------------------------
// 罫線

// themeBorder は color、style、width の値から罫線の書式を作ります。
func themeBorder(color, style, width any) cellBorder {
	s, _ := style.(string)
	return cellBorder{color: toClr(color), style: s, width: toF(width)}
}

// setTableBorders は格子、見出しの下線、外枠の順に罫線を設定します。
func (c *Converter) setTableBorders(node *Block, t *tableLayout) {
	th := c.theme
	get := func(key string, colors, styles, widths any) (any, any, any) {
		pick := func(suffix string, fallback any) any {
			if v := th.Get("table_" + key + suffix); v != nil {
				return v
			}
			return fallback
		}
		return pick("_color", colors), pick("_style", styles), pick("_width", widths)
	}
	color, style, width := get("border", nil, nil, nil)
	colors, styles, widths := expandRect(color, "transparent"), expandRect(style, "solid"), expandRect(width, 0.0)
	color, style, width = get("grid", []any{colors[0], colors[3]}, []any{styles[0], styles[3]}, []any{widths[0], widths[3]})
	gridColors, gridStyles, gridWidths := expandGrid(color, "transparent"), expandGrid(style, "solid"), expandGrid(width, 0.0)
	var frame [4]cellBorder
	for i := range frame {
		frame[i] = themeBorder(colors[i], styles[i], widths[i])
	}
	rows := themeBorder(gridColors[0], gridStyles[0], gridWidths[0])
	cols := themeBorder(gridColors[1], gridStyles[1], gridWidths[1])
	head := themeBorder(get("head_border_bottom", gridColors[0], gridStyles[0], rows.width*2.5))

	grid := node.AttrOrDocAttr("grid", "table-grid", "all")
	if grid != "all" && grid != "rows" {
		rows.width = 0
	}
	if grid != "all" && grid != "cols" {
		cols.width = 0
	}
	around := node.AttrOrDocAttr("frame", "table-frame", "all")
	switch around {
	case "all":
	case "topbot", "ends":
		frame[sideRight].width, frame[sideLeft].width = 0, 0
	case "sides":
		frame[sideTop].width, frame[sideBottom].width = 0, 0
	default:
		for i := range frame {
			frame[i].width = 0
		}
	}

	for _, cell := range t.cells {
		if cell.master == nil {
			cell.borders = [4]cellBorder{rows, cols, rows, cols}
		}
	}
	if t.headerRows > 0 {
		setBorder(t.row(t.headerRows-1), sideBottom, head)
	}
	if grid == "none" && around == "none" {
		return
	}
	lastRow := max(len(node.Table.Head)+len(node.Table.Body)+len(node.Table.Foot), 1) - 1
	if t.headerRows > 0 && lastRow >= t.headerRows {
		setBorder(t.row(t.headerRows), sideTop, head)
	}
	setBorder(t.row(0), sideTop, frame[sideTop])
	setBorder(t.column(t.cols-1), sideRight, frame[sideRight])
	setBorder(t.row(lastRow), sideBottom, frame[sideBottom])
	setBorder(t.column(0), sideLeft, frame[sideLeft])
}
