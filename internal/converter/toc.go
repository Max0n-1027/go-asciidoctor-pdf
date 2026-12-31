package converter

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
)

// resolveTocLevels は目次に載せる階層の深さを返します。
func (c *Converter) resolveTocLevels(doc *asciidoc.Document) int {
	levels := asciidoc.Int(doc.AttrOr("toclevels", "2"))
	if levels >= 1 {
		return levels
	}
	hasPart := slices.ContainsFunc(doc.Sections(), func(sect *Block) bool { return sect.Sectname == "part" })
	if doc.Doctype() == "book" && hasPart {
		return 0
	}
	return 1
}

// allocateToc は目次に必要なページを確保し、占める範囲を返します。目次の内容は本文を配置した後に描きます。
func (c *Converter) allocateToc(doc *asciidoc.Document, levels int, breakAfter bool) *extent {
	page, cursor := c.page, c.cursor()
	ext := c.positionOnto(c.dryRun(dryRunOpts{}, func() {
		c.inkToc(doc, levels, page, cursor, 0)
		if !breakAfter {
			c.themeMargin("block", "bottom", true)
		}
	}), false)
	newPages := ext.toPage - ext.fromPage
	if breakAfter {
		newPages++
	}
	for range newPages {
		c.startNewPage()
	}
	if !breakAfter {
		c.moveCursorTo(ext.toCursor)
	}
	return ext
}

// dotLeader は、見出しとページ番号の間を埋める点線の設定です。
type dotLeader struct {
	text  string
	width float64
	color clr
	// 点線の部分の文字の設定
	family       string
	size         float64
	bold, italic bool
	// levels は点線を付ける階層です (nil はすべて)。
	levels []int
	// 点線とページ番号の間の空白
	spacerSize, spacerWidth float64
}

// tocDotLeader はテーマから点線の設定を作ります。
func (c *Converter) tocDotLeader() (d dotLeader) {
	t := c.theme
	c.themeFont("toc", -1, func() {
		d.family = c.fontFamily
		c.setFontStyle(t.StrOr("toc_dot_leader_font_style", "normal"))
		if v := t.Get("toc_dot_leader_font_size"); v != nil {
			c.fontSize = c.resolveSize(v, c.fontSize)
		}
		d.size, d.bold, d.italic = c.fontSize, c.fontBold, c.fontItalic
		d.color = c.fontColor
		if v := t.Get("toc_dot_leader_font_color"); v != nil {
			d.color = toClr(v)
		}
		switch levels := t.Str("toc_dot_leader_levels"); levels {
		case "", "all":
		case "none":
			d.levels = []int{}
		default:
			d.levels = []int{}
			for _, level := range strings.Fields(levels) {
				d.levels = append(d.levels, asciidoc.Int(level))
			}
		}
		d.text = ". "
		if t.Has("toc_dot_leader_content") {
			d.text = t.Str("toc_dot_leader_content")
		}
		if d.text != "" {
			d.width = c.renderedWidthOfString(d.text)
		}
		d.spacerSize = c.fontSize * 0.25
		c.fontSize = d.spacerSize
		d.spacerWidth = c.renderedWidthOfString(nbsp)
	})
	return d
}

// inkToc は目次を描画し、目次が占めるページ (0 始まり) の一覧を返します。
func (c *Converter) inkToc(doc *asciidoc.Document, levels, tocPage int, startCursor float64, frontMatterPages int) []int {
	if c.scratch == 0 && c.page != tocPage {
		c.goToPage(tocPage)
	}
	startPage := c.page
	c.moveCursorTo(startCursor)
	if title := doc.Attr("toc-title"); title != "" {
		c.themeFontCascade([]fontCat{{"heading", 2}, {"toc_title", -1}}, func() {
			align := cmp.Or(c.theme.Str("toc_title_text_align"), c.headingAlign(2))
			c.inkHeading(title, headingOpts{align: align, level: 2, outdent: true})
		})
	}
	if levels >= 0 {
		leader := c.tocDotLeader()
		c.themeMargin("toc", "top", true)
		c.inkTocLevel(doc.Sections(), levels, &leader, frontMatterPages)
	}
	var pages []int
	for p := tocPage; p <= tocPage+(c.page-startPage); p++ {
		pages = append(pages, p)
	}
	if c.scratch == 0 {
		c.goToPage(c.pageCount() - 1)
	}
	return pages
}

var dropAnchorRx = regexp.MustCompile(`<(?:a\b[^>]*|/a)>`)

// inkTocLevel は、同じ階層のセクションと、その下の階層の項目を配置します。
func (c *Converter) inkTocLevel(entries []*Block, levels int, leader *dotLeader, frontMatterPages int) {
	for _, entry := range entries {
		levels := levels
		if v, ok := entry.Attrs["toclevels"]; ok {
			levels = asciidoc.Int(v)
		}
		if levels < entry.Level || isTrailingBlankSection(entry) {
			continue
		}
		title := c.numberedTitle(entry, false)
		if title == "" {
			continue
		}
		c.themeFont("toc", entry.Level+1, func() {
			title = dropAnchorRx.ReplaceAllString(title, "")
			if c.textTransform != "" {
				title = transformText(title, c.textTransform)
			}
			c.inkTocEntry(entry, title, leader, frontMatterPages)
		})
		if levels > entry.Level {
			c.indent(c.theme.Float("toc_indent", 0), 0, func() {
				c.inkTocLevel(entry.Sections(), levels, leader, frontMatterPages)
			})
		}
	}
}

