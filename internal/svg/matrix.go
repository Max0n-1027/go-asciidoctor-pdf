package svg

import (
	"math"
)

// matrix は PDF の変換行列 [a b c d e f] です。
type matrix [6]float64

var identity = matrix{1, 0, 0, 1, 0, 0}

// mul は m × n (n を先に適用する変換) を返します。
func (m matrix) mul(n matrix) matrix {
	return matrix{
		m[0]*n[0] + m[2]*n[1], m[1]*n[0] + m[3]*n[1],
		m[0]*n[2] + m[2]*n[3], m[1]*n[2] + m[3]*n[3],
		m[0]*n[4] + m[2]*n[5] + m[4], m[1]*n[4] + m[3]*n[5] + m[5],
	}
}

// apply は parse で決めた内容を命令にします。
func (e *element) apply() error {
	switch e.kind {
	case kindRoot:
		if p := e.own.paint(pFill); p == nil || p.none() || p.current {
			e.add(&call{op: "fill_color", color: black})
		}
		e.op("transform", e.d.size.xScale, 0, 0, e.d.size.yScale, 0, 0)
		e.op("transform", 1, 0, 0, 1, -e.d.size.xOffset, e.d.size.yOffset)
	case kindViewport:
		if e.pos != [2]float64{} {
			e.op("transform", 1, 0, 0, 1, e.pos[0], -e.pos[1])
		}
		if e.clipsOverflow() {
			e.op("rect", 0, e.yPos(0.0), e.view.outWidth, e.view.outHeight)
			e.add(&call{op: "clip"})
		}
		e.op("transform", e.view.xScale, 0, 0, e.view.yScale, 0, 0)
		e.op("transform", 1, 0, 0, 1, -e.view.xOffset, e.view.yOffset)
	case kindUse:
		_, hasX := e.attrs["x"]
		_, hasY := e.attrs["y"]
		if hasX || hasY {
			e.enter(&call{op: "transform", args: []float64{1, 0, 0, 1, e.xLen(e.attrOr("x", "0")), -e.yLen(e.attrOr("y", "0"))}})
		}
	case kindTextComponent, kindTextPath:
		e.buildTextChildren()
	default:
		if e.draw != nil {
			e.draw()
		}
	}
	return nil
}

func (m matrix) apply(x, y float64) (float64, float64) {
	return m[0]*x + m[2]*y + m[4], m[1]*x + m[3]*y + m[5]
}

func (m matrix) det() float64 { return m[0]*m[3] - m[1]*m[2] }

func (m matrix) inverse() matrix {
	d := m.det()
	return matrix{m[3] / d, -m[1] / d, -m[2] / d, m[0] / d,
		(m[2]*m[5] - m[3]*m[4]) / d, (m[1]*m[4] - m[0]*m[5]) / d}
}

func (m matrix) finite() bool {
	for _, v := range m {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}
