package pdf

import (
	"bytes"
	"errors"
	"math"
	"regexp"
	"strconv"
)

// Reader は既存の PDF ファイルを読み込みます。
type Reader struct {
	data    []byte
	version string
	xref    map[int]xrefEntry
	trailer Dict
	cache   map[int]any
	busy    map[int]bool
	stms    map[int]map[int]any
	offsets map[int]int
	crypt   *decrypter
	pages   []Dict
	walked  bool
}

var headerVersionRx = regexp.MustCompile(`^%PDF-(\d\.\d)`)

// OpenReader は PDF のデータを解析します。
func OpenReader(data []byte) (*Reader, error) {
	start := bytes.Index(data[:min(len(data), 1024)], []byte("%PDF-"))
	if start < 0 {
		return nil, errors.New("not a PDF file")
	}
	r := &Reader{data: data[start:], version: "1.4", xref: map[int]xrefEntry{}, cache: map[int]any{}, busy: map[int]bool{}, stms: map[int]map[int]any{}}
	if m := headerVersionRx.FindSubmatch(r.data); m != nil {
		r.version = string(m[1])
	}
	if err := r.loadXrefChain(); err != nil || r.trailer["Root"] == nil {
		r.reconstruct()
	}
	if r.catalog() == nil {
		r.reconstruct()
		if r.catalog() == nil {
			return nil, errors.New("the PDF has no document catalog")
		}
	}
	if enc := r.trailer["Encrypt"]; enc != nil {
		if err := r.unlock(enc); err != nil {
			return nil, err
		}
	}
	// カタログのバージョン指定はヘッダーより優先される
	if v, ok := r.catalog()["Version"].(Name); ok && string(v) > r.version {
		r.version = string(v)
	}
	return r, nil
}

// catalog は文書カタログを返します。
func (r *Reader) catalog() Dict {
	root, _ := r.resolve(r.trailer["Root"]).(Dict)
	return root
}

// unlock は暗号化辞書 enc に従って、オブジェクトを復号できるようにします。
func (r *Reader) unlock(enc any) error {
	num := -1
	if ref, ok := enc.(Ref); ok {
		num = ref.Num
	}
	d, _ := r.resolve(enc).(Dict)
	if d == nil {
		return errors.New("the PDF has an invalid encryption dictionary")
	}
	crypt, err := newDecrypter(r, d, num)
	if err != nil {
		return err
	}
	// 復号前に読み込んだオブジェクトは破棄する
	r.crypt = crypt
	r.cache = map[int]any{}
	r.stms = map[int]map[int]any{}
	return nil
}

// Version は PDF のバージョン (例: "1.7") を返します。
func (r *Reader) Version() string { return r.version }

// parseIndirectAt は位置 off にある間接オブジェクト "n g obj ... endobj" を解析します。
func (r *Reader) parseIndirectAt(off, want int) (any, error) {
	if off < 0 || off >= len(r.data) {
		return nil, errors.New("object offset out of range")
	}
	l := &lexer{b: r.data, pos: off}
	next := func() string {
		l.skip()
		return l.regular()
	}
	num, err1 := strconv.Atoi(next())
	_, err2 := strconv.Atoi(next())
	if err1 != nil || err2 != nil || next() != "obj" || want >= 0 && num != want {
		return nil, errors.New("invalid object header")
	}
	v, err := l.object(0)
	if err != nil {
		return nil, err
	}
	d, ok := v.(Dict)
	if !ok {
		return v, nil
	}
	l.skip()
	if !bytes.HasPrefix(r.data[l.pos:], []byte("stream")) {
		return d, nil
	}
	l.pos += len("stream")
	l.accept('\r')
	l.accept('\n')
	return &Stream{Dict: d, Data: r.streamData(l.pos, r.intOf(d["Length"], -1))}, nil
}

// streamData は位置 start から始まるストリームの内容を返します。長さが正しくなければ endstream を探します。
func (r *Reader) streamData(start, length int) []byte {
	if end := start + length; length >= 0 && end <= len(r.data) && endstreamAt(r.data, end) {
		return r.data[start:end]
	}
	data, _, _ := bytes.Cut(r.data[start:], []byte("endstream"))
	if trimmed, ok := bytes.CutSuffix(data, []byte("\n")); ok {
		return bytes.TrimSuffix(trimmed, []byte("\r"))
	}
	return bytes.TrimSuffix(data, []byte("\r"))
}

func endstreamAt(b []byte, p int) bool {
	for p < len(b) && isSpace(b[p]) {
		p++
	}
	return bytes.HasPrefix(b[p:], []byte("endstream"))
}

// get は番号 num のオブジェクトを返します (存在しなければ nil)。
func (r *Reader) get(num int) any {
	if v, ok := r.cache[num]; ok {
		return v
	}
	if r.busy[num] {
		return nil
	}
	r.busy[num] = true
	defer delete(r.busy, num)
	var obj any
	e, ok := r.xref[num]
	switch {
	case ok && e.typ == 1:
		v, err := r.parseIndirectAt(e.off, num)
		if err != nil {
			if off, found := r.scan()[num]; found {
				v, err = r.parseIndirectAt(off, num)
			}
		}
		if err == nil {
			obj = r.decryptObject(v, num, e.gen)
		}
	case ok && e.typ == 2:
		if objs := r.objStm(e.stm); objs != nil {
			obj = objs[num]
		}
	case !ok:
		if off, found := r.scan()[num]; found {
			if v, err := r.parseIndirectAt(off, num); err == nil {
				obj = r.decryptObject(v, num, 0)
			}
		}
	}
	r.cache[num] = obj
	return obj
}

