package svg

import (
	"errors"
	"math"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
)

// gradient は linearGradient / radialGradient 要素の内容です。座標は SVG の座標系で持ちます。
type gradient struct {
	radial, userSpace bool
	transform         matrix
	spread            string
	from, to          point
	r1, r2            float64
	stops             []stop
}

type stop struct {
	offset  float64
	color   pdf.Color
	opacity float64
}

// shading は特定の図形に合わせたグラデーションです。
type shading struct {
	gradient
	matrix matrix
	box    *box // 線幅を含む図形の範囲
}

// tile は特定の図形に合わせたパターンです。
type tile struct {
	x, y, w, h float64 // y は下端
	transform  matrix
	calls      []*call
}

// paintServer は id が指すグラデーションかパターンを返します。後で定義されるものは先に処理します。
func (d *Document) paintServer(id string) *element {
	if id = strings.TrimSpace(id); id == "" {
		return nil
	}
	if s := d.servers[id]; s != nil {
		return s
	}
	if d.resolving[id] {
		d.issue("gradient or pattern '" + id + "' is in a reference loop")
		return nil
	}
	d.resolving[id] = true
	defer delete(d.resolving, id)
	if src := d.root.find(id); src != nil && src.isSVG() {
		if k := tagKind(src.name); k == kindGradient || k == kindPattern {
			newElement(d, src, &callList{}, d.stateInside(src.parent), k).process()
		}
	}
	return d.servers[id]
}

// stateInside は要素 n の内側に引き継がれる状態を返します。
func (d *Document) stateInside(n *node) state {
	if n == nil {
		st := newState()
		st.viewport = d.size
		return st
	}
	if st, ok := d.ancestors[n]; ok {
		return st
	}
	e := &element{d: d, src: n, st: d.stateInside(n.parent), attrs: map[string]string{}, quiet: true}
	e.extract()
	d.ancestors[n] = e.st
	return e.st
}

// inherited は属性を返します。なければ href が指すグラデーションやパターンの属性を使います。
func (e *element) inherited(name string) string {
	for s := e; s != nil; s = s.template {
		if v, ok := s.attrs[name]; ok {
			return v
		}
	}
	return ""
}

// registerServer は要素をグラデーションやパターンとして登録し、href が指す同じ種類の要素を引き継ぎ元にします。
func (e *element) registerServer() error {
	if _, ok := e.attrs["id"]; !ok {
		return errSkip
	}
	if href, _ := e.href(); strings.HasPrefix(href, "#") {
		if s := e.d.paintServer(href[1:]); s != nil && s.kind == e.kind {
			e.template = s
		}
	}
	return nil
}

func (e *element) addServer() {
	if id := strings.TrimSpace(e.attrs["id"]); e.d.servers[id] == nil {
		e.d.servers[id] = e
	}
}

