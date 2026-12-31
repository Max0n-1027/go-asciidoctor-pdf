package pdf

import (
	"errors"
	"unicode"
)

// parseCmap は、文字からグリフへの対応表を読み込みます。
func (f *Font) parseCmap() error {
	table := f.unicodeCmap()
	if table == nil {
		return errors.New("font has no supported unicode cmap")
	}
	f.cmap = map[rune]uint16{}
	if be.Uint16(table) == 12 {
		f.parseCmap12(table)
	} else {
		f.parseCmap4(table)
	}
	return nil
}

// unicodeCmap は、対応している文字の範囲が最も広い Unicode のサブテーブルを返します。
func (f *Font) unicodeCmap() (best []byte) {
	t := f.table("cmap")
	bestScore := 0
	for i := range int(be.Uint16(t[2:])) {
		p := 4 + 8*i
		if p+8 > len(t) {
			break
		}
		platform, encoding, off := be.Uint16(t[p:]), be.Uint16(t[p+2:]), int(be.Uint32(t[p+4:]))
		if off+16 > len(t) {
			continue
		}
		score := 0
		switch format := be.Uint16(t[off:]); {
		case platform == 3 && encoding == 10 && format == 12:
			score = 5
		case platform == 0 && format == 12:
			score = 4
		case platform == 3 && encoding == 1 && format == 4:
			score = 3
		case platform == 0 && format == 4:
			score = 2
		case platform == 3 && encoding == 0 && format == 4:
			score = 1
		}
		if score > bestScore {
			best, bestScore = t[off:], score
		}
	}
	return best
}

func (f *Font) mapRune(r rune, gid int) {
	if gid != 0 && gid < f.numGlyphs {
		f.cmap[r] = uint16(gid)
	}
}

// parseCmap4 は format 4 (16 ビットの文字コードの区間の並び) を読み込みます。
func (f *Font) parseCmap4(t []byte) {
	// 区間ごとの終了文字、開始文字、グリフ番号の差分、グリフ番号の配列への相対位置が、この順に並ぶ
	size := int(be.Uint16(t[6:])) &^ 1
	ends, starts, deltas, offsets := 14, 16+size, 16+2*size, 16+3*size
	if offsets+size > len(t) {
		return
	}
	for i := 0; i < size; i += 2 {
		start, end := int(be.Uint16(t[starts+i:])), int(be.Uint16(t[ends+i:]))
		delta, offset := int(be.Uint16(t[deltas+i:])), int(be.Uint16(t[offsets+i:]))
		for c := start; c <= end && c < 0xFFFF; c++ {
			gid := c
			if offset != 0 {
				p := offsets + i + offset + 2*(c-start)
				if p+2 > len(t) {
					break
				}
				if gid = int(be.Uint16(t[p:])); gid == 0 {
					continue
				}
			}
			f.mapRune(rune(c), (gid+delta)&0xFFFF)
		}
	}
}

// parseCmap12 は format 12 (32 ビットの文字コードの区間の並び) を読み込みます。
func (f *Font) parseCmap12(t []byte) {
	groups := int(be.Uint32(t[12:]))
	for p := 16; groups > 0 && p+12 <= len(t); p += 12 {
		groups--
		start, end, gid := int(be.Uint32(t[p:])), int(be.Uint32(t[p+4:])), int(be.Uint32(t[p+8:]))
		for c := start; c <= min(end, unicode.MaxRune); c++ {
			f.mapRune(rune(c), gid+c-start)
		}
	}
}
