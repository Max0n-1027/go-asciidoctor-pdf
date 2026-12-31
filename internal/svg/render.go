package svg

import (
	"fmt"
	"math"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
)

// Link は画像の中のリンクです。Rect はページ上の範囲 (左、下、右、上) です。
type Link struct {
	Rect [4]float64
	URI  string
}

// renderer は描画命令を内容ストリームに書き出します。
type renderer struct {
	g   *pdf.G
	pdf *pdf.Document
	d   *Document
	// 画像の範囲 (ページの座標)
	left, bottom, top float64
	ctm               matrix
	gs                graphics
	stack             []savedState
	// form はマスクやパターンの内容を書き出していることを示す
	form  bool
	links []Link
}

// graphics は、マスクやパターンの内容に引き継ぐ描画の設定です。
type graphics struct {
	fill, stroke pdf.Color
	lineWidth    float64
	lineCap      float64
	lineJoin     float64
	dash         string
}

type savedState struct {
	ctm matrix
	gs  graphics
}

// Draw は左上が (left, top) になるように SVG を描画し、画像の中のリンクを返します。
func (d *Document) Draw(g *pdf.G, doc *pdf.Document, left, top float64) []Link {
	r := &renderer{g: g, pdf: doc, ctm: identity, gs: graphics{fill: black.c, stroke: black.c, lineWidth: 1, dash: "[] 0 d"}}
	d.styles = d.loadStyles(d.root)
	r.document(d, left, top, func() []*call { return d.rootCalls(newState()) })
	return r.links
}

func (r *renderer) document(d *Document, left, top float64, calls func() []*call) {
	if d.size.invalid() {
		if d.size.negative() {
			d.issue("Negative sizing data means this SVG cannot be rendered")
		}
		return
	}
	outer := *r
	r.d, r.left, r.top, r.bottom = d, left, top, top-d.size.outHeight
	r.save()
	right := left + d.size.outWidth
	r.g.MoveTo(left, r.bottom).LineTo(right, r.bottom).LineTo(right, r.top).LineTo(left, r.top).ClosePath().Clip()
	r.run(calls())
	r.restore()
	r.d, r.left, r.top, r.bottom = outer.d, outer.left, outer.top, outer.bottom
}

func (r *renderer) save() {
	r.stack = append(r.stack, savedState{r.ctm, r.gs})
	r.g.Save()
}

func (r *renderer) restore() {
	last := len(r.stack) - 1
	r.ctm, r.gs = r.stack[last].ctm, r.stack[last].gs
	r.stack = r.stack[:last]
	r.g.Restore()
}

// transform は画像の左上を原点とみなした変換を適用します。
func (r *renderer) transform(m matrix) {
	m[4] += r.left - (r.left*m[0] + r.top*m[2])
	m[5] += r.top - (r.left*m[1] + r.top*m[3])
	r.concat(m)
}

func (r *renderer) concat(m matrix) {
	r.ctm = r.ctm.mul(m)
	r.g.Transform(m[0], m[1], m[2], m[3], m[4], m[5])
}

// rotate は点 (x, y) を中心に angle 度回転した状態で fn を呼びます。
func (r *renderer) rotate(angle, x, y float64, fn func()) {
	sin, cos := math.Sincos(angle * math.Pi / 180)
	x, y = x+r.left, y+r.bottom
	r.save()
	r.concat(matrix{1, 0, 0, 1, x - (x*cos - y*sin), y - (x*sin + y*cos)})
	r.save()
	r.concat(matrix{cos, sin, -sin, cos, 0, 0})
	fn()
	r.restore()
	r.restore()
}

func (r *renderer) setColor(target string, c pdf.Color) {
	if target == "fill" {
		r.gs.fill = c
		r.g.FillColor(c)
	} else {
		r.gs.stroke = c
		r.g.StrokeColor(c)
	}
}

func (r *renderer) setPattern(target, name string) {
	if target == "fill" {
		r.g.FillPattern(name)
	} else {
		r.g.StrokePattern(name)
	}
}

func (r *renderer) run(calls []*call) {
	for _, c := range calls {
		r.call(c)
	}
}

// content は calls を独立した内容ストリームに書き出します。描画の設定は現在のものを引き継ぎます。
func (r *renderer) content(calls []*call) []byte {
	outer := *r
	r.g, r.form = pdf.NewG(), true
	r.save()
	r.g.FillColor(r.gs.fill).StrokeColor(r.gs.stroke).LineWidthReal(r.gs.lineWidth).LineCap(int(r.gs.lineCap))
	r.g.Raw(fmt.Sprintf("%d j\n%s", int(r.gs.lineJoin), r.gs.dash))
	r.run(calls)
	for len(r.stack) > len(outer.stack) {
		r.restore()
	}
	out := r.g.Bytes()
	*r = outer
	return out
}

