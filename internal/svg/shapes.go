package svg

import (
	"errors"
	"math"
	"slices"
	"strings"
)

// parse は要素の属性を読み取り、外接矩形と描画内容を決めます。
func (e *element) parse() error {
	switch e.kind {
	case kindRoot:
		e.st.viewport = e.d.size
	case kindContainer:
		if e.name() == "symbol" && !e.st.insideUse || e.name() == "defs" {
			e.hide()
		}
	case kindAnchor:
		if href, ok := e.href(); ok && strings.TrimSpace(href) != "" {
			e.st.anchor = href
		}
	case kindClipPath:
		e.st.insideClip = true
		e.st.opacity, e.st.lastFill, e.st.lastStroke = 1, 1, 1
		e.hide()
	case kindMarker, kindMask:
		e.hide()
	case kindViewport:
		return e.parseViewport()
	case kindUse:
		return e.parseUse()
	case kindImage:
		return e.parseImage()
	case kindGradient:
		return e.parseGradient()
	case kindPattern:
		return e.parsePattern()
	case kindText:
		return e.parseText()
	case kindTextComponent:
		e.parseTextComponent()
	case kindTextPath:
		return e.parseTextPath()
	default:
		return e.parseShape()
	}
	return nil
}

func (e *element) clipsOverflow() bool {
	v := e.cp().str(pOverflow)
	return v == "hidden" || v == "scroll"
}

func (e *element) parseViewport() error {
	size := func(name string) string {
		for _, attrs := range []map[string]string{e.overrides, e.attrs} {
			if v, ok := attrs[name]; ok && validAttr("length", v) {
				return v
			}
		}
		return "100%"
	}
	e.view = newSizing([2]float64{e.st.viewport.viewWidth, e.st.viewport.viewHeight}, func(name string) (string, bool) {
		if name == "width" || name == "height" {
			return size(name), true
		}
		v, ok := e.attrs[name]
		return v, ok
	})
	e.view.calculate()
	if e.view.negative() {
		return errors.New("Invalid attributes on tag " + e.name() + "; skipping tag")
	}
	if e.view.invalid() {
		return errSkip
	}
	e.pos = [2]float64{e.xLen(e.attrOr("x", "0")), e.yLen(e.attrOr("y", "0"))}
	e.st.viewport = e.view
	return nil
}

func (e *element) parseShape() error {
	switch e.kind {
	case kindCircle:
		if err := e.require("r"); err != nil {
			return err
		}
		r := e.dLen(e.attrs["r"])
		return e.ellipse(r, r, "circle", r)
	case kindEllipse:
		if err := e.require("rx", "ry"); err != nil {
			return err
		}
		rx, ry := e.xLen(e.attrs["rx"]), e.yLen(e.attrs["ry"])
		return e.ellipse(rx, ry, "ellipse", rx, ry)
	case kindRect:
		return e.parseRect()
	case kindLine:
		e.cp().v[pFill] = &paint{}
		e.commands = []pathCommand{
			{op: 'M', to: point{e.xLen(e.attrOr("x1", "0")), e.yLen(e.attrOr("y1", "0"))}},
			{op: 'L', to: point{e.xLen(e.attrOr("x2", "0")), e.yLen(e.attrOr("y2", "0"))}},
		}
	case kindPolyline, kindPolygon:
		if err := e.require("points"); err != nil {
			return err
		}
		points := e.parsePoints(e.attrs["points"])
		if len(points) == 0 {
			return errSkip
		}
		for i, p := range points {
			op := byte('L')
			if i == 0 {
				op = 'M'
			}
			e.commands = append(e.commands, pathCommand{op: op, to: p})
		}
		if e.kind == kindPolygon {
			e.commands = append(e.commands, pathCommand{op: 'Z', to: points[0]})
		}
	case kindPath:
		if err := e.require("d"); err != nil {
			return err
		}
		commands, ok, err := parsePath(e.attrs["d"])
		if err != nil {
			return err
		}
		if !ok {
			e.d.issue("Invalid path data; rendering the path up to the error")
		}
		e.commands = commands
	}
	e.bbox = e.pathBounds()
	e.draw = func() {
		e.drawPath()
		e.drawMarkers()
	}
	return nil
}

func (e *element) ellipse(rx, ry float64, op string, radii ...float64) error {
	x, y := e.xLen(e.attrOr("cx", "0")), e.yPos(e.attrOr("cy", "0"))
	if err := e.requirePositive(rx, ry); err != nil {
		return err
	}
	e.bbox = &box{x - rx, y + ry, x + rx, y - ry}
	e.draw = func() { e.op(op, append([]float64{x, y}, radii...)...) }
	return nil
}

