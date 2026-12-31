package converter

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
)

var bullets = map[string]string{"disc": "•", "circle": "◦", "square": "▪", "none": ""}

var ballotBox = map[string]string{"checked": "☑", "unchecked": "☐"}

// listNumeral は番号付きリストの現在の番号です。kind は番号の種類を表します。
type listNumeral struct {
	kind  string // "int" "roman" "text" (英字とギリシャ文字) "none" (番号の位置だけ空ける) "nil" (番号なし)
	n     int
	text  string
	upper bool
}

func (n listNumeral) String() string {
	switch n.kind {
	case "int":
		return strconv.Itoa(n.n)
	case "roman":
		if n.n < 1 {
			return strconv.Itoa(n.n)
		}
		if n.upper {
			return toRoman(n.n)
		}
		return strings.ToLower(toRoman(n.n))
	}
	return n.text
}

// advance は番号を 1 つ進めます。reversed なら 1 つ戻します。
func (n *listNumeral) advance(reversed bool) {
	switch {
	case n.kind == "text" && reversed:
		n.text = previousText(n.text)
	case n.kind == "text":
		n.text = nextText(n.text)
	case reversed:
		n.n--
	default:
		n.n++
	}
}

// nextText は z の次を aa とするように、文字の番号を 1 つ進めます。
func nextText(s string) string {
	if v, err := strconv.Atoi(s); err == nil {
		return strconv.Itoa(v + 1)
	}
	r := []rune(s)
	for i := len(r) - 1; i >= 0; i-- {
		switch r[i] {
		case 'z':
			r[i] = 'a'
		case 'Z':
			r[i] = 'A'
		default:
			r[i]++
			return string(r)
		}
	}
	return string(r[0]) + string(r)
}

// previousText は文字の番号を 1 つ戻します。a の前は 0 で、その前は負の数になります。
func previousText(s string) string {
	if v, err := strconv.Atoi(s); err == nil {
		return strconv.Itoa(v - 1)
	}
	r := []rune(s)
	for i := len(r) - 1; i >= 0; i-- {
		switch r[i] {
		case 'a', 'A', 'α':
			if len(r) == 1 {
				return "0"
			}
			if i == 0 {
				return string(r[1:])
			}
			r[i] += 'z' - 'a'
		default:
			r[i]--
			return string(r)
		}
	}
	return string(r)
}

// listLevel は順序付き・順序なしリストの中での入れ子の深さを返します。
func listLevel(node *Block) int {
	level := 1
	for p := node.Parent; p != nil; p = p.Parent {
		if p.Context == "ulist" || p.Context == "olist" {
			level++
		}
	}
	return level
}

func firstNumeral(style string) listNumeral {
	switch style {
	case "loweralpha":
		return listNumeral{kind: "text", text: "a"}
	case "upperalpha":
		return listNumeral{kind: "text", text: "A"}
	case "lowergreek":
		return listNumeral{kind: "text", text: "α"}
	case "lowerroman":
		return listNumeral{kind: "roman", n: 1}
	case "upperroman":
		return listNumeral{kind: "roman", n: 1, upper: true}
	case "unstyled", "unnumbered", "no-bullet":
		return listNumeral{kind: "nil"}
	case "none":
		return listNumeral{kind: "none"}
	}
	return listNumeral{kind: "int", n: 1}
}

// marker は箇条書きの記号または番号と、その書式です。
type marker struct {
	text       string
	color      clr
	family     string
	size       float64
	style      string
	lineHeight float64
}

// applyTheme はテーマの prefix で始まるキーの書式を適用します。prefixes は優先する順に並べます。
func (m *marker) applyTheme(c *Converter, prefixes ...string) {
	get := func(name string) any {
		for _, prefix := range prefixes {
			if v := c.theme.Get(prefix + name); v != nil {
				return v
			}
		}
		return nil
	}
	if v := get("_font_color"); v != nil {
		m.color = toClr(v)
	}
	if v, ok := get("_font_family").(string); ok {
		m.family = v
	}
	if v := get("_font_size"); v != nil {
		m.size = c.resolveSize(v, c.fontSize)
	}
	if v, ok := get("_font_style").(string); ok {
		m.style = v
	}
	if v, ok := get("_line_height").(float64); ok {
		m.lineHeight = v
	}
}

