package converter

import (
	"cmp"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
)

// indexName は書式付きの索引語です。文字列と書式の両方が同じものを同じ語とみなします。
type indexName struct {
	text  string
	frags []frag
}

func newIndexName(frags []frag) indexName {
	n := indexName{frags: frags}
	for i := range frags {
		n.text += frags[i].text
	}
	return n
}

func (n indexName) key() string {
	var b strings.Builder
	for _, f := range n.frags {
		if f.image != nil {
			b.WriteString(f.image.path)
			f.image = nil
		}
		fmt.Fprintf(&b, "%+v\x00", f)
	}
	return b.String()
}

// compare は英字の大文字と小文字を区別せずに比べ、同じなら区別して比べます。
func (n indexName) compare(other indexName) int {
	return cmp.Or(strings.Compare(asciiLower(n.text), asciiLower(other.text)), strings.Compare(n.text, other.text))
}

func asciiLower(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		return r
	}, s)
}

// indexTerm は索引語です。
type indexTerm struct {
	name     indexName
	dests    []*indexDest
	subterms indexTerms
	// seeName と seeAlsoNames は参照先の語で、see と seeAlso に対応する索引語が入ります。
	seeName      *indexName
	seeAlsoNames []indexName
	see          *indexTerm
	seeAlso      []*indexTerm
	// unresolved は索引にない語への参照であることを示します。
	unresolved bool
}

func (t *indexTerm) anchor() string {
	sum := md5.Sum([]byte(t.name.text))
	return "__indextermdef-" + hex.EncodeToString(sum[:])
}

// placedDests は配置された箇所をページ順に返します。
func (t *indexTerm) placedDests() []*indexDest {
	var out []*indexDest
	for _, d := range t.dests {
		if d.page > 0 {
			out = append(out, d)
		}
	}
	slices.SortStableFunc(out, func(a, b *indexDest) int { return a.page - b.page })
	return out
}

// indexTerms は登録順に並んだ索引語です。
type indexTerms []*indexTerm

func (l *indexTerms) fetch(name indexName) *indexTerm {
	key := name.key()
	for _, t := range *l {
		if t.name.text == name.text && t.name.key() == key {
			return t
		}
	}
	t := &indexTerm{name: name}
	*l = append(*l, t)
	return t
}

func (l indexTerms) sorted() []*indexTerm {
	out := slices.Clone(l)
	slices.SortStableFunc(out, func(a, b *indexTerm) int { return a.name.compare(b.name) })
	return out
}

// indexDest は索引語が現れる箇所です。
type indexDest struct {
	anchor string
	page   int
	label  string
}

type indexCategory struct {
	name  string
	terms indexTerms
}

// indexCatalog は文書中の索引語を集めたものです。
type indexCatalog struct {
	categories      []*indexCategory
	dests           map[string]*indexDest
	sequence        int
	startPageNumber int
}

func newIndexCatalog() *indexCatalog {
	return &indexCatalog{dests: map[string]*indexDest{}, startPageNumber: 1}
}

func (ic *indexCatalog) empty() bool { return len(ic.categories) == 0 }

// newDest は索引語が現れる箇所を作ります。
func (ic *indexCatalog) newDest() *indexDest {
	ic.sequence++
	d := &indexDest{anchor: fmt.Sprintf("__indexterm-%d", ic.sequence)}
	ic.dests[d.anchor] = d
	return d
}

// store は第 1 語から第 3 語までの索引語を登録し、最後の語を返します。
func (ic *indexCatalog) store(names []indexName, dest *indexDest) *indexTerm {
	if len(names) == 0 {
		return nil
	}
	term := ic.category(names[0].text).terms.fetch(names[0])
	for _, name := range names[1:min(len(names), 3)] {
		term = term.subterms.fetch(name)
	}
	term.dests = append(term.dests, dest)
	return term
}

// category は語の頭文字に対応する分類を返します。文字以外で始まる語は @ に分類します。
func (ic *indexCatalog) category(text string) *indexCategory {
	name := "@"
	if r, _ := utf8.DecodeRuneInString(text); unicode.IsLetter(r) {
		name = strings.ToUpper(string(r))
	}
	for _, category := range ic.categories {
		if category.name == name {
			return category
		}
	}
	category := &indexCategory{name: name}
	ic.categories = append(ic.categories, category)
	return category
}

func (ic *indexCatalog) sortedCategories() []*indexCategory {
	out := slices.Clone(ic.categories)
	slices.SortFunc(out, func(a, b *indexCategory) int { return strings.Compare(a.name, b.name) })
	return out
}

