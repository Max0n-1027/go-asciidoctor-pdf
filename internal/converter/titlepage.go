package converter

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/theme"
)

// startTitlePage はタイトルページを始めます。タイトルページを作らない文書では false を返します。
func (c *Converter) startTitlePage(doc *asciidoc.Document) bool {
	if !doc.HasHeader() || isNotitle(doc) || c.theme.Get("title_page") == false {
		return false
	}
	// 表紙の取り込みなどで空のページが既に始まっている場合は、そのページを使う
	recycle := false
	if c.pageEmpty() {
		if recycle = !c.ppbook || isRecto(c.pageNumber()); recycle {
			c.pdf.Pages[c.page].Chunks = nil
		}
	} else if c.ppbook && c.pageCount() > 0 && isRecto(c.pageNumber()) {
		c.startNewPage()
	}
	next := c.pageCount() + 1
	if recycle {
		next = c.pageNumber()
	}
	if img, set := c.resolveBackgroundImage(doc, "title-page-background-image", "title_page_background_image", false); set {
		side := c.pageSide(next)
		images := c.pageBackgrounds()
		saved := images[side]
		images[side] = img
		defer func() { images[side] = saved }()
	}
	if bg := c.resolveThemeColor("title_page_background_color", clr{}, clr{}); bg.set {
		saved := c.pageBgColor
		c.pageBgColor = bg
		defer func() { c.pageBgColor = saved }()
	}
	if recycle {
		c.initPage()
	} else {
		c.startNewPage()
	}
	return true
}

// resolveTop は "55%" や "2in" のような、現在の位置からの距離で指定された位置を y 座標に解決します。
func (c *Converter) resolveTop(v any) float64 {
	s, ok := v.(string)
	if !ok {
		return c.y - toF(v)
	}
	switch {
	case strings.HasSuffix(s, "vh"):
		return c.pageH * (1 - leadingFloat(s)/100)
	case strings.HasSuffix(s, "%"):
		return c.y - (c.top-c.bottom)*(leadingFloat(s)/100)
	}
	return c.y - theme.StrToPt(s)
}

// inkTitlePage はタイトルページにロゴ・タイトル・著者・改訂情報を配置します。
func (c *Converter) inkTitlePage(doc *asciidoc.Document) {
	t := c.theme
	align := t.StrOr("title_page_text_align", c.baseTextAlign)
	c.inkTitleLogo(doc, align)
	// part はタイトルページの項目を、テーマで指定された余白とフォントで配置する
	part := func(name, text string, o prose) {
		key := "title_page_" + name
		c.moveDown(t.Float(key+"_margin_top", 0))
		c.indent(t.Float(key+"_margin_left", 0), t.Float(key+"_margin_right", 0), func() {
			c.themeFont(key, -1, func() {
				o.align, o.margin = align, fptr(0)
				c.inkProse(text, o)
			})
		})
		c.moveDown(t.Float(key+"_margin_bottom", 0))
	}
	shown := func(name string) bool { return t.Str("title_page_"+name+"_display") != "none" }
	c.themeFont("title_page", -1, func() {
		if v := t.Get("title_page_title_top"); v != nil {
			c.y = c.resolveTop(v)
		}
		main, subtitle := doctitleParts(doc)
		if shown("title") {
			part("title", main, prose{})
		}
		if shown("subtitle") && subtitle != "" {
			part("subtitle", subtitle, prose{})
		}
		if shown("authors") && doc.HasAttr("authors") {
			part("authors", strings.Join(c.titlePageAuthors(doc), t.Str("title_page_authors_delimiter")), prose{})
		}
		if shown("revision") {
			if rev := c.titlePageRevision(doc); rev != "" {
				part("revision", rev, prose{noNormalize: true})
			}
		}
	})
}

// titlePageAuthors は著者ごとの表記を返します。
func (c *Converter) titlePageAuthors(doc *asciidoc.Document) []string {
	t := c.theme
	count := asciidoc.Int(doc.AttrOr("authorcount", "1"))
	var out []string
	for i := 1; i <= max(count, 1); i++ {
		// 2 人目以降の著者の属性には番号が付く
		get := func(key string) *string {
			if i > 1 {
				key += "_" + strconv.Itoa(i)
			}
			if v, ok := doc.Attributes[key]; ok {
				return &v
			}
			return nil
		}
		name := ""
		if v := get("author"); v != nil {
			name = *v
		}
		attrs := map[string]*string{"author": &name, "email": get("email"), "url": nil}
		for _, k := range []string{"firstname", "middlename", "lastname", "authorinitials"} {
			attrs[k] = get(k)
		}
		key := "name_only"
		if email := attrs["email"]; email != nil {
			url := *email
			key = "with_url"
			if strings.Contains(url, "@") {
				key, url = "with_email", "mailto:"+url
			}
			attrs["url"] = &url
		}
		content := t.StrOr("title_page_authors_content_"+key, t.Str("title_page_authors_content"))
		if content != "" {
			restore := overrideAttrs(doc, attrs)
			name = c.applySubsDiscretely(doc, content, subsOpts{fromTheme: true, dropUnresolved: true})
			restore()
		}
		out = append(out, name)
	}
	return out
}

