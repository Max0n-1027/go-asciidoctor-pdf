package converter

import (
	"slices"
	"strconv"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
)

// このファイルは、本文の上下の余白に配置するランニングコンテンツ (ヘッダーとフッター) を扱います。

var (
	pageSides       = [2]string{"recto", "verso"}
	columnPositions = [3]string{"left", "center", "right"}
)

// ---------------------------------------------------------------------------
// ページごとの部・章・節

// runningTitle はランニングコンテンツから参照するセクションです (セクションがなければ title だけを持つ)。
type runningTitle struct {
	sect  *Block
	title string
}

// pageTitles はページごとの部・章・節です (添字は 1 始まりのページ番号)。
type pageTitles struct{ part, chapter, section []runningTitle }

func findSections(b *Block, maxLevel int, out *[]*Block) {
	for _, child := range b.Blocks {
		if child.Context == "section" {
			if child.Level <= maxLevel {
				*out = append(*out, child)
			}
			findSections(child, maxLevel, out)
		} else if len(child.Blocks) > 0 && child.Context != "table" {
			findSections(child, maxLevel, out)
		}
	}
}

// sectionStarts は、各ページで始まる部・章・節です。キーは 1 始まりのページ番号です。
type sectionStarts struct {
	part, chapter map[int]runningTitle
	// 同じページで複数の節が始まるときの、最初と最後の節
	firstSection, lastSection map[int]runningTitle
}

func (c *Converter) sectionStarts(doc *asciidoc.Document, maxLevel int) sectionStarts {
	starts := sectionStarts{map[int]runningTitle{}, map[int]runningTitle{}, map[int]runningTitle{}, map[int]runningTitle{}}
	setFirst := func(m map[int]runningTitle, page int, title runningTitle) {
		if _, ok := m[page]; !ok {
			m[page] = title
		}
	}
	isBook := doc.Doctype() == "book"
	var sections []*Block
	findSections(doc.Block, maxLevel, &sections)
	for _, sect := range sections {
		info := c.sectInfo[sect]
		if info == nil {
			continue
		}
		page, title := info.pageStart, runningTitle{sect: sect}
		switch {
		case isBook && sect.Sectname == "part":
			setFirst(starts.part, page, title)
		case isBook && sect.Level == 1:
			setFirst(starts.chapter, page, title)
			if sect.Sectname == "appendix" && len(starts.part) > 0 {
				// 付録は部に属さない
				starts.part[page] = runningTitle{}
			}
		default:
			setFirst(starts.firstSection, page, title)
			starts.lastSection[page] = title
		}
	}
	return starts
}

// titlesByPage は各ページの部・章・節を求めます。
func (c *Converter) titlesByPage(doc *asciidoc.Document, maxLevel, bodyStartPage int) pageTitles {
	starts := c.sectionStarts(doc, maxLevel)
	isBook := doc.Doctype() == "book"
	pages := c.pageCount()
	out := pageTitles{make([]runningTitle, pages+1), make([]runningTitle, pages+1), make([]runningTitle, pages+1)}
	var part, chapter, section runningTitle
	beforeChapters := isBook
	for page := 1; page <= pages; page++ {
		newPart, startsPart := starts.part[page]
		if startsPart {
			part, chapter, section, beforeChapters = newPart, runningTitle{}, runningTitle{}, false
		}
		newChapter, startsChapter := starts.chapter[page]
		if startsChapter {
			chapter, section, beforeChapters = newChapter, runningTitle{}, false
		}
		first, startsSection := starts.firstSection[page]
		if startsSection {
			section = first
		}
		out.part[page], out.chapter[page], out.section[page] = part, chapter, section
		if beforeChapters {
			out.chapter[page] = c.frontMatterTitle(doc, page < bodyStartPage)
		}
		if toc := c.tocExtent; toc != nil && page > toc.fromPage && page <= toc.toPage+1 {
			title := runningTitle{title: doc.Attr("toc-title")}
			if isBook {
				out.chapter[page], out.section[page] = title, runningTitle{}
			} else {
				out.chapter[page] = runningTitle{}
				if !startsSection {
					out.section[page] = title
				}
			}
		}
		// 次のページで始まる節がなければ、このページで最後に始まった節が続く
		if last, ok := starts.lastSection[page]; ok {
			section = last
		}
	}
	return out
}