// linkDestToPage は索引語が現れるページを記録します。
func (ic *indexCatalog) linkDestToPage(anchor string, page int) {
	d := ic.dests[anchor]
	if d == nil {
		return
	}
	d.page, d.label = page, pageLabel(page, ic.startPageNumber-1)
}

// linkAssociations は「〜を見よ」「〜も見よ」の参照先を索引語に対応付けます。
func (ic *indexCatalog) linkAssociations() {
	find := func(name indexName) *indexTerm {
		for _, category := range ic.categories {
			for _, t := range category.terms.sorted() {
				if t.name.text == name.text {
					return t
				}
			}
		}
		return &indexTerm{name: name, unresolved: true}
	}
	var link func(terms indexTerms)
	link = func(terms indexTerms) {
		for _, t := range terms {
			if t.seeName != nil {
				t.see = find(*t.seeName)
			} else if t.seeAlsoNames != nil {
				t.seeAlso = nil
				for _, name := range t.seeAlsoNames {
					t.seeAlso = append(t.seeAlso, find(name))
				}
			}
			link(t.subterms)
		}
	}
	for _, category := range ic.categories {
		link(category.terms)
	}
}

// consolidateRanges は連続するページ番号を「1-3」の形にまとめます。
func consolidateRanges(labels []string) []string {
	var out []string
	first, last := "", ""
	flush := func() {
		if first == "" {
			return
		}
		if last != first {
			first += "-" + last
		}
		out = append(out, first)
	}
	for _, label := range labels {
		if first != "" && int(leadingFloat(last))+1 == int(leadingFloat(label)) {
			last = label
			continue
		}
		flush()
		first, last = label, label
	}
	flush()
	return out
}

func (c *Converter) inlineIndexterm(n *asciidoc.Inline) string {
	visible := n.Type == "visible"
	if c.scratchInline {
		if visible {
			return n.Text
		}
		return ""
	}
	if c.index == nil {
		// 変換を始める前に、文書のタイトルなどから呼ばれた場合
		c.index = newIndexCatalog()
	}
	parse := func(s string) indexName { return newIndexName(c.parseText(s, true, nil)) }
	names := []indexName{}
	if visible {
		names = append(names, parse(n.Text))
	} else {
		for _, s := range n.List {
			names = append(names, parse(s))
		}
	}
	dest := c.index.newDest()
	if term := c.index.store(names, dest); term != nil {
		if see, ok := n.Attrs["see"]; ok {
			if term.seeName == nil {
				name := parse(see)
				term.seeName = &name
			}
		} else if seeAlso, ok := n.Attrs["see-also"]; ok {
			for _, s := range strings.Split(seeAlso, asciidoc.TermSeparator) {
				name := parse(s)
				if !slices.ContainsFunc(term.seeAlsoNames, func(other indexName) bool { return other.key() == name.key() }) {
					term.seeAlsoNames = append(term.seeAlsoNames, name)
				}
			}
		}
	}
	return `<a id="` + dest.anchor + `" type="indexterm">` + dummyText + "</a>" + n.Text
}

// ---------------------------------------------------------------------------
// 索引の配置

func (c *Converter) convertIndexSection(node *Block) {
	c.index.linkAssociations()
	style := node.Doc.Attr("index-pagenum-sequence-style")
	body := func() { c.convertIndexCategories(style) }
	columns := int(c.theme.Float("index_columns", 1))
	if c.columns != nil || columns < 2 {
		body()
		return
	}
	endCursor, firstColumn := c.withColumns(columns, c.theme.Float("index_column_gap", 0), body)
	if firstColumn {
		c.moveCursorTo(endCursor)
	}
}

func (c *Converter) convertIndexCategories(pagenumStyle string) {
	t := c.theme
	termSpacing := t.Float("description_list_term_spacing", 0)
	margin := t.Float("prose_margin_bottom", 0)
	needed := termSpacing + 2*c.heightOfTypesetText("A", prose{})
	for _, category := range c.index.sortedCategories() {
		if needed > c.cursor() {
			c.advancePage()
		}
		o := prose{align: "left", plain: true, marginBottom: &termSpacing}
		style := t.Str("description_list_term_font_style")
		o.bold, o.italic = strings.Contains(style, "bold"), strings.Contains(style, "italic")
		c.inkProse(category.name, o)
		for _, term := range category.terms.sorted() {
			c.convertIndexTerm(term, pagenumStyle)
		}
		if margin > c.cursor() {
			c.advancePage()
		} else {
			c.moveDown(margin)
		}
	}
}