func (e *element) parseGradient() error {
	if err := e.registerServer(); err != nil {
		return err
	}
	g := &gradient{radial: e.name() == "radialGradient", userSpace: e.inherited("gradientUnits") == "userSpaceOnUse",
		transform: identity, spread: e.inherited("spreadMethod")}
	if v := e.inherited("gradientTransform"); v != "" {
		g.transform = e.parseTransform(v, true)
	}
	or := func(name, def string) string {
		if v := e.inherited(name); v != "" {
			return v
		}
		return def
	}
	portion := func(name string, def float64) float64 { return e.proportionOf(e.inherited(name), def) }
	switch {
	case !g.radial && !g.userSpace:
		g.from = point{portion("x1", 0), portion("y1", 0)}
		g.to = point{portion("x2", 1), portion("y2", 0)}
	case !g.radial:
		g.from = point{e.xLen(or("x1", "0%")), e.yLen(or("y1", "0%"))}
		g.to = point{e.xLen(or("x2", "100%")), e.yLen(or("y2", "0%"))}
	case !g.userSpace:
		g.to = point{portion("cx", 0.5), portion("cy", 0.5)}
		g.from = point{portion("fx", g.to.x), portion("fy", g.to.y)}
		g.r1, g.r2 = portion("fr", 0), portion("r", 0.5)
	default:
		cx, cy := or("cx", "50%"), or("cy", "50%")
		g.to = point{e.xLen(cx), e.yLen(cy)}
		g.from = point{e.xLen(or("fx", cx)), e.yLen(or("fy", cy))}
		g.r1, g.r2 = e.dLen(or("fr", "0%")), e.dLen(or("r", "50%"))
	}
	if g.radial {
		// 焦点は円の内側に収める
		if limit := g.r2 * 0.999; math.Hypot(g.from.x-g.to.x, g.from.y-g.to.y) > limit {
			sin, cos := math.Sincos(math.Atan2(g.from.y-g.to.y, g.from.x-g.to.x))
			g.from = point{g.to.x + limit*cos, g.to.y + limit*sin}
		}
	}
	if g.stops = e.gradientStops(); len(g.stops) == 0 {
		if e.template == nil {
			return errors.New("gradient does not have any valid stops")
		}
		g.stops = e.template.gradient.stops
	}
	e.gradient = g
	e.addServer()
	return errSkip // 参照されるまで何も描画しない
}

func (e *element) gradientStops() []stop {
	var stops []stop
	for _, c := range e.src.svgElements() {
		offset, ok := c.attr("offset")
		if c.name != "stop" || !ok {
			continue
		}
		s := newElement(e.d, c, &callList{}, e.st, kindStop)
		s.process()
		at := 0.0
		if validAttr("number_or_percentage", offset) {
			at = clamp(e.proportionOf(offset, 0), 0, 1)
		}
		if len(stops) > 0 {
			at = max(at, stops[len(stops)-1].offset)
		}
		col, ok := s.cp().v[pStopColor].(color)
		if !ok {
			col, _ = s.cp().v[pColor].(color)
		}
		stops = append(stops, stop{at, col.c, clamp(s.cp().num(pStopOpacity), 0, 1) * col.alpha})
	}
	if len(stops) == 0 {
		return nil
	}
	if first := stops[0]; first.offset > 0 {
		first.offset = 0
		stops = append([]stop{first}, stops...)
	}
	if last := stops[len(stops)-1]; last.offset < 1 {
		last.offset = 1
		stops = append(stops, last)
	}
	return stops
}

// gradientFor は図形 target に合わせたグラデーションを返します。
func (e *element) gradientFor(target *element) *shading {
	s := &shading{gradient: *e.gradient}
	b := target.bbox
	if b != nil {
		width := target.outlineWidth()
		s.box = &box{b.left - width, b.top + width, b.right + width, b.bottom - width}
	}
	height := e.d.size.outHeight
	s.matrix = matrix{1, 0, 0, -1, 0, height}
	if b != nil && !s.userSpace {
		s.matrix = s.matrix.mul(matrix{b.width(), 0, 0, b.height(), b.left, height - b.top})
	}
	s.matrix = s.matrix.mul(s.transform)
	solid := func(opacity float64) *shading {
		last := s.stops[len(s.stops)-1]
		last.opacity *= opacity
		first := last
		first.offset, last.offset = 0, 1
		return &shading{gradient: gradient{to: point{1, 0}, stops: []stop{first, last}}, matrix: identity, box: s.box}
	}
	switch {
	case s.matrix.det() == 0 || !s.matrix.finite():
		return solid(0)
	case s.radial && s.r2 <= 0, !s.radial && s.from == s.to:
		return solid(1)
	}
	return s
}

// outlineWidth は線を描く図形の線幅を返します。
func (e *element) outlineWidth() float64 {
	if e.cp().paint(pStroke).none() {
		return 0
	}
	if v := e.own.v[pStrokeWidth]; v != nil {
		return e.dLen(v)
	}
	return 1
}

func (e *element) parsePattern() error {
	if err := e.registerServer(); err != nil {
		return err
	}
	e.hide()
	e.addServer()
	return nil
}

