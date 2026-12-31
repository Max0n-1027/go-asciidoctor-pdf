package converter

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/svg"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/theme"
)

// pxToPt は画像のピクセル (96 dpi) をポイントに換算する係数です。
const pxToPt = 0.75

// ---------------------------------------------------------------------------
// 画像の場所と形式

var (
	dataURIRx = regexp.MustCompile(`(?s)^data:image/(png|jpe?g|gif|pdf|bmp|tiff|svg\+xml);base64,(.*)$`)
	urlRx     = regexp.MustCompile(`(?m)^[\p{L}\p{M}\p{Nl}][\p{L}\p{M}\p{N}+.-]*://`)
)

func isURL(s string) bool { return strings.Contains(s, ":/") && urlRx.MatchString(s) }

// imageLabel は警告や代替テキストに表示する画像の名前です。data URI ではデータの部分だけを表示します。
func imageLabel(target string) string {
	if m := dataURIRx.FindStringSubmatch(target); m != nil {
		return m[2]
	}
	return target
}

// imageFormat は画像の形式を返します (データ URI の種類、format 属性、拡張子の順に調べます)。
func imageFormat(target string, attrs map[string]string) string {
	if m := dataURIRx.FindStringSubmatch(target); m != nil {
		return strings.TrimSuffix(m[1], "+xml")
	}
	if f := attrs["format"]; f != "" {
		return f
	}
	if i := strings.IndexAny(target, "?#"); i >= 0 && isURL(target) {
		target = target[:i]
	}
	return strings.ToLower(strings.TrimPrefix(path.Ext(target), "."))
}

// imageBase は画像の相対パスの基準です。
type imageBase struct {
	// imagesdir が真なら文書の imagesdir 属性を、偽なら dir を基準にします。
	imagesdir bool
	dir       string
}

// resolveImagePath は画像の場所を解決します。リモートの画像を取得できない場合は警告を出し、空文字列を返します。
func (c *Converter) resolveImagePath(node *Block, target string, base imageBase) string {
	if dataURIRx.MatchString(target) {
		return target
	}
	doc := node.Doc
	dir := base.dir
	if base.imagesdir {
		if dir = doc.Attr("imagesdir"); dir == "." || dir == "./" {
			dir = ""
		}
	}
	switch {
	case filepath.IsAbs(target):
		return filepath.Clean(target)
	case isURL(target):
		return c.fetchImage(doc, target)
	case filepath.IsAbs(dir):
		return filepath.Join(dir, target)
	case isURL(dir):
		return c.fetchImage(doc, strings.TrimSuffix(dir, "/")+"/"+target)
	}
	return filepath.FromSlash(doc.SystemPath(target, dir, "image"))
}

func allowURIRead(doc *asciidoc.Document) bool { return doc != nil && doc.HasAttr("allow-uri-read") }

// fetchImage はリモートの画像を取得して保管します。同じ URL の取得と失敗の警告は 1 回だけです。
func (c *Converter) fetchImage(doc *asciidoc.Document, url string) string {
	if !allowURIRead(doc) {
		c.logf("WARN", "cannot embed remote image: %s (allow-uri-read attribute not enabled)", url)
		return ""
	}
	data, done := c.remote[url]
	if !done {
		var err error
		if data, err = fetch(url); err != nil {
			c.logf("WARN", "could not retrieve remote image: %s; %v", url, err)
		}
		c.remote[url] = data
	}
	if data == nil {
		return ""
	}
	return url
}

func fetch(url string) ([]byte, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(resp.Status)
	}
	return io.ReadAll(resp.Body)
}

// readable は resolveImagePath が返した場所を読み取れるかどうかを返します。
// ディレクトリも読み取れるものとして扱い、readImage でエラーにします (警告の内容を本家に合わせるため)。
func (c *Converter) readable(p string) bool {
	if p == "" || isURL(p) || strings.HasPrefix(p, "data:") {
		return p != ""
	}
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	f.Close()
	return true
}

// decodeBase64 は Base64 の文字列を展開します。無関係な文字は読み飛ばします (Ruby の String#unpack1('m') 相当)。
func decodeBase64(s string) []byte {
	s, _, _ = strings.Cut(s, "=")
	s = strings.Map(func(r rune) rune {
		if r < utf8.RuneSelf && (r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r == '+' || r == '/') {
			return r
		}
		return -1
	}, s)
	if len(s)%4 == 1 {
		s = s[:len(s)-1]
	}
	data, _ := base64.RawStdEncoding.DecodeString(s)
	return data
}

func (c *Converter) readImage(p string) ([]byte, error) {
	if m := dataURIRx.FindStringSubmatch(p); m != nil {
		return decodeBase64(m[2]), nil
	}
	if data, ok := c.remote[p]; ok {
		return data, nil
	}
	data, err := os.ReadFile(p)
	if errors.Is(err, syscall.EISDIR) {
		err = fmt.Errorf("Is a directory @ io_fread - %s", p)
	}
	return data, err
}

