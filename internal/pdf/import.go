package pdf

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// ImportedPage は他の PDF から取り込んだページです。
// 上に何も描かないページは元の内容とリソースをそのままコピーし、描く場合は Form XObject として包んで配置します
// (リソース名の衝突を避けるため)。
type ImportedPage struct {
	// MediaBox は元のページの MediaBox です ([左下 x, 左下 y, 右上 x, 右上 y])。
	MediaBox [4]float64
	// Boxes は CropBox / BleedBox / TrimBox / ArtBox です。
	Boxes  map[string][4]float64
	Rotate int

	src       *Reader
	content   []byte
	streams   any
	resources any
	group     any
	annots    []any
	resName   string
}

// Content は元のページの内容ストリーム (復号済み) を返します。
func (p *ImportedPage) Content() []byte { return p.content }

// Width と Height は MediaBox の寸法を返します。
func (p *ImportedPage) Width() float64  { return p.MediaBox[2] - p.MediaBox[0] }
func (p *ImportedPage) Height() float64 { return p.MediaBox[3] - p.MediaBox[1] }

type importKey struct {
	r     *Reader
	index int
}

// ImportPage は r の index 番目 (0 始まり) のページを取り込みます。同じページは一度だけ取り込みます。
func (d *Document) ImportPage(r *Reader, index int) (*ImportedPage, error) {
	if d.importCache == nil {
		d.importCache = map[importKey]*ImportedPage{}
	}
	key := importKey{r, index}
	if ip, ok := d.importCache[key]; ok {
		return ip, nil
	}
	pages := r.pageDicts()
	if index < 0 || index >= len(pages) {
		return nil, fmt.Errorf("page %d not found", index+1)
	}
	pd := pages[index]
	ip := &ImportedPage{src: r, Boxes: map[string][4]float64{}, streams: pd["Contents"], resources: pd["Resources"], group: pd["Group"]}
	mb, ok := r.rect(pd["MediaBox"])
	if !ok {
		mb = [4]float64{0, 0, 612, 792}
	}
	ip.MediaBox = mb
	for _, k := range []string{"CropBox", "BleedBox", "TrimBox", "ArtBox"} {
		if b, ok := r.rect(pd[Name(k)]); ok {
			ip.Boxes[k] = b
		}
	}
	ip.Rotate = ((r.intOf(pd["Rotate"], 0)%360)/90*90 + 360) % 360
	content, err := r.pageContent(pd)
	if err != nil {
		return nil, err
	}
	ip.content = content
	if annots, ok := r.resolve(pd["Annots"]).(Array); ok {
		ip.annots = annots
	}
	ip.resName = d.AddResource("XObject", "Imp", func(b *Builder) int { return b.w.formXObject(ip) })
	d.importCache[key] = ip
	if r.version > d.Version && r.version <= "2.0" {
		d.Version = r.version
	}
	return ip, nil
}

// pageContent はページの内容ストリームを復号し、分割されていればつないで返します。
func (r *Reader) pageContent(page Dict) ([]byte, error) {
	switch c := r.resolve(page["Contents"]).(type) {
	case *Stream:
		return r.Decode(c)
	case Array:
		var content []byte
		for _, e := range c {
			s, ok := r.resolve(e).(*Stream)
			if !ok {
				continue
			}
			data, err := r.Decode(s)
			if err != nil {
				return nil, err
			}
			content = append(append(content, data...), '\n')
		}
		return content, nil
	case nil:
		return nil, nil
	}
	return nil, errors.New("invalid page contents")
}

// copier は取り込み元の PDF のオブジェクトを出力側にコピーします。
type copier struct {
	w     *writer
	r     *Reader
	ids   map[int]int
	queue []int
}

func newCopier(w *writer, r *Reader) *copier {
	return &copier{w: w, r: r, ids: map[int]int{}}
}

// pageLike はページツリーやカタログなど、コピーすると元の文書全体を引き込んでしまうオブジェクトかどうかを返します。
func (cp *copier) pageLike(v any) bool {
	d := cp.r.dict(v)
	if d == nil {
		return false
	}
	switch d["Type"] {
	case Name("Page"), Name("Pages"), Name("Catalog"), Name("Outlines"):
		return true
	}
	return false
}

func (cp *copier) ref(ref Ref) int {
	if id, ok := cp.ids[ref.Num]; ok {
		return id
	}
	obj := cp.r.get(ref.Num)
	if obj == nil || cp.pageLike(obj) {
		cp.ids[ref.Num] = 0
		return 0
	}
	id := cp.w.alloc()
	cp.ids[ref.Num] = id
	cp.queue = append(cp.queue, ref.Num)
	return id
}

