package converter

import (
	"math"
	"slices"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/theme"
)

// textStyle は、タグやロールに対応するテーマの書式です。nil や空の項目は、周囲の書式を引き継ぎます。
type textStyle struct {
	color     *clr
	family    string
	size      any
	transform string
	// styles は加える書体と文字飾りです。先頭の normal は、周囲の太字と斜体を取り消します。
	styles []string
	// reset は、周囲の書体と文字飾りをすべて取り消すことを示します (ロールの font_style: normal)。
	reset           bool
	decorationColor *clr
	decorationWidth *optional

	bg, borderColor           *clr
	borderWidth, borderOffset *optional
	borderRadius              *optional
	centered                  bool
}

func assign[T any](to, from *T) {
	if from != nil {
		*to = *from
	}
}

// apply は書式を断片に加えます。
func (f *frag) apply(s textStyle) {
	assign(&f.color, s.color)
	if s.family != "" {
		f.family = s.family
	}
	switch size := s.size.(type) {
	case float64:
		f.size, f.sizeRel = size, ""
	case string:
		if size != "" {
			f.size, f.sizeRel = 0, size
		}
	}
	if s.reset {
		f.bold, f.italic, f.underline, f.strike, f.sub, f.sup = false, false, false, false, false, false
	}
	f.applyStyles(s.styles)
	assign(&f.lineColor, s.decorationColor)
	assign(&f.lineWidth, s.decorationWidth)
	assign(&f.bg, s.bg)
	assign(&f.borderColor, s.borderColor)
	assign(&f.borderWidth, s.borderWidth)
	assign(&f.borderOffset, s.borderOffset)
	if s.borderRadius != nil {
		f.borderRadius = s.borderRadius.value
	}
	if s.centered {
		f.align = "center"
	}
	if s.transform != "" {
		f.transform = s.transform
	}
}

func (f *frag) applyStyles(styles []string) {
	for _, style := range styles {
		switch style {
		case "normal":
			f.bold, f.italic = false, false
		case "bold":
			f.bold = true
		case "italic":
			f.italic = true
		case "underline":
			f.underline = true
		case "line-through":
			f.strike = true
		}
	}
}

// styleKey は、要素の種類 (タグまたはロール) と名前、下書きの深さの組です。
type styleKey struct {
	kind, name string
	depth      int
}

func (c *Converter) tagStyle(tag string) textStyle {
	return c.restyle("tag", tag, c.tagStyles[tag])
}

func (c *Converter) roleStyle(role string) (textStyle, bool) {
	style, ok := c.roleStyles[role]
	return c.restyle("role", role, style), ok
}

// restyle は、タグまたはロールを適用するたびに変わる書式を反映します。
// 本家は font_style の normal (太字と斜体の取り消し) を、同じ要素に最初に適用したときだけ有効にする。
// 2 回目からは、normal_italic でも周囲の太字がそのまま残る。
func (c *Converter) restyle(kind, name string, style textStyle) textStyle {
	if len(style.styles) > 0 && style.styles[0] == "normal" {
		key := styleKey{kind, name, c.draftDepth}
		if c.normalUsed[key] {
			style.styles = style.styles[1:]
		}
		c.normalUsed[key] = true
	}
	return style
}

// buildTextStyles は、タグとロールの書式をテーマから作ります。
func (c *Converter) buildTextStyles() {
	c.tagStyles = map[string]textStyle{
		"button": c.boxedStyle("button"),
		"code":   c.boxedStyle("codespan"),
		"kbd":    c.boxedStyle("kbd"),
		"link":   c.linkStyle(),
		"mark":   c.markStyle(),
		"menu":   c.fontStyle("menu"),
	}
	if kbd := c.tagStyles["kbd"]; kbd.family == "" {
		kbd.family = c.theme.Str("codespan_font_family")
		c.tagStyles["kbd"] = kbd
	}
	c.buildRoleStyles()
}

// themeColor はテーマの色を返します。設定がなければ nil を返します。
func (c *Converter) themeColor(key string) *clr {
	if v := c.theme.Get(key); v != nil {
		color := toClr(v)
		return &color
	}
	return nil
}

// themeNumber はテーマの数値を返します。設定がなければ nil を返します。
func (c *Converter) themeNumber(key string) *optional {
	if v, ok := c.theme.Num(key); ok {
		return &optional{v, true}
	}
	return nil
}

// fontStyle は、カテゴリーに設定された文字の書式を返します。
func (c *Converter) fontStyle(category string) textStyle {
	t := c.theme
	return textStyle{
		color:  c.themeColor(category + "_font_color"),
		family: t.Str(category + "_font_family"),
		size:   t.Get(category + "_font_size"),
		styles: textStyles(t.Str(category+"_font_style"), ""),
	}
}

