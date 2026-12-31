package svg

import (
	"errors"
	"math"
	"regexp"
	"strings"
)

type point struct{ x, y float64 }

// pathCommand はパスの 1 区間です。op は M (移動)、L (直線)、C (曲線)、Z (閉じる) のいずれかで、to は区間の終点です。
type pathCommand struct {
	op     byte
	to     point
	c1, c2 point
}

var (
	pathNumberRx  = regexp.MustCompile(`^[ \t\r\n,]*([+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?)`)
	pathFlagRx    = regexp.MustCompile(`^[ \t\r\n,]*([01])`)
	pathCommandRx = regexp.MustCompile(`^[ \t\r\n]*([A-Za-z])`)
)

// scanNumber は先頭の数値を読み取り、残りの文字列を返します。
func scanNumber(s string, rx *regexp.Regexp) (v float64, rest string, ok bool) {
	m := rx.FindStringSubmatchIndex(s)
	if m == nil {
		return 0, s, false
	}
	v, ok = parseNumber(strings.TrimSuffix(s[m[2]:m[3]], "."))
	if !ok {
		return 0, s, false
	}
	return v, s[m[1]:], true
}

func scanNumbers(s string) (out []float64, rest string) {
	for {
		v, next, ok := scanNumber(s, pathNumberRx)
		if !ok {
			return out, s
		}
		out, s = append(out, v), next
	}
}

// pathParams は命令ごとの引数の数です。
var pathParams = map[byte]int{'A': 7, 'C': 6, 'H': 1, 'L': 2, 'M': 2, 'Q': 4, 'S': 4, 'T': 2, 'V': 1, 'Z': 0}

// parsePath は path 要素の d 属性を解析します。途中に誤りがあれば、そこまでの内容と false を返します。
func parsePath(d string) (commands []pathCommand, ok bool, err error) {
	d = strings.TrimRight(d, " \t\r\n")
	b := pathBuilder{}
	for first := true; d != ""; first = false {
		m := pathCommandRx.FindStringSubmatch(d)
		if m == nil {
			return b.commands, false, nil
		}
		name := m[1][0]
		upper := name &^ 0x20
		if first && upper != 'M' {
			return nil, false, errors.New("Path data must begin with a moveto")
		}
		d = d[len(m[0]):]
		count, known := pathParams[upper]
		if !known {
			return b.commands, false, nil
		}
		if upper == 'Z' {
			b.closePath()
			if _, _, extra := scanNumber(d, pathNumberRx); extra {
				return b.commands, false, nil
			}
			d = strings.TrimLeft(d, " \t\r\n")
			continue
		}
		sets := 0
		for {
			args := make([]float64, count)
			rest, complete := d, true
			for i := range args {
				rx := pathNumberRx
				if upper == 'A' && (i == 3 || i == 4) {
					rx = pathFlagRx
				}
				if args[i], rest, complete = scanNumber(rest, rx); !complete {
					break
				}
			}
			if !complete {
				if _, _, extra := scanNumber(d, pathNumberRx); extra || sets == 0 {
					return b.commands, false, nil
				}
				break
			}
			d = rest
			op := upper
			if upper == 'M' && sets > 0 {
				op = 'L'
			}
			b.add(op, name != upper, args)
			sets++
		}
		d = strings.TrimLeft(d, " \t\r\n")
	}
	return b.commands, true, nil
}

type pathBuilder struct {
	commands    []pathCommand
	last, start point
	// cubic, quad は直前の曲線の制御点 (S と T の計算に使う。直前が曲線でなければ nil)
	cubic, quad *point
}

func (b *pathBuilder) push(c pathCommand) {
	b.commands = append(b.commands, c)
	b.last = c.to
}

func (b *pathBuilder) closePath() {
	b.push(pathCommand{op: 'Z', to: b.start})
	b.cubic, b.quad = nil, nil
}

func (b *pathBuilder) add(op byte, relative bool, a []float64) {
	at := func(i int) point {
		p := point{a[i], a[i+1]}
		if relative && len(b.commands) > 0 {
			p.x += b.last.x
			p.y += b.last.y
		}
		return p
	}
	reflect := func(p *point) point {
		if p == nil {
			return b.last
		}
		return point{2*b.last.x - p.x, 2*b.last.y - p.y}
	}
	cubic, quad := b.cubic, b.quad
	b.cubic, b.quad = nil, nil
	switch op {
	case 'M':
		b.start = at(0)
		b.push(pathCommand{op: 'M', to: b.start})
	case 'L':
		b.push(pathCommand{op: 'L', to: at(0)})
	case 'H', 'V':
		p := b.last
		target := &p.x
		if op == 'V' {
			target = &p.y
		}
		if relative {
			*target += a[0]
		} else {
			*target = a[0]
		}
		b.push(pathCommand{op: 'L', to: p})
	case 'C':
		c2 := at(2)
		b.cubic = &c2
		b.push(pathCommand{op: 'C', to: at(4), c1: at(0), c2: c2})
	case 'S':
		c2 := at(0)
		b.cubic = &c2
		b.push(pathCommand{op: 'C', to: at(2), c1: reflect(cubic), c2: c2})
	case 'Q', 'T':
		var c, to point
		if op == 'Q' {
			c, to = at(0), at(2)
		} else {
			c, to = reflect(quad), at(0)
		}
		b.quad = &c
		c1 := point{b.last.x + (c.x-b.last.x)*2/3, b.last.y + (c.y-b.last.y)*2/3}
		c2 := point{c1.x + (to.x-b.last.x)/3, c1.y + (to.y-b.last.y)/3}
		b.push(pathCommand{op: 'C', to: to, c1: c1, c2: c2})
	case 'A':
		b.arc(math.Abs(a[0]), math.Abs(a[1]), a[2], a[3] != 0, a[4] != 0, at(5))
	}
}

