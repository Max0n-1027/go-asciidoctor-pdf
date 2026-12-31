package converter

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/theme"
)

// placeholder はインライン画像の場所を確保するための文字です。幅は文字間隔で指定します。
const placeholder = "\u2063"

// normalize は断片をフォントごとに分け、フォントで表せない文字を置き換えます。
func (b *textBox) normalize(frags []frag) []frag {
	c := b.c
	if len(c.fallbackFonts) > 0 {
		var out []frag
		for i := range frags {
			out = b.splitByFont(out, &frags[i])
		}
		frags = out
	} else {
		frags = append([]frag(nil), frags...)
	}
	for i := range frags {
		f := &frags[i]
		if f.image != nil {
			continue
		}
		family := f.family
		if family == "" {
			family = c.fontFamily
		}
		f.text = c.encodeText(c.fonts.get(family, "normal"), f.text)
	}
	return frags
}

// encodeText は文字列をフォントで表せる文字に置き換えます。表せない文字があれば警告を出します。
func (c *Converter) encodeText(font *pdf.Font, text string) string {
	out, ok := font.Normalize(text)
	if !ok && c.Verbose && c.scratch == 0 {
		c.logf("WARN", "The following text could not be fully converted to the Windows-1252 character set:\n%s",
			strings.TrimRightFunc("| "+strings.ReplaceAll(strings.TrimSuffix(text, "\n"), "\n", "\n| "), unicode.IsSpace))
	}
	return out
}

// splitByFont は断片を、文字を表示できるフォント (代替フォントを含む) ごとに分けて out に加えます。
func (b *textBox) splitByFont(out []frag, f *frag) []frag {
	if f.image != nil {
		return append(out, *f)
	}
	c := b.c
	style := styleName(f.bold || c.fontBold, f.italic || c.fontItalic)
	family := f.family
	if family == "" {
		family = c.fontFamily
	}
	fontFor := func(r rune) string {
		if r == 0 || c.fonts.get(family, style).HasGlyph(r) {
			return family
		}
		for _, name := range c.fallbackFonts {
			if c.fonts.get(name, style).HasGlyph(r) {
				return name
			}
		}
		c.warnMissingGlyph(r, family)
		return family
	}
	start, current := 0, ""
	add := func(end int) {
		if end == start {
			return
		}
		part := *f
		part.text = f.text[start:end]
		if current != family {
			part.family = current
		}
		out = append(out, part)
		start = end
	}
	for i, r := range f.text {
		if name := fontFor(r); name != current {
			add(i)
			current = name
		}
	}
	add(len(f.text))
	return out
}

func (c *Converter) warnMissingGlyph(r rune, family string) {
	if !c.Verbose || c.scratch > 0 || c.missingChars[r] || r == '\n' {
		return
	}
	c.missingChars[r] = true
	c.logf("WARN", "Could not locate the character `%c' (\\u%04x) in the following fonts: %s", r, r, strings.Join(append([]string{family}, c.fallbackFonts...), ", "))
}

// face は断片を描画するフォントと大きさを返します。
func (b *textBox) face(f *frag) (*pdf.Font, float64) {
	c := b.c
	font := c.currentFont()
	if f.family != "" || f.bold || f.italic {
		family := f.family
		if family == "" {
			family = c.fontFamily
		}
		font = c.fonts.get(family, styleName(f.bold, f.italic))
	}
	return font, c.fragSize(f)
}

const subSupRelativeSize = 0.583

// fragSize は断片のフォントサイズを返します。
func (c *Converter) fragSize(f *frag) float64 {
	scale := 1.0
	if f.sub || f.sup {
		scale = subSupRelativeSize
	}
	if f.sizeRel == "" {
		size := f.size
		if size == 0 {
			size = c.fontSize
		}
		return size * scale
	}
	n := leadingFloat(f.sizeRel) * scale
	switch {
	case strings.HasSuffix(f.sizeRel, "rem"):
		return c.rootFontSize * n
	case strings.HasSuffix(f.sizeRel, "em"):
		return c.fontSize * n
	case strings.HasSuffix(f.sizeRel, "%"):
		return c.fontSize * (n / 100)
	}
	return n
}

// spacingOf は断片の文字間隔を返します。画像の断片では、確保する幅を文字間隔で表します。
func (b *textBox) spacingOf(f *frag) float64 {
	if f.image != nil && f.image.placed {
		return f.image.w
	}
	return b.o.charSpacing
}

// measure は断片の書式でテキストの幅を測ります。
func (b *textBox) measure(f *frag, text string, kerning bool) float64 {
	font, size := b.face(f)
	return measureText(font, size, b.spacingOf(f), text, kerning)
}

func measureText(font *pdf.Font, size, spacing float64, text string, kerning bool) float64 {
	if text == placeholder {
		return spacing
	}
	width := font.Measure(text, kerning) * (size / 1000)
	if n := utf8.RuneCountInString(text); n > 0 {
		width += spacing * float64(n-1)
	}
	return width
}

// fragWidth は断片の幅の指定を pt に換算します。
func (c *Converter) fragWidth(spec string) float64 {
	if strings.HasSuffix(spec, "em") {
		return leadingFloat(spec) * c.fontSize
	}
	return theme.StrToPt(spec)
}
