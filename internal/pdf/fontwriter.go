package pdf

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

func (d *Document) writeFont(w *writer, f *Font) int {
	if f.builtin {
		encoding := " /Encoding /WinAnsiEncoding"
		if f.symbolic {
			encoding = ""
		}
		return w.add(fmt.Sprintf("<< /Type /Font /Subtype /Type1 /BaseFont /%s%s >>", f.PSName, encoding))
	}
	sc := func(v int) string { return num(float64(v) * f.scaleFactor()) }
	var fileID int
	fileKey, cidType, cidToGID := "FontFile2", "CIDFontType2", " /CIDToGIDMap /Identity"
	if f.cff {
		// CFF はサブセット化せずに埋め込む。CID 形式でない CFF では CID がそのままグリフ ID になる
		fileKey, cidType, cidToGID = "FontFile3", "CIDFontType0", ""
		fileID = w.addStream("/Subtype /CIDFontType0C", f.table("CFF "), true)
	} else {
		program := f.subset()
		fileID = w.addStream(fmt.Sprintf("/Length1 %d", len(program)), program, true)
	}

	codes := make([]int, 0, len(f.used))
	for code := range f.used {
		codes = append(codes, int(code))
	}
	sort.Ints(codes)
	if len(f.sharedGlyphs) > 0 {
		table := make([]byte, 2*(codes[len(codes)-1]+1))
		for _, code := range codes {
			be.PutUint16(table[2*code:], f.glyphOf(code))
		}
		cidToGID = fmt.Sprintf(" /CIDToGIDMap %d 0 R", w.addStream("", table, true))
	}
	// サブセットタグ (内容から決定的に生成)
	var h uint32 = 2166136261
	for _, code := range codes {
		h = (h ^ uint32(code)) * 16777619
	}
	tag := make([]byte, 6)
	for i := range tag {
		tag[i] = byte('A' + h%26)
		h = h/26 + uint32(i)*7919
	}
	baseName := string(tag) + "+" + f.PSName

	flags := 4
	if f.Fixed {
		flags |= 1
	}
	if f.ItalicAngle != 0 {
		flags |= 64
	}
	descID := w.add(fmt.Sprintf("<< /Type /FontDescriptor /FontName /%s /Flags %d /FontBBox [%s %s %s %s] /ItalicAngle %s /Ascent %s /Descent %s /CapHeight %s /XHeight %s /StemV 80 /%s %d 0 R >>",
		baseName, flags, sc(f.BBox[0]), sc(f.BBox[1]), sc(f.BBox[2]), sc(f.BBox[3]), num(f.ItalicAngle), sc(f.Ascent), sc(f.Descent), sc(f.CapHeight), sc(f.XHeight), fileKey, fileID))

	var wb strings.Builder
	wb.WriteString("[")
	for i := 0; i < len(codes); {
		j := i
		fmt.Fprintf(&wb, "%d [", codes[i])
		for j < len(codes) && (j == i || codes[j] == codes[j-1]+1) {
			wb.WriteString(strconv.Itoa(f.width1000(f.glyphOf(codes[j]))))
			wb.WriteByte(' ')
			j++
		}
		wb.WriteString("] ")
		i = j
	}
	wb.WriteString("]")
	cidID := w.add(fmt.Sprintf("<< /Type /Font /Subtype /%s /BaseFont /%s /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor %d 0 R /DW %s /W %s%s >>",
		cidType, baseName, descID, strconv.Itoa(f.width1000(0)), wb.String(), cidToGID))

	var cm strings.Builder
	cm.WriteString("/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def\n/CMapName /Adobe-Identity-UCS def\n/CMapType 2 def\n1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n")
	for i := 0; i < len(codes); i += 100 {
		end := i + 100
		if end > len(codes) {
			end = len(codes)
		}
		fmt.Fprintf(&cm, "%d beginbfchar\n", end-i)
		for _, code := range codes[i:end] {
			fmt.Fprintf(&cm, "<%04X> <", code)
			for _, u := range utf16.Encode([]rune{f.used[uint16(code)]}) {
				fmt.Fprintf(&cm, "%04X", u)
			}
			cm.WriteString(">\n")
		}
		cm.WriteString("endbfchar\n")
	}
	cm.WriteString("endcmap\nCMapName currentdict /CMap defineresource pop\nend\nend\n")
	tuID := w.addStream("", []byte(cm.String()), true)

	return w.add(fmt.Sprintf("<< /Type /Font /Subtype /Type0 /BaseFont /%s /Encoding /Identity-H /DescendantFonts [%d 0 R] /ToUnicode %d 0 R >>", baseName, cidID, tuID))
}
