// Package svg は SVG 画像を PDF の描画命令に変換します。
// Asciidoctor PDF が使う prawn-svg と同じ規則で要素を解釈し、同じ順序で演算子を書き出します。
//
// 変換は 2 段階で行います。まず要素を描画命令 (call) の木に展開し、次にそれを内容ストリームへ書き出します。
// クリップやパターンは、展開済みの命令を複製して使います。
package svg

import (
	"encoding/base64"
	"errors"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
)

// Source は解析済みの SVG 文書です。大きさや描画先が異なる Document を何度でも作れます。
type Source struct{ root *node }

// Parse は SVG 文書を解析します。
func Parse(data []byte) (*Source, error) {
	root, err := parseXML(data)
	if err != nil {
		return nil, err
	}
	return &Source{root}, nil
}

// HasWidth はルート要素に width 属性があるかどうかを返します。
func (s *Source) HasWidth() bool {
	_, ok := s.root.attr("width")
	return ok
}

// Options は SVG の描画条件です。
type Options struct {
	// Bounds は大きさの基準にする領域の寸法です。
	Bounds [2]float64
	// Width と Height は描画する大きさです (0 なら SVG の指定に従う)。両方を指定した場合は幅を優先します。
	Width, Height float64
	Fonts         Fonts
	// FallbackFont は指定のフォントが見つからないときに使うファミリーです。
	FallbackFont string
	// CurrentFont は FallbackFont も見つからないときに使うフォントです。
	CurrentFont *pdf.Font
	// ReadFile と ReadWeb は、SVG から参照されるファイルと URL を読み込みます (nil なら読み込まない)。
	ReadFile, ReadWeb func(string) ([]byte, error)
}

// Document は描画する大きさを決めた SVG です。
type Document struct {
	root    *node
	opts    Options
	size    *sizing
	issues  []string
	byID    map[string]*element
	servers map[string]*element // グラデーションとパターン
	// resolving は処理中のグラデーションとパターン (参照の循環を見つけるため)
	resolving map[string]bool
	// ancestors は要素の内側に引き継がれる状態
	ancestors map[*node]state
	styles    map[*node][]declaration
	faces     map[string]map[string]*pdf.Font // @font-face で登録されたフォント
	external  map[string]*node
	// top は入れ子の SVG を含む画像全体の文書です。
	top *Document
}

// New は描画する大きさを決めた文書を作ります。
func (s *Source) New(opts Options) *Document {
	d := newDocument(s.root, opts, s.root.attr)
	if opts.Width > 0 {
		d.size.reqWidth = &opts.Width
	}
	if opts.Height > 0 {
		d.size.reqHeight = &opts.Height
	}
	d.size.calculate()
	return d
}

func newDocument(root *node, opts Options, attr func(string) (string, bool)) *Document {
	d := &Document{root: root, opts: opts, byID: map[string]*element{}, servers: map[string]*element{},
		resolving: map[string]bool{}, ancestors: map[*node]state{}, external: map[string]*node{}}
	d.top = d
	d.size = newSizing(opts.Bounds, attr)
	return d
}

// Width と Height は描画する大きさを返します。
func (d *Document) Width() float64  { return d.size.outWidth }
func (d *Document) Height() float64 { return d.size.outHeight }

// ResizeWidth は縦横比を保って幅を w にします。
func (d *Document) ResizeWidth(w float64) {
	d.size.reqWidth, d.size.reqHeight = &w, nil
	d.size.calculate()
}

// ResizeHeight は縦横比を保って高さを h にします。
func (d *Document) ResizeHeight(h float64) {
	d.size.reqWidth, d.size.reqHeight = nil, &h
	d.size.calculate()
}

// Issues は対応していない要素などの警告を返します。
func (d *Document) Issues() []string { return d.issues }

func (d *Document) issue(msg string) {
	if t := d.top; !slices.Contains(t.issues, msg) {
		t.issues = append(t.issues, msg)
	}
}

func (d *Document) rootCalls(st state) []*call {
	var out callList
	newElement(d, d.root, &out, st, kindRoot).process()
	return out.items
}

