package svg

import (
	"slices"
	"strings"
)

// textComponent は text / tspan / tref / textPath 要素の文字に関する情報です。
type textComponent struct {
	e      *element
	parent *textComponent
	// 文字ごとの位置と回転。given は属性の値、left は配置中にまだ使っていない値
	given, left glyphPositions
	length      *float64 // textLength
	stretch     bool     // lengthAdjust="spacingAndGlyphs"
	face        *typeface
	fallbacks   []*typeface
	built       bool
	children    []textChild
	// textPath の場合の、パスと開始位置
	path  *pathMeasure
	start float64
}

type glyphPositions struct{ x, y, dx, dy, rotate []float64 }

func (p glyphPositions) clone() glyphPositions {
	return glyphPositions{slices.Clone(p.x), slices.Clone(p.y), slices.Clone(p.dx), slices.Clone(p.dy), slices.Clone(p.rotate)}
}

// textChild は文字列 (node) か、入れ子の部品 (component) のどちらかです。
type textChild struct {
	node      *textNode
	component *textComponent
}

type textNode struct {
	owner             *textComponent
	text              string
	leading, trailing bool // 前後に空白があった
	chunks            []*textChunk
}

// textChunk は 1 回の描画命令で書き出す文字列です。
type textChunk struct {
	runs           []textRun
	count          int
	x, y, dx, dy   *float64
	rotate         float64
	width, advance float64 // advance は textLength で調整した後の幅
	fixed          bool
	offset         float64
}

type textRun struct {
	face *typeface
	text string
}

func (e *element) parseText() error {
	root := newElement(e.d, e.src, &callList{}, *e.outer, kindTextComponent)
	root.text = &textComponent{e: root}
	root.process()
	e.text = root.text
	if e.text.built {
		e.text.joinSpaces()
	}
	return nil
}

func (e *element) parseTextComponent() {
	t := e.text
	list := func(name string, convert func(any) float64) []float64 {
		var out []float64
		for _, v := range splitList(strings.TrimSpace(e.attrs[name])) {
			out = append(out, convert(v))
		}
		return out
	}
	t.given = glyphPositions{list("x", e.xLen), list("y", e.yPos), list("dx", e.xLen), list("dy", e.yLen),
		list("rotate", func(v any) float64 { n, _ := parseNumber(v.(string)); return n })}
	if v := e.attrs["textLength"]; strings.ContainsAny(v, "0123456789") {
		n := e.xLen(v)
		t.length = &n
	}
	t.stretch = e.attrs["lengthAdjust"] == "spacingAndGlyphs"
	t.selectFonts()
}

func (e *element) parseTextPath() error {
	href, _ := e.href()
	id, ok := strings.CutPrefix(href, "#")
	if !ok {
		e.d.issue("<textPath> must reference a path element")
		return errSkip
	}
	path := e.d.byID[id]
	if path == nil {
		if src := e.d.root.find(id); src != nil && src.name == "path" {
			path = newElement(e.d, src, &callList{}, e.d.stateInside(nil), kindPath)
			path.process()
		}
	}
	if path == nil || path.kind != kindPath {
		e.d.issue("<textPath> reference '" + href + "' is not a path element")
		return errSkip
	}
	e.text.path = measurePath(path.commands)
	if e.text.path.total <= 0 {
		return errSkip
	}
	if v := strings.TrimSpace(e.attrs["startOffset"]); v != "" {
		e.text.start = toPixels(v, e.text.path.total, e.cp().fontSize)
	}
	e.parseTextComponent()
	return nil
}

func (t *textComponent) selectFonts() {
	e := t.e
	weight, italic := weightName(e.cp().str(pFontWeight)), e.cp().str(pFontStyle) == "italic"
	var faces []*typeface
	for _, name := range append(parseFontFamilies(e.cp().str(pFontFamily)), e.d.opts.FallbackFont) {
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		f := e.d.findFont(name, weight, italic)
		if f != nil && !slices.ContainsFunc(faces, func(o *typeface) bool { return o.font == f.font }) {
			faces = append(faces, f)
		}
	}
	if len(faces) == 0 {
		e.d.issue("Font family '" + e.cp().str(pFontFamily) + "' style '" + e.cp().str(pFontStyle) +
			"' is not a known font, and the fallback font could not be found.")
		t.face = &typeface{font: e.d.opts.CurrentFont}
		return
	}
	t.face = faces[0]
	seen := []string{t.face.family}
	for _, f := range faces[1:] {
		if !slices.Contains(seen, f.family) && slices.Contains(e.d.familyStyles(f.family), "normal") {
			t.fallbacks = append(t.fallbacks, e.d.typeface(f.family, "normal"))
		}
		seen = append(seen, f.family)
	}
}

