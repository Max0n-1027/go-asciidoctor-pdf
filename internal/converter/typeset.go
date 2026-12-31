package converter

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/theme"
)

// このファイルは、断片の列を現在位置から流し込む処理 (Prawn の formatted_text とその拡張に相当) です。

// resolveSize はテーマなどで指定されたフォントサイズ (数値・em・rem・%) を pt に換算します。
func (c *Converter) resolveSize(spec any, cur float64) float64 {
	switch v := spec.(type) {
	case float64:
		if v == 1 {
			return c.rootFontSize
		}
		if v < 1 {
			return cur * v
		}
		return v
	case string:
		n := theme.StrToPt(strings.TrimRight(v, "rem%"))
		if f, err := strconv.ParseFloat(strings.TrimRight(v, "rem%"), 64); err == nil {
			n = f
		}
		switch {
		case strings.HasSuffix(v, "rem"):
			return c.rootFontSize * n
		case strings.HasSuffix(v, "em"):
			return cur * n
		case strings.HasSuffix(v, "%"):
			return cur * n / 100
		}
		if n > 0 {
			return n
		}
	}
	return cur
}

// flow は断片を流し込んだ結果です。
type flow struct {
	rest []frag
	// printed は 1 行以上配置できたこと、finished はすべて配置し終えたことを示す
	printed, finished bool
	// page は rest の先頭の断片が最初に残ったページ (1 始まり)
	page int
}

// pour は断片を現在位置からページの下端まで流し込みます。
// restPage は断片が持ち越されてきたページです (新しく書き始めるときは 0)。
func (c *Converter) pour(frags []frag, restPage int, o textOpts) flow {
	page := c.page + 1
	if len(frags) > 0 && restPage != page {
		c.y -= o.initialGap
	}
	box := c.newTextBox(frags, c.left, c.y, c.width, c.y-c.bottom, o)
	box.indent = 0
	rest := box.render(true)
	out := flow{rest: rest, printed: box.lines > 0, finished: box.everythingPrinted}
	if len(rest) > 0 {
		out.page = page
		if !out.printed && restPage != 0 && restPage != page {
			var text strings.Builder
			for i := range rest {
				if rest[i].image != nil {
					text.WriteString(rest[i].image.path)
				} else {
					text.WriteString(rest[i].text)
				}
			}
			c.logf("ERROR", "cannot fit formatted text on page: %s", text.String())
			c.markPageEmpty()
			out.rest = nil
		}
	}
	c.y -= box.textHeight()
	if o.finalGap || o.firstLine && out.printed && !out.finished {
		c.y -= box.lineGap() + o.leading
	}
	return out
}

// pourRest は残りの断片を次のページ以降に流し込みます。
func (c *Converter) pourRest(f flow, o textOpts) {
	for len(f.rest) > 0 {
		c.advancePage()
		f = c.pour(f.rest, f.page, o)
	}
}

// fillText は断片を現在位置から流し込みます。ページをまたぐ場合は改ページします。
func (c *Converter) fillText(frags []frag, o textOpts) {
	if o.indentFirst == 0 {
		c.pourRest(c.pour(frags, 0, o), o)
		return
	}
	firstLine := func() (f flow) {
		first := o
		first.singleLine, first.firstLine = true, true
		c.indent(o.indentFirst, 0, func() { f = c.pour(frags, 0, first) })
		return
	}
	f := firstLine()
	if !f.printed && !f.finished {
		c.advancePage()
		f = firstLine()
	}
	if !f.finished {
		c.pourRest(c.pour(f.rest, f.page, o), o)
	}
}

// firstLineOpts は段落の 1 行目だけに適用する書式です。
type firstLineOpts struct {
	hasStyle     bool
	bold, italic bool
	color        clr
	transform    string
}

