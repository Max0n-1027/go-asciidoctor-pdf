package asciidoc

import (
	"cmp"
	"maps"
	"strings"
)

// parseDocumentHeader は文書のヘッダーを解析します。本文の最初のブロックに付くメタデータがあれば返します。
func (p *parser) parseDocumentHeader(reader *Reader) *meta {
	doc, attrs := p.doc, p.doc.Attributes
	blockMeta := newMeta()
	if !reader.atEnd() {
		p.parseBlockMetadataLines(reader, blockMeta, false)
	}
	hasTitle := p.isNextLineDoctitle(reader, blockMeta, Int(attrs["leveloffset"]))
	if hasTitle && blockMeta.attrs["title"] != "" {
		// 文書タイトルの上にブロックのタイトルは置けないため、本文の先頭に引き継ぐ
		attrs["authorcount"] = "0"
		return p.finalizeHeader(blockMeta, false)
	}
	if attrs["doctitle"] != "" {
		doc.setHeaderTitle(attrs["doctitle"])
	}
	if hasTitle {
		p.parseTitleSection(reader, blockMeta)
		blockMeta.clear()
	} else if author, ok := attrs["author"]; ok {
		authors := processAuthors(author, true, false)
		if _, ok := attrs["authorinitials"]; ok {
			delete(authors, "authorinitials")
		}
		maps.Copy(attrs, authors)
	} else if authors, ok := attrs["authors"]; ok {
		maps.Copy(attrs, processAuthors(authors, true, true))
	} else {
		attrs["authorcount"] = "0"
	}
	if doc.Doctype() == "manpage" {
		p.parseManpageHeader(reader, blockMeta)
	}
	return p.finalizeHeader(blockMeta, true)
}

// parseTitleSection は、文書タイトルとそれに続く著者・改訂・属性の行を解析します。
func (p *parser) parseTitleSection(reader *Reader, blockMeta *meta) {
	doc, attrs := p.doc, p.doc.Attributes
	doctitle := attrs["doctitle"]
	overridden := doctitle != ""
	doc.at = reader.here()
	id, _, title, _, atx := p.parseSectionTitle(reader, "")
	doc.ID = id
	if !overridden {
		doc.setHeaderTitle(title)
		doctitle = subSpecialChars(title)
		if strings.Contains(doctitle, "{") {
			doctitle = doc.subAttributesOpts(doctitle, attrSubOpts{missing: "skip"})
		}
		attrs["doctitle"] = doctitle
	}
	if !atx && !doc.locked["compat-mode"] {
		// 下線で書かれた文書タイトルは、compat モードを有効にする
		attrs["compat-mode"] = ""
		doc.Compat = true
	}
	if separator, ok := blockMeta.attrs["separator"]; ok && !doc.locked["title-separator"] {
		attrs["title-separator"] = separator
	}
	if v, ok := blockMeta.attrs["id"]; ok {
		doc.ID = v
	}
	for _, name := range []string{"role", "reftext"} {
		if v, ok := blockMeta.attrs[name]; ok {
			attrs[name] = v
		}
	}
	delete(doc.modified, "doctitle")
	p.parseHeaderMetadata(reader)
	if doc.modified["doctitle"] {
		// ヘッダー内の属性定義で文書タイトルが変更された
		if v := attrs["doctitle"]; v == "" || v == doctitle {
			attrs["doctitle"] = doctitle
		} else {
			doc.setHeaderTitle(v)
		}
	} else if overridden {
		doc.modified["doctitle"] = true
	}
	if doc.ID != "" {
		doc.Register(doc.ID, &Ref{Block: doc.Block})
	}
}