func (e *element) parseRect() error {
	if err := e.require("width", "height"); err != nil {
		return err
	}
	x, y := e.xLen(e.attrOr("x", "0")), e.yPos(e.attrOr("y", "0"))
	w, h := e.xLen(e.attrs["width"]), e.yLen(e.attrs["height"])
	if err := e.requirePositive(w, h); err != nil {
		return err
	}
	e.bbox = &box{x, y, x + w, y - h}
	rxAttr, hasX := e.attrs["rx"]
	ryAttr, hasY := e.attrs["ry"]
	if !hasX && !hasY {
		e.draw = func() { e.op("rect", x, y, w, h) }
		return nil
	}
	rx, ry := e.xLen(rxAttr), e.yLen(ryAttr)
	if !hasX {
		rx = ry
	} else if !hasY {
		ry = rx
	}
	rx, ry = clamp(rx, 0, w/2), clamp(ry, 0, h/2)
	if rx == ry {
		e.draw = func() { e.op("rounded_rect", x, y, w, h, rx) }
		return nil
	}
	e.draw = func() {
		x2, y2 := x+w, y-h
		corner := func(cx, cy, from, to float64) {
			for _, s := range arcToCurves(cx, cy, rx, ry, from, to, 0) {
				e.op("curve", s.c1.x, s.c1.y, s.c2.x, s.c2.y, s.to.x, s.to.y)
			}
		}
		e.op("move", x+rx, y)
		e.op("line", x2-rx, y)
		corner(x2-rx, y-ry, math.Pi/2, 0)
		e.op("line", x2, y2+ry)
		corner(x2-rx, y2+ry, 0, -math.Pi/2)
		e.op("line", x+rx, y2)
		corner(x+rx, y2+ry, -math.Pi/2, -math.Pi)
		e.op("line", x, y-ry)
		corner(x+rx, y-ry, math.Pi, math.Pi/2)
		e.op("close")
	}
	return nil
}

func (e *element) parsePoints(s string) []point {
	values, rest := scanNumbers(s)
	if strings.Trim(rest, " \t\r\n,") != "" {
		e.d.issue("points attribute has an invalid number; ignoring it and the rest")
	}
	if len(values)%2 == 1 {
		e.d.issue("points attribute has an odd number of points; ignoring the last one")
	}
	var out []point
	for i := 0; i+1 < len(values); i += 2 {
		out = append(out, point{values[i], values[i+1]})
	}
	return out
}

// flip は SVG の座標を、y 軸が上向きの座標に変換します。
func (e *element) flip(p point) (float64, float64) { return p.x, e.d.size.outHeight - p.y }

func (e *element) pathBounds() *box {
	if len(e.commands) == 0 {
		return nil
	}
	x, y := e.flip(e.commands[0].to)
	b := box{x, y, x, y}
	for _, c := range e.commands[1:] {
		x, y = e.flip(c.to)
		b.left, b.right = min(b.left, x), max(b.right, x)
		b.bottom, b.top = min(b.bottom, y), max(b.top, y)
	}
	return &b
}

func (e *element) drawPath() {
	for _, c := range e.commands {
		x, y := e.flip(c.to)
		switch c.op {
		case 'M':
			e.op("move", x, y)
		case 'L':
			e.op("line", x, y)
		case 'Z':
			e.op("close")
		case 'C':
			x1, y1 := e.flip(c.c1)
			x2, y2 := e.flip(c.c2)
			e.op("curve", x1, y1, x2, y2, x, y)
		}
	}
}

func (e *element) drawMarkers() {
	n := len(e.commands)
	if n == 0 {
		return
	}
	angles := pathAngles(e.commands)
	place := func(id propID, from, to int) {
		marker := e.reference(id, "marker")
		for i := from; marker != nil && i < to; i++ {
			marker.placeMarker(e, e.commands[i].to, angles[i])
		}
	}
	place(pMarkerStart, 0, 1)
	place(pMarkerMid, 1, n-1)
	place(pMarkerEnd, n-1, n)
}

