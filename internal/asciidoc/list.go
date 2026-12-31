package asciidoc

import (
	"strconv"
	"strings"
)

// listRxMap は、リストの種類ごとの項目の書式です。
var listRxMap = map[string]*Rx{"ulist": unorderedListRx, "olist": orderedListRx, "dlist": descriptionListRx, "colist": calloutListRx}

// siblingTest は、行が同じリストの次の項目かどうかを判定します。
type siblingTest func(line string) bool

func newList(parent *Block, listType string) *Block {
	list := NewBlock(parent, listType)
	list.ContentModel = "compound"
	return list
}

// parseList は箇条書きと番号付きリストを解析します。
func (p *parser) parseList(reader *Reader, listType string, parent *Block, style string) *Block {
	list := newList(parent, listType)
	for {
		line, _ := reader.peek()
		m := listRxMap[listType].Match(line)
		if m == nil {
			return list
		}
		list.Blocks = append(list.Blocks, p.parseListItem(reader, list, m, style))
		if reader.atEnd() {
			return list
		}
	}
}

// parseCalloutList はソースコードの番号に対する説明のリストを解析します。
func (p *parser) parseCalloutList(reader *Reader, match *M, parent *Block) *Block {
	list := newList(parent, "colist")
	autonum := 0
	for index := 1; match != nil; index++ {
		at := reader.here()
		number := match.S(1)
		if number == "." {
			autonum++
			number = strconv.Itoa(autonum)
		}
		if number != strconv.Itoa(index) {
			p.doc.Warn(at.at("callout list item index: expected %d, got %s", index, number))
		}
		item := p.parseListItem(reader, list, match, "")
		list.Blocks = append(list.Blocks, item)
		if coids := p.doc.callouts.calloutIDs(index); coids == "" {
			p.doc.Warn(at.at("no callout found for <%d>", index))
		} else {
			item.Attrs["coids"] = coids
		}
		line, _ := reader.peek()
		match = calloutListRx.Match(line)
	}
	p.doc.callouts.nextList()
	return list
}

// parseDescriptionList は説明リストを解析します。同じ説明を共有する用語は 1 つの項目にまとめます。
func (p *parser) parseDescriptionList(reader *Reader, match *M, parent *Block) *Block {
	list := newList(parent, "dlist")
	siblingRx := descriptionListSiblingRx[match.S(2)]
	var current *Block
	for match != nil {
		term, desc := p.parseDescriptionListItem(reader, list, match, siblingRx.Test)
		if current == nil || current.Desc != nil {
			current = NewBlock(list, "list_item")
			current.ContentModel = "compound"
			current.at = term.at
			list.Blocks = append(list.Blocks, current)
		}
		current.Terms = append(current.Terms, term)
		current.Desc = desc
		line, _ := reader.peek()
		match = siblingRx.Match(line)
	}
	return list
}

// newListItem は次に読む行で始まるリスト項目を作ります。
func newListItem(reader *Reader, list *Block, text string) *Block {
	item := NewBlock(list, "list_item")
	item.ContentModel = "compound"
	item.RawText = text
	item.at = reader.here()
	return item
}

func (p *parser) parseDescriptionListItem(reader *Reader, list *Block, match *M, isSibling siblingTest) (term, desc *Block) {
	text := match.S(1)
	term = newListItem(reader, list, text)
	if strings.HasPrefix(text, "[[") {
		if m := leadingInlineAnchorRx.Match(text); m != nil {
			reftext := m.S(2)
			if !m.Has(2) {
				reftext = strings.TrimLeft(m.Post(), " \t")
			}
			p.registerInlineAnchor(m.S(1), reftext, term, "ref", reader.here())
		}
	}
	desc = newListItem(reader, list, match.S(3))
	p.parseListItemContent(reader, desc, match.Has(3), "dlist", isSibling)
	if !desc.HasText() && len(desc.Blocks) == 0 {
		return term, nil
	}
	return term, desc
}