// parseManpageHeader は man ページのタイトルと NAME セクションを読み取り、文書属性に設定します。
func (p *parser) parseManpageHeader(reader *Reader, blockMeta *meta) {
	doc := p.doc
	attrs := doc.Attributes
	if m := manpageTitleVolnumRx.Match(attrs["doctitle"]); m != nil {
		title := m.S(1)
		if strings.Contains(title, "{") {
			title = doc.SubAttributes(title)
		}
		attrs["manvolnum"], attrs["mantitle"] = m.S(2), Downcase(title)
	} else {
		at := reader.here()
		at.line = 1
		doc.Error(at.at("non-conforming manpage title"))
		attrs["mantitle"] = cmp.Or(attrs["doctitle"], attrs["docname"], "command")
		attrs["manvolnum"] = "1"
	}
	if name, ok := attrs["manname"]; ok {
		if _, ok := attrs["manpurpose"]; ok {
			setDefault(attrs, "manname-title", "Name")
			attrs["mannames"] = name
			return
		}
	}
	reader.skipBlankLines()
	restore := reader.save()
	p.parseBlockMetadataLines(reader, blockMeta, false)
	fail := func(reason string) {
		restore()
		reader.error(reason)
		attrs["manname"] = cmp.Or(attrs["docname"], "command")
		attrs["mannames"] = attrs["manname"]
	}
	level, ok := p.isNextLineSection(reader, newMeta())
	if !ok {
		fail("name section expected")
		return
	}
	if level != 1 {
		fail("name section must be at level 1")
		return
	}
	section := p.initializeSection(reader, doc.Block, newMeta())
	lines := reader.readLinesUntil(readOpts{breakOnBlankLines: true, skipLineComments: true})
	for i, line := range lines {
		lines[i] = strings.TrimLeft(line, " \t")
	}
	m := manpageNamePurposeRx.Match(strings.Join(lines, " "))
	if m == nil {
		fail("non-conforming name section body")
		return
	}
	names := strings.Split(doc.SubAttributes(m.S(1)), ",")
	for i, name := range names {
		names[i] = strings.TrimLeft(name, " ")
	}
	setDefault(attrs, "manname-title", section.Title())
	if section.ID != "" {
		attrs["manname-id"] = section.ID
	}
	attrs["manname"], attrs["mannames"] = names[0], strings.Join(names, ", ")
	attrs["manpurpose"] = doc.SubAttributes(m.S(2))
}

// finalizeHeader はヘッダーで定義された属性を整え、本文の解析後に戻せるように保存します。
func (p *parser) finalizeHeader(blockMeta *meta, headerValid bool) *meta {
	doc := p.doc
	attrs := doc.Attributes
	// ヘッダーで定義した属性は再生対象から外す
	blockMeta.entries = nil
	if !headerValid {
		blockMeta.attrs["invalid-header"] = ""
	}
	if _, ok := attrs["doctitle"]; !ok {
		if title, ok := doc.findTitle(); ok {
			attrs["doctitle"] = title
		}
	}
	if doc.ID == "" {
		doc.ID = attrs["css-signature"]
	}
	normalizeTocAttributes(attrs)
	if icons, ok := attrs["icons"]; ok && icons != "" && icons != "font" {
		if _, has := attrs["icontype"]; !has {
			attrs["icons"] = ""
			if icons != "image" {
				attrs["icontype"] = icons
			}
		}
	}
	doc.Compat = doc.HasAttr("compat-mode")
	if doc.Compat {
		if v, ok := attrs["language"]; ok {
			attrs["source-language"] = v
		}
	}
	if doc.ParentDoc == nil {
		// 値を指定して固定した sectnums は、本文の途中で切り替えられる
		if _, ok := attrs["sectnums"]; ok {
			delete(doc.locked, "sectnums")
		}
		// ソースコードの色付けの方法はヘッダーで決まり、本文の途中では変えられない
		if name := attrs["source-highlighter"]; attrs[name+"-unavailable"] == "" {
			doc.highlighter = name
		}
	}
	doc.saveHeaderAttributes()
	return blockMeta
}

// normalizeTocAttributes は目次の位置を表すいくつかの書き方を toc / toc-placement / toc-position にそろえます。
func normalizeTocAttributes(attrs map[string]string) {
	toc, ok := attrs["toc"]
	if _, toc2 := attrs["toc2"]; toc2 {
		delete(attrs, "toc2")
		toc, ok = "left", true
	}
	if !ok {
		return
	}
	position, hasPlacement := attrs["toc-placement"]
	if !hasPlacement {
		position = "macro"
	}
	if position == "auto" {
		position = attrs["toc-position"]
	}
	if toc == "" && position == "" {
		return
	}
	attrs["toc"], attrs["toc-placement"] = "", "auto"
	switch position = cmp.Or(position, toc, "left"); position {
	case "left", "<", "&lt;":
		attrs["toc-position"] = "left"
	case "right", ">", "&gt;":
		attrs["toc-position"] = "right"
	case "top", "^":
		attrs["toc-position"] = "top"
	case "bottom", "v":
		attrs["toc-position"] = "bottom"
	case "preamble", "macro":
		attrs["toc-position"] = "content"
		attrs["toc-placement"] = position
	default:
		delete(attrs, "toc-position")
	}
}