func (r *Reader) decryptObject(v any, num, gen int) any {
	if r.crypt == nil || num == r.crypt.encNum {
		return v
	}
	return r.crypt.object(v, num, gen)
}

// objStm はオブジェクトストリームに含まれるオブジェクトを返します。
func (r *Reader) objStm(num int) map[int]any {
	if objs, ok := r.stms[num]; ok {
		return objs
	}
	r.stms[num] = nil
	s, ok := r.get(num).(*Stream)
	if !ok {
		return nil
	}
	data, err := r.Decode(s)
	if err != nil {
		return nil
	}
	n := r.intOf(s.Dict["N"], 0)
	first := r.intOf(s.Dict["First"], 0)
	l := &lexer{b: data}
	objs := map[int]any{}
	type pair struct{ num, off int }
	var pairs []pair
	for i := 0; i < n; i++ {
		a, err1 := l.object(0)
		b, err2 := l.object(0)
		an, ok1 := a.(int64)
		bn, ok2 := b.(int64)
		if err1 != nil || err2 != nil || !ok1 || !ok2 {
			break
		}
		pairs = append(pairs, pair{int(an), int(bn)})
	}
	for _, p := range pairs {
		ol := &lexer{b: data, pos: first + p.off}
		if ol.pos < 0 || ol.pos >= len(data) {
			continue
		}
		if v, err := ol.object(0); err == nil {
			if _, isKw := v.(keyword); !isKw {
				objs[p.num] = v
			}
		}
	}
	r.stms[num] = objs
	return objs
}

// resolve は間接参照をたどって値を返します。
func (r *Reader) resolve(v any) any {
	for i := 0; i < 32; i++ {
		ref, ok := v.(Ref)
		if !ok {
			return v
		}
		v = r.get(ref.Num)
	}
	return nil
}

func (r *Reader) dict(v any) Dict {
	switch x := r.resolve(v).(type) {
	case Dict:
		return x
	case *Stream:
		return x.Dict
	}
	return nil
}

func (r *Reader) number(v any) (float64, bool) {
	switch x := r.resolve(v).(type) {
	case int64:
		return float64(x), true
	case float64:
		return x, true
	}
	return 0, false
}

func (r *Reader) intOf(v any, def int) int {
	if f, ok := r.number(v); ok {
		return int(f)
	}
	return def
}

func (r *Reader) ints(v any) []int {
	arr, ok := r.resolve(v).(Array)
	if !ok {
		return nil
	}
	out := make([]int, 0, len(arr))
	for _, e := range arr {
		out = append(out, r.intOf(e, 0))
	}
	return out
}

// rect は矩形の配列を [左下 x, 左下 y, 右上 x, 右上 y] に正規化します。
func (r *Reader) rect(v any) ([4]float64, bool) {
	arr, ok := r.resolve(v).(Array)
	if !ok || len(arr) < 4 {
		return [4]float64{}, false
	}
	var out [4]float64
	for i := 0; i < 4; i++ {
		f, ok := r.number(arr[i])
		if !ok {
			return [4]float64{}, false
		}
		out[i] = f
	}
	x1, x2 := math.Min(out[0], out[2]), math.Max(out[0], out[2])
	y1, y2 := math.Min(out[1], out[3]), math.Max(out[1], out[3])
	if x2-x1 <= 0 || y2-y1 <= 0 {
		return [4]float64{}, false
	}
	return [4]float64{x1, y1, x2, y2}, true
}

var inheritablePageKeys = []Name{"Resources", "MediaBox", "CropBox", "Rotate"}

// pageDicts はページ辞書の一覧を返します (継承される属性は各ページにコピー済み)。
func (r *Reader) pageDicts() []Dict {
	if r.walked {
		return r.pages
	}
	r.walked = true
	root := r.dict(r.trailer["Root"])
	if root == nil {
		return nil
	}
	visited := map[int]bool{}
	var walk func(node any, inherited Dict, depth int)
	walk = func(node any, inherited Dict, depth int) {
		if depth > 64 || len(r.pages) > 100000 {
			return
		}
		if ref, ok := node.(Ref); ok {
			if visited[ref.Num] {
				return
			}
			visited[ref.Num] = true
		}
		d := r.dict(node)
		if d == nil {
			return
		}
		inh := Dict{}
		for k, v := range inherited {
			inh[k] = v
		}
		for _, k := range inheritablePageKeys {
			if v, ok := d[k]; ok && v != nil {
				inh[k] = v
			}
		}
		kids, hasKids := r.resolve(d["Kids"]).(Array)
		if d["Type"] == Name("Pages") || (d["Type"] != Name("Page") && hasKids) {
			for _, kid := range kids {
				walk(kid, inh, depth+1)
			}
			return
		}
		page := Dict{}
		for k, v := range d {
			page[k] = v
		}
		for k, v := range inh {
			if _, has := page[k]; !has {
				page[k] = v
			}
		}
		r.pages = append(r.pages, page)
	}
	walk(root["Pages"], Dict{}, 0)
	return r.pages
}

// NumPages はページ数を返します。
func (r *Reader) NumPages() int { return len(r.pageDicts()) }

func (r *Reader) names(v any) []Name {
	switch x := r.resolve(v).(type) {
	case Name:
		return []Name{x}
	case Array:
		out := make([]Name, 0, len(x))
		for _, e := range x {
			if n, ok := r.resolve(e).(Name); ok {
				out = append(out, n)
			}
		}
		return out
	}
	return nil
}