// frontMatterTitle は最初の章より前のページの章タイトルを返します。
func (c *Converter) frontMatterTitle(doc *asciidoc.Document, beforeBody bool) runningTitle {
	if beforeBody {
		return runningTitle{title: doc.Title()}
	}
	if title, ok := doc.Attributes["preface-title"]; ok {
		return runningTitle{title: title}
	}
	if doc.AttrUnspecified("preface-title") {
		return runningTitle{title: "Preface"}
	}
	return runningTitle{}
}

// ---------------------------------------------------------------------------
// 配置

// runningLayout は用紙の向きごとに決まる、ヘッダーまたはフッターの配置です。
type runningLayout struct {
	lm                       lineMetrics
	valign                   string
	valignOffset             float64
	borderWidth              float64
	ruleWidth, ruleSpacing   float64
	background, border, rule clr
	sides                    [2]runningSide
}

// runningSide は recto または verso のページでの配置です。
type runningSide struct {
	// trim は背景と枠線を描く領域、content は内容を配置する領域です。
	trim, content area
	image         *areaImage
	// stamp は背景と枠線です (なければ nil)。
	stamp   *stamp
	columns [3]runningColumn
}

type runningColumn struct {
	align    string
	x, width float64
	// text は文章の内容 (image があれば使わない)、link は画像に付けるリンクです。
	text  string
	image *areaImage
	link  string
}

// sideKey は recto / verso ごとの設定のキーを返します (なければ共通の設定のキー)。
func (c *Converter) sideKey(periphery, side, name string) string {
	if key := periphery + "_" + side + "_" + name; c.theme.Get(key) != nil {
		return key
	}
	return periphery + "_" + name
}

// inheritedMargin は余白の設定を展開します。左右の値が inherit なら base の値を使います。
func inheritedMargin(v any, base [4]float64) [4]float64 {
	if v == nil {
		return [4]float64{0, base[1], 0, base[3]}
	}
	list, ok := v.([]any)
	if !ok || len(list) == 0 {
		list = []any{v}
	}
	var out [4]float64
	for i := range out {
		at := i
		if at >= len(list) {
			at -= 2
		}
		if at < 0 || at >= len(list) {
			at = 0
		}
		if list[at] == "inherit" {
			if i%2 == 1 {
				out[i] = base[i]
			}
			continue
		}
		out[i] = toF(list[at])
	}
	return out
}