func (b *pathBuilder) arc(rx, ry, rotation float64, large, sweep bool, to point) {
	const delta = 1e-10
	near := func(a, b float64) bool { return math.Abs(a-b) < delta }
	from := b.last
	if near(from.x, to.x) && near(from.y, to.y) {
		return
	}
	if near(rx, 0) || near(ry, 0) {
		b.push(pathCommand{op: 'L', to: to})
		return
	}
	phi := math.Mod(math.Mod(rotation, 360)+360, 360) * 2 * math.Pi / 360
	sin, cos := math.Sincos(phi)
	dx, dy := (from.x-to.x)/2, (from.y-to.y)/2
	xp, yp := cos*dx+sin*dy, -sin*dx+cos*dy
	if hat := xp*xp/(rx*rx) + yp*yp/(ry*ry); hat > 1 {
		rx *= math.Sqrt(hat)
		ry *= math.Sqrt(hat)
	}
	r2x, r2y := rx*rx, ry*ry
	square := (r2x*r2y - r2x*yp*yp - r2y*xp*xp) / (r2x*yp*yp + r2y*xp*xp)
	base := math.Sqrt(max(square, 0))
	if large == sweep {
		base = -base
	}
	cpx, cpy := base*rx*yp/ry, base*-ry*xp/rx
	cx := cos*cpx - sin*cpy + (from.x+to.x)/2
	cy := sin*cpx + cos*cpy + (from.y+to.y)/2
	ux, uy := (xp-cpx)/rx, (yp-cpy)/ry
	vx, vy := (-xp-cpx)/rx, (-yp-cpy)/ry
	start := math.Atan2(uy, ux)
	span := math.Atan2(ux*vy-uy*vx, ux*vx+uy*vy)
	if !sweep && span > 0 {
		span -= 2 * math.Pi
	} else if sweep && span < 0 {
		span += 2 * math.Pi
	}
	for _, c := range arcToCurves(cx, cy, rx, ry, start, start+span, phi) {
		b.push(c)
	}
}

// arcToCurves は楕円弧をベジェ曲線に分割します。
func arcToCurves(cx, cy, a, b, from, to, theta float64) []pathCommand {
	sinT, cosT := math.Sincos(theta)
	at := func(eta float64) point {
		sin, cos := math.Sincos(eta)
		return point{cx + a*cosT*cos - b*sinT*sin, cy + a*sinT*cos + b*cosT*sin}
	}
	slope := func(eta float64) point {
		sin, cos := math.Sincos(eta)
		return point{-a*cosT*sin - b*sinT*cos, -a*sinT*sin + b*cosT*cos}
	}
	steps, d := 1, to-from
	for steps < 1024 && math.Abs(d) > math.Pi/2 {
		steps *= 2
		d = (to - from) / float64(steps)
	}
	out := make([]pathCommand, steps)
	for i := range out {
		start, end := from+float64(i)*d, from+float64(i+1)*d
		tan := math.Tan((end - start) / 2)
		alpha := math.Sin(end-start) * ((math.Sqrt(4+3*tan*tan) - 1) / 3)
		p1, p2, s1, s2 := at(start), at(end), slope(start), slope(end)
		out[i] = pathCommand{op: 'C', to: p2,
			c1: point{p1.x + alpha*s1.x, p1.y + alpha*s1.y},
			c2: point{p2.x - alpha*s2.x, p2.y - alpha*s2.y}}
	}
	return out
}

func degrees(from, to point) float64 {
	return math.Atan2(to.y-from.y, to.x-from.x) * 180 / math.Pi
}

