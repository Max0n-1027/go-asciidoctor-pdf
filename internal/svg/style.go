package svg

import (
	"slices"
	"strings"
)

func (e *element) stroked() bool { return !e.cp().paint(pStroke).none() && e.st.strokeWidth > 0 }

// applyStandard は変形・不透明度・クリップ・色など、すべての要素に共通する属性を命令にします。
func (e *element) applyStandard() error {
	e.applyTransform()
	if err := e.applyOpacity(); err != nil {
		return err
	}
	if err := e.applyClipPath(); err != nil {
		return err
	}
	if err := e.applyMask(); err != nil {
		return err
	}
	if !e.st.insideClip {
		if err := e.applyColors(); err != nil {
			return err
		}
		e.applyStroke()
	}
	if e.kind == kindTextComponent || e.kind == kindTextPath || e.st.insideClip || e.container() {
		return nil
	}
	fill, stroke := !e.cp().paint(pFill).none(), e.stroked()
	op := "end_path"
	switch {
	case fill && stroke:
		op = "fill_and_stroke"
	case fill:
		op = "fill"
	case stroke:
		op = "stroke"
	}
	e.enter(&call{op: op, evenOdd: fill && e.cp().str(pFillRule) == "evenodd"})
	return nil
}

func (e *element) applyOpacity() error {
	drawable := !e.container()
	isText := e.kind == kindText || e.kind == kindTextComponent || e.kind == kindTextPath
	visible := e.cp().str(pVisibility) == "visible"
	if e.st.insideClip && !isText {
		if drawable && !visible {
			return errSkip
		}
		return nil
	}
	if !e.st.insideClip {
		e.st.opacity *= clamp(e.cp().num(pOpacity), 0, 1)
	}
	paintOpacity := func(opacity, paintID propID) (float64, error) {
		if e.st.insideClip || e.kind == kindImage {
			return 1, nil
		}
		target, err := e.resolvePaint(e.cp().paint(paintID))
		alpha := 1.0
		if c, ok := target.(color); ok {
			alpha = c.alpha
		}
		return clamp(e.cp().num(opacity), 0, 1) * alpha, err
	}
	fill, err := paintOpacity(pFillOpacity, pFill)
	if err != nil {
		return err
	}
	stroke, err := paintOpacity(pStrokeOpacity, pStroke)
	if err != nil {
		return err
	}
	fill *= e.st.opacity
	stroke *= e.st.opacity
	if !visible {
		fill, stroke = 0, 0
	}
	if e.st.lastFill != fill || e.st.lastStroke != stroke {
		e.st.lastFill, e.st.lastStroke = fill, stroke
		e.enter(&call{op: "opacity", args: []float64{fill, stroke}})
	}
	return nil
}

// resolvePaint は塗りの指定を、色・グラデーション・パターンのいずれかに解決します (なければ nil)。
func (e *element) resolvePaint(p *paint) (any, error) {
	if p.hasURL {
		if id, ok := strings.CutPrefix(p.url, "#"); ok {
			if server := e.d.paintServer(id); server != nil {
				return server, nil
			}
		}
		p.unresolved = true
	}
	switch {
	case p.current:
		c, _ := e.cp().v[pColor].(color)
		return c, nil
	case p.hasColor:
		return p.color, nil
	}
	return nil, nil
}

func (e *element) applyColors() error {
	for _, id := range []propID{pFill, pStroke} {
		p := e.own.paint(id)
		if p == nil {
			continue
		}
		name := propConfigs[id].name
		target, err := e.resolvePaint(p)
		if err != nil {
			return err
		}
		switch t := target.(type) {
		case color:
			e.add(&call{op: name + "_color", color: t})
		case *element:
			if t.kind == kindGradient {
				e.add(&call{op: name + "_gradient", data: t.gradientFor(e)})
			} else {
				tile, err := t.patternFor(e)
				if err != nil {
					return err
				}
				if tile != nil {
					e.add(&call{op: name + "_pattern", data: tile})
				}
			}
		default:
			if !p.hasColor && !p.current && p.hasURL {
				e.d.issue("Could not resolve " + name + " URI to a gradient or pattern element")
			}
		}
	}
	return nil
}

func (e *element) applyStroke() {
	if v := e.own.v[pStrokeWidth]; v != nil && v != "inherit" {
		e.st.strokeWidth = e.dLen(v)
		e.op("line_width", e.st.strokeWidth)
	}
	if v := e.own.v[pStrokeLinecap]; v != nil && v != "inherit" {
		e.op("line_cap", float64(slices.Index(propConfigs[pStrokeLinecap].keywords, v.(string))))
	}
	if v := e.own.v[pStrokeLinejoin]; v != nil && v != "inherit" {
		e.op("line_join", float64(slices.Index(propConfigs[pStrokeLinejoin].keywords, v.(string))))
	}
	if v, ok := e.own.v[pStrokeMiterlimit].(float64); ok {
		e.op("miter_limit", v)
	}
	if e.own.v[pStrokeDasharray] == nil && e.own.v[pStrokeDashoffset] == nil {
		return
	}
	var values []float64
	sum := 0.0
	if list, ok := e.cp().v[pStrokeDasharray].([]any); ok {
		for _, v := range list {
			values = append(values, e.dLen(v))
			sum += values[len(values)-1]
		}
	}
	if len(values)%2 == 1 {
		values = append(values, values...)
	}
	c := &call{op: "dash"}
	if sum != 0 {
		c.args, c.phase = values, e.dLen(e.cp().v[pStrokeDashoffset])
	}
	e.add(c)
}

// reference は url(#id) が指す要素を返します。
func (e *element) reference(id propID, tag string) *element {
	iri, ok := e.own.v[id].(funcIRI)
	if !ok {
		return nil
	}
	name, local := strings.CutPrefix(string(iri), "#")
	if local {
		if ref := e.d.byID[name]; ref != nil && ref.name() == tag {
			return ref
		}
	}
	prop := propConfigs[id].name
	if src := e.d.root.find(name); local && src != nil && src.name == tag {
		e.d.issue("Unsupported " + prop + " reference to a " + tag + " that is defined later or not rendered")
	} else {
		e.d.issue("Could not resolve " + prop + " URI to a " + tag + " element")
	}
	return nil
}