func (c *Converter) layoutRunningContent(periphery string, doc *asciidoc.Document) *runningLayout {
	t := c.theme
	height := t.Float(periphery+"_height", 0)
	l := &runningLayout{
		lm:          c.calcLineMetrics(t.Float(periphery+"_line_height", c.baseLineHeight)),
		valign:      "center",
		borderWidth: t.Float(periphery+"_border_width", 0),
		ruleWidth:   t.Float(periphery+"_column_rule_width", 0),
		ruleSpacing: t.Float(periphery+"_column_rule_spacing", 0),
		background:  c.resolveThemeColor(periphery+"_background_color", clr{}, clr{}),
		border:      c.resolveThemeColor(periphery+"_border_color", c.themeClr("base_border_color"), clr{}),
		rule:        c.resolveThemeColor(periphery+"_column_rule_color", clr{}, clr{}),
	}
	if list := t.List(periphery + "_vertical_align"); len(list) > 0 {
		if s, ok := list[0].(string); ok && s != "middle" {
			l.valign = s
		}
		if len(list) > 1 {
			l.valignOffset = toF(list[1])
		}
	}
	for i, side := range pageSides {
		pageMargin := c.pageMargins.forLayout(c.pageLayout())[i]
		margin := inheritedMargin(t.Get(c.sideKey(periphery, side, "margin")), pageMargin)
		padding := inheritedMargin(t.Get(c.sideKey(periphery, side, "content_margin")),
			[4]float64{0, pageMargin[1] - margin[1], 0, pageMargin[3] - margin[3]})
		for j, v := range expandPadding(t.Get(c.sideKey(periphery, side, "padding"))) {
			padding[j] += v
		}
		trim := area{x: margin[3], top: height + margin[2], w: c.pageW - margin[3] - margin[1], h: height}
		offset := l.borderWidth * 0.5
		if periphery == "header" {
			trim.top, offset = c.pageH-margin[0], 0
		}
		content := area{x: trim.x + padding[3], top: trim.top - padding[0] - offset, w: trim.w - padding[1] - padding[3],
			h: height - padding[0] - padding[2] - l.borderWidth*0.5}
		l.sides[i] = runningSide{trim: trim, content: content, columns: c.runningColumns(periphery, side, content.w)}
	}
	recto, verso := &l.sides[0], &l.sides[1]
	if recto.image, _ = c.resolveBackgroundImage(doc, "", periphery+"_background_image", false); recto.image != nil {
		if verso.image = recto.image; recto.trim.w != verso.trim.w {
			verso.image, _ = c.resolveBackgroundImage(doc, "", periphery+"_background_image", false)
		}
	}
	for i := range l.sides {
		s := &l.sides[i]
		for j := range s.columns {
			c.runningColumnContent(doc, periphery, i, j, l)
		}
		if l.background.set || l.borderWidth > 0 || s.image != nil {
			s.stamp = c.newStamp(func() { c.inkRunningBackground(periphery, l, s) })
		}
	}
	return l
}

// runningColumns は列の幅の設定 (例: "<25% =50% >25%") から列の配置を決めます。
func (c *Converter) runningColumns(periphery, side string, width float64) (cols [3]runningColumn) {
	key := c.sideKey(periphery, side, "columns")
	if c.theme.Get(key) == nil {
		for i, align := range columnPositions {
			cols[i] = runningColumn{align: align, width: width}
		}
		return
	}
	specs := [3]string{"0", "100", "0"}
	switch fields := strings.Fields(strings.ReplaceAll(c.theme.Str(key), ",", " ")); len(fields) {
	case 0:
	case 1:
		specs[1] = fields[0]
	case 2:
		specs = [3]string{fields[0], "0", fields[1]}
	default:
		specs = [3]string(fields[:3])
	}
	total := 0.0
	for i, spec := range specs {
		cols[i].align = "left"
		if spec[0] < '0' || spec[0] > '9' {
			switch spec[0] {
			case '=':
				cols[i].align = "center"
			case '>':
				cols[i].align = "right"
			}
			spec = spec[1:]
		}
		cols[i].width = leadingFloat(spec)
		total += cols[i].width
	}
	for i := range cols {
		cols[i].width = cols[i].width / total * width
		if i > 0 {
			cols[i].x = cols[i-1].x + cols[i-1].width
		}
	}
	return
}