// itemMarker はリスト項目の記号または番号を返し、番号を次に進めます。記号がなければ nil を返します。
func (c *Converter) itemMarker(node, list *Block) *marker {
	m := &marker{color: c.fontColor, family: c.fontFamily, size: c.fontSize, lineHeight: c.baseLineHeight}
	if v := c.theme.Get("list_marker_font_color"); v != nil {
		m.color = toClr(v)
	}
	if list.Context == "ulist" {
		kind := c.listBullets[len(c.listBullets)-1]
		content := bullets[kind]
		if kind == "checkbox" {
			if !node.HasAttr("checkbox") {
				return nil
			}
			kind = "unchecked"
			if node.HasAttr("checked") {
				kind = "checked"
			}
			content = ballotBox[kind]
		}
		if kind == "" {
			return nil
		}
		m.text = c.theme.StrOr("ulist_marker_"+kind+"_content", content)
		m.applyTheme(c, "ulist_marker_"+kind, "ulist_marker")
		return m
	}
	num := &c.listNumerals[len(c.listNumerals)-1]
	if num.kind == "nil" || num.kind == "none" {
		return nil
	}
	m.text = num.String() + "."
	if list.Context == "olist" {
		if list.Style == "decimal" && num.n > -10 && num.n < 10 {
			m.text = fmt.Sprintf("%02d.", num.n)
			if num.n < 0 {
				m.text = fmt.Sprintf("%03d.", num.n)
			}
		}
		m.applyTheme(c, "olist_marker")
	}
	num.advance(list.Context == "olist" && list.Option("reversed"))
	return m
}

// legacyIconFont は旧来の fa フォントの記号を含む、現在のアイコンフォントを探します。
func (c *Converter) legacyIconFont(glyph string) string {
	c.logf("INFO", "deprecated fa icon set found in theme; use fas, far, or fab instead")
	for _, set := range fontAwesomeIconSets {
		for _, v := range c.iconLegend(set) {
			if v == glyph {
				return set
			}
		}
	}
	return "fas"
}

// inkMarker は項目の本文の左側に記号または番号を描画します。
func (c *Converter) inkMarker(m *marker) {
	if m.family == "fa" {
		m.family = c.legacyIconFont(m.text)
	}
	gap := c.renderedWidthOfString("x")
	defer c.restoreFont(c.saveFont())
	c.fontFamily, c.fontSize = m.family, m.size
	c.setFontStyle(cmp.Or(m.style, "normal"))
	frags := []frag{{text: m.text, color: m.color}}
	// 幅は字間調整なしで測り、描画時だけ字間を詰める
	width := c.renderedWidthOfString(m.text)
	lm := c.calcLineMetrics(m.lineHeight)
	height := c.heightOfTypesetText(m.text, prose{lineHeight: m.lineHeight, singleLine: true, noNormalize: true})
	offset := width + gap
	if c.renderedWidthOfString("x") == gap {
		// 先頭の文字には字間が付かないため、その分を右に戻す。本家は記号と本文のフォントが同じ幅のときだけ補正する
		offset += markerCharSpacing
	}
	c.float(func() {
		if c.media == "prepress" && c.cursor() < height {
			c.advancePage()
		}
		c.drawMarker(frags, -offset, width, lm, textOpts{align: "right", charSpacing: markerCharSpacing, singleLine: true, leading: lm.leading})
	})
}

// drawMarker は、左端から offset の位置に項目の記号を描画します。残りの高さに収まらないときは次のページに描画します。
func (c *Converter) drawMarker(frags []frag, offset, width float64, lm lineMetrics, o textOpts) {
	box := c.newTextBox(frags, 0, 0, width, unlimitedHeight, o)
	box.render(false)
	if c.cursor()-lm.padTop+0.0001 < box.textHeight() && !c.atPageTop() {
		c.advancePage()
	}
	c.drawTextBox(frags, c.left+offset, c.y-lm.padTop, width, 0, o)
}

const markerCharSpacing = -0.5
