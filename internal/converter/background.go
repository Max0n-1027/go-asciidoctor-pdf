package converter

import (
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/theme"
)

// このファイルは、表紙・ページの背景・ランニングコンテンツのように、領域に合わせて配置する画像を扱います。

var imageAttrValueRx = regexp.MustCompile(`^image:{1,2}(.*?)\[(.*?)\]$`)

// area は画像などを配置する領域です (x と top は左上の座標)。
type area struct{ x, top, w, h float64 }

// areaImage は領域に合わせて配置する画像です。
type areaImage struct {
	path, format string
	// page は PDF から取り込むページです。
	page int
	// attrs は image:: マクロの形式で指定された属性です (マクロの形式でなければ nil)。
	attrs map[string]string
	// background は背景としての配置 (既定で領域いっぱいに広げ、position 属性を使える) を示します。
	background bool
	// symbolic は特別な値 ("" は白紙ページ、"~" は何もしない) が指定されたことを示します。
	symbolic bool
	// align と valign は領域の中での位置です (空なら中央)。valign が "offset" なら、上端から offset だけ下げます。
	align, valign string
	offset        float64
	// sized は決定済みの大きさです (nil なら配置する領域に合わせて決める)。
	sized *sizedImage
}

// resolveBackgroundImage は文書属性 (なければテーマのキー) から画像を解決します。
// 指定がないか、画像を使えない場合は (nil, false) を、"none" などで無効にされている場合は (nil, true) を返します。
func (c *Converter) resolveBackgroundImage(doc *asciidoc.Document, attrKey, themeKey string, symbolic bool) (*areaImage, bool) {
	value, ok := doc.Attributes[attrKey]
	fromTheme := !ok || attrKey == ""
	if fromTheme {
		if !c.theme.Has(themeKey) {
			return nil, false
		}
		value = c.theme.Str(themeKey)
	}
	if symbolic && (value == "" || value == "~") {
		return &areaImage{path: value, symbolic: true}, true
	}
	if value == "none" || value == "" {
		return nil, true
	}
	img := &areaImage{background: true}
	base := imageBase{}
	if m := imageAttrValueRx.FindStringSubmatch(value); m != nil {
		value, base.imagesdir = m[1], true
		img.attrs = doc.ParseAttributes(m[2], []string{"alt", "width"}, nil, map[string]string{})
	}
	if fromTheme {
		value, base = c.themeImagePath(doc, value), c.themeBase()
	} else {
		value = strings.Replace(value, "{page-layout}", c.pageLayout(), 1)
	}
	img.format = imageFormat(value, img.attrs)
	if img.path = c.resolveImagePath(doc.Block, value, base); img.path == "" {
		return nil, false
	}
	if !c.readable(img.path) {
		key := attrKey
		if key == "" {
			key = themeKey
		}
		c.logf("WARN", "%s not found or readable: %s", strings.NewReplacer("-", " ", "_", " ").Replace(key), img.path)
		return nil, false
	}
	if img.format == "pdf" {
		img.page = max(rubyToI(img.attrs["page"]), 1)
	}
	return img, true
}

// themeImagePath はテーマで指定された画像のパスに含まれる属性参照を展開します。
func (c *Converter) themeImagePath(doc *asciidoc.Document, value string) string {
	return c.applySubsDiscretely(doc, value, subsOpts{attributesOnly: true, fromTheme: true, layout: true})
}

// themeBase はテーマで指定されたパスの基準を返します。
func (c *Converter) themeBase() imageBase {
	if c.themesDir == theme.BundledDir {
		return imageBase{}
	}
	return imageBase{dir: c.themesDir}
}

// place は領域 a に合わせた画像の大きさを決めます。
func (c *Converter) place(img *areaImage, a area) (*sizedImage, error) {
	li, err := c.loadImage(img.path, img.format)
	if err != nil {
		return nil, err
	}
	bounds := [2]float64{a.w, a.h}
	fit := func() *sizedImage {
		im := c.sizeImageWithin(li, 0, bounds)
		if li.svg != nil {
			im.fit(a.w, a.h)
		} else if ratio := li.w / li.h; ratio > a.w/a.h {
			im.w, im.h = a.w, a.w/ratio
		} else {
			im.w, im.h = a.h*ratio, a.h
		}
		return im
	}
	mode := img.attrs["fit"]
	width, explicit := c.explicitImageWidth(img.attrs, widthOpts{bounds: a.w})
	switch {
	case mode == "" && !img.background && explicit:
		mode = "none"
	case mode == "", mode == "fill" && li.svg != nil:
		mode = "contain"
	}
	intrinsic := c.sizeImage(li, 0)
	switch mode {
	case "none":
		if explicit {
			return c.sizeImageWithin(li, width.of(intrinsic.w), bounds), nil
		}
		im := c.sizeImageWithin(li, 0, bounds)
		if li.svg == nil {
			// 幅の指定がなければ、画像の 1 ピクセルを 1pt とする
			im.w, im.h = li.w, li.h
		}
		return im, nil
	case "scale-down":
		if explicit {
			w := width.of(intrinsic.w)
			if w > a.w || w*(intrinsic.h/intrinsic.w) > a.h {
				return fit(), nil
			}
			return c.sizeImageWithin(li, w, bounds), nil
		}
		if intrinsic.w > a.w || intrinsic.h > a.h {
			return fit(), nil
		}
		im := c.sizeImageWithin(li, 0, bounds)
		if li.svg == nil {
			im.w, im.h = li.w, li.h
		}
		return im, nil
	case "cover":
		if a.w*(intrinsic.h/intrinsic.w) < a.h {
			im := c.sizeImageWithin(li, 0, bounds)
			im.fitHeight(a.h)
			return im, nil
		}
		return c.sizeImageWithin(li, a.w, bounds), nil
	case "fill":
		im := c.sizeImageWithin(li, 0, bounds)
		im.w, im.h = a.w, a.h
		return im, nil
	}
	return fit(), nil
}