// parseListItem は説明リスト以外のリスト項目を解析します。
func (p *parser) parseListItem(reader *Reader, list *Block, match *M, style string) *Block {
	listType, marker, text := list.Context, match.S(1), match.S(2)
	at := reader.here()
	item := newListItem(reader, list, text)
	switch listType {
	case "ulist":
		switch {
		case !strings.HasPrefix(text, "["):
		case style == "bibliography":
			if m := inlineBiblioAnchorRx.Match(text); m != nil {
				p.registerInlineAnchor(m.S(1), m.S(2), item, "bibref", at)
			}
		case strings.HasPrefix(text, "[["):
			p.catalogLeadingAnchor(text, item, at)
		case strings.HasPrefix(text, "[ ] "), strings.HasPrefix(text, "[x] "), strings.HasPrefix(text, "[*] "):
			list.Attrs["checklist-option"], list.Options["checklist"] = "", true
			item.Attrs["checkbox"] = ""
			if text[1] != ' ' {
				item.Attrs["checked"] = ""
			}
			item.RawText = text[4:]
		}
	case "olist":
		var implicitStyle string
		marker, implicitStyle = p.resolveOrderedListMarker(list, marker, at)
		if len(list.Blocks) == 0 && style == "" {
			list.Style, list.MarkerStyle = implicitStyle, !strings.HasPrefix(marker, ".")
		}
		p.catalogLeadingAnchor(text, item, at)
	case "colist":
		marker = "<1>"
		p.catalogLeadingAnchor(text, item, at)
	}
	item.Marker = marker
	p.parseListItemContent(reader, item, true, listType, func(line string) bool {
		m := listRxMap[listType].Match(line)
		return m != nil && marker == normalizeListMarker(listType, m.S(1))
	})
	return item
}

// parseListItemContent は項目に続く行とブロックを解析して item に加えます。hasText は、項目の行にテキストがあるかどうかです。
func (p *parser) parseListItemContent(reader *Reader, item *Block, hasText bool, listType string, isSibling siblingTest) {
	reader.shift()
	at := reader.here()
	sub := newBlockReader(p.doc, readListItemLines(reader, listType, isSibling, hasText), at)
	if !sub.hasMore() {
		return
	}
	// 行コメントの先に続きの行があれば、項目のテキストの続きとみなす
	opts := blockOpts{listType: listType, textOnly: !hasText}
	comments := sub.skipLineComments()
	next, more := sub.peek()
	if more {
		sub.unshiftAll(comments)
	}
	adjacent := next != ""
	if adjacent && listType != "dlist" {
		opts.textOnly = true
	}
	for {
		if block := p.nextBlock(sub, item, newMeta(), opts); block != nil {
			item.Blocks = append(item.Blocks, block)
		}
		opts.textOnly = false
		if !sub.hasMore() {
			break
		}
	}
	if adjacent && len(item.Blocks) > 0 && item.Blocks[0].Context == "paragraph" {
		text := item.Blocks[0].Source()
		if item.RawText != "" {
			text = item.RawText + "\n" + text
		}
		item.RawText = text
		item.Blocks = item.Blocks[1:]
	}
}

const (
	// listContinuation は、ブロックをリスト項目に連結する行です。
	listContinuation = "+"
	// continuationPlaceholder は、連結に使った listContinuation を置き換える行です。
	// 空行として扱われますが、入れ子のリストはこの行でも連結が始まることを認識します。
	continuationPlaceholder = "\x00"
)

// itemLine はリスト項目に属する行です。continuation は、ブロックを連結する行であることを示します。
type itemLine struct {
	text         string
	continuation bool
}

// listContinuationState は、リスト項目への連結の状態です。
type listContinuationState int

const (
	continuationInactive listContinuationState = iota
	continuationActive
	// continuationFrozen は、連結の行が続いたために連結できなくなった状態です。
	continuationFrozen
)

// listItemReader はリスト項目に属する行を集めます。
type listItemReader struct {
	*Reader
	isSibling siblingTest
	dlist     bool
	buffer    []itemLine
	// hasText は項目にテキストがあるかどうかです。説明リストの項目は、テキストが見つかるまで空行の先も読みます。
	hasText bool
	// nested は、入れ子のリストの中にいることを示します。連結の行は、入れ子のリストを解析するときに処理します。
	nested bool
	// continuation は、直前の行からブロックが連結されているかどうかです。
	continuation listContinuationState
	// detached は、空行に続く連結の行の位置です (なければ -1)。その行は最も外側の項目に属します。
	detached int
}

