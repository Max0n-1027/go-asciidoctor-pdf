package svg

import (
	"errors"
	"slices"
	"strings"
)

func (e *element) applyClipPath() error {
	clip := e.reference(pClipPath, "clipPath")
	if clip == nil {
		return nil
	}
	var calls []*call
	if clip.attrOr("clipPathUnits", "userSpaceOnUse") == "objectBoundingBox" {
		if e.bbox == nil {
			e.d.issue(`clipPath with clipPathUnits="objectBoundingBox" requires element to have a bounding box`)
			return nil
		}
		var err error
		if calls, err = clip.boundingBoxCalls(*e.bbox, clip.src); err != nil {
			return err
		}
	} else {
		calls = duplicate(clip.base.items)
	}
	isText := func(op string) bool { return op == "text" }
	if !containsOp(calls, func(op string) bool { return isText(op) || slices.Contains(geometryOps, op) }) {
		e.hide()
		return nil
	}
	e.enter(&call{op: "group"})
	if containsOp(calls, isText) {
		e.add(&call{op: "soft_mask", children: callList{calls}})
		return nil
	}
	if !containsOp(calls, func(op string) bool { return op != "save" && op != "restore" && !slices.Contains(geometryOps, op) }) {
		calls = withoutSaves(calls)
	}
	e.cur.items = append(e.cur.items, calls...)
	e.add(&call{op: "clip", evenOdd: clip.drawnChildren() == 1 && clip.cp().str(pClipRule) == "evenodd"})
	return nil
}

func withoutSaves(calls []*call) []*call {
	var out []*call
	for _, c := range calls {
		if c.op != "save" && c.op != "restore" {
			c.children.items = withoutSaves(c.children.items)
			out = append(out, c)
		}
	}
	return out
}

func (e *element) drawnChildren() int {
	depth, count := 0, 0
	for i := 0; i+1 < len(e.cur.items); i++ {
		switch e.cur.items[i].op {
		case "save":
			depth++
			if depth == 1 && e.cur.items[i+1].op != "restore" {
				count++
			}
		case "restore":
			depth--
		}
	}
	return count
}

func (e *element) applyMask() error {
	mask := e.reference(pMask, "mask")
	if mask == nil {
		return nil
	}
	e.enter(&call{op: "group"})
	calls, err := mask.maskCalls(e.bbox)
	if err != nil {
		return err
	}
	e.add(&call{op: "soft_mask", children: callList{calls}})
	return nil
}

func (e *element) maskCalls(bbox *box) ([]*call, error) {
	units := e.attrOr("maskUnits", "objectBoundingBox")
	contentUnits := e.attrOr("maskContentUnits", "userSpaceOnUse")
	if contentUnits == "objectBoundingBox" && bbox == nil {
		e.d.issue(`mask with maskContentUnits="objectBoundingBox" requires element to have a bounding box`)
		return nil, nil
	}
	var calls []*call
	if bbox != nil || units == "userSpaceOnUse" {
		var left, top, w, h float64
		if units == "objectBoundingBox" {
			left = bbox.left + e.proportion("x", -0.1)*bbox.width()
			top = bbox.top - e.proportion("y", -0.1)*bbox.height()
			w = e.proportion("width", 1.2) * bbox.width()
			h = e.proportion("height", 1.2) * bbox.height()
		} else {
			left, top = e.xLen(e.attrOr("x", "-10%")), e.yPos(e.attrOr("y", "-10%"))
			w, h = e.xLen(e.attrOr("width", "120%")), e.yLen(e.attrOr("height", "120%"))
		}
		calls = append(calls, &call{op: "rect", args: []float64{left, top, w, h}}, &call{op: "clip"})
	}
	if contentUnits == "objectBoundingBox" {
		content, err := e.boundingBoxCalls(*bbox, e.src)
		return append(calls, content...), err
	}
	return append(calls, duplicate(e.base.items)...), nil
}

// proportion は 0〜1 の割合 (または百分率) で指定された属性を読み取ります。
func (e *element) proportion(name string, def float64) float64 {
	return e.proportionOf(e.attrs[name], def)
}

func (e *element) proportionOf(v string, def float64) float64 {
	v = strings.TrimSpace(v)
	if p, ok := parsePercentage(v); ok {
		return float64(p) / 100
	}
	if l, ok := parseLength(v); ok {
		return l.pixels(e.cp().fontSize)
	}
	return def
}

// boundingBoxCalls は、外接矩形を 1×1 とみなす座標系で書かれた内容を、実際の外接矩形に合わせた命令にします。
func (e *element) boundingBoxCalls(b box, src *node) ([]*call, error) {
	if e.expanding {
		return nil, errors.New("<" + e.name() + "> references itself")
	}
	unit := &sizing{bounds: [2]float64{1, 1}, docWidth: 1.0, docHeight: 1.0}
	unit.calculate()
	saved := e.d.size
	e.d.size, e.expanding = unit, true
	st := e.st
	st.viewport, st.insideUse = unit, true
	content := newElement(e.d, src, &callList{}, st, kindContainer)
	content.process()
	e.d.size, e.expanding = saved, false
	return scaleCalls(duplicate(content.base.items), b), nil
}

func scaleCalls(calls []*call, b box) []*call {
	w, h := b.width(), b.height()
	for _, c := range calls {
		a := c.args
		point := func(i int) { a[i], a[i+1] = b.left+a[i]*w, b.top-(1-a[i+1])*h }
		switch c.op {
		case "rect", "ellipse":
			point(0)
			a[2], a[3] = a[2]*w, a[3]*h
		case "rounded_rect":
			point(0)
			a[2], a[3], a[4] = a[2]*w, a[3]*h, a[4]*w
		case "circle":
			point(0)
			if w == h {
				a[2] *= w
			} else {
				c.op, c.args = "ellipse", []float64{a[0], a[1], a[2] * w, a[2] * h}
			}
		case "move", "line":
			point(0)
		case "curve":
			point(0)
			point(2)
			point(4)
		}
		scaleCalls(c.children.items, b)
	}
	return calls
}

func containsOp(calls []*call, match func(string) bool) bool {
	return slices.ContainsFunc(calls, func(c *call) bool { return match(c.op) || containsOp(c.children.items, match) })
}

var geometryOps = words("move line curve close rect rounded_rect circle ellipse")