// boxedStyle は、背景と枠線のあるカテゴリーの書式を返します。
func (c *Converter) boxedStyle(category string) textStyle {
	s := c.fontStyle(category)
	s.bg = c.themeColor(category + "_background_color")
	if s.borderWidth = c.themeNumber(category + "_border_width"); s.borderWidth != nil {
		if s.borderColor = c.themeColor(category + "_border_color"); s.borderColor == nil {
			s.borderColor = c.baseBorderColor()
		}
	}
	if s.bg != nil || s.borderWidth != nil {
		s.borderOffset = c.themeNumber(category + "_border_offset")
		s.borderRadius = c.themeNumber(category + "_border_radius")
	}
	s.centered = s.borderOffset != nil
	return s
}

func (c *Converter) baseBorderColor() *clr {
	color := c.themeClr("base_border_color")
	return &color
}

func (c *Converter) linkStyle() textStyle {
	t := c.theme
	s := c.fontStyle("link")
	s.styles = textStyles(t.Str("link_font_style"), t.Str("link_text_decoration"))
	s.decorationColor = c.themeColor("link_text_decoration_color")
	s.decorationWidth = c.themeNumber("link_text_decoration_width")
	if s.bg = c.themeColor("link_background_color"); s.bg != nil {
		s.borderOffset = c.themeNumber("link_border_offset")
	}
	s.centered = s.borderOffset != nil
	return s
}

func (c *Converter) markStyle() textStyle {
	s := textStyle{color: c.themeColor("mark_font_color"), styles: textStyles(c.theme.Str("mark_font_style"), "")}
	if s.bg = c.themeColor("mark_background_color"); s.bg != nil {
		s.borderOffset = c.themeNumber("mark_border_offset")
	}
	s.centered = s.borderOffset != nil
	return s
}

// buildRoleStyles は、テーマの role_ で始まるキーからロールの書式を作り、既定のロールを補います。
func (c *Converter) buildRoleStyles() {
	t := c.theme
	c.roleStyles = map[string]textStyle{}
	for _, key := range t.Keys() {
		name, ok := strings.CutPrefix(key, "role_")
		if !ok {
			continue
		}
		if role, property, ok := strings.Cut(name, "_"); ok {
			style := c.roleStyles[role]
			if c.setRoleProperty(&style, role, property) {
				c.roleStyles[role] = style
			}
		}
	}
	defaults := map[string]textStyle{
		"line-through": {styles: []string{"line-through"}},
		"underline":    {styles: []string{"underline"}},
		"big":          {size: c.relativeSize("base_font_size_large", "1.1667em")},
		"small":        {size: c.relativeSize("base_font_size_small", "0.8333em")},
	}
	for role, style := range defaults {
		if _, ok := c.roleStyles[role]; !ok {
			c.roleStyles[role] = style
		}
	}
}

// setRoleProperty は、テーマのキー role_<ロール>_<項目> の値を書式に設定します。知らない項目なら false を返します。
func (c *Converter) setRoleProperty(s *textStyle, role, property string) bool {
	t, key := c.theme, "role_"+role+"_"+property
	color := func() *clr {
		// 値が null なら、周囲の色を取り消す
		v := toClr(t.Get(key))
		return &v
	}
	switch property {
	case "font_color":
		s.color = color()
	case "font_family":
		s.family = t.Str(key)
	case "font_size":
		s.size = t.Get(key)
	case "font_style", "text_decoration":
		s.styles = textStyles(t.Str("role_"+role+"_font_style"), t.Str("role_"+role+"_text_decoration"))
		s.reset = s.styles == nil
	case "text_decoration_color":
		s.decorationColor = color()
	case "text_decoration_width":
		s.decorationWidth = c.themeNumber(key)
	case "text_transform":
		s.transform = t.Str(key)
	case "background_color":
		s.bg = color()
	case "border_color":
		s.borderColor = color()
	case "border_offset":
		s.borderOffset = c.themeNumber(key)
	case "border_radius":
		s.borderRadius = c.themeNumber(key)
	case "border_width":
		s.borderWidth = c.themeNumber(key)
		if !t.Has("role_" + role + "_border_color") {
			s.borderColor = c.baseBorderColor()
		}
	default:
		return false
	}
	return true
}

// relativeSize は、テーマのキーに設定された文字の大きさを、基本の大きさに対する倍率で返します。
func (c *Converter) relativeSize(key, fallback string) string {
	size, ok := c.theme.Num(key)
	if !ok {
		return fallback
	}
	ratio := size / c.theme.Float("base_font_size", 12)
	return theme.FormatNumber(math.Round(ratio*1e5)/1e5) + "em"
}

// textStyles は、font_style と text_decoration の値を、断片に加える書式の並びにします。加えるものがなければ nil を返します。
func textStyles(fontStyle, decoration string) (styles []string) {
	switch fontStyle {
	case "bold", "italic":
		styles = []string{fontStyle}
	case "bold_italic", "normal_italic":
		styles = strings.Split(fontStyle, "_")
	}
	if slices.Contains([]string{"underline", "line-through"}, decoration) {
		styles = append(styles, decoration)
	}
	return styles
}