// patternFor は図形 target に合わせたパターンを返します。描画できない場合は nil を返します。
func (e *element) patternFor(target *element) (*tile, error) {
	or := func(name, def string) string {
		if v := e.inherited(name); v != "" {
			return v
		}
		return def
	}
	b := target.bbox
	t := &tile{transform: identity}
	units := or("patternUnits", "objectBoundingBox")
	if units == "objectBoundingBox" {
		w, h := e.proportionOf(e.inherited("width"), 0), e.proportionOf(e.inherited("height"), 0)
		if b == nil || w <= 0 || h <= 0 {
			return nil, nil
		}
		t.w, t.h = w*b.width(), h*b.height()
		t.x = b.left + e.proportionOf(e.inherited("x"), 0)*b.width()
		t.y = b.top - e.proportionOf(e.inherited("y"), 0)*b.height() - t.h
	} else {
		t.w, t.h = e.xLen(or("width", "0")), e.yLen(or("height", "0"))
		if t.w <= 0 || t.h <= 0 {
			return nil, nil
		}
		t.x = e.xLen(or("x", "0"))
		t.y = e.d.size.outHeight - e.yLen(or("y", "0")) - t.h
	}
	if v := e.inherited("patternTransform"); v != "" {
		t.transform = e.parseTransform(v, true)
	}
	content := e
	for content.template != nil && len(content.src.svgElements()) == 0 {
		content = content.template
	}
	if v := e.inherited("viewBox"); v != "" {
		t.calls = duplicate(content.base.items)
		if vb, ok := parseViewBox(v); ok && vb[2] > 0 && vb[3] > 0 {
			a := newAspect(e.inherited("preserveAspectRatio"), t.w, t.h, vb[2], vb[3])
			sx, sy := a.w/vb[2], a.h/vb[3]
			t.calls = append([]*call{
				{op: "transform", args: []float64{sx, 0, 0, sy, 0, 0}},
				{op: "transform", args: []float64{1, 0, 0, 1, -vb[0] + a.x/sx, vb[1] - a.y/sy}},
			}, t.calls...)
		}
		return t, nil
	}
	if or("patternContentUnits", "userSpaceOnUse") == "objectBoundingBox" {
		if b == nil {
			return nil, nil
		}
		var err error
		t.calls, err = e.boundingBoxCalls(*b, content.src)
		return t, err
	}
	t.calls = duplicate(content.base.items)
	if top := e.d.size.outHeight - t.y - t.h; units == "userSpaceOnUse" && (t.x != 0 || top != 0) {
		t.calls = []*call{{op: "transform", args: []float64{1, 0, 0, 1, t.x, -top}, children: callList{t.calls}}}
	}
	return t, nil
}

func (p *props) paint(id propID) *paint { v, _ := p.v[id].(*paint); return v }

// paint は fill / stroke の値です。
type paint struct {
	color      color
	hasColor   bool
	current    bool // currentColor
	url        string
	hasURL     bool
	unresolved bool // url の参照先が見つからなかった
}

func (p *paint) none() bool { return !p.hasColor && !p.current && (!p.hasURL || p.unresolved) }

func parsePaint(s string) *paint {
	values := parseCSSValues(s)
	p := &paint{}
	if len(values) > 0 && values[0].fn == "url" {
		if len(values[0].args) != 1 {
			return nil
		}
		p.url, p.hasURL = values[0].args[0], true
		if values = values[1:]; len(values) == 0 {
			return p
		}
	}
	if len(values) == 2 && values[1].fn == "icc-color" {
		values = values[:1]
	}
	if len(values) != 1 {
		return nil
	}
	switch strings.ToLower(values[0].text) {
	case "none":
		return p
	case "currentcolor":
		p.current = true
		return p
	}
	var ok bool
	if p.color, ok = parseColor(values[0]); !ok {
		return nil
	}
	p.hasColor = true
	return p
}