func (p *parser) isNextLineDoctitle(reader *Reader, blockMeta *meta, leveloffset int) bool {
	level, ok := p.isNextLineSection(reader, blockMeta)
	return ok && level+leveloffset == 0
}

// parseHeaderMetadata は、文書タイトルに続く著者の行、改訂情報の行、属性定義を解析します。
func (p *parser) parseHeaderMetadata(reader *Reader) {
	doc, attrs := p.doc, p.doc.Attributes
	implicit := map[string]string{}
	nextLine := func() (string, bool) {
		p.processAttributeEntries(reader, nil)
		if reader.nextLineEmpty() {
			return "", false
		}
		return reader.read()
	}
	if line, ok := nextLine(); ok {
		implicit = processAuthors(line, false, true)
		count := implicit["authorcount"]
		attrs["authorcount"] = count
		if count != "0" {
			doc.setHeaderAttrs(implicit, implicitAuthorKeys(Int(count)))
		}
		implied := map[string]string{"author": attrs["author"], "authorinitials": attrs["authorinitials"], "authors": attrs["authors"]}
		if line, ok := nextLine(); ok {
			if m := revisionInfoLineRx.Match(line); m != nil {
				doc.setHeaderAttrs(revisionInfo(m), []string{"revnumber", "revdate", "revremark"})
			} else {
				reader.unshift(line)
			}
		}
		p.processAttributeEntries(reader, nil)
		reader.skipBlankLines()
		if count != "0" {
			p.applyAuthorAttributes(implicit, implied)
			return
		}
	}
	p.applyAuthorAttributes(implicit, map[string]string{})
}

// revisionInfo は、改訂情報の行から版・日付・備考を取り出します。
func revisionInfo(m *M) map[string]string {
	info := map[string]string{}
	if m.Has(1) {
		info["revnumber"] = strings.TrimRight(m.S(1), " \t")
	}
	if component := strip(m.S(2)); component != "" {
		if !m.Has(1) && strings.HasPrefix(component, "v") {
			info["revnumber"] = component[1:]
		} else {
			info["revdate"] = component
		}
	}
	if m.Has(3) {
		info["revremark"] = strings.TrimRight(m.S(3), " \t")
	}
	return info
}

// applyAuthorAttributes は、author、authors、author_1 などの属性で指定された著者を、ほかの著者の属性に反映します。
// implicit は著者の行の内容、implied は著者の行から設定された属性の値です。
func (p *parser) applyAuthorAttributes(implicit, implied map[string]string) {
	attrs := p.doc.Attributes
	var authors map[string]string
	if author, ok := attrs["author"]; ok && author != implied["author"] {
		authors = processAuthors(author, true, false)
		if attrs["authorinitials"] != implied["authorinitials"] {
			delete(authors, "authorinitials")
		}
	} else if list, ok := attrs["authors"]; ok && list != implied["authors"] {
		authors = processAuthors(list, true, true)
	} else {
		authors = explicitAuthors(attrs, implicit)
	}
	if authors != nil && authors["authorcount"] != "0" {
		maps.Copy(attrs, authors)
		if email, ok := attrs["email_1"]; ok {
			setDefault(attrs, "email", email)
		}
	} else if len(implied) == 0 {
		attrs["authorcount"] = "0"
	}
}

// setHeaderAttrs は values のうちまだ定義していない属性を、ヘッダー用の置換をして keys の順に設定します。
// 値に含まれるカウンターは置換のたびに進むため、順序によって結果が変わります。
func (d *Document) setHeaderAttrs(values map[string]string, keys []string) {
	for _, key := range keys {
		v, ok := values[key]
		if _, exists := d.Attributes[key]; ok && !exists {
			d.Attributes[key] = d.ApplySubs(v, HeaderSubs, d.Block)
		}
	}
}
