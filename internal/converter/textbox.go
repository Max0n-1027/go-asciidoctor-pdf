package converter

import (
	"math"
	"strings"
	"unicode/utf8"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
)

// このファイルは Prawn の Text::Formatted (Box / Arranger / LineWrap / Fragment) と、
// Asciidoctor PDF によるその拡張を移植したものです。改行位置と座標を本家と一致させるため、
// 計算の順序まで合わせています。

// textOpts は文字組みの設定です。
type textOpts struct {
	align               string
	leading             float64
	charSpacing         float64
	noKerning           bool
	normalizeLineHeight bool
	forceJustify        bool
	singleLine          bool
	bottomGutter        float64
	// indentFirst は最初の行だけに加える字下げ (負値で突き出し)
	indentFirst float64
	// initialGap は書き始めのページごとに入れる行頭の余白
	initialGap float64
	// firstLine は続きの行がある最初の行であることを示す
	firstLine bool
	// finalGap は最後の行の下にも行間を入れる
	finalGap bool
	// valign と valignOffset は枠の中での垂直方向の配置
	valign       string
	valignOffset float64
	// shrinkToFit は収まるまでフォントを小さくする
	shrinkToFit bool
	// noCharWrap は 1 行に収まらない単語を文字単位で折り返さない
	noCharWrap bool
}

// unlimitedHeight は高さを制限しない場合の枠の高さです。
const unlimitedHeight = 1e8

// textBox は書式付きの断片の列を、指定した枠の中に流し込みます。
type textBox struct {
	c             *Converter
	frags         []frag
	x, top        float64
	width, height float64
	o             textOpts
	// indent は最初の行だけに適用する字下げ
	indent  float64
	kerning bool

	queue arranger
	// 直近の行の寸法
	line     textLine
	baseline float64
	lines    int
	// everythingPrinted はすべての断片を配置し終えたかどうかを示す
	everythingPrinted bool
	// lastBaseline は最後に描画した行のベースラインの位置
	lastBaseline float64
}

// textLine は 1 行に並べる断片です。
type textLine struct {
	frags             []lineFrag
	width             float64
	spaces            int
	asc, desc, height float64
	paraEnd           bool
}

// lineFrag は行に配置した断片です。
type lineFrag struct {
	*frag
	shown               string
	font                *pdf.Font
	size, spacing       float64
	width               float64
	asc, desc, height   float64
	excludeTrailing     bool
	left, baseline, end float64
}

func (c *Converter) newTextBox(frags []frag, x, top, width, height float64, o textOpts) *textBox {
	return &textBox{c: c, frags: frags, x: x, top: top, width: width, height: height, o: o}
}

// render は枠に収まるだけの行を配置し、残りの断片を返します。ink が偽なら計測だけを行います。
func (b *textBox) render(ink bool) []frag {
	c := b.c
	b.kerning = c.kerning && !b.o.noKerning && c.currentFont().HasKerning()
	frags := b.normalize(b.frags)
	if b.o.shrinkToFit {
		size := c.fontSize
		defer func() { c.fontSize = size }()
		for {
			b.wrap(frags, false)
			if b.everythingPrinted || c.fontSize <= 5 {
				break
			}
			c.fontSize = max(c.fontSize-0.5, 5)
		}
	}
	switch b.o.valign {
	case "center", "middle":
		b.wrap(frags, false)
		h := b.textHeight()
		b.top -= (b.height-h+b.line.desc)*0.5 + b.o.valignOffset
		b.height = h
	case "bottom":
		b.wrap(frags, false)
		h := b.textHeight()
		b.top -= b.height - h + b.o.valignOffset
		b.height = h
	default:
		b.top -= b.o.valignOffset
	}
	return b.wrap(frags, ink)
}

// textHeight は配置した行全体の高さを返します。
func (b *textBox) textHeight() float64 { return math.Abs(b.baseline - b.line.desc) }

// lineGap は最後の行の行送りに含まれる余白です。
func (b *textBox) lineGap() float64 { return b.line.height - (b.line.asc + b.line.desc) }

// wrap は断片を行に分けながら配置し、枠に収まらなかった断片を返します。
func (b *textBox) wrap(frags []frag, ink bool) []frag {
	b.placeImages(frags)
	b.queue = newArranger(b, frags)
	b.line = textLine{}
	b.baseline, b.lines = 0, 0
	w := &lineWrap{b: b, q: &b.queue, noCharWrap: b.o.noCharWrap}
	var highlight *frag
	var spacer frag
	for stop := false; !stop; {
		width, indent := b.width, 0.0
		if b.indent != 0 && b.lines == 0 {
			indent = b.indent
			width -= indent
		}
		if len(frags) > 0 && frags[0].linenum {
			// 行番号付きのソースコード: 折り返した行の先頭に行番号と同じ幅の空白を補う
			q := &b.queue
			if first := q.peek(0); first.linenum {
				spacer = *first
				spacer.text = nbsp + strings.Repeat(" ", utf8.RuneCountInString(first.text)-1)
				highlight = nil
				if second := q.peek(1); second != nil && second.highlight {
					h := *second
					highlight = &h
				}
			} else {
				first.text = strings.TrimLeft(first.text, " \t")
				if highlight != nil {
					q.unshift(*highlight)
				}
				q.unshift(spacer)
			}
		}
		line := w.wrapLine(width)
		if b.o.noCharWrap && len(b.queue.consumed) == 0 && !b.queue.finished() {
			// 1 語も入らない
			break
		}
		b.line = line
		if !b.fits(&line) {
			b.queue.repack(&line)
			break
		}
		if b.lines == 0 {
			b.baseline = -line.asc
		} else {
			b.baseline -= line.height + b.o.leading
		}
		b.lines++
		if ink {
			b.drawLine(&line, b.x+indent, width)
		}
		stop = b.o.singleLine || b.queue.finished()
	}
	b.everythingPrinted = b.queue.finished()
	return b.queue.rest()
}

// fits は行が枠の残りの高さに収まるかどうかを返します。
func (b *textBox) fits(line *textLine) bool {
	height := b.height
	if b.o.bottomGutter > 0 && b.queue.finished() {
		full := false
		for i := range line.frags {
			full = full || line.frags[i].image != nil && line.frags[i].image.fullHeight
		}
		if !full {
			height -= b.o.bottomGutter
		}
	}
	need := line.asc + line.desc
	if b.lines > 0 {
		need = line.desc + line.height + b.o.leading
	}
	return math.Abs(b.baseline)+need <= height+0.0001
}