func (e *element) buildTextChildren() {
	t := e.text
	t.built = true
	nodes := e.src.children
	if e.name() == "tref" {
		nodes = nil
		href, _ := e.href()
		var ref *node
		if id, ok := strings.CutPrefix(href, "#"); ok {
			ref = e.d.root.find(id)
		}
		if ref == nil {
			e.d.issue("tref tag references '" + href + "' which could not be resolved")
		} else {
			nodes = ref.textNodes()
		}
	}
	for _, n := range nodes {
		if n.name == "" {
			t.children = append(t.children, textChild{node: t.newNode(n.text)})
			continue
		}
		if !n.isSVG() {
			continue
		}
		switch n.name {
		case "tspan", "tref":
			t.addComponent(n, kindTextComponent)
		case "textPath":
			t.addComponent(n, kindTextPath)
		case "title", "desc", "metadata":
		case "a", "altGlyph":
			e.d.issue("Unsupported tag '" + n.name + "' inside text tag; ignoring")
		default:
			if !slices.Contains(reportedByParent, n.name) {
				e.d.issue("Unknown tag '" + n.name + "' inside text tag; ignoring")
			}
		}
	}
}

// textNodes は title などを除く、内側のすべての文字データを返します。
func (n *node) textNodes() []*node {
	var out []*node
	for _, c := range n.children {
		switch c.name {
		case "":
			out = append(out, c)
		case "title", "desc", "metadata":
		default:
			out = append(out, c.textNodes()...)
		}
	}
	return out
}

func (t *textComponent) addComponent(src *node, k kind) {
	child := newElement(t.e.d, src, &callList{}, t.e.st, k)
	child.text = &textComponent{e: child, parent: t}
	child.process()
	if child.text.built && !child.hidden() {
		t.children = append(t.children, textChild{component: child.text})
	}
}

func (t *textComponent) newNode(s string) *textNode {
	if t.e.st.preserveSpace {
		return &textNode{owner: t, text: strings.NewReplacer("\n", " ", "\t", " ").Replace(s)}
	}
	s = strings.NewReplacer("\n", "", "\t", " ").Replace(s)
	n := &textNode{owner: t, leading: strings.HasPrefix(s, " "), trailing: strings.HasSuffix(s, " ")}
	n.text = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '\r' }), " ")
	return n
}

func (t *textComponent) eachNode(fn func(*textNode)) {
	for _, c := range t.children {
		if c.node != nil {
			fn(c.node)
		} else {
			c.component.eachNode(fn)
		}
	}
}

// joinSpaces は、要素の境目にあった空白を前後の文字列に戻します。
func (t *textComponent) joinSpaces() {
	var nodes []*textNode
	t.eachNode(func(n *textNode) { nodes = append(nodes, n) })
	for len(nodes) > 0 && nodes[len(nodes)-1].text == "" {
		nodes = nodes[:len(nodes)-1]
	}
	for len(nodes) > 0 && nodes[0].text == "" {
		nodes = nodes[1:]
	}
	nodes = slices.DeleteFunc(nodes, func(n *textNode) bool { return n.text == "" && !n.leading && !n.trailing })
	for i := 0; i+1 < len(nodes); i++ {
		a, b := nodes[i], nodes[i+1]
		switch {
		case a.text == "":
		case a.trailing:
			a.text += " "
		case b.leading:
			b.text = " " + b.text
		}
	}
}

// 文字間隔などの指定 (指定がなければ 2 番目の戻り値が偽)
func (t *textComponent) spacing(id propID) (float64, bool) {
	v, ok := t.e.cp().v[id].(length)
	return t.e.xLen(v), ok
}

func (t *textComponent) glyphSpacing() float64 {
	kerning, _ := t.spacing(pKerning)
	letter, _ := t.spacing(pLetterSpacing)
	return kerning + letter
}

func (t *textComponent) kerned() bool {
	return t.e.cp().str(pKerning) == "auto" && t.e.cp().str(pFontKerning) != "none"
}

func (t *textComponent) stretchesGlyphs() bool {
	for c := t; c != nil; c = c.parent {
		if c.length != nil {
			return c.stretch
		}
	}
	return false
}

// layOut は文字列を描画単位に分け、それぞれの幅を求めます。
func (t *textComponent) layOut() {
	t.left = t.given.clone()
	for _, c := range t.children {
		if c.node != nil {
			c.node.layOut()
		} else {
			c.component.layOut()
		}
	}
	if t.length == nil {
		return
	}
	flexible, fixed := 0.0, 0.0
	t.eachNode(func(n *textNode) {
		for _, c := range n.chunks {
			fixed += c.offset
			if c.fixed {
				fixed += c.advance
			} else {
				flexible += c.width
			}
		}
	})
	if flexible > 0 {
		factor := max(*t.length-fixed, 0) / flexible
		t.eachNode(func(n *textNode) {
			for _, c := range n.chunks {
				if !c.fixed {
					c.advance, c.fixed = c.width*factor, true
				}
			}
		})
	}
}