// titlePageRevision は改訂情報の表記を返します。
func (c *Converter) titlePageRevision(doc *asciidoc.Document) string {
	t := c.theme
	if content := t.Str("title_page_revision_content"); content != "" {
		return c.applySubsDiscretely(doc, content, subsOpts{fromTheme: true, dropUnresolved: true})
	}
	delims := []string{", ", ": "}
	for i, d := range t.List("title_page_revision_delimiter") {
		if s, ok := d.(string); ok && i < 2 {
			delims[i] = s
		}
	}
	rev := ""
	if doc.HasAttr("revnumber") {
		rev = doc.Attr("revnumber")
		if label, ok := doc.Attributes["version-label"]; ok {
			rev = label + " " + rev
		}
	}
	for i, key := range []string{"revdate", "revremark"} {
		if !doc.HasAttr(key) {
			continue
		}
		if rev != "" {
			rev += delims[i]
		}
		rev += doc.Attr(key)
	}
	return rev
}

// overrideAttrs は文書の属性を一時的に置き換え、元に戻す関数を返します (値が nil の属性は取り除きます)。
func overrideAttrs(doc *asciidoc.Document, values map[string]*string) (restore func()) {
	apply := func(values map[string]*string) map[string]*string {
		saved := map[string]*string{}
		for k, v := range values {
			if old, ok := doc.Attributes[k]; ok {
				saved[k] = &old
			} else {
				saved[k] = nil
			}
			if v == nil {
				delete(doc.Attributes, k)
			} else {
				doc.Attributes[k] = *v
			}
		}
		return saved
	}
	saved := apply(values)
	return func() { apply(saved) }
}

type subsOpts struct {
	// attributesOnly は属性参照だけを展開します (既定では段落と同じ置換をすべて適用する)。
	attributesOnly bool
	// fromTheme はテーマで指定された値として扱い、imagesdir をテーマのディレクトリにします。
	fromTheme bool
	// layout は page-layout 属性に現在の用紙の向きを設定します。
	layout bool
	// dropUnresolved は、解決できない属性参照を含む行を取り除きます。
	dropUnresolved bool
}

var simpleAttrRefRx = regexp.MustCompile(`(?:^|[^\\])\{([\p{L}\p{N}_]+(?:-[\p{L}\p{N}_]+)*)\}`)

// applySubsDiscretely は文書の状態に影響を与えずに、文字列に置換を適用します。
func (c *Converter) applySubsDiscretely(doc *asciidoc.Document, value string, o subsOpts) string {
	skip := "skip"
	attrs := map[string]*string{"attribute-missing": &skip}
	if o.fromTheme && c.themeBase().dir != "" {
		dir := c.themesDir
		attrs["imagesdir"] = &dir
		if !doc.HasAttr("docimagesdir") {
			docDir := filepath.Join(doc.Attr("docdir"), doc.Attr("imagesdir"))
			attrs["docimagesdir"] = &docDir
		}
	}
	if o.layout {
		layout := c.pageLayout()
		attrs["page-layout"] = &layout
	}
	defer overrideAttrs(doc, attrs)()
	escaped := strings.Contains(value, `\{`)
	if escaped {
		value = strings.ReplaceAll(value, `\{`, `\\{`)
	}
	before := value
	if o.attributesOnly {
		value = doc.SubAttributes(value)
	} else {
		value = doc.ApplySubs(value, asciidoc.NormalSubs, doc.Block)
	}
	if o.dropUnresolved && strings.Contains(value, "{") {
		var kept []string
		for _, line := range strings.Split(value, "\n") {
			if m := simpleAttrRefRx.FindStringSubmatch(line); m == nil || !strings.Contains(before, "{"+m[1]+"}") {
				kept = append(kept, line)
			}
		}
		value = strings.Join(kept, "\n")
	}
	if escaped {
		value = strings.ReplaceAll(value, `\{`, "{")
	}
	return value
}
