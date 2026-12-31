package svg

import (
	"math"
	"regexp"
	"strings"
)

var transformRx = regexp.MustCompile(`(\w+)\s*\(([^()]+)\)`)

func (e *element) applyTransform() {
	transform, ok := e.attrs["transform"]
	if !ok || e.kind == kindTextPath || e.kind == kindTextComponent && e.name() == "tspan" {
		return
	}
	if m := e.parseTransform(transform, false); m != identity {
		e.enter(&call{op: "transform", args: m[:]})
	}
}

// parseTransform は transform 属性を行列にします。svgSpace が偽なら y 軸が上向きの座標系の行列を返します。
func (e *element) parseTransform(value string, svgSpace bool) matrix {
	flip := -1.0
	if svgSpace {
		flip = 1
	}
	type transform struct {
		name string
		args []float64
	}
	var list []transform
	for _, m := range transformRx.FindAllStringSubmatch(value, -1) {
		t := transform{name: m[1]}
		for _, arg := range regexp.MustCompile(`\s*[,\s]\s*`).Split(strings.TrimSpace(m[2]), -1) {
			v, ok := parseNumber(arg)
			if !ok {
				e.d.issue("Invalid number in transform '" + value + "'; ignoring")
				return identity
			}
			t.args = append(t.args, v)
		}
		list = append(list, t)
	}
	m := identity
	for _, t := range list {
		arg := func(i int) float64 {
			if i < len(t.args) {
				return t.args[i]
			}
			return 0
		}
		switch t.name {
		case "translate":
			m = m.mul(matrix{1, 0, 0, 1, arg(0), flip * arg(1)})
		case "translateX":
			m = m.mul(matrix{1, 0, 0, 1, arg(0), 0})
		case "translateY":
			m = m.mul(matrix{1, 0, 0, 1, 0, flip * arg(0)})
		case "rotate":
			a := arg(0) * math.Pi / 180
			r := matrix{math.Cos(a), flip * math.Sin(a), -flip * math.Sin(a), math.Cos(a), 0, 0}
			switch len(t.args) {
			case 1:
				m = m.mul(r)
			case 3:
				m = m.mul(matrix{1, 0, 0, 1, arg(1), flip * arg(2)}).mul(r).mul(matrix{1, 0, 0, 1, -arg(1), -flip * arg(2)})
			default:
				e.d.issue("transform 'rotate' must have either one or three arguments")
			}
		case "scale":
			sy := arg(0)
			if len(t.args) > 1 {
				sy = arg(1)
			}
			m = m.mul(matrix{arg(0), 0, 0, sy, 0, 0})
		case "skewX":
			m = m.mul(matrix{1, 0, flip * math.Tan(arg(0)*math.Pi/180), 1, 0, 0})
		case "skewY":
			m = m.mul(matrix{1, flip * math.Tan(arg(0)*math.Pi/180), 0, 1, 0, 0})
		case "matrix":
			if len(t.args) != 6 {
				e.d.issue("transform 'matrix' must have six arguments")
				continue
			}
			m = m.mul(matrix{arg(0), flip * arg(1), flip * arg(2), arg(3), arg(4), flip * arg(5)})
		default:
			e.d.issue("Unknown transformation '" + t.name + "'; ignoring")
		}
	}
	if !m.finite() {
		e.d.issue("transform '" + value + "' is too large; ignoring")
		return identity
	}
	return m
}