// readListItemLines はリスト項目に属する行を読み取ります。
func readListItemLines(reader *Reader, listType string, isSibling siblingTest, hasText bool) []string {
	r := &listItemReader{Reader: reader, isSibling: isSibling, dlist: listType == "dlist", hasText: hasText, detached: -1}
	r.collect()
	if r.detached >= 0 && r.detached < len(r.buffer) {
		r.buffer[r.detached].text = ""
	}
	// 末尾の空行と連結の行を取り除く
	for size := len(r.buffer); size > 0; size = len(r.buffer) {
		last := r.buffer[size-1]
		if last.text != "" && !last.continuation {
			break
		}
		r.buffer = r.buffer[:size-1]
		if last.continuation {
			break
		}
	}
	lines := make([]string, len(r.buffer))
	for i, line := range r.buffer {
		lines[i] = line.text
		if line.continuation && line.text == "" {
			lines[i] = continuationPlaceholder
		}
	}
	return lines
}

// collect は、項目が終わるまで行を集めます。
func (r *listItemReader) collect() {
	for r.hasMore() {
		line, marked := r.readLine()
		if r.isSibling(line) {
			r.unshift(line)
			return
		}
		if !r.accept(line, marked) {
			return
		}
	}
}

// accept は行を項目に加えます。項目に属さない行なら、元に戻して false を返します。
func (r *listItemReader) accept(line string, marked bool) bool {
	var prev itemLine
	afterBlank := false
	if len(r.buffer) > 0 {
		prev = r.buffer[len(r.buffer)-1]
		afterBlank = prev.text == ""
	}
	if prev.continuation {
		r.activateContinuation()
		if marked {
			if r.continuation != continuationFrozen {
				r.continuation = continuationFrozen
				r.pushContinuation(line)
			}
			return true
		}
	}
	active := r.continuation == continuationActive
	_, terminator, delimited := matchDelimitedBlock(line)
	switch {
	case delimited:
		if !active {
			r.unshift(line)
			return false
		}
		r.push(line)
		r.push(r.readLinesUntil(readOpts{terminator: terminator, readLastLine: true})...)
		r.continuation = continuationInactive
	case r.dlist && !active && isBlockAttributeLine(line):
		return r.pushBlockAttributes(line)
	case active && line != "":
		r.pushAttached(line, marked)
	case afterBlank:
		return r.acceptAfterBlank(line)
	case marked:
		r.hasText = true
		r.pushContinuation(line)
	default:
		r.hasText = r.hasText || line != ""
		r.detectNestedList(line)
		r.push(line)
	}
	return true
}

// activateContinuation は、連結の行の次の行から、ブロックを連結する状態にします。
func (r *listItemReader) activateContinuation() {
	if r.continuation != continuationInactive {
		return
	}
	r.continuation = continuationActive
	r.hasText = true
	if !r.nested {
		r.buffer[len(r.buffer)-1].text = ""
	}
}

// pushAttached は、連結されたブロックの行を加えます。
func (r *listItemReader) pushAttached(line string, marked bool) {
	switch {
	case literalParagraphRx.Test(line):
		r.pushLiteral(line)
	case blockTitleRx.Test(line), blockAttributeLineRx.Test(line), attributeEntryRx.Test(line):
		// ブロックが見つかるまで、属性やタイトルの行を取り込む
		r.push(line)
		return
	case marked:
		r.pushContinuation(line)
	default:
		r.detectNestedList(line)
		r.push(line)
	}
	r.continuation = continuationInactive
}

// acceptAfterBlank は、空行に続く行を加えます。
func (r *listItemReader) acceptAfterBlank(line string) bool {
	if line == "" {
		if r.atEnd() {
			return true
		}
		if line, _ = r.readLine(); r.isSibling(line) {
			r.unshift(line)
			return true
		}
	}
	switch {
	case line == listContinuation:
		r.detached = len(r.buffer)
		r.pushContinuation(line)
	case !r.hasText:
		// 空行の先にあるテキストを取り込む
		if !r.nested {
			r.buffer = r.buffer[:len(r.buffer)-1]
		}
		r.push(line)
		r.hasText = true
	case r.isNestedListItem(line, false):
		r.push(line)
	case literalParagraphRx.Test(line):
		r.pushLiteral(line)
	default:
		r.unshift(line)
		return false
	}
	return true
}

// readLine は次の行を読み取ります。continuation は、その行がブロックを連結する行であることを示します。
func (r *listItemReader) readLine() (line string, continuation bool) {
	line = r.readMarked()
	if line == continuationPlaceholder {
		return "", true
	}
	return line, line == listContinuation
}

func (r *listItemReader) push(lines ...string) {
	for _, line := range lines {
		r.buffer = append(r.buffer, itemLine{text: line})
	}
}

func (r *listItemReader) pushContinuation(line string) {
	r.buffer = append(r.buffer, itemLine{line, true})
}

