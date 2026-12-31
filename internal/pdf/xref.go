package pdf

import (
	"bytes"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strconv"
)

type xrefEntry struct {
	typ      byte // 0: 空き, 1: ファイル内, 2: オブジェクトストリーム内
	off      int
	stm, idx int
	gen      int
}

// loadXrefChain は、最新の相互参照から順に Prev をたどって、すべての相互参照を読み込みます。
func (r *Reader) loadXrefChain() error {
	marker := bytes.LastIndex(r.data, []byte("startxref"))
	if marker < 0 {
		return errors.New("startxref not found")
	}
	l := &lexer{b: r.data, pos: marker + len("startxref")}
	v, err := l.object(0)
	start, ok := v.(int64)
	if err != nil || !ok {
		return errors.New("invalid startxref")
	}
	seen := map[int]bool{}
	for queue := []int{int(start)}; len(queue) > 0; {
		off := queue[0]
		queue = queue[1:]
		if off <= 0 || off >= len(r.data) || seen[off] {
			continue
		}
		seen[off] = true
		trailer, err := r.loadXrefSection(off)
		if err != nil {
			return err
		}
		if r.trailer == nil {
			r.trailer = trailer
		} else {
			for k, v := range trailer {
				if _, has := r.trailer[k]; !has && k != "Prev" && k != "XRefStm" {
					r.trailer[k] = v
				}
			}
		}
		if hybrid, ok := trailer["XRefStm"].(int64); ok {
			queue = append([]int{int(hybrid)}, queue...)
		}
		if prev, ok := trailer["Prev"].(int64); ok {
			queue = append(queue, int(prev))
		}
	}
	if len(r.xref) == 0 || r.trailer == nil {
		return errors.New("empty cross-reference table")
	}
	return nil
}

// loadXrefSection は位置 off の相互参照を読み込み、トレーラーを返します。
func (r *Reader) loadXrefSection(off int) (Dict, error) {
	l := &lexer{b: r.data, pos: off}
	l.skip()
	if bytes.HasPrefix(r.data[l.pos:], []byte("xref")) {
		l.pos += len("xref")
		return r.loadXrefTable(l)
	}
	obj, err := r.parseIndirectAt(off, -1)
	if err != nil {
		return nil, err
	}
	s, ok := obj.(*Stream)
	if !ok || s.Dict["Type"] != Name("XRef") {
		return nil, errors.New("invalid cross-reference stream")
	}
	return s.Dict, r.loadXrefStream(s)
}

// addEntry は相互参照の項目を登録します。新しい相互参照から順に読むので、登録済みの項目が優先されます。
func (r *Reader) addEntry(num int, entry xrefEntry) {
	if _, exists := r.xref[num]; !exists {
		r.xref[num] = entry
	}
}

// loadXrefTable は相互参照表を、xref の後ろから読み込みます。
func (r *Reader) loadXrefTable(l *lexer) (Dict, error) {
	next := func() string {
		l.skip()
		return l.regular()
	}
	for token := next(); token != "trailer"; token = next() {
		start, err1 := strconv.Atoi(token)
		count, err2 := strconv.Atoi(next())
		if err1 != nil || err2 != nil || count < 0 {
			return nil, errors.New("invalid cross-reference table")
		}
		for num := start; num < start+count && l.pos < len(l.b); num++ {
			off, _ := strconv.Atoi(next())
			gen, _ := strconv.Atoi(next())
			if next() == "n" && off > 0 {
				r.addEntry(num, xrefEntry{typ: 1, off: off, gen: gen})
			} else {
				r.addEntry(num, xrefEntry{typ: 0})
			}
		}
	}
	v, err := l.object(0)
	trailer, ok := v.(Dict)
	if err != nil || !ok {
		return nil, errors.New("invalid trailer")
	}
	return trailer, nil
}