// fillTextFirstLine は 1 行目だけ別の書式で配置し、残りを通常の書式で流し込みます。
func (c *Converter) fillTextFirstLine(frags []frag, o textOpts, first firstLineOpts) {
	saved := c.saveFont()
	if first.hasStyle {
		c.fontBold, c.fontItalic = first.bold, first.italic
	}
	if first.color.set {
		c.fontColor = first.color
	}
	fo := o
	fo.singleLine, fo.firstLine = true, true
	// 1 行目に入る範囲を調べる
	box := c.newTextBox(slices.Clone(frags), 0, 0, c.width-o.indentFirst, unlimitedHeight, fo)
	rest := box.render(false)
	// Prawn は試し描きの前に断片の色を取り除くので、試し描きの結果から作る部分は文中の色を失う
	dropColors(rest)
	dropColors(box.queue.consumed)
	page := 0
	if len(rest) > 0 {
		page = c.page + 1
	}
	if first.transform != "" && first.transform != "none" {
		// 文字変換によって改行位置が変わらないよう、1 行目だけを変換し、収まるように縮小する
		line := box.queue.consumed
		frags = slices.Clone(line)
		for i := range frags {
			frags[i].text = transformPlain(frags[i].text, first.transform)
		}
		fo.shrinkToFit = true
		if len(rest) > 0 {
			fo.finalGap = true
			fo.forceJustify = o.align == "justify" && len(line) > 0 && line[len(line)-1].text != "\n"
		}
	}
	c.indent(o.indentFirst, 0, func() {
		f := c.pour(frags, 0, fo)
		if !f.printed && !f.finished {
			// 1 行目が入らなければ、次のページから通常の書式で配置する
			rest, page = f.rest, f.page
			dropColors(rest)
		}
	})
	c.restoreFont(saved)
	if len(rest) > 0 {
		c.pourRest(c.pour(rest, page, o), o)
	}
}

// dropColors は断片に個別に指定された文字色を取り除きます。
func dropColors(frags []frag) {
	for i := range frags {
		frags[i].color = clr{}
	}
}

// heightOfFragments は断片を幅 width に流し込んだときの高さを返します。
func (c *Converter) heightOfFragments(frags []frag, width float64, o textOpts) float64 {
	h := 0.0
	c.measuring(func() {
		box := c.newTextBox(frags, 0, 0, width, unlimitedHeight, o)
		box.render(false)
		h = box.textHeight()
	})
	return h
}

// measuring は fn の実行中、警告を出さずに計測だけを行う状態にします。
func (c *Converter) measuring(fn func()) {
	c.scratch++
	defer func() { c.scratch-- }()
	fn()
}

// widthOfFragments は、断片を折り返さずに並べたときの、最も長い行の幅を返します。
// 代替フォントは考慮しません。末尾の空白を幅に含めないのは最後の行だけです。
func (c *Converter) widthOfFragments(frags []frag) float64 {
	var byLine []frag
	for _, f := range frags {
		for i, text := range strings.Split(f.text, "\n") {
			if i > 0 {
				byLine = append(byLine, frag{text: "\n"})
			}
			if text != "" || f.image != nil {
				part := f
				part.text = text
				byLine = append(byLine, part)
			}
		}
	}
	widest, width := 0.0, 0.0
	c.measuring(func() {
		box := c.newTextBox(nil, 0, 0, 0, 0, textOpts{})
		box.kerning = c.kerning
		for i := range byLine {
			family := cmp.Or(byLine[i].family, c.fontFamily)
			byLine[i].text = c.encodeText(c.fonts.get(family, "normal"), byLine[i].text)
		}
		q := arranger{b: box, consumed: byLine}
		for _, f := range q.finalize().frags {
			if f.text == "\n" {
				width = 0
				continue
			}
			width += f.width
			widest = max(widest, width)
		}
	})
	return widest
}

// renderedWidthOfString は代替フォントを考慮した文字列の幅を返します。
func (c *Converter) renderedWidthOfString(s string) float64 {
	width := 0.0
	c.measuring(func() {
		box := c.newTextBox(nil, 0, 0, 0, 0, textOpts{})
		for _, f := range box.normalize([]frag{{text: s, bold: c.fontBold, italic: c.fontItalic}}) {
			width += box.measure(&f, f.text, c.kerning)
		}
	})
	return width
}

// drawTextBox は固定領域内にテキストを描画します (改ページしません)。height が 0 以下なら高さを制限しません。
// 戻り値は描画した高さです。
func (c *Converter) drawTextBox(frags []frag, x, top, width, height float64, o textOpts) float64 {
	if height <= 0 {
		height = unlimitedHeight
	}
	box := c.newTextBox(frags, x, top, width, height, o)
	box.render(true)
	return box.textHeight()
}