// pushLiteral は、項目に見える行が含まれていてもリテラル段落をまとめて取り込みます。
func (r *listItemReader) pushLiteral(line string) {
	r.unshift(line)
	o := readOpts{preserveLastLine: true, breakOnBlankLines: true, breakOnListContinuation: true}
	if r.dlist {
		// 字下げされた次の項目を取り込まないようにする
		o.breakIf = r.isSibling
	}
	r.push(r.readLinesUntil(o)...)
}

// pushBlockAttributes は、属性の行が入れ子のリストに付くものなら取り込みます。それ以外は行を戻して false を返します。
func (r *listItemReader) pushBlockAttributes(line string) bool {
	attributes := []string{line}
	for {
		next, ok := r.peek()
		switch {
		case !ok:
			// 後に続くブロックがない属性の行は捨てる
			return true
		case next == "" || isBlockAttributeLine(next):
			r.shift()
			attributes = append(attributes, next)
			continue
		case !isDelimitedBlock(next) && anyListRx.Test(next) && !r.isSibling(next):
			r.push(attributes...)
			return true
		}
		r.unshiftAll(attributes)
		return false
	}
}

// detectNestedList は、行が入れ子のリストの項目かどうかを調べて記録します。
// すでに入れ子のリストの中なら、テキストのない説明リストの項目だけを調べます。
func (r *listItemReader) detectNestedList(line string) { r.isNestedListItem(line, r.nested) }

func (r *listItemReader) isNestedListItem(line string, dlistOnly bool) bool {
	if !dlistOnly && (unorderedListRx.Test(line) || orderedListRx.Test(line)) {
		r.nested = true
		return true
	}
	m := descriptionListRx.Match(line)
	if m == nil {
		return false
	}
	r.nested = true
	if m.S(3) == "" {
		r.hasText = false
	}
	return true
}

// ---------------------------------------------------------------------------
// 番号付きリストのマーカー

// orderedListMarker は番号付きリストのマーカーの書式です。
type orderedListMarker struct {
	style string
	rx    *Rx
	// first は最初の項目のマーカーで、同じ書式の項目を見分けるために使います。
	first string
	// nth は index 番目 (0 始まり) の項目に期待される番号を返します。
	nth func(index int) string
}

var orderedListMarkers = []orderedListMarker{
	{"arabic", rx(`^\d+\.$`), "1.", func(i int) string { return strconv.Itoa(i + 1) }},
	{"loweralpha", rx(`^[a-z]\.$`), "a.", func(i int) string { return string(rune('a' + i)) }},
	{"lowerroman", rx(`^[ivx]+\)$`), "i)", func(i int) string { return strings.ToLower(intToRoman(i + 1)) }},
	{"upperalpha", rx(`^[A-Z]\.$`), "A.", func(i int) string { return string(rune('A' + i)) }},
	{"upperroman", rx(`^[IVX]+\)$`), "I)", func(i int) string { return intToRoman(i + 1) }},
}

func findOrderedListMarker(marker string) (found orderedListMarker, ok bool) {
	for _, m := range orderedListMarkers {
		if m.rx.Test(marker) {
			return m, true
		}
	}
	return orderedListMarker{}, false
}

// normalizeListMarker は、同じリストの項目ならば等しくなる形にマーカーを変換します。
func normalizeListMarker(listType, marker string) string {
	switch {
	case listType == "colist":
		return "<1>"
	case listType == "olist" && !strings.HasPrefix(marker, "."):
		if m, ok := findOrderedListMarker(marker); ok {
			return m.first
		}
	}
	return marker
}

// resolveOrderedListMarker は次の項目のマーカーを正規化し、番号の種類を返します。番号が連続していなければ警告します。
func (p *parser) resolveOrderedListMarker(list *Block, marker string, at location) (normalized, style string) {
	if strings.HasPrefix(marker, ".") {
		// ドットの数は入れ子の深さを表す
		if depth := len(marker); depth <= len(orderedListMarkers) {
			return marker, orderedListMarkers[depth-1].style
		}
		return marker, "arabic"
	}
	m, ok := findOrderedListMarker(marker)
	if !ok {
		return marker, "arabic"
	}
	actual := marker[:len(marker)-1]
	if m.style == "arabic" {
		actual = strconv.Itoa(Int(actual))
	}
	if expected := m.nth(len(list.Blocks)); expected != actual {
		p.doc.Warn(at.at("list item index: expected %s, got %s", expected, actual))
	}
	return m.first, m.style
}
