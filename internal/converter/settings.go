package converter

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/data"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/theme"
)

func (c *Converter) loadTheme(doc *asciidoc.Document) *theme.Theme {
	if c.theme != nil {
		return c.theme
	}
	warn := func(msg string) { c.Log("WARN", msg) }
	root := doc
	for root.ParentDoc != nil {
		root = root.ParentDoc
	}
	docdir := root.Attr("docdir")
	themesDir := ""
	if v, ok := root.Attributes["pdf-themesdir"]; ok {
		themesDir = strings.ReplaceAll(v, "{docdir}", docdir)
	}
	name, hasName := root.Attributes["pdf-theme"]
	var t *theme.Theme
	var err error
	switch {
	case hasName:
		t, err = theme.Load(name, themesDir, warn)
	case root.AttrOr("media", "screen") == "screen":
		t, err = theme.Load("", "", warn)
	default:
		t, err = theme.Load("default-for-print", "", warn)
	}
	if err != nil {
		if themesDir != "" {
			c.Log("ERROR", fmt.Sprintf("could not locate or load the pdf theme `%s' in %s because of %v; reverting to default theme", name, themesDir, err))
		} else {
			c.Log("ERROR", fmt.Sprintf("could not locate or load the built-in pdf theme `%s' because of %v; reverting to default theme", name, err))
		}
		t, _ = theme.Load("", "", warn)
	}
	c.themesDir = t.Dir
	c.prepareTheme(t)
	c.theme = t
	c.buildTextStyles()
	return t
}

func (c *Converter) prepareTheme(t *theme.Theme) {
	if t.Str("base_border_color") == "transparent" {
		t.Set("base_border_color", nil)
	}
	t.SetDefault("base_font_color", "000000")
	t.SetDefault("base_font_family", "Helvetica")
	t.SetDefault("base_font_style", "normal")
	t.SetDefault("page_numbering_start_at", "body")
	t.SetDefault("running_content_start_at", "body")
	t.SetDefault("heading_chapter_break_before", "always")
	t.SetDefault("heading_part_break_before", "always")
	for _, k := range []string{"heading_margin_page_top", "heading_margin_top", "heading_margin_bottom", "prose_text_indent", "prose_text_indent_inner",
		"prose_margin_bottom", "block_margin_bottom", "list_indent", "list_item_spacing", "description_list_term_spacing",
		"description_list_description_indent", "image_border_width", "callout_list_margin_top_after_code", "footnotes_item_spacing",
		"toc_indent", "toc_hanging_indent"} {
		t.SetDefault(k, 0.0)
	}
	borderColor := t.Get("base_border_color")
	if borderColor == nil {
		borderColor = "000000"
	}
	t.SetDefault("table_border_color", borderColor)
	t.SetDefault("table_border_width", 0.5)
	t.SetDefault("thematic_break_border_color", borderColor)
	t.SetDefault("code_linenum_font_color", "999999")
	t.SetDefault("role_unresolved_font_color", "FF0000")
	t.SetDefault("footnotes_margin_top", "auto")
	t.SetDefault("index_columns", 2.0)
	t.SetDefault("index_column_gap", t.Float("base_font_size", 12))
	t.SetDefault("kbd_separator_content", "+"+zwsp)
	t.SetDefault("menu_caret_content", nbsp+"› ")
	t.SetDefault("title_page_authors_delimiter", ", ")
}

// quotes は引用符 (二重の開き・閉じ、単一の開き・閉じ) を返します。
func (c *Converter) quotes() [4]string {
	q := [4]string{"&#8220;", "&#8221;", "&#8216;", "&#8217;"}
	if list := c.theme.List("quotes"); len(list) > 0 {
		for i := 0; i < 4 && i < len(list); i++ {
			if s, ok := list[i].(string); ok && s != "" {
				q[i] = s
			}
		}
	}
	return q
}

func (c *Converter) themeClr(key string) clr { return toClr(c.theme.Get(key)) }

// resolveThemeColor はテーマの色を解決します (transparent は透明用の代替色になります)。
func (c *Converter) resolveThemeColor(key string, fallback, transparent clr) clr {
	v := c.theme.Get(key)
	if v == nil {
		return fallback
	}
	col := toClr(v)
	if col.transparent {
		return transparent
	}
	return col
}

// expandPadding は余白の省略記法 (1〜4 要素) を上・右・下・左に展開します。
func expandPadding(v any) [4]float64 {
	list, ok := v.([]any)
	if !ok {
		all := toF(v)
		return [4]float64{all, all, all, all}
	}
	at := func(i int) float64 { return toF(list[i]) }
	switch len(list) {
	case 0:
		return [4]float64{}
	case 1:
		return [4]float64{at(0), at(0), at(0), at(0)}
	case 2:
		return [4]float64{at(0), at(1), at(0), at(1)}
	case 3:
		return [4]float64{at(0), at(1), at(2), at(1)}
	}
	return [4]float64{at(0), at(1), at(2), at(3)}
}

func (c *Converter) themePadding(key string) [4]float64 { return expandPadding(c.theme.Get(key)) }