func shift(list *[]float64, current **float64) {
	if len(*list) == 0 {
		return
	}
	v := (*list)[0]
	*list = (*list)[1:]
	if *current == nil {
		*current = &v
	}
}

func (n *textNode) layOut() {
	t := n.owner
	n.chunks = nil
	size := t.e.cp().fontSize
	for text := []rune(n.text); len(text) > 0; {
		c := &textChunk{}
		var rotate *float64
		// single は、残りの文字に個別の位置や回転があるため 1 文字ずつ描くことを示す
		single, rotationLeft := false, false
		for comp := t; comp != nil; comp = comp.parent {
			left := &comp.left
			shift(&left.x, &c.x)
			shift(&left.y, &c.y)
			shift(&left.dx, &c.dx)
			shift(&left.dy, &c.dy)
			if len(left.rotate) > 0 {
				v := left.rotate[0]
				if len(left.rotate) > 1 {
					left.rotate = left.rotate[1:]
				}
				if rotate == nil {
					rotate = &v
					single = single || !(len(left.rotate) == 1 && left.rotate[0] == 0)
				}
			}
			single = single || len(left.x)+len(left.y)+len(left.dx)+len(left.dy) > 0 || rotate != nil && *rotate != 0
			rotationLeft = rotationLeft || len(left.rotate) > 1
		}
		if rotate != nil {
			c.rotate = -*rotate
		}
		part := text
		if single {
			part = text[:1]
		}
		c.runs = t.splitRuns(string(part))
		for _, r := range c.runs {
			c.width += r.face.width(r.text, size, t.kerned())
			c.count += len([]rune(r.text))
			word, _ := t.spacing(pWordSpacing)
			c.width += word * float64(strings.Count(r.text, " "))
		}
		c.width += t.glyphSpacing() * float64(max(c.count-1, 0))
		c.advance = c.width
		if c.dx != nil {
			c.offset = max(*c.dx, 0)
		}
		n.chunks = append(n.chunks, c)
		text = text[len(part):]
		if !single && rotationLeft {
			// まとめて描いた文字の分だけ、残りの回転の指定を読み飛ばす
			for comp := t; comp != nil; comp = comp.parent {
				if skip := min(len(part)-1, len(comp.left.rotate)-1); skip > 0 {
					comp.left.rotate = comp.left.rotate[skip:]
				}
			}
		}
	}
}

// splitRuns は文字列を、同じフォントで描ける範囲ごとに分けます。
func (t *textComponent) splitRuns(text string) []textRun {
	var runs []textRun
	for _, r := range text {
		face := t.face
		if !face.font.HasGlyph(r) {
			for _, f := range t.fallbacks {
				if f.font.HasGlyph(r) {
					face = f
					break
				}
			}
		}
		if len(runs) > 0 && runs[len(runs)-1].face == face {
			runs[len(runs)-1].text += string(r)
		} else {
			runs = append(runs, textRun{face, string(r)})
		}
	}
	for i := range runs {
		runs[i].text = t.e.d.opts.Fonts.Encode(runs[i].face.font, runs[i].text)
	}
	return runs
}

// baselineOffset は dominant-baseline などの指定による、ベースラインからのずれを返します。
func (t *textComponent) baselineOffset() float64 {
	baseline := t.e.cp().str(pAlignmentBaseline)
	if baseline == "auto" || baseline == "baseline" {
		baseline = t.e.cp().str(pDominantBaseline)
	}
	size, asc, desc := t.e.cp().fontSize, t.face.ascender(), t.face.descender()
	halfLeading := (size - (asc+desc)*size) / 2
	switch baseline {
	case "middle":
		return -t.face.xHeight(size) / 2
	case "mathematical":
		return -(asc + desc) * size / 2
	case "central":
		return -(asc - desc) * size / 2
	case "hanging":
		return -asc * size
	case "text-before-edge", "before-edge":
		return -asc*size - halfLeading
	case "text-after-edge", "after-edge", "ideographic":
		return desc*size + halfLeading
	}
	return 0
}

func (t *textComponent) baselineShift() float64 {
	size := t.e.cp().fontSize
	switch v := t.e.cp().v[pBaselineShift].(type) {
	case length:
		return v.pixels(size)
	case percentage:
		if t.parent != nil {
			size = t.parent.e.cp().fontSize
		}
		return float64(v) / 100 * size
	case string:
		switch v {
		case "super":
			return t.face.ascender() * size / 1.2
		case "sub":
			return -t.face.ascender() * size / 1.2
		}
	}
	return 0
}
