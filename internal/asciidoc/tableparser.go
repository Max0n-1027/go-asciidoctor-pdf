package asciidoc

import (
	"cmp"
	"regexp"
	"strconv"
	"strings"
)

// tableParser は表の行をセルに分けます。
type tableParser struct {
	*parser
	reader *Reader
	block  *Block
	table  *Table

	// format は "psv" "csv" "dsv" のいずれか、delimiter はセルの区切り文字
	format, delimiter string

	// hasHeader は、最初の行がヘッダーであることを示します。implicitHeader なら、まだ確定していません
	// (次の行が空ならヘッダーになる)。
	hasHeader, implicitHeader bool
	// headerBoundary は最初の行に続く空行の数に 1 を加えた値です (空行がないか、別のセルが始まっていれば 0)。
	headerBoundary int

	// colcount は列の数です。最初の行を読み終えるまでは 0 になります。
	colcount int
	// buffer は読み取り中のセルの内容です。cellOpen は、セルが次の行に続くことを示します。
	buffer   string
	cellOpen bool
	// specs は、これから閉じるセルの指定です。
	specs []*cellSpec
	row   []*Cell
	// visits は現在の行で埋めた列の数、rowspans[i] は i 行先で rowspan によって埋まる列の数です。
	visits   int
	rowspans []int
	// lineIndex は、行頭にセルの区切りがある行の番号です (最初の行は 0)。
	lineIndex int
	// start は表の先頭の位置、mark は最後のセルを閉じたときの読み取り位置です。
	start, mark location
}

// cellSpec は psv 形式のセルの指定 (例: "2+^.>s|") です。
type cellSpec struct {
	colspan, rowspan, repeat int
	halign, valign, style    string
}

func newCellSpec() *cellSpec { return &cellSpec{colspan: 1, rowspan: 1, repeat: 1} }

var (
	tableCellHorzAlignments = map[string]string{"<": "left", ">": "right", "^": "center"}
	tableCellVertAlignments = map[string]string{"<": "top", ">": "bottom", "^": "middle"}
	// tableCellStyles の "none" は、列のスタイルを取り消す指定です。
	tableCellStyles = map[string]string{"d": "none", "s": "strong", "e": "emphasis", "m": "monospaced", "h": "header", "l": "literal", "a": "asciidoc"}
)

// parseAlignment は「水平.垂直」の形の配置の指定を読み取ります。
func parseAlignment(spec string) (halign, valign string) {
	h, v, _ := strings.Cut(spec, ".")
	return tableCellHorzAlignments[h], tableCellVertAlignments[v]
}

func (p *parser) parseTable(reader *Reader, parent *Block, attrs map[string]string) *Block {
	table := &Table{}
	block := newLeaf(parent, "table", "empty", nil)
	block.Table = table
	attrs["tablepcwidth"] = strconv.Itoa(tableWidth(attrs))
	if _, ok := attrs["rotate-option"]; ok {
		attrs["orientation"] = "landscape"
	}
	table.Columns = parseColspecs(attrs["cols"])
	explicitColumns := len(table.Columns) > 0

	t := &tableParser{parser: p, reader: reader, block: block, table: table, colcount: len(table.Columns), rowspans: []int{0}, lineIndex: -1}
	skipped, _ := reader.skipBlankLines()
	t.start, t.mark = reader.here(), reader.here()
	_, t.hasHeader = attrs["header-option"]
	if _, noHeader := attrs["noheader-option"]; !t.hasHeader && !noHeader && skipped == 0 {
		t.hasHeader, t.implicitHeader = true, true
	}
	t.resolveFormat(attrs)
	if explicitColumns {
		p.doc.assignColumnWidths(table.Columns)
	}
	t.readCells()
	if t.visits > 0 {
		p.doc.Error(t.cellStart().at("dropping cells from incomplete row detected end of table"))
	}
	if !explicitColumns && len(table.Columns) > 0 {
		p.doc.assignColumnWidths(table.Columns)
	}
	attrs["colcount"], attrs["rowcount"] = strconv.Itoa(len(table.Columns)), strconv.Itoa(len(table.Body))

	_, hasFooter := attrs["footer-option"]
	if len(table.Body) > 0 {
		for _, cell := range table.Body[0] {
			t.settleCell(cell)
		}
	}
	table.partition(t.hasHeader, hasFooter)
	return block
}

// partition は本体の行をヘッダーとフッターに分けます。
func (t *Table) partition(hasHeader, hasFooter bool) {
	if hasHeader && len(t.Body) > 0 {
		t.Head, t.Body = t.Body[:1:1], t.Body[1:]
	}
	if last := len(t.Body) - 1; hasFooter && last >= 0 {
		t.Body, t.Foot = t.Body[:last:last], t.Body[last:]
	}
}