// runningColumnContent は列の内容を決めます。image:: マクロだけの内容は、列に合わせて配置する画像になります。
func (c *Converter) runningColumnContent(doc *asciidoc.Document, periphery string, side, column int, l *runningLayout) {
	col := &l.sides[side].columns[column]
	col.text = c.theme.Str(periphery + "_" + pageSides[side] + "_" + columnPositions[column] + "_content")
	m := imageAttrValueRx.FindStringSubmatch(col.text)
	if m == nil {
		return
	}
	attrs := doc.ParseAttributes(m[2], []string{"alt", "width"}, nil, map[string]string{})
	img := &areaImage{format: imageFormat(m[1], attrs), attrs: attrs, align: col.align, valign: l.valign}
	img.path = c.resolveImagePath(doc.Block, c.applySubsDiscretely(doc, m[1], subsOpts{attributesOnly: true, fromTheme: true}), c.themeBase())
	if !c.readable(img.path) {
		// インライン画像として処理し、警告と代替テキストの出力を任せる
		col.text = "image:" + img.path + "[" + m[2] + "]"
		return
	}
	switch v := c.theme.Get(periphery + "_image_vertical_align").(type) {
	case nil:
	case string:
		img.valign = v
	default:
		img.valign, img.offset = "offset", toF(v)
	}
	col.image, col.link = img, attrs["link"]
}

// ---------------------------------------------------------------------------
// 描画

// inkRunningContent は本文の各ページにヘッダーまたはフッターを配置します。
func (c *Converter) inkRunningContent(periphery string, doc *asciidoc.Document, skip frontMatter, bodyStartPage int) {
	pages := c.pageCount()
	first := skip.running + 1
	for first <= pages && c.pdf.Pages[first-1].Imported {
		first++
	}
	if first > pages {
		return
	}
	prevPage, prevY := c.page, c.y
	titles := c.titlesByPage(doc, int(c.theme.Float(periphery+"_sectlevels", 2)), bodyStartPage)
	attrs := doc.Attributes
	attrs["doctitle"] = doctitle(doc)
	attrs["document-title"], attrs["document-subtitle"] = doctitleParts(doc)
	attrs["page-count"] = strconv.Itoa(pages - skip.numbering)
	layouts := map[string]*runningLayout{}
	for page := first; page <= pages; page++ {
		if c.noRunning[periphery][page] || c.pdf.Pages[page-1].Imported {
			continue
		}
		c.goToPage(page - 1)
		virtual := page - skip.numbering
		label := pageLabel(page, skip.numbering)
		folio := virtual
		if c.folioPhysical {
			folio = page
		}
		layout := c.pageLayout()
		attrs["page-layout"] = layout
		if layouts[layout] == nil {
			layouts[layout] = c.layoutRunningContent(periphery, doc)
		}
		c.setRunningAttributes(doc, periphery, titles, page, label)
		c.inkRunningSide(periphery, doc, layouts[layout], c.pageSide(folio), label)
	}
	c.goToPage(prevPage)
	c.y = prevY
}

// setRunningAttributes はページごとに変わる属性を設定します。
func (c *Converter) setRunningAttributes(doc *asciidoc.Document, periphery string, titles pageTitles, page int, label string) {
	attrs := doc.Attributes
	if doc.HasAttr("pagenums") {
		attrs["page-number"] = label
	}
	style := c.theme.Str(periphery + "_title_style")
	set := func(name string, t runningTitle) {
		attrs[name+"-title"] = t.title
		if t.sect == nil {
			return
		}
		switch style {
		case "basic":
			attrs[name+"-title"] = t.sect.Title()
		case "toc":
			attrs[name+"-title"] = c.numberedTitle(t.sect, false)
		default:
			attrs[name+"-title"] = c.numberedTitle(t.sect, true)
		}
	}
	numeral := func(name string, t runningTitle) {
		delete(attrs, name+"-numeral")
		if t.sect != nil && t.sect.Numeral != "" {
			attrs[name+"-numeral"] = t.sect.Numeral
		}
	}
	set("part", titles.part[page])
	numeral("part", titles.part[page])
	set("chapter", titles.chapter[page])
	numeral("chapter", titles.chapter[page])
	set("section", titles.section[page])
	attrs["section-or-chapter-title"] = attrs["section-title"]
	if attrs["section-title"] == "" {
		attrs["section-or-chapter-title"] = attrs["chapter-title"]
	}
}