// inkAreaImage は画像を領域 a に配置し、描いた範囲を返します。
func (c *Converter) inkAreaImage(img *areaImage, a area) (area, error) {
	im := img.sized
	if im == nil {
		var err error
		if im, err = c.place(img, a); err != nil {
			return area{}, err
		}
	}
	at := alignedArea(im, a, img.align, img.valign, img.offset)
	if img.background {
		if h, v, ok := backgroundPosition(img.attrs["position"]); ok {
			at = alignedArea(im, a, h, v, 0)
		}
	}
	return at, c.inkImage(im, at.x, at.top)
}

// alignedArea は領域 a の中で画像が占める範囲を返します。
func alignedArea(im *sizedImage, a area, align, valign string, offset float64) area {
	out := area{x: a.x, top: a.top, w: im.w, h: im.h}
	switch align {
	case "left":
	case "right":
		out.x = a.x + a.w - im.w
	default:
		out.x = a.x + (a.w-im.w)/2
	}
	switch valign {
	case "top":
	case "bottom":
		out.top = a.top - a.h + im.h
	case "offset":
		out.top = a.top - offset
	default:
		out.top = a.top - (a.h-im.h)/2
	}
	return out
}

// inkPageImage はページ全体を領域として画像を配置します。
func (c *Converter) inkPageImage(img *areaImage) error {
	_, err := c.inkAreaImage(img, c.pageArea())
	return err
}

func (c *Converter) pageArea() area { return area{0, c.pageH, c.pageW, c.pageH} }

// backgroundPosition は "left top" や "center" のような位置の指定を、水平方向と垂直方向に分けます。
func backgroundPosition(value string) (h, v string, ok bool) {
	first, second, pair := strings.Cut(value, " ")
	if !pair {
		switch value {
		case "left", "right", "center":
			return value, "center", true
		case "top", "bottom":
			return "center", value, true
		}
		return "", "", false
	}
	center := false
	for _, keyword := range []string{first, second} {
		switch keyword {
		case "left", "right":
			h = keyword
		case "top", "bottom":
			v = keyword
		case "center":
			center = true
		}
	}
	if center {
		if h == "" {
			h = "center"
		}
		if v == "" {
			v = "center"
		}
	}
	return h, v, h != "" && v != ""
}

// ---------------------------------------------------------------------------
// 表紙

// inkCoverPage は表紙 (face は "front" か "back") を配置します。
func (c *Converter) inkCoverPage(doc *asciidoc.Document, face string) {
	img, _ := c.resolveBackgroundImage(doc, face+"-cover-image", "cover_"+face+"_image", true)
	if img == nil {
		return
	}
	if img.symbolic && img.path == "~" {
		if c.media == "prepress" {
			c.pageMargins.cover[0] = c.pageMargins.forLayout(c.pageLayout())[0]
		}
		return
	}
	if face == "back" {
		c.goToPage(c.pageCount() - 1)
	}
	var err error
	switch {
	case img.symbolic:
		// 空の値は白紙の表紙を表す。表のときは後の処理でこのページが再利用されないようにする
		c.addPage(pageOpts{})
		if face == "front" {
			c.inked()
		}
	case img.format == "pdf":
		_, err = c.importPage(img.path, importOpts{page: img.page, advance: face != "back"})
	default:
		c.addPage(pageOpts{})
		err = c.inkPageImage(img)
	}
	if err != nil {
		c.logf("WARN", "could not embed %s cover image: %s; %v", face, img.path, err)
	}
}

// ---------------------------------------------------------------------------
// ページの背景と前景

// pageBackgrounds は現在の用紙の向きで使う、左右のページの背景画像を返します (0: recto, 1: verso)。
func (c *Converter) pageBackgrounds() *[2]*areaImage {
	layout := c.pageLayout()
	images := c.pageBg[layout]
	if images == nil {
		base, _ := c.resolveBackgroundImage(c.doc, "page-background-image", "page_background_image", false)
		images = &[2]*areaImage{base, base}
		for _, side := range []int{1, 0} {
			name := pageSides[side]
			if img, set := c.resolveBackgroundImage(c.doc, "page-background-image-"+name, "page_background_image_"+name, false); set {
				images[side] = img
			}
		}
		c.pageBg[layout] = images
	}
	return images
}