// ---------------------------------------------------------------------------
// 画像の読み込みと寸法

// loadedImage は読み込んだ画像です。
type loadedImage struct {
	path string
	data []byte
	svg  *svg.Source
	w, h float64 // ラスター画像のピクセル寸法
	err  error
}

// loadImage は画像を読み込んで解析します。結果は場所ごとに保管します。
func (c *Converter) loadImage(p, format string) (*loadedImage, error) {
	if li, ok := c.images[p]; ok {
		return li, li.err
	}
	li := &loadedImage{path: p}
	c.images[p] = li
	if li.data, li.err = c.readImage(p); li.err != nil {
		return li, li.err
	}
	if format == "svg" {
		li.svg, li.err = svg.Parse(li.data)
		return li, li.err
	}
	var w, h int
	if w, h, li.err = pdf.ImageSize(li.data); li.err == nil {
		li.w, li.h = float64(w), float64(h)
	}
	return li, li.err
}

// sizedImage は描画する大きさを決めた画像です。
type sizedImage struct {
	src  *loadedImage
	svg  *svg.Document
	w, h float64
}

// sizeImage は画像の幅を width にします。width が 0 なら画像固有の大きさを使います。
// 幅を指定していない SVG などの大きさは、現在の領域の寸法を基準に決まります。
func (c *Converter) sizeImage(li *loadedImage, width float64) *sizedImage {
	return c.sizeImageWithin(li, width, [2]float64{c.width, c.boundsHeight()})
}

func (c *Converter) sizeImageWithin(li *loadedImage, width float64, bounds [2]float64) *sizedImage {
	if li.svg != nil {
		return c.sizeSVG(li, width, 0, bounds)
	}
	im := &sizedImage{src: li, w: li.w * pxToPt, h: li.h * pxToPt}
	if width > 0 {
		im.fitWidth(width)
	}
	return im
}

// sizeSVG は SVG の大きさを決めます。width と height は指定がなければ 0 です。
func (c *Converter) sizeSVG(li *loadedImage, width, height float64, bounds [2]float64) *sizedImage {
	opts := svg.Options{Bounds: bounds, Width: width, Height: height, Fonts: svgFonts{c}, CurrentFont: c.currentFont(),
		FallbackFont: c.theme.StrOr("svg_fallback_font_family", c.theme.Str("base_font_family"))}
	if !strings.HasPrefix(li.path, "data:") {
		opts.ReadFile = c.svgFileReader(filepath.Dir(li.path))
	}
	if allowURIRead(c.doc) {
		opts.ReadWeb = fetch
	}
	drawing := li.svg.New(opts)
	return &sizedImage{src: li, svg: drawing, w: drawing.Width(), h: drawing.Height()}
}

// svgFileReader は SVG から参照されるファイルを dir を基準に読み込む関数を返します。
func (c *Converter) svgFileReader(dir string) func(string) ([]byte, error) {
	return func(name string) ([]byte, error) {
		if !filepath.IsAbs(name) {
			name = filepath.Join(dir, filepath.FromSlash(name))
		}
		name = filepath.Clean(name)
		if c.jailDir != "" && !strings.HasPrefix(name, c.jailDir+string(filepath.Separator)) {
			return nil, errors.New("file path points to location outside of jail " + c.jailDir)
		}
		return os.ReadFile(name)
	}
}

// fitWidth と fitHeight は、縦横比を保って幅または高さを指定の値にします。
func (im *sizedImage) fitWidth(w float64) {
	if im.svg != nil {
		im.svg.ResizeWidth(w)
		im.w, im.h = im.svg.Width(), im.svg.Height()
		return
	}
	scale := w / im.src.w
	im.w, im.h = im.src.w*scale, im.src.h*scale
}

func (im *sizedImage) fitHeight(h float64) {
	if im.svg != nil {
		im.svg.ResizeHeight(h)
		im.w, im.h = im.svg.Width(), im.svg.Height()
		return
	}
	scale := h / im.src.h
	im.w, im.h = im.src.w*scale, im.src.h*scale
}

// fit は縦横比を保ったまま、w × h の領域に収まる最大の大きさにします。
func (im *sizedImage) fit(w, h float64) {
	im.fitWidth(w)
	if im.h > h {
		im.fitHeight(h)
	}
}

// drawImage は左上が (x, top) になるように画像を描画します。
func (c *Converter) drawImage(g *pdf.G, im *sizedImage, x, top float64) error {
	if c.scratch > 0 {
		return nil
	}
	if im.svg == nil {
		img, err := c.pdf.AddImage(im.src.data)
		if err == nil {
			g.Image(img, x, top-im.h, im.w, im.h)
		}
		return err
	}
	page := c.pdf.Pages[c.page]
	for _, link := range im.svg.Draw(g, c.pdf, x, top) {
		page.Annots = append(page.Annots, pdf.Annot{Rect: link.Rect, URI: link.URI})
	}
	for _, issue := range im.svg.Issues() {
		c.logf("WARN", "problem encountered in image: %s; %s", im.src.path, issue)
	}
	return nil
}

