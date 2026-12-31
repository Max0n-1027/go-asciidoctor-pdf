package converter

import (
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
)

// placeImages は断片のうち画像の寸法を決め、行に必要な大きさを確保します。
// 使えない画像は代替テキストのまま残します。
func (b *textBox) placeImages(frags []frag) {
	for i := range frags {
		if im := frags[i].image; im != nil && !im.placed {
			b.placeImage(&frags[i])
		}
	}
}

func (b *textBox) placeImage(f *frag) {
	c := b.c
	// 画像の寸法は配置するたびに決めるため、元の断片と共有しない
	im := *f.image
	li, err := c.loadImage(im.path, im.format)
	if err != nil {
		c.logf("WARN", "%s", imageErrorText(im.path, err))
		f.image = nil
		return
	}
	width, scale := im.requestedWidth(b.width)
	im.sizedImage = c.sizeImage(li, width)
	if width == 0 && im.w*scale != im.w || im.w > b.width {
		im.fitWidth(min(im.w*scale, b.width))
	}
	frameHeight := c.boundsHeight()
	maxHeight := frameHeight
	switch {
	case im.fit == "line":
		maxHeight = min(maxHeight, fontHeight(c.currentFont(), c.fontSize))
	case im.fit == "none":
		maxHeight = c.top - c.margin[2]
	case c.cell != nil && c.cell.text:
		maxHeight = c.cell.outer
	}
	if im.h > maxHeight {
		im.fitHeight(maxHeight)
	}
	font := c.currentFont()
	if lineHeight := fontHeight(font, c.fontSize); im.h > lineHeight*1.5 {
		// 行より大きい画像は、下端をディセンダーに揃えて行の高さを広げる
		im.enlarged = true
		im.desc = descender(font, c.fontSize)
		im.asc = im.h - im.desc
		if im.h == frameHeight {
			im.asc -= c.calcLineMetrics(c.baseLineHeight).padTop
			im.fullHeight = true
		}
		f.size, f.sizeRel = im.h*(c.fontSize/lineHeight), ""
	}
	im.placed = true
	f.image = &im
	f.text = placeholder
}

// requestedWidth は img 要素で指定された幅を返します。width が 0 なら、画像固有の幅に scale を掛けた幅にします。
func (im *inlineImage) requestedWidth(available float64) (width, scale float64) {
	switch spec := im.width; {
	case spec == "":
		return available, 1
	case spec == "auto":
		return 0, 1
	case strings.HasPrefix(spec, "auto*"):
		return 0, leadingFloat(spec[5:])
	default:
		number, intrinsic, percent := strings.Cut(spec, "%")
		width = leadingFloat(number)
		if percent {
			// % の後ろに画像固有の幅が続く場合は、その幅に対する割合
			base := available
			if intrinsic != "" {
				base = leadingFloat(intrinsic)
			}
			width = width / 100 * base
		}
		return min(width, available), 1
	}
}

func (c *Converter) drawInlineImage(g *pdf.G, f *lineFrag, top, bottom float64) {
	im := f.image
	imageTop := top - (top-bottom-im.h)/2
	if im.enlarged {
		imageTop = bottom + im.h
	}
	if err := c.drawImage(g, im.sizedImage, f.left+(f.end-f.left-im.w)/2, imageTop); err != nil {
		c.logf("WARN", "%s", imageErrorText(im.path, err))
	}
}