// inkRunningSide は現在のページにヘッダーまたはフッターを描きます。
func (c *Converter) inkRunningSide(periphery string, doc *asciidoc.Document, l *runningLayout, side int, label string) {
	s := &l.sides[side]
	c.pdf.Pages[c.page].Add(slices.Concat([]byte("q\n"), graphicsReset))
	defer func() { c.pdf.Pages[c.page].Add([]byte("Q\n")) }()
	if s.stamp != nil {
		c.inkStamp(s.stamp)
	}
	hasRule := l.rule.set && l.ruleWidth > 0
	c.themeFontCascade([]fontCat{{periphery, -1}, {periphery + "_" + pageSides[side], -1}}, func() {
		previous := false
		for i := range s.columns {
			col := &s.columns[i]
			if col.text == "" || col.width <= 0 {
				continue
			}
			box := area{x: s.content.x + col.x, top: s.content.top, w: col.width, h: s.content.h}
			rule := hasRule && previous && col.width < s.content.w
			if hasRule && col.width < s.content.w {
				if previous {
					box.x += l.ruleSpacing * 0.5
					box.w -= l.ruleSpacing
				} else {
					box.w -= l.ruleSpacing * 0.5
				}
			}
			if col.image != nil {
				c.inkRunningImage(col, box)
			}
			if col.image == nil && col.text != "" {
				c.themeFont(periphery+"_"+pageSides[side]+"_"+columnPositions[i], -1, func() {
					c.inkRunningText(doc, l, col, box, label)
				})
			}
			if rule {
				x := s.content.x + col.x
				c.strokeRule(l.rule, l.ruleWidth, c.theme.Str(periphery+"_column_rule_style"), x, box.top, x, box.top-box.h)
			}
			previous = true
		}
	})
}

// inkRunningBackground はヘッダーまたはフッターの背景と枠線を描きます。
func (c *Converter) inkRunningBackground(periphery string, l *runningLayout, s *runningSide) {
	c.fillRect(s.trim.x, s.trim.top, s.trim.w, s.trim.h, l.background)
	if l.borderWidth > 0 {
		y := s.trim.top
		if periphery == "header" {
			y -= s.trim.h
		}
		c.strokeRule(l.border, l.borderWidth, c.theme.Str(periphery+"_border_style"), s.trim.x, y, s.trim.x+s.trim.w, y)
	}
	if s.image != nil {
		if _, err := c.inkAreaImage(s.image, s.trim); err != nil {
			panic(fatalError{imageErrorText(s.image.path, err)})
		}
	}
}

// inkRunningImage は列に画像を配置します。配置できない画像は、以降のページも含めて代替テキストに置き換えます。
func (c *Converter) inkRunningImage(col *runningColumn, box area) {
	at, err := c.inkAreaImage(col.image, box)
	if err == nil {
		if col.link != "" {
			c.linkImage(col.link, at.x, at.top, at.w, at.h)
		}
		return
	}
	c.logf("WARN", "could not embed image in running content: %s; %v", col.image.path, err)
	col.text = ""
	if alt := col.image.attrs["alt"]; alt != "" {
		col.text = "[" + alt + "]"
	}
	col.image = nil
}

func (c *Converter) inkRunningText(doc *asciidoc.Document, l *runningLayout, col *runningColumn, box area, label string) {
	text := label
	if col.text != "{page-number}" {
		text = c.applySubsDiscretely(doc, col.text, subsOpts{fromTheme: true, dropUnresolved: true})
		if c.textTransform != "" {
			text = transformText(text, c.textTransform)
		}
	} else if !doc.HasAttr("pagenums") {
		return
	}
	if text == "" {
		return
	}
	top := box.top
	if l.valign == "center" {
		top += descender(c.currentFont(), c.fontSize) * 0.5
	}
	c.drawTextBox(c.parseText(text, true, nil), box.x, top, box.w, box.h-l.lm.padTop-l.lm.padBottom,
		textOpts{align: col.align, leading: l.lm.leading, valign: l.valign, valignOffset: l.valignOffset})
}