// loadXrefStream は相互参照ストリーム (PDF 1.5 以降) を読み込みます。
func (r *Reader) loadXrefStream(s *Stream) error {
	data, err := r.Decode(s)
	if err != nil {
		return err
	}
	widths := r.ints(s.Dict["W"])
	if len(widths) < 3 || min(widths[0], widths[1], widths[2]) < 0 || widths[0]+widths[1]+widths[2] == 0 {
		return errors.New("invalid cross-reference stream widths")
	}
	rowLen := widths[0] + widths[1] + widths[2]
	index := r.ints(s.Dict["Index"])
	if len(index) < 2 {
		index = []int{0, r.intOf(s.Dict["Size"], 0)}
	}
	field := func(width int) (v int) {
		for _, b := range data[:width] {
			v = v<<8 | int(b)
		}
		data = data[width:]
		return v
	}
	for i := 0; i+1 < len(index); i += 2 {
		for num := index[i]; num < index[i]+index[i+1] && rowLen <= len(data); num++ {
			typ := 1
			if widths[0] > 0 {
				typ = field(widths[0])
			}
			a, b := field(widths[1]), field(widths[2])
			switch typ {
			case 1:
				r.addEntry(num, xrefEntry{typ: 1, off: a, gen: b})
			case 2:
				r.addEntry(num, xrefEntry{typ: 2, stm: a, idx: b})
			default:
				r.addEntry(num, xrefEntry{typ: 0})
			}
		}
	}
	return nil
}

var objHeaderRx = regexp.MustCompile(`(\d+)[\x00\t\n\f\r ]+(\d+)[\x00\t\n\f\r ]+obj\b`)

// scan はファイル全体から "n g obj" を探して各オブジェクトの位置を返します (相互参照表が壊れている場合の代替)。
func (r *Reader) scan() map[int]int {
	if r.offsets != nil {
		return r.offsets
	}
	r.offsets = map[int]int{}
	for _, m := range objHeaderRx.FindAllSubmatchIndex(r.data, -1) {
		if m[0] > 0 && r.data[m[0]-1] >= '0' && r.data[m[0]-1] <= '9' {
			continue
		}
		num, err := strconv.Atoi(string(r.data[m[2]:m[3]]))
		if err == nil {
			r.offsets[num] = m[0]
		}
	}
	return r.offsets
}

// reconstruct は相互参照表を使わずにオブジェクトとトレーラーを復元します。
func (r *Reader) reconstruct() {
	r.xref = map[int]xrefEntry{}
	r.cache = map[int]any{}
	r.stms = map[int]map[int]any{}
	offsets := r.scan()
	for num, off := range offsets {
		r.xref[num] = xrefEntry{typ: 1, off: off}
	}
	trailer := r.scanTrailers()
	nums := slices.Sorted(maps.Keys(offsets))
	for _, num := range nums {
		s, ok := r.get(num).(*Stream)
		if !ok {
			continue
		}
		switch s.Dict["Type"] {
		case Name("XRef"):
			for k, v := range s.Dict {
				if _, has := trailer[k]; !has {
					trailer[k] = v
				}
			}
		case Name("ObjStm"):
			for n := range r.objStm(num) {
				r.addEntry(n, xrefEntry{typ: 2, stm: num})
			}
		}
	}
	if _, ok := r.resolve(trailer["Root"]).(Dict); !ok {
		for _, num := range nums {
			if d, ok := r.get(num).(Dict); ok && d["Type"] == Name("Catalog") {
				trailer["Root"] = Ref{Num: num}
				break
			}
		}
	}
	r.trailer = trailer
	r.cache = map[int]any{}
}

// scanTrailers はファイル内のすべてのトレーラーを、後ろのものを優先してまとめます。
func (r *Reader) scanTrailers() Dict {
	trailer := Dict{}
	marker := []byte("trailer")
	for pos := 0; ; {
		i := bytes.Index(r.data[pos:], marker)
		if i < 0 {
			return trailer
		}
		pos += i + len(marker)
		l := &lexer{b: r.data, pos: pos}
		if v, err := l.object(0); err == nil {
			d, _ := v.(Dict)
			maps.Copy(trailer, d)
		}
	}
}
