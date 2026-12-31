package svg

import (
	"math"
	"regexp"
	"strings"
)

const defaultAspectRatio = "xMidYMid meet"

// sizing は SVG の寸法と viewBox から、出力の大きさと拡大率を求めます。
type sizing struct {
	bounds [2]float64
	// docWidth, docHeight は width / height 属性の値 (nil なら指定なし)
	docWidth, docHeight any
	viewBox             string
	aspectRatio         string
	// reqWidth, reqHeight は呼び出し側が求める大きさ (nil なら指定なし)
	reqWidth, reqHeight *float64

	xOffset, yOffset, xScale, yScale float64
	viewWidth, viewHeight, diagonal  float64
	outWidth, outHeight              float64
}

func newSizing(bounds [2]float64, attr func(string) (string, bool)) *sizing {
	s := &sizing{bounds: bounds, aspectRatio: defaultAspectRatio}
	dimension := func(name string) any {
		v, ok := attr(name)
		if !ok {
			return nil
		}
		// 96 dpi の px を pt に換算する (Asciidoctor PDF が prawn-svg に加えている変更)
		if strings.HasSuffix(v, "px") {
			return leadingFloat(v) * 0.75
		}
		return v
	}
	s.docWidth, s.docHeight = dimension("width"), dimension("height")
	s.viewBox, _ = attr("viewBox")
	if v, ok := attr("preserveAspectRatio"); ok {
		s.aspectRatio = v
	}
	return s
}

func (s *sizing) calculate() {
	s.xOffset, s.yOffset, s.xScale, s.yScale = 0, 0, 1, 1
	container := s.bounds
	if s.reqWidth != nil {
		container[0] = *s.reqWidth
	}
	if s.reqHeight != nil {
		container[1] = *s.reqHeight
	}
	output := func(doc any, req *float64, container float64) (float64, bool) {
		if doc != nil {
			return toPixels(doc, container, em), true
		}
		if req != nil {
			return *req, true
		}
		return 0, false
	}
	w, hasW := output(s.docWidth, s.reqWidth, container[0])
	h, hasH := output(s.docHeight, s.reqHeight, container[1])
	if vb, ok := parseViewBox(s.viewBox); ok {
		s.xOffset, s.yOffset, s.viewWidth, s.viewHeight = vb[0], vb[1], vb[2], vb[3]
		if s.viewWidth > 0 && s.viewHeight > 0 {
			if !hasW && !hasH {
				w, hasW = container[0], true
			}
			if !hasW {
				w = h * s.viewWidth / s.viewHeight
			}
			if !hasH {
				h = w * s.viewHeight / s.viewWidth
			}
			a := newAspect(s.aspectRatio, w, h, s.viewWidth, s.viewHeight)
			s.xScale = a.w / s.viewWidth
			s.yScale = a.h / s.viewHeight
			s.xOffset -= a.x / s.xScale
			s.yOffset -= a.y / s.yScale
		}
	} else {
		if !hasW {
			w = container[0]
		}
		if !hasH {
			h = container[1]
		}
		s.viewWidth, s.viewHeight = w, h
	}
	s.outWidth, s.outHeight = w, h
	if s.invalid() {
		return
	}
	s.diagonal = math.Hypot(s.viewWidth, s.viewHeight) / math.Sqrt2
	switch {
	case s.reqWidth != nil:
		scale := *s.reqWidth / s.outWidth
		s.outWidth = *s.reqWidth
		s.outHeight *= scale
		s.xScale *= scale
		s.yScale *= scale
	case s.reqHeight != nil:
		scale := *s.reqHeight / s.outHeight
		s.outHeight = *s.reqHeight
		s.outWidth *= scale
		s.xScale *= scale
		s.yScale *= scale
	}
}

func (s *sizing) invalid() bool {
	for _, v := range []float64{s.viewWidth, s.viewHeight, s.outWidth, s.outHeight} {
		if !(v > 0) || math.IsInf(v, 0) {
			return true
		}
	}
	return s.reqWidth != nil && *s.reqWidth <= 0 || s.reqHeight != nil && *s.reqHeight <= 0
}

func (s *sizing) negative() bool {
	return s.viewWidth < 0 || s.viewHeight < 0 || s.outWidth < 0 || s.outHeight < 0 ||
		s.reqWidth != nil && *s.reqWidth < 0 || s.reqHeight != nil && *s.reqHeight < 0
}

// aspect は preserveAspectRatio に従って対象を領域に配置した結果です。
type aspect struct {
	w, h, x, y float64
	slice      bool
}

var alignRx = regexp.MustCompile(`(?i)^x(Min|Mid|Max)Y(Min|Mid|Max)$`)

func newAspect(value string, cw, ch, ow, oh float64) aspect {
	if value == "" {
		value = defaultAspectRatio
	}
	parts := strings.Fields(value)
	if len(parts) > 0 && parts[0] == "defer" {
		parts = parts[1:]
	}
	align := ""
	a := aspect{}
	if len(parts) > 0 {
		align = parts[0]
	}
	if len(parts) > 1 {
		a.slice = parts[1] == "slice"
	}
	if align == "none" {
		a.w, a.h = cw, ch
		return a
	}
	hpos, vpos := "mid", "mid"
	if m := alignRx.FindStringSubmatch(align); m != nil {
		hpos, vpos = strings.ToLower(m[1]), strings.ToLower(m[2])
	}
	offset := func(pos string, space float64) float64 {
		switch pos {
		case "mid":
			return space / 2
		case "max":
			return space
		}
		return 0
	}
	ratio := ow / oh
	if (cw/ch > ratio) == a.slice {
		a.w, a.h = cw, cw/ratio
		a.y = offset(vpos, ch-cw/ratio)
	} else {
		a.w, a.h = ch*ratio, ch
		a.x = offset(hpos, cw-ch*ratio)
	}
	return a
}