// pathAngles は各頂点でのマーカーの向き (度) を返します。
func pathAngles(commands []pathCommand) []float64 {
	type direction struct {
		in, out float64
		none    bool
	}
	differing := func(base point, candidates ...point) point {
		for _, p := range candidates[:len(candidates)-1] {
			if p != base {
				return p
			}
		}
		return candidates[len(candidates)-1]
	}
	bisect := func(a, b float64) float64 {
		mid := (a + b) / 2
		if math.Abs(a-b) > 180 {
			if mid >= 0 {
				return mid - 180
			}
			return mid + 180
		}
		return mid
	}
	dirs := make([]direction, len(commands))
	var last point
	for i, c := range commands {
		switch c.op {
		case 'M':
			dirs[i].none = true
		case 'C':
			dirs[i].in = degrees(last, differing(last, c.c1, c.c2, c.to))
			dirs[i].out = degrees(differing(c.to, c.c2, c.c1, last), c.to)
		default:
			dirs[i].in = degrees(last, c.to)
			dirs[i].out = dirs[i].in
		}
		last = c.to
	}
	angles := make([]float64, 0, len(commands))
	for i := 0; i+1 < len(dirs); i++ {
		a, b := dirs[i], dirs[i+1]
		switch {
		case a.none:
			angles = append(angles, b.in)
		case b.none:
			angles = append(angles, a.out)
		default:
			angles = append(angles, bisect(a.out, b.out))
		}
	}
	end := dirs[len(dirs)-1].out
	if commands[len(commands)-1].op == 'Z' && len(angles) > 0 {
		end = bisect(end, angles[0])
		angles[0] = end
	}
	return append(angles, end)
}

// pathMeasure はパス上の距離から位置と向きを求めます。
type pathMeasure struct {
	segments []pathSegment
	total    float64
}

type pathSegment struct {
	from          point
	c             pathCommand
	length, until float64
	table         []float64 // 曲線を等分した各点までの長さ
}

const curveSteps = 64

func measurePath(commands []pathCommand) *pathMeasure {
	m := &pathMeasure{}
	var current, start point
	distance := func(a, b point) float64 { return math.Hypot(b.x-a.x, b.y-a.y) }
	for _, c := range commands {
		if c.op == 'M' {
			current, start = c.to, c.to
			continue
		}
		if c.op == 'Z' {
			if current == start {
				continue
			}
			c.to = start
		}
		seg := pathSegment{from: current, c: c}
		if c.op == 'C' {
			seg.table = make([]float64, curveSteps+1)
			prev := current
			for i := 1; i <= curveSteps; i++ {
				p := seg.at(float64(i) / curveSteps)
				seg.table[i] = seg.table[i-1] + distance(prev, p)
				prev = p
			}
			seg.length = seg.table[curveSteps]
		} else {
			seg.length = distance(current, c.to)
		}
		m.total += seg.length
		seg.until = m.total
		m.segments = append(m.segments, seg)
		current = c.to
	}
	return m
}

func (s *pathSegment) at(t float64) point {
	if s.c.op != 'C' {
		return point{s.from.x + t*(s.c.to.x-s.from.x), s.from.y + t*(s.c.to.y-s.from.y)}
	}
	u := 1 - t
	f := func(p0, p1, p2, p3 float64) float64 {
		return u*u*u*p0 + 3*u*u*t*p1 + 3*u*t*t*p2 + t*t*t*p3
	}
	return point{f(s.from.x, s.c.c1.x, s.c.c2.x, s.c.to.x), f(s.from.y, s.c.c1.y, s.c.c2.y, s.c.to.y)}
}

func (s *pathSegment) angle(t float64) float64 {
	if s.c.op != 'C' {
		return degrees(s.from, s.c.to)
	}
	u := 1 - t
	f := func(p0, p1, p2, p3 float64) float64 {
		return 3*u*u*(p1-p0) + 6*u*t*(p2-p1) + 3*t*t*(p3-p2)
	}
	return degrees(point{}, point{f(s.from.x, s.c.c1.x, s.c.c2.x, s.c.to.x), f(s.from.y, s.c.c1.y, s.c.c2.y, s.c.to.y)})
}

// param は区間の始点からの距離に対応する媒介変数を返します。
func (s *pathSegment) param(distance float64) float64 {
	if s.table == nil {
		if s.length > 0 {
			return distance / s.length
		}
		return 0
	}
	if distance <= 0 {
		return 0
	}
	if distance >= s.length {
		return 1
	}
	low, high := 0, curveSteps
	for low < high-1 {
		if mid := (low + high) / 2; s.table[mid] < distance {
			low = mid
		} else {
			high = mid
		}
	}
	fraction := 0.0
	if s.table[high] > s.table[low] {
		fraction = (distance - s.table[low]) / (s.table[high] - s.table[low])
	}
	return (float64(low) + fraction) / curveSteps
}

// at は始点からの距離に対応する位置と向き (度) を返します。
func (m *pathMeasure) at(distance float64) (p point, angle float64, ok bool) {
	if distance < 0 || distance > m.total {
		return point{}, 0, false
	}
	for i := range m.segments {
		if s := &m.segments[i]; distance <= s.until {
			t := s.param(distance - (s.until - s.length))
			return s.at(t), s.angle(t), true
		}
	}
	return point{}, 0, false
}
