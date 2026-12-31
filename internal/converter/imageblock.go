package converter

import (
	"regexp"
	"slices"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
)

type imageOpts struct {
	base imageBase
	// pinned は改ページや枠線、下の余白を付けずに、現在の位置に配置します。
	pinned bool
}

var alignments = []string{"left", "center", "right"}

// imageAlignment は画像ブロックの配置と、回り込みの指定 (left / right。なければ空文字列) を返します。
func (c *Converter) imageAlignment(node *Block) (align, floatTo string) {
	if v := node.Attr("float"); v == "left" || v == "right" {
		return v, v
	}
	if v, ok := node.Attrs["align"]; ok {
		if slices.Contains(alignments, v) {
			return v, ""
		}
		return "left", ""
	}
	roles := node.Roles()
	for i := len(roles) - 1; i >= 0; i-- {
		if slices.Contains(alignments, roles[i]) {
			return roles[i], ""
		}
	}
	return c.theme.StrOr("image_align", "left"), ""
}

// convertImage は画像ブロックを配置します。画像を使えない場合は代わりに代替テキストを出力します。
func (c *Converter) convertImage(node *Block, o imageOpts) {
	target := node.Attr("target")
	format := imageFormat(target, node.Attrs)
	if format == "pdf" {
		c.convertPDFImage(node, target, o)
		return
	}
	align, floatTo := c.imageAlignment(node)
	p := c.resolveImagePath(node, target, o.base)
	if p != "" && !c.readable(p) {
		c.logf("WARN", "image to embed not found or not readable: %s", p)
		p = ""
	}
	if p == "" {
		c.onImageError(node, target, align, o)
		return
	}
	li, err := c.loadImage(p, format)
	if err == nil {
		err = c.placeImageBlock(node, li, align, floatTo, o)
	}
	if err != nil {
		c.logf("WARN", "%s", imageErrorText(p, err))
		c.onImageError(node, target, align, o)
	}
}

// placeImageBlock は読み込んだ画像を、キャプションなどとともに配置します。
func (c *Converter) placeImageBlock(node *Block, li *loadedImage, align, floatTo string, o imageOpts) (err error) {
	t := c.theme
	available := c.width
	width, _ := c.explicitImageWidth(node.Attrs, widthOpts{bounds: available, vw: true, fallback: true, constrain: true})
	scale := 0.0
	if width.unit == "iw" {
		scale, width.value = width.value/100, 0
	}

	caption := captionOpts{category: "image", bottom: t.StrOr("image_caption_end", "bottom") == "bottom", blockAlign: align,
		blockWidth: width.value, maxWidth: t.Get("image_caption_max_width")}
	if s, _ := caption.maxWidth.(string); floatTo != "" && !strings.HasPrefix(s, "fit-content") {
		caption.maxWidth = "fit-content"
	}
	captionHeight := 0.0
	if node.HasTitle() {
		captionHeight = c.captionHeight(node.CaptionedTitle(), caption)
	}

	var im *sizedImage
	place := func() {
		im = c.sizeImage(li, width.value)
		switch {
		case scale > 0 && li.svg != nil:
			im.fitWidth(min(available, im.w*scale))
		case scale > 0:
			im.fitWidth(im.w * scale)
		case width.value == 0 && im.w > available && (li.svg == nil || li.svg.HasWidth()):
			im.fitWidth(available)
		}
		if !o.pinned && im.h > c.cursor()-captionHeight && !c.atPageTop() && !(isFirstChild(node) && c.atTop[node.Parent]) {
			c.advancePage()
		}
		if rest := c.cursor() - captionHeight; im.h > rest && rest > 0 {
			im.fitHeight(rest)
		}
		c.addDestForBlock(node)
		caption.blockWidth = im.w
		if !caption.bottom && node.HasTitle() {
			c.inkCaption(node.CaptionedTitle(), caption)
		}
		x, top := c.left+alignOffset(align, available, im.w), c.y
		if err = c.inkImage(im, x, top); err != nil {
			return
		}
		if !o.pinned && !node.HasRole("noborder") {
			c.drawImageBorder(x, top, im.w, im.h)
		}
		if link := node.Attr("link"); link != "" {
			c.linkImage(link, x, top, im.w, im.h)
		}
		c.moveDown(im.h)
	}
	if node.Option("align-to-page") {
		c.spanPageWidth(place)
	} else {
		place()
	}
	if err != nil {
		return err
	}
	if caption.bottom && node.HasTitle() {
		c.inkCaption(node.CaptionedTitle(), caption)
	}
	if next := nextEnclosedBlock(node, false); !o.pinned && next != nil {
		if floatTo != "" && next.Context == "paragraph" && im.w < c.width {
			c.initFloatBox(im.w, im.h+captionHeight, floatTo)
		} else {
			c.themeMargin("block", "bottom", true)
		}
	}
	return nil
}

// alignOffset は幅 available の領域に幅 w のものを配置するときの、左端からの距離を返します。
func alignOffset(align string, available, w float64) float64 {
	switch align {
	case "center":
		return (available - w) * 0.5
	case "right":
		return available - w
	}
	return 0
}