// inkImage は左上が (x, top) になるように、画像を現在のページに描画します。
func (c *Converter) inkImage(im *sizedImage, x, top float64) error {
	g := pdf.NewG()
	if err := c.drawImage(g, im, x, top); err != nil {
		return err
	}
	c.draw(g)
	return nil
}

// svgFonts は SVG の中の文字に、テーマのフォントと標準 14 フォントを使えるようにします。
type svgFonts struct{ c *Converter }

func (f svgFonts) Families() []string {
	return slices.Concat(slices.Sorted(maps.Keys(f.c.fonts.files)), slices.Sorted(maps.Keys(builtinFamilies)))
}

func (f svgFonts) Styles(family string) []string {
	styles, ok := f.c.fonts.files[family]
	if !ok {
		styles = builtinFamilies[family]
	}
	return slices.Sorted(maps.Keys(styles))
}

func (f svgFonts) Font(family, style string) *pdf.Font { return f.c.fonts.get(family, style) }

func (f svgFonts) Load(data []byte) (*pdf.Font, error) {
	font, err := pdf.ParseFont(data)
	if err == nil {
		f.c.fonts.register(font)
	}
	return font, err
}

func (f svgFonts) Encode(font *pdf.Font, text string) string { return f.c.encodeText(font, text) }

// ---------------------------------------------------------------------------
// 幅の指定

// imageWidth は属性やテーマで指定された画像の幅です。
type imageWidth struct {
	value float64
	// unit は "" (pt)、"iw" (画像固有の幅に対する %)、"%" (領域の幅が決まっていない場合の %) のいずれかです。
	unit string
}

// of は幅を pt に換算します。intrinsic は画像固有の幅です。
func (w imageWidth) of(intrinsic float64) float64 {
	if w.unit == "" {
		return w.value
	}
	return intrinsic * (w.value / 100)
}

type widthOpts struct {
	bounds float64 // 0 なら % をそのまま返す
	// vw は vw 単位を、fallback はテーマの既定の幅を使えるようにし、constrain は width 属性の幅を領域の幅に制限します。
	vw, fallback, constrain bool
}

var digitsRx = regexp.MustCompile(`^\d+$`)

// explicitImageWidth は属性 (pdfwidth / scale / scaledwidth / width) やテーマから画像の幅を解決します。
func (c *Converter) explicitImageWidth(attrs map[string]string, o widthOpts) (imageWidth, bool) {
	percent := func(s string) imageWidth {
		if o.bounds == 0 {
			return imageWidth{leadingFloat(s), "%"}
		}
		return imageWidth{value: leadingFloat(s) / 100 * o.bounds}
	}
	length := func(s string) imageWidth {
		if v, ok := strings.CutSuffix(s, "vw"); ok && o.vw {
			return imageWidth{value: c.pageW * (leadingFloat(v) / 100)}
		}
		return imageWidth{value: theme.StrToPt(s)}
	}
	if v, ok := attrs["pdfwidth"]; ok {
		switch {
		case strings.HasSuffix(v, "%"):
			return percent(v), true
		case strings.HasSuffix(v, "iw"):
			return imageWidth{leadingFloat(v), "iw"}, true
		}
		return length(v), true
	}
	if v, ok := attrs["scale"]; ok {
		return imageWidth{leadingFloat(v), "iw"}, true
	}
	if v, ok := attrs["scaledwidth"]; ok {
		if strings.HasSuffix(v, "%") {
			return percent(v), true
		}
		return imageWidth{value: theme.StrToPt(v)}, true
	}
	if o.fallback {
		switch v := c.theme.Get("image_width").(type) {
		case float64:
			return imageWidth{value: v}, true
		case string:
			if strings.HasSuffix(v, "%") {
				return percent(v), true
			}
			return length(v), true
		}
	}
	v, ok := attrs["width"]
	if !ok {
		return imageWidth{}, false
	}
	var w imageWidth
	switch {
	case strings.HasSuffix(v, "%"):
		w = percent(v)
	case digitsRx.MatchString(v):
		w.value = leadingFloat(v) * pxToPt
	default:
		return imageWidth{}, false
	}
	if o.constrain && w.unit == "" {
		w.value = min(o.bounds, w.value)
	}
	return w, true
}

// intrinsicWidth は画像固有の幅 (pt) を返します。読み込めない画像では 0 です。
func (c *Converter) intrinsicWidth(p, format string) float64 {
	li, err := c.loadImage(p, format)
	if err != nil {
		return 0
	}
	return c.sizeImage(li, 0).w
}

func imageErrorText(p string, err error) string {
	return fmt.Sprintf("could not embed image: %s; %v", imageLabel(p), err)
}
