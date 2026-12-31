package converter

import (
	"path"
	"strings"
)

// admonitionIcon は注記ブロックのアイコンの設定です。
type admonitionIcon struct {
	name, image string
	color       clr
	// size はフォントアイコン、width は画像アイコンのために確保するラベルの幅です。scale を掛けた大きさで描きます。
	size, width, scale float64
}

var defaultAdmonitionIcons = map[string]admonitionIcon{
	"caution":   {name: "fas-fire", color: hexClr("BF3400")},
	"important": {name: "fas-exclamation-circle", color: hexClr("BF0000")},
	"note":      {name: "fas-info-circle", color: hexClr("19407C")},
	"tip":       {name: "far-lightbulb", color: hexClr("111111")},
	"warning":   {name: "fas-exclamation-triangle", color: hexClr("BF6900")},
}

func (c *Converter) admonitionIcon(kind string) admonitionIcon {
	icon := defaultAdmonitionIcons[kind]
	icon.size, icon.width, icon.scale = 36, 36, 2.0/3
	custom, _ := c.theme.Get("admonition_icon_" + kind).(map[string]any)
	if name, ok := custom["name"]; ok {
		icon.name, _ = name.(string)
	}
	if name, _ := custom["name"].(string); name != "" {
		if _, _, ok := c.splitIconSet(name); !ok {
			c.logf("INFO", "%s admonition in theme uses icon from deprecated fa icon set; use fas, far, or fab instead", kind)
		}
	}
	icon.image, _ = custom["image"].(string)
	if v := toClr(custom["stroke_color"]); v.set {
		icon.color = v
	}
	for key, field := range map[string]*float64{"size": &icon.size, "width": &icon.width, "scale": &icon.scale} {
		if v := custom[key]; v != nil {
			*field = toF(v)
		}
	}
	if icon.name == "" {
		icon.name = defaultAdmonitionIcons["note"].name
	}
	return icon
}

// admonitionLabel は注記ブロックの左側に置くラベル (アイコンまたは文字列) です。
type admonitionLabel struct {
	kind, text string
	// width はラベルのために確保する幅です。
	width float64
	// size はフォントアイコンの大きさ、または画像アイコンの幅です。
	size  float64
	color clr
	// set と glyph はフォントアイコン、image は画像アイコンの内容です。
	set, glyph    string
	image         string
	align, valign string
}

func (l *admonitionLabel) fonts() []fontCat {
	return []fontCat{{"admonition_label", -1}, {"admonition_label_" + l.kind, -1}}
}

func (c *Converter) admonitionLabel(node *Block) *admonitionLabel {
	t := c.theme
	l := &admonitionLabel{kind: node.Attr("name"), text: sanitize(node.Attr("textlabel")),
		align: t.StrOr("admonition_label_text_align", "center"), valign: t.StrOr("admonition_label_vertical_align", "middle")}
	if l.valign == "middle" {
		l.valign = "center"
	}
	if icons, ok := node.Doc.Attributes["icons"]; ok {
		icon := c.admonitionIcon(l.kind)
		if icons == "font" && !node.HasAttr("icon") {
			if l.set, l.glyph, ok = c.resolveIcon(icon.name); ok {
				l.width, l.size, l.color = icon.size, icon.size*icon.scale, icon.color
			} else {
				c.logf("WARN", "%s is not a valid icon name", icon.name)
			}
		} else if l.image = c.admonitionIconImage(node, l.kind, icon.image); l.image != "" {
			l.width, l.size = icon.width, icon.width*icon.scale
		}
	}
	if l.glyph == "" && l.image == "" {
		c.themeFontCascade(l.fonts(), func() { l.width = c.renderedWidthOfString(transformPlain(l.text, c.textTransform)) })
	}
	l.width = max(l.width, t.Float("admonition_label_min_width", 0))
	return l
}

// admonitionIconImage は画像アイコンの場所を返します (使えなければ警告を出し、空文字列を返します)。
func (c *Converter) admonitionIconImage(node *Block, kind, themed string) string {
	doc := node.Doc
	icon, custom := node.Attrs["icon"]
	var target, p string
	if !custom && themed != "" {
		target = c.applySubsDiscretely(doc, themed, subsOpts{attributesOnly: true, fromTheme: true})
		p = c.resolveImagePath(node, target, c.themeBase())
	} else {
		if !custom {
			icon = kind
		}
		if path.Ext(icon) == "" {
			icon += "." + c.rootDoc(doc).AttrOr("icontype", "png")
		}
		target = c.iconURI(doc, icon)
		p = c.resolveImagePath(node, target, imageBase{})
	}
	if c.readable(p) {
		return p
	}
	what := ""
	if !custom {
		what = " for " + strings.ToUpper(kind)
	}
	if p == "" {
		p = target
	}
	c.logf("WARN", "admonition icon image%s not found or not readable: %s", what, p)
	return ""
}

