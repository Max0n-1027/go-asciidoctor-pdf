package asciidoc

import (
	"cmp"
	"strings"
)

// parseBlockMetadataLines は、ブロックの上に続くメタデータの行をすべて読み取ります。
func (p *parser) parseBlockMetadataLines(reader *Reader, blockMeta *meta, textOnly bool) {
	for p.parseBlockMetadataLine(reader, blockMeta, textOnly) {
		reader.shift()
		if reader.atEnd() {
			break
		}
	}
}

// parseBlockMetadataLine は、次の行がブロックのメタデータ (アンカー、属性リスト、タイトル、属性定義) かコメントなら
// 処理して true を返します。textOnly なら、属性リストの類と行コメントだけを認めます。
func (p *parser) parseBlockMetadataLine(reader *Reader, blockMeta *meta, textOnly bool) bool {
	line, ok := reader.peek()
	if !ok || line == "" {
		return false
	}
	switch line[0] {
	case '[':
		return p.parseBlockAttributeLine(reader, line, blockMeta.attrs)
	case '/':
		return skipComment(reader, line, textOnly)
	case '.':
		if m := blockTitleRx.Match(line); m != nil && !textOnly {
			blockMeta.attrs["title"] = m.S(1)
			return true
		}
	case ':':
		if m := attributeEntryRx.Match(line); m != nil && !textOnly {
			p.processAttributeEntry(reader, blockMeta, m)
			return true
		}
	}
	return false
}

// parseBlockAttributeLine は、[[id]] か [属性リスト] の行を処理します。
func (p *parser) parseBlockAttributeLine(reader *Reader, line string, attrs map[string]string) bool {
	doc := p.doc
	if strings.HasPrefix(line, "[[") {
		m := blockAnchorRx.Match(line)
		if m == nil {
			return false
		}
		if m.Has(1) {
			attrs["id"] = m.S(1)
		} else {
			delete(attrs, "id")
		}
		if m.Has(2) {
			attrs["reftext"] = doc.SubAttributes(m.S(2))
		}
		return true
	}
	m := blockAttributeListRx.Match(line)
	if m == nil {
		return false
	}
	inherited := attrs["1"]
	doc.ParseAttributes(doc.SubAttributes(m.S(1)), nil, doc.Block, attrs)
	if _, ok := attrs["1"]; ok {
		warn := func(msg string) { doc.Warn(reader.previous().at("%s", msg)) }
		// スタイルの指定がない属性リストは、先に指定されたスタイルを変えない
		if attrs["1"] = cmp.Or(parseStyleAttribute(attrs, warn), inherited); attrs["1"] == "" {
			delete(attrs, "1")
		}
	}
	return true
}

// skipComment は、行コメントを読み飛ばす対象とみなします。lineOnly でなければ、コメントブロックも読み飛ばします。
func skipComment(reader *Reader, line string, lineOnly bool) bool {
	switch {
	case !strings.HasPrefix(line, "//"):
		return false
	case !strings.HasPrefix(line, "///"):
		return true
	case lineOnly || len(line) == 3 || !uniform(line, '/'):
		return false
	}
	reader.readLinesUntil(readOpts{terminator: line, skipFirstLine: true, preserveLastLine: true, skipProcessing: true, context: "comment"})
	return true
}