// drawPageBackground は新しいページに背景画像を描きます (side は 0: recto, 1: verso)。
func (c *Converter) drawPageBackground(side int) {
	images := c.pageBackgrounds()
	img := images[side]
	if img == nil {
		return
	}
	if err := c.embedPageBackground(img); err != nil {
		if images[1-side] == img {
			images[1-side] = nil
		}
		images[side] = nil
		c.logf("WARN", "could not embed page background image: %s; %v", img.path, err)
	}
}

func (c *Converter) embedPageBackground(img *areaImage) error {
	if img.format != "pdf" {
		err := c.inkPageImage(img)
		c.pages[c.page].ink = 0
		return err
	}
	// ページを PDF の内容に置き換える (背景色とランニングコンテンツは適用されない)
	r, err := c.openPDF(img.path)
	if err != nil || img.page > r.NumPages() {
		return err
	}
	ip, err := c.pdf.ImportPage(r, img.page-1)
	if err == nil {
		page := c.pdf.Pages[c.page]
		page.Chunks, page.Import, page.Imported = nil, ip, true
		// 余白は前のページから引き継ぐ (最初のページでは既定の 0.5 インチになる)
		margin := prawnMargin
		if c.page > 0 {
			margin = c.pages[c.page-1].margin
		}
		c.pages[c.page].margin = margin
		c.enterPage(c.page, c.pageW, c.pageH, margin)
	}
	return err
}

// stampForegroundImage は取り込んだページを除く各ページの前面に画像を重ねます。
func (c *Converter) stampForegroundImage(doc *asciidoc.Document, hasFrontCover bool) {
	first := 0
	if hasFrontCover {
		first = 1
	}
	stampable := func(p *pdf.Page) bool { return !p.Imported }
	if first >= c.pageCount() || !slices.ContainsFunc(c.pdf.Pages[first:], stampable) {
		return
	}
	img, _ := c.resolveBackgroundImage(doc, "page-foreground-image", "page_foreground_image", false)
	if img == nil {
		return
	}
	// 大きさはすべてのページで共通で、この時点のページ (最後のページ) に合わせて決まる
	var err error
	if img.sized, err = c.place(img, c.pageArea()); err != nil {
		panic(fatalError{imageErrorText(img.path, err)})
	}
	stamps := map[string]*stamp{}
	for i := first; i < c.pageCount(); i++ {
		if !stampable(c.pdf.Pages[i]) {
			continue
		}
		c.goToPage(i)
		layout := c.pageLayout()
		if stamps[layout] == nil {
			stamps[layout] = c.newStamp(func() {
				if err := c.inkPageImage(img); err != nil {
					panic(fatalError{imageErrorText(img.path, err)})
				}
			})
		}
		c.inkStamp(stamps[layout])
	}
}

// ---------------------------------------------------------------------------
// タイトルページのロゴ

// inkTitleLogo はタイトルページのロゴを配置します。align はロゴの配置が指定されていない場合に使います。
func (c *Converter) inkTitleLogo(doc *asciidoc.Document, align string) {
	t := c.theme
	target, ok := doc.Attributes["title-logo-image"]
	fromTheme := !ok
	if fromTheme {
		target = t.Str("title_page_logo_image")
	}
	if t.Str("title_page_logo_display") == "none" || !ok && !t.Has("title_page_logo_image") {
		return
	}
	node := asciidoc.NewBlock(doc.Block, "image")
	base := imageBase{}
	if m := imageAttrValueRx.FindStringSubmatch(target); m != nil {
		target, base.imagesdir = m[1], true
		doc.ParseAttributes(m[2], []string{"alt", "width", "height"}, nil, node.Attrs)
	}
	if fromTheme {
		target, base = c.themeImagePath(doc, target), c.themeBase()
		if base.dir != "" && !filepath.IsAbs(target) && !isURL(target) && !strings.HasPrefix(target, "data:") {
			target = filepath.Join(base.dir, target)
		}
	}
	if imageFormat(target, nil) == "pdf" {
		c.logf("ERROR", "PDF format not supported for title page logo image: %s", target)
		return
	}
	node.Attrs["target"] = target
	for _, v := range []string{node.Attrs["align"], t.Str("title_page_logo_align"), align} {
		if v == "left" || v == "center" || v == "right" {
			node.Attrs["align"] = v
			break
		}
	}
	y := c.y
	if top, ok := node.Attrs["top"]; ok {
		c.y = c.resolveTop(top)
	} else if t.Has("title_page_logo_top") {
		c.y = c.resolveTop(t.Get("title_page_logo_top"))
	} else {
		y = math.NaN()
	}
	c.indent(t.Float("title_page_logo_margin_left", 0), t.Float("title_page_logo_margin_right", 0), func() {
		c.convertImage(node, imageOpts{base: base, pinned: true})
	})
	if !math.IsNaN(y) {
		c.y = y
	}
}