// placeMarker は図形 target の頂点にマーカーを描く命令を、target の命令の最後に追加します。
func (e *element) placeMarker(target *element, at point, angle float64) {
	size := newSizing([2]float64{}, func(name string) (string, bool) { v, ok := e.attrs[name]; return v, ok })
	size.docWidth, size.docHeight = e.attrOr("markerWidth", "3"), e.attrOr("markerHeight", "3")
	size.calculate()
	if size.invalid() {
		percent := func(name string) bool {
			v := strings.TrimSpace(e.attrs[name])
			return strings.HasSuffix(v, "%") && leadingFloat(v) != 0
		}
		if percent("markerWidth") || percent("markerHeight") {
			e.d.issue("<marker> with a percentage markerWidth or markerHeight is not supported")
		} else if size.negative() {
			e.d.issue("<marker> cannot be rendered due to negative sizing information")
		}
		return
	}
	previous := target.cur
	defer func() { target.cur = previous }()
	target.cur = target.base
	target.op("save")
	target.applyTransform()
	if target.applyOpacity() != nil || target.applyClipPath() != nil {
		return
	}
	target.op("transform", 1, 0, 0, 1, at.x, -at.y)
	inner := target.cur
	if orient := strings.TrimSpace(e.attrs["orient"]); orient != "auto" {
		angle, _ = parseAngle(orient)
	}
	if angle != 0 {
		target.enter(&call{op: "rotate", args: []float64{-angle, 0, e.yPos(0.0)}})
	}
	if e.attrs["markerUnits"] != "userSpaceOnUse" {
		target.op("transform", target.st.strokeWidth, 0, 0, target.st.strokeWidth, 0, 0)
	}
	target.op("transform", 1, 0, 0, 1, -e.xLen(e.attrOr("refX", "0"))*size.xScale, e.yLen(e.attrOr("refY", "0"))*size.yScale)
	if e.clipsOverflow() {
		target.op("rect", size.xOffset*size.xScale, e.yPos(size.yOffset*size.yScale), size.outWidth, size.outHeight)
		target.add(&call{op: "clip"})
	}
	target.op("transform", size.xScale, 0, 0, size.yScale, 0, 0)
	st := e.st
	st.lastFill, st.lastStroke = target.st.lastFill, target.st.lastStroke
	content := newElement(e.d, nil, &callList{}, st, kindContainer)
	content.own.compute(&st.props)
	content.parseAndApply()
	content.cur.items = append(content.cur.items, duplicate(e.base.items)...)
	target.cur.items = append(target.cur.items, duplicate(content.base.items)...)
	target.cur = inner
	target.op("restore")
}

// useTarget は <use> が参照する要素です。
type useTarget struct {
	src  *node
	kind kind
}

func (e *element) parseUse() error {
	if e.hidden() {
		return errSkip
	}
	href, ok := e.href()
	if !ok {
		return errors.New("use tag must have an href or xlink:href")
	}
	var target *useTarget
	if id, local := strings.CutPrefix(href, "#"); local {
		if ref := e.d.byID[id]; ref != nil {
			target = &useTarget{ref.src, ref.kind}
		} else if src := e.d.root.find(id); src != nil {
			target = &useTarget{src, tagKind(src.name)}
		}
	} else {
		var err error
		if target, err = e.externalUse(href); err != nil {
			return err
		}
	}
	if target == nil || target.kind == kindUnknown {
		return errors.New("use tag references '" + href + "' which could not be resolved")
	}
	if slices.Contains(e.st.useChain, target.src) || e.src.inside(target.src) {
		return errors.New("use tag references '" + href + "', which contains it")
	}
	e.st.useChain = append(slices.Clone(e.st.useChain), target.src)
	if target.src.name == "symbol" {
		target.kind = kindViewport
	}
	if target.kind == kindTextComponent || target.kind == kindTextPath {
		return errors.New("attempted to <use> a component inside a text element, this is not supported")
	}
	e.st.insideUse = true
	e.use = target
	return nil
}

// externalUse は別の SVG ファイルにある要素を読み込みます。
func (e *element) externalUse(href string) (*useTarget, error) {
	i := strings.LastIndexByte(href, '#')
	if i < 0 {
		return nil, errors.New("use tag with external href must include a fragment identifier")
	}
	ref, id := href[:i], href[i+1:]
	root := e.d.external[ref]
	if root == nil {
		data, err := e.d.load(ref)
		if err != nil {
			return nil, errors.New("use tag could not load external SVG from '" + ref + "': " + err.Error())
		}
		if root, err = parseXML(data); err != nil {
			return nil, errors.New("use tag references external SVG at '" + ref + "' which could not be parsed")
		}
		if isWebURL(ref) {
			e.d.restrictReferences(root, ref)
		}
		for n, decls := range e.d.loadStyles(root) {
			if e.d.styles == nil {
				e.d.styles = map[*node][]declaration{}
			}
			e.d.styles[n] = decls
		}
		e.d.external[ref] = root
	}
	src := root.find(id)
	if src == nil {
		return nil, nil
	}
	return &useTarget{src, tagKind(src.name)}, nil
}

// restrictReferences は、Web から読み込んだ SVG の中の参照を絶対 URL に直します。Web 以外を指す要素は取り除きます。
func (d *Document) restrictReferences(root *node, base string) {
	var visit func(n *node)
	visit = func(n *node) {
		n.children = slices.DeleteFunc(n.children, func(c *node) bool {
			if c.name != "image" && c.name != "use" {
				return false
			}
			for i, a := range c.attrs {
				if a.name != "href" && a.name != "xlink:href" {
					continue
				}
				isData := len(a.value) >= 5 && strings.EqualFold(a.value[:5], "data:")
				resolved := a.value
				if !isData {
					resolved = resolveURL(base, strings.TrimSpace(a.value))
				}
				if isData && c.name == "use" || !isData && !isWebURL(resolved) {
					d.issue("external SVG from '" + base + "' may not reference '" + a.value + "'")
					return true
				}
				c.attrs[i].value = resolved
			}
			return false
		})
		for _, c := range n.elements() {
			visit(c)
		}
	}
	visit(root)
}