// tableWidth は width 属性の値を 1〜100 の百分率として返します。0 を指定した場合だけ 0 になります。
func tableWidth(attrs map[string]string) int {
	value, ok := attrs["width"]
	width := Int(value)
	if !ok || width > 100 || width < 1 && value != "0" && value != "0%" {
		return 100
	}
	return width
}

// parseColspecs は cols 属性の値から列を作ります。
func parseColspecs(records string) []*Column {
	records = strings.ReplaceAll(records, " ", "")
	if records == "" {
		return nil
	}
	var cols []*Column
	add := func(col Column, count int) {
		for range count {
			c := col
			cols = append(cols, &c)
		}
	}
	if n := Int(records); strconv.Itoa(n) == records {
		add(Column{Width: 1}, n)
		return cols
	}
	sep := ";"
	if strings.Contains(records, ",") {
		sep = ","
	}
	for record := range strings.SplitSeq(records, sep) {
		m := columnSpecRx.Match(record)
		if m == nil {
			continue
		}
		col, count := Column{Width: 1, Style: tableCellStyles[m.S(4)]}, 1
		col.HAlign, col.VAlign = parseAlignment(m.S(2))
		switch width := m.S(3); width {
		case "":
		case "~":
			col.Width = autoWidth
		default:
			col.Width = Int(width)
		}
		if m.Has(1) {
			count = Int(m.S(1))
		}
		add(col, count)
	}
	return cols
}

// tableDelimiters は形式ごとの既定の区切り文字です。"!sv" は入れ子の表の psv です。
var tableDelimiters = map[string]string{"psv": "|", "csv": ",", "dsv": ":", "tsv": "\t", "!sv": "!"}

func (t *tableParser) resolveFormat(attrs map[string]string) {
	format, ok := attrs["format"]
	if _, valid := tableDelimiters[format]; ok && (!valid || format == "!sv") {
		t.doc.Error(t.reader.previous().at("illegal table format: %s", format))
		format = ""
	}
	format = cmp.Or(format, "psv")
	t.format = format
	if format == "tsv" {
		t.format = "csv"
	}
	if format == "psv" && t.doc.IsNested() {
		format = "!sv"
	}
	t.delimiter = cmp.Or(attrs["separator"], tableDelimiters[format])
	if t.delimiter == `\t` {
		t.delimiter = "\t"
	}
}

// readCells は表の行を最後まで読み、セルを table.Body に加えます。
func (t *tableParser) readCells() {
	for index := 0; ; index++ {
		line, ok := t.reader.read()
		if !ok {
			return
		}
		// blank は、行を区切らずに buffer へ加えることを示す
		blank := index > 0 && line == ""
		switch {
		case blank:
			if t.headerBoundary > 0 {
				t.headerBoundary++
			}
		case t.format == "psv":
			if spec, rest, found := parseCellSpecStart(line, t.delimiter); found {
				t.closeOpenCell(spec)
				line = rest
				t.headerBoundary = 0
			} else if t.headerBoundary > 0 && t.headerBoundary == index {
				// 最初の行のセルが空行の先に続いているので、ヘッダーではない
				t.cancelHeader()
			}
		}
		if index == 0 {
			t.mark = t.reader.here()
			if t.implicitHeader {
				if next, more := t.reader.peek(); more && next == "" {
					t.headerBoundary = 1
				} else {
					t.cancelHeader()
				}
			}
		}
		t.splitLine(line, blank, index == 0)
		if t.cellOpen {
			if !t.reader.hasMore() {
				t.closeCell(true)
			}
		} else if t.reader.atEnd() {
			return
		}
	}
}

// cancelHeader は、最初の行をヘッダーとして扱うのをやめます。
func (t *tableParser) cancelHeader() {
	t.hasHeader, t.implicitHeader, t.headerBoundary = false, false, 0
}