// inkTocEntry は目次の 1 項目を配置します。下書きではページ番号が決まっていないので、見出しだけを配置します。
func (c *Converter) inkTocEntry(entry *Block, title string, leader *dotLeader, frontMatterPages int) {
	t := c.theme
	hanging := t.Float("toc_hanging_indent", 0)
	placeholder := c.renderedWidthOfString(strings.Repeat("0", c.tocMaxDigits))
	if c.scratch > 0 {
		c.indent(0, placeholder, func() {
			c.inkProse(title, prose{anchorSelf: true, noNormalize: true, hangingIndent: hanging, normalizeLineHeight: true, margin: fptr(0)})
		})
		return
	}
	anchor, label := entry.ID, "?"
	if info := c.sectInfo[entry]; info != nil {
		anchor = cmp.Or(info.anchor, anchor)
		if info.pageStart > 0 {
			label = pageLabel(info.pageStart, frontMatterPages)
		}
	}
	startPage, startY := c.page, c.y
	inherited := &frag{anchor: anchor, color: c.fontColor}
	inherited.decoration = textDecoration(func(suffix string) any {
		if v := t.Get("toc_h" + strconv.Itoa(entry.Level+1) + suffix); v != nil {
			return v
		}
		return t.Get("toc" + suffix)
	})
	frags := c.parseText(title, false, inherited)
	lm := c.calcLineMetrics(c.baseLineHeight)
	// 描画されない断片 (空の要素など) もあるため、最後に描画された断片の位置を使う
	var last fragPos
	for i := range frags {
		frags[i].pos = &last
	}
	c.indent(0, placeholder, func() {
		c.typesetFragments(frags, lm, prose{hangingIndent: hanging, normalizeLineHeight: true})
	})
	if !last.set {
		return
	}
	endPage, endY := c.page, c.y
	c.y = startY
	if lastTop := last.top + lm.padTop; last.page > startPage || startY-lastTop > lm.height {
		c.y = lastTop
	}
	number := frag{text: label, color: c.fontColor, anchor: anchor, bold: c.fontBold, italic: c.fontItalic, family: c.fontFamily, size: c.fontSize}
	if leader.width > 0 && (leader.levels == nil || slices.Contains(leader.levels, entry.Level)) {
		space := c.width - (last.right - c.left + hanging) - leader.spacerWidth - c.renderedWidthOfString(label)
		saved := c.saveFont()
		c.fontFamily, c.fontSize, c.fontBold, c.fontItalic = leader.family, leader.size, leader.bold, leader.italic
		c.typesetFragments([]frag{
			{text: strings.Repeat(leader.text, max(0, int(space/leader.width))), color: leader.color},
			{text: nbsp, size: leader.spacerSize},
			number,
		}, lm, prose{align: "right"})
		c.restoreFont(saved)
	} else {
		c.typesetFragments([]frag{number}, lm, prose{align: "right"})
	}
	if c.page != endPage {
		c.goToPage(endPage)
	}
	c.y = endY
}

// pageLabel は、前付け (frontMatterPages ページ) を小文字のローマ数字とするページ番号を返します。
func pageLabel(page, frontMatterPages int) string {
	if page <= frontMatterPages {
		return strings.ToLower(toRoman(page))
	}
	return strconv.Itoa(page - frontMatterPages)
}

func toRoman(n int) string {
	vals := []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1}
	syms := []string{"M", "CM", "D", "CD", "C", "XC", "L", "XL", "X", "IX", "V", "IV", "I"}
	var b strings.Builder
	for i, v := range vals {
		for n >= v {
			b.WriteString(syms[i])
			n -= v
		}
	}
	return b.String()
}

func (c *Converter) convertToc(node *Block, placement string) {
	// 本家では、下書き用の文書が目次の有無を別に覚えている
	if c.scratch == 0 && c.tocExtent != nil || c.scratchToc[c.scratch] {
		return
	}
	doc := node.Doc
	if !doc.AttrIs("toc-placement", placement) || !doc.HasAttr("toc") || len(doc.Sections()) == 0 {
		return
	}
	isBook := doc.Doctype() == "book"
	if isBook {
		c.startFacingPage(placement == "macro" && node.Option("nonfacing"))
	}
	if placement == "macro" {
		id := node.ID
		if id == "" {
			id = "toc"
		}
		c.tocDest = c.blockDest(false)
		c.addDest(id, c.tocDest)
	}
	titleAsPage := isBook || doc.HasAttr("title-page")
	c.tocExtent = c.allocateToc(doc, c.resolveTocLevels(doc), titleAsPage)
	c.scratchToc[c.scratch] = c.scratch > 0
	if titleAsPage {
		skip := frontMatter{numbering: c.index.startPageNumber - 1}
		c.startAtToc(&skip, c.tocExtent)
		c.index.startPageNumber = skip.numbering + 1
	}
	if placement == "macro" {
		for p := c.tocExtent.fromPage; p <= c.tocExtent.toPage; p++ {
			if node.Option("noheader") {
				c.noRunning["header"][p+1] = true
			}
			if node.Option("nofooter") {
				c.noRunning["footer"][p+1] = true
			}
		}
	}
}
