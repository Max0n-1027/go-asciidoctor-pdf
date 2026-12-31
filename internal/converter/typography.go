package converter

import (
	"fmt"
	"math"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
)

func (c *Converter) currentFont() *pdf.Font {
	return c.fonts.get(c.fontFamily, styleName(c.fontBold, c.fontItalic))
}

func (c *Converter) setFontStyle(style string) {
	switch style {
	case "bold":
		c.fontBold, c.fontItalic = true, false
	case "italic":
		c.fontBold, c.fontItalic = false, true
	case "bold_italic":
		c.fontBold, c.fontItalic = true, true
	case "normal_italic":
		c.fontBold, c.fontItalic = false, true
	case "normal":
		c.fontBold, c.fontItalic = false, false
	}
}

// textDefaults は、下書きに引き継がれず、初期値に戻る文字の設定です。
type textDefaults struct {
	lineHeight       float64
	transform, align string
	kerning          bool
}

type fontState struct {
	family       string
	size         float64
	bold, italic bool
	color        clr
	lineHeight   float64
	transform    string
	kerning      bool
}

func (c *Converter) saveFont() fontState {
	return fontState{c.fontFamily, c.fontSize, c.fontBold, c.fontItalic, c.fontColor, c.baseLineHeight, c.textTransform, c.kerning}
}

func (c *Converter) restoreFont(s fontState) {
	c.fontFamily, c.fontSize, c.fontBold, c.fontItalic = s.family, s.size, s.bold, s.italic
	c.fontColor, c.baseLineHeight, c.textTransform, c.kerning = s.color, s.lineHeight, s.transform, s.kerning
}

// themeFont はテーマのカテゴリに対応するフォント設定を適用して fn を実行します。
// level が 0 以上なら見出しレベル (h1〜h6) 用のキーも参照します。
func (c *Converter) themeFont(category string, level int, fn func()) {
	t := c.theme
	saved := c.saveFont()
	var family, style, transform string
	var size any
	var color any
	var lineHeight, kern any
	scale := false
	if level >= 0 {
		hcat := fmt.Sprintf("%s_h%d", category, level)
		pick := func(suffix string) any {
			if v := t.Get(hcat + suffix); v != nil {
				return v
			}
			return t.Get(category + suffix)
		}
		family, _ = pick("_font_family").(string)
		if family == "" {
			family = t.Str("base_font_family")
		}
		if size = pick("_font_size"); size == nil {
			size = c.rootFontSize
			scale = true
		} else if _, isStr := size.(string); !isStr {
			scale = true
		}
		if style, _ = pick("_font_style").(string); style == "" {
			// レベル別の指定では、周囲の書体を引き継がない
			style = "normal"
		}
		color = pick("_font_color")
		kern = pick("_font_kerning")
		lineHeight = pick("_line_height")
		transform, _ = pick("_text_transform").(string)
	} else {
		family = t.Str(category + "_font_family")
		if family == "" {
			family = c.fontFamily
		}
		if size = t.Get(category + "_font_size"); size == nil {
			size = c.fontSize
		} else if _, isStr := size.(string); !isStr {
			scale = true
		}
		style = t.Str(category + "_font_style")
		color = t.Get(category + "_font_color")
		kern = t.Get(category + "_font_kerning")
		lineHeight = t.Get(category + "_line_height")
		transform = t.Str(category + "_text_transform")
	}
	if color != nil {
		c.fontColor = toClr(color)
	}
	if k, ok := kern.(string); ok {
		c.kerning = k != "none"
	}
	if lh, ok := lineHeight.(float64); ok {
		c.baseLineHeight = lh
	}
	if transform != "" {
		if transform == "none" {
			c.textTransform = ""
		} else {
			c.textTransform = transform
		}
	}
	c.fontFamily = family
	c.fontSize = c.resolveSize(size, c.fontSize)
	if style != "" {
		c.setFontStyle(style)
	}
	if scale {
		c.fontSize *= c.fontScale
	}
	fn()
	c.restoreFont(saved)
}

type fontCat struct {
	name  string
	level int
}

func (c *Converter) themeFontCascade(cats []fontCat, fn func()) {
	seen := map[fontCat]bool{}
	var uniq []fontCat
	for _, cat := range cats {
		if !seen[cat] {
			seen[cat] = true
			uniq = append(uniq, cat)
		}
	}
	var run func(i int)
	run = func(i int) {
		if i == len(uniq) {
			fn()
			return
		}
		c.themeFont(uniq[i].name, uniq[i].level, func() { run(i + 1) })
	}
	run(0)
}

type lineMetrics struct {
	height, leading, padTop, padBottom float64
}

func (c *Converter) calcLineMetrics(lineHeight float64) lineMetrics {
	gap := lineGap(c.currentFont(), c.fontSize)
	h := lineHeight * c.fontSize
	leading := h - c.fontSize
	half := leading / 2
	if lineHeight == math.Trunc(lineHeight) && c.fontSize == math.Trunc(c.fontSize) {
		// 本家では、行の高さとフォントサイズがどちらも整数のとき、整数の割り算になる
		half = math.Floor(half)
	}
	return lineMetrics{height: h, leading: leading, padTop: half + gap, padBottom: half}
}