func (c *Converter) convertIndexTerm(term *indexTerm, pagenumStyle string) {
	screen := c.media == "screen"
	link := frag{}
	link.apply(c.tagStyle("link"))
	// refer は参照先の語を断片にします。索引にある語にはリンクを付けます。
	refer := func(before string, target *indexTerm) []frag {
		frags := []frag{{text: before}}
		for _, f := range target.name.frags {
			if screen && !target.unresolved {
				f = f.over(link)
				f.anchor = target.anchor()
			}
			frags = append(frags, f)
		}
		return append(frags, frag{text: ")"})
	}
	frags := slices.Clone(term.name.frags)
	var seeAlso []*indexTerm
	if dests := term.placedDests(); len(dests) > 0 {
		if screen {
			frags = slices.Insert(frags, 0, frag{text: dummyText, name: term.anchor()})
		}
		if term.see != nil {
			frags = append(frags, refer(" (see ", term.see)...)
		} else {
			for _, d := range c.indexPageNumbers(dests, pagenumStyle) {
				if !screen {
					frags = append(frags, frag{text: ", " + d.label})
					continue
				}
				f := link
				f.text, f.anchor = d.label, d.anchor
				frags = append(frags, frag{text: ", "}, f)
			}
			seeAlso = slices.Clone(term.seeAlso)
			slices.SortStableFunc(seeAlso, func(a, b *indexTerm) int { return a.name.compare(b.name) })
		}
	}
	indent := c.theme.Float("description_list_description_indent", 0)
	typeset := func(frags []frag) {
		c.typesetFragments(consolidateFrags(frags), c.calcLineMetrics(c.baseLineHeight), prose{align: "left", hangingIndent: indent * 2})
	}
	typeset(frags)
	if len(seeAlso) == 0 && len(term.subterms) == 0 {
		return
	}
	c.indent(indent, 0, func() {
		for _, other := range seeAlso {
			typeset(refer("(see also ", other))
		}
		for _, sub := range term.subterms.sorted() {
			c.convertIndexTerm(sub, pagenumStyle)
		}
	})
}

// indexPageNumbers は索引に載せるページ番号を返します。画面用の文書では style に応じてまとめます。
func (c *Converter) indexPageNumbers(dests []*indexDest, style string) []indexDest {
	var out []indexDest
	for _, d := range dests {
		if c.media == "screen" && style != "page" && style != "range" ||
			!slices.ContainsFunc(out, func(other indexDest) bool { return other.label == d.label }) {
			out = append(out, *d)
		}
	}
	if c.media == "screen" && style != "range" {
		return out
	}
	labels := make([]string, len(out))
	anchors := map[string]string{}
	for i, d := range out {
		labels[i], anchors[d.label] = d.label, d.anchor
	}
	out = out[:0]
	for _, label := range consolidateRanges(labels) {
		first, _, _ := strings.Cut(label, "-")
		out = append(out, indexDest{label: label, anchor: anchors[first]})
	}
	return out
}

// consolidateFrags は書式が同じ断片が続く部分を 1 つにまとめます。
func consolidateFrags(frags []frag) []frag {
	var out []frag
	previous := ""
	for _, f := range frags {
		plain := f
		plain.text = ""
		key := newIndexName([]frag{plain}).key()
		if len(out) > 0 && key == previous {
			out[len(out)-1].text += f.text
			continue
		}
		out = append(out, f)
		previous = key
	}
	return out
}

// over は base の書式の上に f の書式を重ねた断片を返します。
func (f frag) over(base frag) frag {
	bold, italic, underline, strike := base.bold, base.italic, base.underline, base.strike
	if f.bold || f.italic || f.underline || f.strike {
		// 字形のスタイルは個別には重ならず、全体が置き換わる
		bold, italic, underline, strike = f.bold, f.italic, f.underline, f.strike
	}
	if !f.color.set {
		f.color = base.color
	}
	if f.family == "" {
		f.family = base.family
	}
	if f.size == 0 && f.sizeRel == "" {
		f.size, f.sizeRel = base.size, base.sizeRel
	}
	if !f.lineColor.set {
		f.lineColor = base.lineColor
	}
	if !f.lineWidth.set {
		f.lineWidth = base.lineWidth
	}
	if !f.bg.set {
		f.bg = base.bg
	}
	if !f.borderColor.set {
		f.borderColor, f.borderWidth, f.borderRadius = base.borderColor, base.borderWidth, base.borderRadius
		f.borderOffset = base.borderOffset
	}
	f.bold, f.italic, f.underline, f.strike = bold, italic, underline, strike
	return f
}