// splitLine は 1 行を区切り文字で分け、セルを閉じるか buffer に加えます。
func (t *tableParser) splitLine(line string, blank, first bool) {
	for {
		before, after, found := strings.Cut(line, t.delimiter)
		if blank || !found {
			break
		}
		escaped := t.format != "csv" && strings.HasSuffix(before, `\`)
		if escaped || t.format == "csv" && t.hasUnclosedQuotes(before) {
			// この区切り文字はセルの内容の一部
			if escaped {
				before = before[:len(before)-1]
			}
			t.buffer += before + t.delimiter
			if after == "" {
				if escaped {
					t.buffer += "\n"
					t.cellOpen = true
				}
				return
			}
			line = after
			continue
		}
		if t.format == "psv" {
			var spec *cellSpec
			spec, before = parseCellSpecEnd(before)
			t.specs = append(t.specs, spec)
		}
		t.buffer += before
		t.closeCell(false)
		line, blank = after, after == ""
	}
	t.buffer += line + "\n"
	switch {
	case t.format == "psv":
		t.cellOpen = true
	case t.format == "csv" && t.hasUnclosedQuotes(""):
		if first && t.headerBoundary > 0 {
			t.cancelHeader()
		}
		t.cellOpen = true
	default:
		t.closeCell(true)
	}
}

// hasUnclosedQuotes は、buffer に appended を加えた内容が閉じていない引用符で始まるかどうかを返します。
func (t *tableParser) hasUnclosedQuotes(appended string) bool {
	record := strip(t.buffer + appended)
	if record == `"` {
		return true
	}
	if !strings.HasPrefix(record, `"`) {
		return false
	}
	if strings.HasPrefix(record, `""`) || strings.HasSuffix(record, `""`) {
		record = strings.ReplaceAll(record, `""`, "")
		return strings.HasPrefix(record, `"`) && !strings.HasSuffix(record, `"`)
	}
	return !strings.HasSuffix(record, `"`)
}

// parseCellSpecStart は、行が (指定と) 区切り文字で始まっていれば、セルの指定と残りの行を返します。
func parseCellSpecStart(line, delimiter string) (spec *cellSpec, rest string, ok bool) {
	before, rest, found := strings.Cut(line, delimiter)
	if !found {
		return nil, line, false
	}
	m := cellSpecStartRx.Match(before)
	if m == nil {
		return nil, line, false
	}
	return buildCellSpec(m), rest, true
}

// parseCellSpecEnd は、区切り文字の前の文字列をセルの内容と、次のセルの指定に分けます。
func parseCellSpecEnd(text string) (spec *cellSpec, content string) {
	m := cellSpecEndRx.Match(text)
	if m == nil {
		return newCellSpec(), text
	}
	return buildCellSpec(m), m.Pre()
}

func buildCellSpec(m *M) *cellSpec {
	spec := newCellSpec()
	columns, rows, _ := strings.Cut(m.S(1), ".")
	switch m.S(2) {
	case "+":
		if columns != "" {
			spec.colspan = Int(columns)
		}
		if rows != "" {
			spec.rowspan = Int(rows)
		}
	case "*":
		if columns != "" {
			spec.repeat = Int(columns)
		}
	}
	spec.halign, spec.valign = parseAlignment(m.S(3))
	spec.style = tableCellStyles[m.S(4)]
	return spec
}

// cellStart は読み取り中のセルが始まる位置を返します。
func (t *tableParser) cellStart() location {
	at := t.mark
	at.line--
	return at
}

// closeOpenCell は、行頭に区切り文字があるときに、前の行から続くセルを閉じます。
func (t *tableParser) closeOpenCell(next *cellSpec) {
	t.specs = append(t.specs, next)
	if t.cellOpen {
		t.closeCell(true)
	}
	t.lineIndex++
}

var quotesRx = regexp.MustCompile(`"+`)

// takeCell は溜めた文字列をセルの内容として取り出します。spec は psv 形式のときだけ返します。
func (t *tableParser) takeCell() (text string, spec *cellSpec) {
	text, t.buffer = t.buffer, ""
	if t.format == "psv" {
		if len(t.specs) == 0 {
			t.doc.Error(t.start.at("table missing leading separator; recovering automatically"))
			return text, newCellSpec()
		}
		spec, t.specs = t.specs[0], t.specs[1:]
		return text, spec
	}
	text = strip(text)
	if t.format != "csv" || !strings.Contains(text, `"`) {
		return text, nil
	}
	if text == `"` {
		t.doc.Error(t.reader.previous().at("unclosed quote in CSV data; setting cell to empty"))
		return "", nil
	}
	if strings.HasPrefix(text, `"`) && strings.HasSuffix(text, `"`) {
		text = strip(text[1 : len(text)-1])
	}
	return quotesRx.ReplaceAllString(text, `"`), nil
}

// closeCell は読み取り中のセルを現在の行に加え、行が埋まればその行を閉じます。eol は行末で閉じることを示します。
func (t *tableParser) closeCell(eol bool) {
	text, spec := t.takeCell()
	repeat := 1
	if spec != nil {
		repeat = spec.repeat
	}
	for i := 1; i <= repeat; i++ {
		start := t.cellStart()
		cell := &Cell{Colspan: 1, Rowspan: 1, Table: t.block, spec: spec, raw: text, at: start}
		if spec != nil {
			cell.Colspan, cell.Rowspan = spec.colspan, spec.rowspan
		}
		index := len(t.row)
		if t.colcount == 0 {
			// 列の数は最初の行のセルから決まる
			index = len(t.table.Columns)
			for range max(cell.Colspan, 1) {
				t.table.Columns = append(t.table.Columns, &Column{Width: 1})
			}
		}
		if index < len(t.table.Columns) {
			cell.Column = t.table.Columns[index]
		} else {
			cell.Column = &Column{}
		}
		t.fillCell(cell, t.hasHeader && len(t.table.Body) == 0)
		t.mark = t.reader.here()
		t.addCell(cell)
		switch filled := t.visits + t.rowspans[0]; {
		case t.colcount == 0:
			if t.lineIndex > 0 || eol && i == repeat {
				t.closeRow(false)
			}
		case filled > t.colcount:
			t.doc.Error(start.at("dropping cell because it exceeds specified number of columns"))
			t.closeRow(true)
		case filled == t.colcount:
			t.closeRow(false)
		}
	}
	t.cellOpen = false
}

func (t *tableParser) addCell(cell *Cell) {
	for i := 1; i < cell.Rowspan; i++ {
		if i == len(t.rowspans) {
			t.rowspans = append(t.rowspans, 0)
		}
		t.rowspans[i] += cell.Colspan
	}
	t.visits += cell.Colspan
	t.row = append(t.row, cell)
}

func (t *tableParser) closeRow(drop bool) {
	if !drop {
		t.table.Body = append(t.table.Body, t.row)
	}
	if t.colcount == 0 {
		t.colcount = t.visits
	}
	t.visits, t.row = 0, nil
	if t.rowspans = t.rowspans[1:]; len(t.rowspans) == 0 {
		t.rowspans = []int{0}
	}
}

// fillCell はセルのスタイルと内容を決めます。ヘッダーの行のセルは、スタイルの指定を無視します。
func (t *tableParser) fillCell(cell *Cell, inHeader bool) {
	spec, col := cell.spec, cell.Column
	if spec == nil {
		spec = &cellSpec{}
	}
	cell.RawText, cell.inHeader = cell.raw, inHeader
	cell.HAlign = cmp.Or(spec.halign, col.HAlign, "left")
	cell.VAlign = cmp.Or(spec.valign, col.VAlign, "top")
	if !inHeader {
		if cell.Style = cmp.Or(spec.style, col.Style); cell.Style == "none" {
			cell.Style = ""
		}
	}
	start := cell.at
	if cell.spec != nil {
		start.line += cell.trim()
	}
	switch {
	case cell.Style == "asciidoc":
		cell.Inner = t.parseCellDocument(cell, start)
	case !inHeader:
		t.catalogCellAnchor(cell)
	}
}

// settleCell は、ヘッダーかどうかを確定できなかった行のセルを、確定した結果に合わせます。
func (t *tableParser) settleCell(cell *Cell) {
	switch {
	case !cell.inHeader:
	case t.hasHeader:
		t.catalogCellAnchor(cell)
	default:
		t.fillCell(cell, false)
	}
}

// catalogCellAnchor はセルの先頭にあるアンカーを参照先として登録します。
func (t *tableParser) catalogCellAnchor(cell *Cell) {
	if cell.spec != nil && cell.Style != "literal" {
		t.catalogLeadingAnchor(cell.RawText, cell.block(), cell.at)
	}
}

// trim はセルの内容の前後の空白を取り除き、取り除いた先頭の空行の数を返します。
func (c *Cell) trim() (blankLines int) {
	if c.Style != "asciidoc" && c.Style != "literal" {
		c.RawText = strip(c.RawText)
		return 0
	}
	text := strings.TrimRight(c.RawText, whitespace)
	c.RawText = strings.TrimLeft(text, "\n")
	blankLines = len(text) - len(c.RawText)
	if c.Style == "asciidoc" && blankLines == 0 {
		c.RawText = strings.TrimLeft(text, whitespace)
	}
	return blankLines
}

// parseCellDocument は AsciiDoc 形式のセルの内容 (start から始まる) を入れ子の文書として解析します。
func (p *parser) parseCellDocument(cell *Cell, start location) *Document {
	var lines []string
	if cell.RawText != "" {
		lines = strings.Split(cell.RawText, "\n")
	}
	if len(lines) > 0 && strings.Contains(lines[0], "::") {
		// セルの最初の行は、区切り文字の後にあるディレクティブがまだ処理されていない
		var processed []string
		for reader := newReader(p.doc, lines[:1:1], start); reader.hasMore(); {
			line, _ := reader.read()
			processed = append(processed, line)
		}
		lines = append(processed, lines[1:]...)
	}
	return parseNested(p.doc, lines, start)
}