// promotePrefaceBlock は書籍の preamble (preface-title 付き) を序文セクションに昇格させます。
func promotePrefaceBlock(doc *asciidoc.Document) {
	if doc.Doctype() != "book" || len(doc.Blocks) < 2 {
		return
	}
	pre, next := doc.Blocks[0], doc.Blocks[1]
	if pre.Context != "preamble" || pre.RawTitle == "" || next.Context != "section" {
		return
	}
	if len(pre.Blocks) > 0 && pre.Blocks[0].Style == "abstract" {
		return
	}
	preface := asciidoc.NewBlock(doc.Block, "section")
	preface.Level = next.Level
	preface.ContentModel = "compound"
	preface.Special = true
	preface.Sectname = "preface"
	preface.Attrs["1"], preface.Attrs["style"] = "preface", "preface"
	preface.SetTitle(pre.RawTitle)
	// 本家は、この ID を参照先として登録しない
	preface.ID = asciidoc.GenerateSectionID(preface.Title(), doc)
	if len(pre.Blocks) > 0 && pre.Blocks[0].Option("notitle") {
		preface.Options["notitle"] = true
		markLead(pre.Blocks[0])
	}
	preface.Blocks = pre.Blocks
	for _, b := range preface.Blocks {
		b.Parent = preface
	}
	doc.Blocks[0] = preface
}

// initPDF は、文書とテーマの設定から変換の初期状態を作ります。
func (c *Converter) initPDF(doc *asciidoc.Document) {
	promotePrefaceBlock(doc)
	for _, name := range []string{"outline", "outline-title", "pagenums"} {
		if doc.AttrUnspecified(name) {
			doc.Attributes[name] = ""
		}
	}
	c.loadTheme(doc)
	c.now = time.Now()
	c.pdf = pdf.New()
	c.pdf.Compress = doc.HasAttr("compress")
	if version, ok := doc.Attributes["pdf-version"]; ok {
		if !slices.Contains([]string{"1.3", "1.4", "1.5", "1.6", "1.7"}, version) {
			version = "1.4"
		}
		c.pdf.Version = version
	}
	c.buildPDFInfo(doc)
	if doc.Safe >= asciidoc.SafeSafe {
		c.jailDir = doc.BaseDir
	}
	c.initFonts(doc)
	c.initPages(doc)
	c.initText(doc)
	c.conumGlyphs = conumGlyphs(c.theme.StrOr("conum_glyphs", "circled"))
	if v := c.theme.Get("section_indent"); v != nil {
		c.hasSectionIndent = true
		if list, ok := v.([]any); ok && len(list) >= 2 {
			c.sectionIndent = [2]float64{toF(list[0]), toF(list[1])}
		} else {
			c.sectionIndent = [2]float64{toF(v), toF(v)}
		}
	}
	c.tocMaxDigits = 3
	if v, ok := doc.Attributes["toc-max-pagenum-digits"]; ok {
		c.tocMaxDigits = asciidoc.Int(v)
	}
	c.bottomGutters = []map[*Block]float64{{}}
	if c.index == nil {
		c.index = newIndexCatalog()
	}
}

// initFonts は、フォントを探すディレクトリを決め、基本のフォントを読み込みます。
func (c *Converter) initFonts(doc *asciidoc.Document) {
	t := c.theme
	dir := data.FontsDirToken
	if v, ok := doc.Attributes["pdf-fontsdir"]; ok {
		dir = strings.ReplaceAll(v, "{docdir}", doc.Attr("docdir"))
	} else if t.Dir != theme.BundledDir {
		dir = t.Dir + ";" + data.FontsDirToken
	}
	c.fonts = newFontSet(t.FontCatalog(), dir, c.pdf.RegisterFont)
	// 基本のフォントがなければ、内容に関係なく変換できない
	c.fonts.get(t.Str("base_font_family"), t.Str("base_font_style"))
	c.fallbackFonts = t.FontFallbacks()
}

// initPages は、媒体と用紙の設定を決めます。
func (c *Converter) initPages(doc *asciidoc.Document) {
	c.media = doc.AttrOr("media", "screen")
	folio := "virtual"
	if c.media == "prepress" {
		folio = "physical"
	}
	folio = doc.AttrOr("pdf-folio-placement", folio)
	c.folioPhysical = folio == "physical" || folio == "physical-inverted"
	c.folioInverted = folio == "virtual-inverted" || folio == "physical-inverted"
	c.pageW, c.pageH = c.resolvePageSize()
	margin, ok := c.pageMarginSetting(doc, "pdf-page-margin", "page_margin")
	if !ok {
		margin = prawnMargin
	}
	c.initPageMargins(doc, margin)
	white := hexClr("FFFFFF")
	c.pageBgColor = c.resolveThemeColor("page_background_color", white, white)
}

// initText は、本文の文字の設定を決めます。
func (c *Converter) initText(doc *asciidoc.Document) {
	t := c.theme
	c.fontFamily = t.Str("base_font_family")
	c.rootFontSize = t.Float("base_font_size", 12)
	c.fontSize, c.fontScale = c.rootFontSize, 1
	c.fontColor = c.themeClr("base_font_color")
	c.setFontStyle(t.StrOr("base_font_style", "normal"))
	c.kerning = t.Str("base_font_kerning") != "none"
	c.textDecorationWidth = optional{}
	if width, ok := t.Num("base_text_decoration_width"); ok {
		c.textDecorationWidth = some(width)
	}
	c.baseLineHeight = t.Float("base_line_height", 1)
	c.baseTextAlign = t.StrOr("base_text_align", "left")
	if align := doc.Attr("text-align"); slices.Contains([]string{"left", "center", "right", "justify"}, align) {
		c.baseTextAlign = align
	}
	c.cjkLineBreaks = doc.AttrIs("scripts", "cjk")
	c.initHyphenation(doc)
	c.draftText = textDefaults{lineHeight: c.baseLineHeight, transform: c.textTransform, align: c.baseTextAlign, kerning: c.kerning}
}

// toF はテーマの値を長さ (pt) にします。
func toF(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		return theme.StrToPt(x)
	}
	return 0
}