func (c *Converter) convertAdmonition(node *Block) {
	t := c.theme
	label := c.admonitionLabel(node)
	padding := c.themePadding("admonition_padding")
	labelPadding := padding
	if t.Get("admonition_label_padding") != nil {
		labelPadding = c.themePadding("admonition_label_padding")
	}
	c.arrangeBlock(node, func(ext *extent) {
		c.addDestForBlock(node)
		c.inkBox("admonition", ext, boxOpts{})
		c.padBox([4]float64{0, padding[1], 0, labelPadding[3]}, nil, func() {
			if ext != nil {
				height := c.cursor()
				if ext.singlePage() {
					height = ext.fromCursor - ext.toCursor
				}
				ruleColor := c.resolveThemeColor("admonition_column_rule_color", c.themeClr("base_border_color"), clr{})
				if width := t.Float("admonition_column_rule_width", 0); width > 0 && ruleColor.set {
					c.eachPage(ext, func(top, height float64, _, _ bool) {
						x := c.left + label.width + labelPadding[1]
						c.strokeRule(ruleColor, width, t.Str("admonition_column_rule_style"), x, top, x, top-height)
					})
				}
				c.float(func() { c.inkAdmonitionLabel(label, area{c.left, c.y, label.width, height}) })
			}
			c.padBox([4]float64{padding[0], 0, padding[2], label.width + labelPadding[1] + padding[3]}, node, func() {
				if node.HasTitle() {
					c.inkCaption(node.Title(), captionOpts{category: "admonition"})
				}
				c.themeFont("admonition", -1, func() { c.traverse(node) })
			})
		})
	})
	c.marginAfter("block", node)
}

func (c *Converter) inkAdmonitionLabel(l *admonitionLabel, box area) {
	switch {
	case l.glyph != "":
		c.inkAdmonitionGlyph(l, box)
		return
	case l.image != "":
		err := c.inkAdmonitionImage(l, box)
		if err == nil {
			return
		}
		c.logf("WARN", "could not embed admonition icon image: %s; %v", l.image, err)
	}
	c.themeFontCascade(l.fonts(), func() {
		frags := []frag{{text: transformPlain(l.text, c.textTransform)}}
		if l.image != "" {
			// 画像の代わりに表示する場合は、確保してある幅に収まるように縮小する
			if width := c.renderedWidthOfString(frags[0].text); width > l.width {
				c.fontSize = c.fontSize * l.width / width
			}
		}
		lm := c.calcLineMetrics(1)
		o := textOpts{align: l.align, valign: l.valign, leading: lm.leading, shrinkToFit: true, noCharWrap: true}
		if l.valign == "center" {
			height := c.heightOfFragments(frags, l.width, textOpts{leading: lm.leading}) + lm.padTop + lm.padBottom
			if d := (box.h - height) * 0.5; d > 0 {
				box.top -= d
				box.h -= d
			}
			o.valign = "top"
		}
		c.drawTextBox(frags, box.x, box.top-lm.padTop, box.w, box.h-lm.padTop, o)
	})
}

// inkAdmonitionGlyph はアイコンフォントの文字をラベルとして配置します。アイコンの形は正方形とみなします。
func (c *Converter) inkAdmonitionGlyph(l *admonitionLabel, box area) {
	saved := c.saveFont()
	defer c.restoreFont(saved)
	c.fontFamily, c.fontBold, c.fontItalic = l.set, false, false
	height := min(l.size, box.h)
	c.fontSize = height
	// 文字の描画高さがアイコンの大きさを超える場合は縮小する
	font := c.currentFont()
	if rendered := ascender(font, height) + descender(font, height); rendered > height {
		c.fontSize = height / rendered * height
	}
	valign := l.valign
	if valign == "center" {
		valign = "top"
		if d := (box.h - height) * 0.5; d > 0 {
			box.top -= d
			box.h -= d
		}
	}
	f := frag{text: l.glyph, color: l.color}
	if !f.color.set {
		f.color = c.fontColor
	}
	c.drawTextBox([]frag{f}, box.x, box.top, box.w, box.h, textOpts{align: l.align, valign: valign})
}

func (c *Converter) inkAdmonitionImage(l *admonitionLabel, box area) error {
	li, err := c.loadImage(l.image, imageFormat(l.image, nil))
	if err != nil {
		return err
	}
	bounds := [2]float64{box.w, box.h}
	im := c.sizeImageWithin(li, l.size, bounds)
	if li.svg != nil {
		im = c.sizeSVG(li, l.size, box.h, bounds)
	}
	if im.h > box.h {
		im.fitHeight(box.h)
	}
	at := alignedArea(im, box, l.align, l.valign, 0)
	return c.inkImage(im, at.x, at.top)
}
