package pdf

import (
	"bytes"
	"maps"
	"math/bits"
	"slices"
)

func (f *Font) glyphRange(gid int) (int, int) {
	loca := f.table("loca")
	if f.locaLong {
		if 4*gid+8 > len(loca) {
			return 0, 0
		}
		return int(be.Uint32(loca[4*gid:])), int(be.Uint32(loca[4*gid+4:]))
	}
	if 2*gid+4 > len(loca) {
		return 0, 0
	}
	return 2 * int(be.Uint16(loca[2*gid:])), 2 * int(be.Uint16(loca[2*gid+2:]))
}

// subset は使用済みグリフだけを残したフォントプログラムを生成します。
// グリフ ID は元のまま保持し、未使用グリフのアウトラインを空にします。
func (f *Font) subset() []byte {
	glyf := f.table("glyf")
	keep := f.usedGlyphs()
	newGlyf := make([]byte, 0, len(glyf)/4)
	newLoca := make([]byte, 0, 4*(f.numGlyphs+1))
	for gid := range f.numGlyphs {
		newLoca = be.AppendUint32(newLoca, uint32(len(newGlyf)))
		if keep[gid] {
			newGlyf = pad4(append(newGlyf, f.outline(gid)...))
		}
	}
	newLoca = be.AppendUint32(newLoca, uint32(len(newGlyf)))
	head := bytes.Clone(f.table("head"))
	be.PutUint32(head[8:], 0)  // checkSumAdjustment
	be.PutUint16(head[50:], 1) // loca は 32 ビット
	tables := map[string][]byte{"head": head, "glyf": newGlyf, "loca": newLoca}
	for _, tag := range []string{"hhea", "maxp", "hmtx", "cvt ", "fpgm", "prep"} {
		if t := f.table(tag); t != nil {
			tables[tag] = t
		}
	}
	return buildFont(tables)
}

// outline はグリフの輪郭のデータを返します。
func (f *Font) outline(gid int) []byte {
	glyf := f.table("glyf")
	start, end := f.glyphRange(gid)
	if start >= end || end > len(glyf) {
		return nil
	}
	return glyf[start:end]
}

// usedGlyphs は、使用した文字のグリフと、それを構成するグリフの集合を返します。
func (f *Font) usedGlyphs() map[int]bool {
	keep := map[int]bool{}
	var add func(gid int)
	add = func(gid int) {
		if gid >= f.numGlyphs || keep[gid] {
			return
		}
		keep[gid] = true
		for _, part := range components(f.outline(gid)) {
			add(part)
		}
	}
	add(0)
	for code := range f.used {
		add(int(f.glyphOf(int(code))))
	}
	return keep
}

// components は、複合グリフを構成するグリフの番号を返します。
func components(outline []byte) (gids []int) {
	const (
		wordArgs       = 0x01
		hasScale       = 0x08
		moreComponents = 0x20
		hasXYScale     = 0x40
		hasMatrix      = 0x80
	)
	if len(outline) < 10 || signed(outline, 0) >= 0 {
		return nil
	}
	for p := 10; p+4 <= len(outline); {
		flags := be.Uint16(outline[p:])
		gids = append(gids, int(be.Uint16(outline[p+2:])))
		if flags&moreComponents == 0 {
			break
		}
		p += 6
		if flags&wordArgs != 0 {
			p += 2
		}
		switch {
		case flags&hasScale != 0:
			p += 2
		case flags&hasXYScale != 0:
			p += 4
		case flags&hasMatrix != 0:
			p += 8
		}
	}
	return gids
}

func pad4(b []byte) []byte {
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}

// buildFont はテーブルを 1 つのフォントファイルにまとめます。
func buildFont(tables map[string][]byte) []byte {
	n := len(tables)
	entrySelector := bits.Len(uint(n)) - 1
	searchRange := 16 << entrySelector
	buf := be.AppendUint32(nil, 0x00010000)
	for _, v := range []int{n, searchRange, entrySelector, 16*n - searchRange} {
		buf = be.AppendUint16(buf, uint16(v))
	}
	directory := len(buf)
	buf = append(buf, make([]byte, 16*n)...)
	head := 0
	for i, tag := range slices.Sorted(maps.Keys(tables)) {
		if tag == "head" {
			head = len(buf)
		}
		entry := buf[directory+16*i:]
		copy(entry, tag)
		be.PutUint32(entry[4:], tableChecksum(tables[tag]))
		be.PutUint32(entry[8:], uint32(len(buf)))
		be.PutUint32(entry[12:], uint32(len(tables[tag])))
		buf = pad4(append(buf, tables[tag]...))
	}
	be.PutUint32(buf[head+8:], 0xB1B0AFBA-tableChecksum(buf))
	return buf
}

func tableChecksum(d []byte) uint32 {
	var sum uint32
	for i := 0; i+4 <= len(d); i += 4 {
		sum += be.Uint32(d[i:])
	}
	if rem := len(d) % 4; rem != 0 {
		var last [4]byte
		copy(last[:], d[len(d)-rem:])
		sum += be.Uint32(last[:])
	}
	return sum
}
