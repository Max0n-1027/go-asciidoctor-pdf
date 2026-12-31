package asciidoc

import (
	"fmt"
	"maps"
	"path/filepath"
)

// meta はブロックに先行するメタデータ (属性リスト、タイトル、属性定義) を保持します。
type meta struct {
	attrs   map[string]string
	entries []AttrEntry
}

func newMeta() *meta { return &meta{attrs: map[string]string{}} }

func (m *meta) clear() {
	m.attrs = map[string]string{}
	m.entries = nil
}

func (m *meta) style() string { return m.attrs["1"] }

// Parse は AsciiDoc のソースを解析して文書を返します。
func Parse(input string, opts Options) (doc *Document, err error) {
	doc = newDocument(opts)
	doc.initAttributes(opts)
	docfile := doc.Attributes["docfile"]
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(parseError)
			if !ok {
				panic(r)
			}
			doc, err = nil, fmt.Errorf("%s: Failed to load AsciiDoc document - %w", displayPath(docfile), e)
		}
	}()
	file := ""
	if docfile != "" {
		file = filepath.Base(docfile)
	}
	reader := newReader(doc, rawLines([]byte(input)), location{file: file, dir: doc.BaseDir, line: 1})
	for lines := reader.cur.lines; len(lines) > 0 && lines[len(lines)-1] == ""; {
		lines = lines[:len(lines)-1]
		reader.cur.lines = lines
	}
	doc.parse(reader)
	return doc, nil
}

// parse はヘッダーと本文を解析し、属性をヘッダーの直後の状態に戻します。
func (d *Document) parse(reader *Reader) {
	p := &parser{doc: d}
	blockMeta := p.parseDocumentHeader(reader)
	for reader.hasMore() {
		var section *Block
		section, blockMeta = p.nextSection(reader, d.Block, blockMeta)
		if section != nil {
			d.assignNumeral(section)
			d.Blocks = append(d.Blocks, section)
		}
	}
	d.RestoreAttributes()
	d.parsed = true
}

// nestedResetAttributes は入れ子文書が親から引き継がず、自分で定義できる属性です。
var nestedResetAttributes = []string{"doctitle", "compat-mode", "doctype", "notitle", "showtitle", "toc", "toc-placement", "toc-position"}

// parseNested は表セル内の AsciiDoc を入れ子文書として解析します。親の属性は引き継ぎ、上書きできません。
func parseNested(parent *Document, lines []string, at location) *Document {
	doc := &Document{
		Attributes: maps.Clone(parent.Attributes),
		Refs:       parent.Refs,
		Inline:     parent.Inline,
		Logger:     parent.Logger,
		Safe:       parent.Safe,
		BaseDir:    parent.BaseDir,
		ParentDoc:  parent,
		locked:     maps.Clone(parent.locked),
		modified:   map[string]bool{},
		callouts:   parent.callouts,
		includes:   parent.includes,
		nextIDs:    parent.nextIDs,
		Compat:     parent.Compat,
		sourcemap:  parent.sourcemap,

		maxAttrValueSize: parent.maxAttrValueSize,
	}
	for name := range parent.Attributes {
		doc.locked[name] = true
	}
	for _, name := range nestedResetAttributes {
		delete(doc.Attributes, name)
		delete(doc.locked, name)
	}
	doc.doctype = parent.Attributes["doctype"]
	doc.setDoctype("article")
	doc.Attributes["toc-placement"] = parent.AttrOr("toc-placement", "auto")
	if parent.Compat {
		doc.Attributes["compat-mode"] = ""
	}
	doc.Block = NewBlock(nil, "document")
	doc.Block.Doc = doc
	doc.ContentModel = "compound"
	doc.Attrs["\x00nested"] = ""
	doc.parse(newBlockReader(doc, lines, at))
	return doc
}

type parser struct {
	doc *Document
}

// IsNested は入れ子文書かどうかを返します。
func (d *Document) IsNested() bool { return d.ParentDoc != nil }