// softMask は calls の明るさを不透明度とするマスクを登録し、リソース名を返します。
func (r *renderer) softMask(calls []*call) string {
	content := r.content(calls)
	return r.pdf.AddResource("ExtGState", "GS", func(b *pdf.Builder) int {
		group := b.Content("/Type /XObject /Subtype /Form /BBox [-10000 -10000 10000 10000] /Group << /Type /Group /S /Transparency /CS /DeviceRGB /I false /K false >>", content)
		return b.Add(fmt.Sprintf("<< /Type /ExtGState /SMask << /Type /Mask /S /Luminosity /G %d 0 R >> /AIS false /BM /Normal /OP false /op false /OPM 1 /SA true >>", group))
	})
}

func (r *renderer) link(uri string, b box) {
	if r.form {
		return
	}
	m := r.ctm.mul(matrix{1, 0, 0, 1, r.left, r.bottom})
	rect := [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, p := range b.corners() {
		x, y := m.apply(p.x, p.y)
		if math.IsNaN(x+y) || math.IsInf(x+y, 0) {
			return
		}
		rect = [4]float64{min(rect[0], x), min(rect[1], y), max(rect[2], x), max(rect[3], y)}
	}
	r.links = append(r.links, Link{rect, uri})
}

func (b box) corners() [4]point {
	return [4]point{{b.left, b.top}, {b.left, b.bottom}, {b.right, b.top}, {b.right, b.bottom}}
}

// area は描画している画像の範囲を、画像の座標で返します。
func (r *renderer) area() box {
	return box{0, r.d.size.outHeight, r.d.size.outWidth, 0}
}

func matrixArray(m matrix) string { return "[" + pdf.Reals(m[:]...) + "]" }

// setGradient はグラデーションを色として設定します。
func (r *renderer) setGradient(target string, s *shading) {
	offset := matrix{1, 0, 0, 1, r.left, r.bottom}
	// パターンの座標は内容ストリームの初期座標なので、現在の変換を含める。フォームの中では平行移動だけを使う
	base := offset
	if !r.form {
		base = r.ctm.mul(offset)
	}
	if !base.finite() {
		return
	}
	opaque := true
	for _, stop := range s.stops {
		opaque = opaque && stop.opacity >= 1
	}
	if !opaque {
		b := r.area()
		if s.box != nil {
			b = *s.box
		}
		pattern := r.shadingPattern(s, offset, "DeviceGray", func(st stop) string { return pdf.Reals(st.opacity) })
		content := pdf.NewG().FillPattern(pattern).Rect(b.left+r.left, b.bottom+r.bottom, b.width(), b.height()).Fill().Bytes()
		bbox := pdf.Reals(b.left+r.left, b.bottom+r.bottom, b.right+r.left, b.top+r.bottom)
		r.g.GState(r.pdf.AddResource("ExtGState", "GS", func(o *pdf.Builder) int {
			group := o.Content("/Type /XObject /Subtype /Form /BBox ["+bbox+"] /Group << /Type /Group /S /Transparency /I true /CS /DeviceGray >>", content)
			return o.Add(fmt.Sprintf("<< /Type /ExtGState /SMask << /Type /Mask /S /Luminosity /G %d 0 R >> /AIS false >>", group))
		}))
	}
	space := s.stops[0].color.Space()
	r.setPattern(target, r.shadingPattern(s, base, space, func(st stop) string { return st.color.Operands() }))
}

func (r *renderer) shadingPattern(s *shading, page matrix, space string, value func(stop) string) string {
	count, flip, m := s.wrap(page, r.area())
	coords := pdf.Reals(s.from.x, s.from.y, s.to.x, s.to.y)
	kind := 2
	if s.radial {
		kind = 3
		coords = pdf.Reals(s.from.x, s.from.y, s.r1, s.to.x, s.to.y, s.r2)
	}
	return r.pdf.AddResource("Pattern", "P", func(b *pdf.Builder) int {
		var parts []int
		for i := 0; i+1 < len(s.stops); i++ {
			parts = append(parts, b.Add(fmt.Sprintf("<< /FunctionType 2 /Domain [0.0 1.0] /C0 [%s] /C1 [%s] /N 1.0 >>", value(s.stops[i]), value(s.stops[i+1]))))
		}
		fn := parts[0]
		if len(parts) > 1 {
			var bounds []float64
			for _, st := range s.stops[1 : len(s.stops)-1] {
				bounds = append(bounds, st.offset)
			}
			fn = b.Add(stitching("1.0", parts, bounds, func(int) string { return "0.0 1.0" }))
		}
		if s.repeats() {
			repeated := make([]int, count)
			var bounds []float64
			for i := range repeated {
				repeated[i] = fn
				if i > 0 {
					bounds = append(bounds, float64(i))
				}
			}
			fn = b.Add(stitching(fmt.Sprint(count), repeated, bounds, func(i int) string {
				if s.spread == "reflect" && (i+flip)%2 != 0 {
					return "1 0"
				}
				return "0 1"
			}))
		}
		return b.Add(fmt.Sprintf("<< /PatternType 2 /Matrix %s /Shading << /ShadingType %d /ColorSpace /%s /Coords [%s] /Domain [0 %d] /Function %d 0 R /Extend [true true] >> >>",
			matrixArray(m), kind, space, coords, count, fn))
	})
}

// stitching は複数の関数をつなぎ合わせる関数の辞書を返します。
func stitching(domain string, fns []int, bounds []float64, encode func(int) string) string {
	refs, codes := make([]string, len(fns)), make([]string, len(fns))
	for i, id := range fns {
		refs[i], codes[i] = fmt.Sprintf("%d 0 R", id), encode(i)
	}
	return fmt.Sprintf("<< /FunctionType 3 /Domain [0 %s] /Functions [%s] /Bounds [%s] /Encode [%s] >>",
		domain, strings.Join(refs, " "), pdf.Reals(bounds...), strings.Join(codes, " "))
}

func (s *shading) repeats() bool { return s.spread == "reflect" || s.spread == "repeat" }

// maxRepeat はグラデーションを繰り返す回数の上限です。
const maxRepeat = 50

// wrap は、図形全体を覆うのに必要な繰り返しの回数と、最初の繰り返しの偶奇、グラデーションの座標からの変換を返します。
func (s *shading) wrap(page matrix, area box) (count, flip int, m matrix) {
	m = page.mul(s.matrix)
	if !s.repeats() {
		return 1, 0, m
	}
	space, covered := m, area
	if s.box != nil {
		space, covered = s.matrix, *s.box
	}
	if space.det() == 0 {
		return 1, 0, m
	}
	inverse := space.inverse()
	var corners [4]point
	for i, p := range covered.corners() {
		corners[i].x, corners[i].y = inverse.apply(p.x, p.y)
	}
	dx, dy := s.to.x-s.from.x, s.to.y-s.from.y
	n, delta := 0.0, point{}
	if s.radial {
		n = 1
		dr := s.r2 - s.r1
		a := dx*dx + dy*dy - dr*dr
		for _, p := range corners {
			px, py := p.x-s.from.x, p.y-s.from.y
			b := px*dx + py*dy + s.r1*dr
			root := math.Sqrt(b*b - a*(px*px+py*py-s.r1*s.r1))
			t0, t1 := (b+root)/a, (b-root)/a
			if math.IsNaN(t0+t1) || math.IsInf(t0+t1, 0) {
				return 1, 0, m
			}
			n = max(n, t0, t1)
		}
		n = math.Ceil(n)
	} else {
		low, high := math.Inf(1), math.Inf(-1)
		for _, p := range corners {
			t := (dx*(p.x-s.from.x) + dy*(p.y-s.from.y)) / (dx*dx + dy*dy)
			low, high = min(low, t), max(high, t)
		}
		if math.IsNaN(high-low) || math.IsInf(high-low, 0) {
			return 1, 0, m
		}
		n = math.Ceil(high-low) + 1
		first := math.Floor(low)
		delta = point{dx * first, dy * first}
		flip = int(math.Abs(math.Mod(first, 2)))
	}
	n = min(n, maxRepeat)
	repeated := m.mul(matrix{1, 0, 0, 1, delta.x, delta.y}).mul(matrix{1, 0, 0, 1, s.from.x, s.from.y}).
		mul(matrix{n, 0, 0, n, 0, 0}).mul(matrix{1, 0, 0, 1, -s.from.x, -s.from.y})
	if !repeated.finite() {
		return 1, 0, m
	}
	return int(n), flip, repeated
}

// tiling はパターンを登録し、リソース名を返します。
func (r *renderer) tiling(t *tile) string {
	height := r.d.size.outHeight
	toPage := matrix{1, 0, 0, -1, r.left, r.bottom + height}
	toSVG := matrix{1, 0, 0, -1, t.x, height - t.y}
	inverse := toPage.mul(toSVG).inverse()
	full := toPage.mul(matrix{r.d.size.xScale, 0, 0, r.d.size.yScale, 0, 0}).mul(t.transform).mul(toSVG)
	content := pdf.NewG().Transform(inverse[0], inverse[1], inverse[2], inverse[3], inverse[4], inverse[5]).Bytes()
	content = append(content, r.content(t.calls)...)
	dict := fmt.Sprintf("/PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 %s] /XStep %s /YStep %s /Matrix %s",
		pdf.Reals(t.w, t.h), pdf.Reals(t.w), pdf.Reals(t.h), matrixArray(full))
	return r.pdf.AddResource("Pattern", "P", func(b *pdf.Builder) int { return b.Content(dict, content) })
}