// flush はコピー待ちのオブジェクトをすべて書き出します。
func (cp *copier) flush() {
	for len(cp.queue) > 0 {
		num := cp.queue[0]
		cp.queue = cp.queue[1:]
		id := cp.ids[num]
		switch obj := cp.r.get(num).(type) {
		case *Stream:
			cp.w.setRawStream(id, cp.streamDict(obj), obj.Data)
		default:
			cp.w.set(id, cp.ser(obj))
		}
	}
}

// streamDict はストリームの辞書の項目 (Length を除く) を書き出します。
func (cp *copier) streamDict(s *Stream) string {
	dict := Dict{}
	for k, v := range s.Dict {
		if k != "Length" {
			dict[k] = v
		}
	}
	return strings.TrimSuffix(strings.TrimPrefix(cp.ser(dict), "<<"), ">>")
}

func encodeName(n Name) string {
	var b strings.Builder
	b.WriteByte('/')
	for i := 0; i < len(n); i++ {
		c := n[i]
		if c < 0x21 || c > 0x7e || c == '#' || isDelim(c) {
			fmt.Fprintf(&b, "#%02X", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// ser は値を PDF の構文で書き出します (間接参照は出力側の番号に置き換えます)。
func (cp *copier) ser(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case bool:
		return strconv.FormatBool(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case Name:
		return encodeName(x)
	case String:
		return "<" + fmt.Sprintf("%X", []byte(x)) + ">"
	case Ref:
		if id := cp.ref(x); id > 0 {
			return strconv.Itoa(id) + " 0 R"
		}
		return "null"
	case Array:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = cp.ser(e)
		}
		return "[" + strings.Join(parts, " ") + "]"
	case Dict:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, string(k))
		}
		sort.Strings(keys)
		var b strings.Builder
		b.WriteString("<<")
		for _, k := range keys {
			b.WriteString(encodeName(Name(k)))
			b.WriteByte(' ')
			b.WriteString(cp.ser(x[Name(k)]))
			b.WriteByte(' ')
		}
		b.WriteString(">>")
		return b.String()
	case *Stream:
		// ストリームは直接値にできないので間接オブジェクトとして書き出す
		return strconv.Itoa(cp.w.addRawStream(cp.streamDict(x), x.Data)) + " 0 R"
	}
	return "null"
}

// annotation は取り込んだページの注釈を書き出し、その番号を返します (書き出さない場合は 0)。
// 元の文書のページを指すリンクやポップアップは取り込めないため除外します。
func (cp *copier) annotation(v any) int {
	d := cp.r.dict(v)
	if d == nil {
		return 0
	}
	sub, _ := cp.r.resolve(d["Subtype"]).(Name)
	if sub == "Popup" {
		return 0
	}
	if sub == "Link" {
		if _, ok := d["Dest"]; ok {
			return 0
		}
		if a := cp.r.dict(d["A"]); a != nil {
			if s, _ := cp.r.resolve(a["S"]).(Name); s == "GoTo" {
				return 0
			}
		}
	}
	out := Dict{}
	for k, val := range d {
		switch k {
		case "P", "Parent", "Popup", "IRT", "StructParent":
			continue
		}
		out[k] = val
	}
	return cp.w.add(cp.ser(out))
}

func (w *docWriter) copier(r *Reader) *copier {
	cp := w.copiers[r]
	if cp == nil {
		cp = newCopier(w.writer, r)
		w.copiers[r] = cp
	}
	return cp
}

// serOr は値を書き出します。値がなければ空の辞書や配列などの def を返します。
func (cp *copier) serOr(v any, def string) string {
	if v == nil {
		return def
	}
	return cp.ser(v)
}

// copyContents は取り込んだページの内容ストリームへの参照を配列として返します。
func (w *docWriter) copyContents(ip *ImportedPage) string {
	cp := w.copier(ip.src)
	if streams, ok := ip.src.resolve(ip.streams).(Array); ok {
		return cp.ser(streams)
	}
	return "[" + cp.serOr(ip.streams, "") + "]"
}

// formXObject は取り込んだページを Form XObject として書き出し、その番号を返します。
func (w *docWriter) formXObject(ip *ImportedPage) int {
	cp := w.copier(ip.src)
	dict := fmt.Sprintf("/Type /XObject /Subtype /Form /FormType 1 /BBox %s /Resources %s", box(ip.MediaBox), cp.serOr(ip.resources, "<< >>"))
	if ip.group != nil {
		dict += " /Group " + cp.ser(ip.group)
	}
	return w.addStream(dict, ip.content, w.doc.Compress)
}