// spanPageWidth は左右の余白を取り除き、ページ全体の幅を領域として fn を呼びます。
func (c *Converter) spanPageWidth(fn func()) {
	c.indent(-c.left, -(c.pageW - c.left - c.width), fn)
}

func (c *Converter) drawImageBorder(x, top, w, h float64) {
	t := c.theme
	if t.Str("image_border_fit") == "auto" {
		x, w = c.left, c.width
	}
	border := c.resolveThemeColor("image_border_color", c.themeClr("base_border_color"), clr{})
	c.fillAndStroke(x, top, w, h, clr{}, border, t.Get("image_border_width"), t.Str("image_border_style"), t.Float("image_border_radius", 0))
}

// linkImage は画像の範囲にリンクを付けます。
func (c *Converter) linkImage(uri string, x, top, w, h float64) {
	if c.scratch > 0 {
		return
	}
	a := pdf.Annot{Rect: [4]float64{x, top - h, x + w, top}, URI: uri}
	if dest, ok := strings.CutPrefix(uri, "#"); ok {
		a.URI, a.Dest = "", dest
	}
	page := c.pdf.Pages[c.page]
	page.Annots = append(page.Annots, a)
}

// onImageError は画像の代わりに代替テキストを出力します。
func (c *Converter) onImageError(node *Block, target, align string, o imageOpts) {
	template := "%{link}[%{alt}]%{/link} | <em>%{target}</em>"
	if c.theme.Has("image_alt_content") {
		if template = c.theme.Str("image_alt_content"); template == "" {
			return
		}
	}
	open, end := "", ""
	if link := node.Attr("link"); link != "" {
		open, end = `<a href="`+link+`">`, "</a>"
	}
	text := strings.NewReplacer("%{link}", open, "%{/link}", end, "%{alt}", node.Attr("alt"), "%{target}", imageLabel(target)).Replace(template)
	c.themeFont("image_alt", -1, func() {
		c.inkProse(text, prose{align: align, margin: fptr(0), noNormalize: true})
	})
	if node.HasTitle() {
		c.inkCaption(node.CaptionedTitle(), captionOpts{category: "image", bottom: true})
	}
	if !o.pinned {
		c.marginAfter("block", node)
	}
}

// ---------------------------------------------------------------------------
// 音声と動画

var vimeoThumbnailRx = regexp.MustCompile(`<thumbnail_url>(.*?)</thumbnail_url>`)

func (c *Converter) convertAudio(node *Block) {
	c.inkMediaLink(node, c.mediaURI(node), "audio")
}

// convertVideo は動画へのリンクを出力します。サムネイル画像があれば、リンク付きの画像ブロックとして出力します。
func (c *Converter) convertVideo(node *Block) {
	poster, target := node.Attr("poster"), node.Attr("target")
	uri, kind := "", "video"
	switch poster {
	case "youtube":
		uri, kind, poster = "https://www.youtube.com/watch?v="+target, "YouTube video", ""
		if allowURIRead(c.doc) {
			poster = "https://img.youtube.com/vi/" + target + "/maxresdefault.jpg"
		}
	case "vimeo":
		uri, kind, poster = "https://vimeo.com/"+target, "Vimeo video", ""
		if allowURIRead(c.doc) {
			data, _ := fetch("https://vimeo.com/api/oembed.xml?url=https%3A//vimeo.com/" + target + "&width=1280")
			if m := vimeoThumbnailRx.FindSubmatch(data); m != nil {
				poster = string(m[1])
			}
		}
	default:
		uri = c.mediaURI(node)
	}
	if poster == "" {
		c.inkMediaLink(node, uri, kind)
		return
	}
	original := node.Attrs
	defer func() { node.Attrs = original }()
	node.Attrs = map[string]string{}
	for k, v := range original {
		node.Attrs[k] = v
	}
	node.Attrs["target"], node.Attrs["link"] = poster, uri
	c.convertImage(node, imageOpts{base: imageBase{imagesdir: true}})
}

// mediaURI は音声や動画の参照先を imagesdir を基準に解決します。
func (c *Converter) mediaURI(node *Block) string {
	target, dir := node.Attr("target"), ""
	if node.Doc != nil {
		dir = strings.TrimSuffix(c.rootDoc(node.Doc).Attr("imagesdir"), "/")
	}
	if dir == "" || dir == "." || isURL(target) || strings.HasPrefix(target, "/") {
		return target
	}
	return dir + "/" + target
}

func (c *Converter) inkMediaLink(node *Block, uri, kind string) {
	c.addDestForBlock(node)
	symbol := "\u25ba"
	if node.Doc != nil && c.rootDoc(node.Doc).Attr("icons") == "font" {
		glyph, _ := c.iconGlyph("fas", "play")
		symbol = `<font name="fas">` + glyph + "</font>"
	}
	c.inkProse(symbol+nbsp+`<a href="`+uri+`">`+uri+`</a> <em>(`+kind+`)</em>`, prose{noNormalize: true, margin: fptr(0)})
	if node.HasTitle() {
		c.inkCaption(node.Title(), captionOpts{bottom: true})
	}
	c.marginAfter("block", node)
}