var (
	dataURLRx = regexp.MustCompile(`(?i)^data:image/(png|jpe?g|svg\+xml);base64(;[a-z0-9]+)*,`)
	schemeRx  = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9+.-]*):`)
)

// load は SVG から参照されるデータを読み込みます。
func (d *Document) load(ref string) ([]byte, error) {
	if len(ref) >= 5 && strings.EqualFold(ref[:5], "data:") {
		m := dataURLRx.FindString(ref)
		if m == "" {
			return nil, errors.New("prawn-svg only supports base64-encoded image/png, image/jpeg, image/jpg, and image/svg+xml data URLs")
		}
		return decodeBase64(ref[len(m):]), nil
	}
	scheme := ""
	if m := schemeRx.FindStringSubmatch(ref); m != nil {
		scheme = strings.ToLower(m[1])
	}
	switch scheme {
	case "http", "https":
		if d.top.opts.ReadWeb != nil {
			return d.top.opts.ReadWeb(ref)
		}
	case "", "file":
		if d.opts.ReadFile != nil {
			name := ref
			if u, err := url.Parse(ref); err == nil {
				name = u.Path
			}
			return d.opts.ReadFile(name)
		}
	}
	return nil, errors.New("No handler available for this URL scheme")
}

func decodeBase64(s string) []byte {
	s = strings.Map(func(r rune) rune {
		if r <= ' ' || r == '=' {
			return -1
		}
		return r
	}, s)
	out, _ := base64.RawStdEncoding.DecodeString(s)
	return out
}

func isWebURL(ref string) bool {
	m := schemeRx.FindStringSubmatch(ref)
	return m != nil && (strings.EqualFold(m[1], "http") || strings.EqualFold(m[1], "https"))
}

// resolveURL は base を基準に参照先を解決します。
func resolveURL(base, ref string) string {
	if schemeRx.MatchString(ref) || base == "" {
		return ref
	}
	if schemeRx.MatchString(base) {
		if u, err := url.Parse(base); err == nil {
			if r, err := u.Parse(ref); err == nil {
				return r.String()
			}
		}
		return ref
	}
	if path.IsAbs(ref) {
		return ref
	}
	return path.Join(path.Dir(base), ref)
}

// fontFace は @font-face で指定されたフォントを登録します。
func (d *Document) fontFace(decls []declaration) {
	values := map[string]string{}
	for _, decl := range decls {
		values[decl.name] = decl.value
	}
	family := strings.Trim(values["font-family"], `"' `)
	if family == "" || d.opts.Fonts == nil {
		return
	}
	weight, italic := weightName(values["font-weight"]), values["font-style"] == "italic" || values["font-style"] == "oblique"
	style := subfamily(weight, italic)
	register := func(f *pdf.Font) {
		if d.faces == nil {
			d.faces = map[string]map[string]*pdf.Font{}
		}
		if d.faces[family] == nil {
			d.faces[family] = map[string]*pdf.Font{}
		}
		d.faces[family][style] = f
	}
	for _, entry := range splitSources(values["src"]) {
		parts := parseCSSValues(entry)
		if len(parts) == 0 || len(parts[0].args) == 0 {
			continue
		}
		switch parts[0].fn {
		case "local":
			if face := d.findFont(parts[0].args[0], weight, italic); face != nil {
				register(face.font)
				return
			}
		case "url":
			if len(parts) > 1 && parts[1].fn == "format" && !slices.Contains([]string{"truetype", "opentype"}, parts[1].args[0]) {
				continue
			}
			ref := parts[0].args[0]
			data, err := d.load(ref)
			if err == nil {
				var f *pdf.Font
				if f, err = d.opts.Fonts.Load(data); err == nil {
					register(f)
					return
				}
				err = errors.New("font data could not be parsed")
			}
			d.issue("Failed to load @font-face font from " + ref + ": " + err.Error())
		}
	}
}

func splitSources(s string) []string {
	var out []string
	depth, start := 0, 0
	quote := rune(0)
	for i, ch := range s {
		switch {
		case quote != 0:
			if ch == quote {
				quote = 0
			}
		case ch == '"' || ch == '\'':
			quote = ch
		case ch == '(':
			depth++
		case ch == ')':
			depth--
		case ch == ',' && depth == 0:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}
