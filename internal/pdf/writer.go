package pdf

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"slices"
	"strings"
)

func deflate(data []byte) []byte {
	var buf bytes.Buffer
	w, _ := zlib.NewWriterLevel(&buf, zlib.BestCompression)
	w.Write(data)
	w.Close()
	return buf.Bytes()
}

// writer は間接オブジェクトを溜めて PDF ファイルとして書き出します。
type writer struct {
	objs [][]byte
}

// alloc は中身が未定のオブジェクト番号を確保します。
func (w *writer) alloc() int {
	w.objs = append(w.objs, nil)
	return len(w.objs)
}

func (w *writer) set(id int, body string) { w.objs[id-1] = []byte(body) }

func (w *writer) add(body string) int {
	id := w.alloc()
	w.set(id, body)
	return id
}

func (w *writer) addStream(dict string, data []byte, compress bool) int {
	if compress {
		data = deflate(data)
		dict += " /Filter [/FlateDecode]"
	}
	return w.addRawStream(strings.TrimSpace(dict), data)
}

// addRawStream はエンコード済みのデータをそのままストリームとして追加します。
func (w *writer) addRawStream(dict string, data []byte) int {
	id := w.alloc()
	w.setRawStream(id, dict, data)
	return id
}

func (w *writer) setRawStream(id int, dict string, data []byte) {
	var b bytes.Buffer
	fmt.Fprintf(&b, "<< %s /Length %d >>\nstream\n", dict, len(data))
	b.Write(data)
	b.WriteString("\nendstream")
	w.objs[id-1] = b.Bytes()
}

// writeFile はヘッダー・オブジェクト・相互参照表・トレーラーを書き出します。
func (w *writer) writeFile(out io.Writer, version string, catalogID, infoID int) (int64, error) {
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "%%PDF-%s\n%%\xFF\xFF\xFF\xFF\n", version)
	offsets := make([]int, len(w.objs))
	for i, body := range w.objs {
		offsets[i] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n", i+1)
		buf.Write(body)
		buf.WriteString("\nendobj\n")
	}
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(w.objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root %d 0 R /Info %d 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(w.objs)+1, catalogID, infoID, xref)
	n, err := out.Write(buf.Bytes())
	return int64(n), err
}

// docWriter は 1 つの Document を書き出す間の状態を持ちます。
type docWriter struct {
	*writer
	doc     *Document
	pagesID int
	pageIDs []int
	// resources はフォント (Font) と画像など (XObject) の、名前 → オブジェクト番号の対応です。
	resources map[string]map[string]int
	copiers   map[*Reader]*copier
}

// WriteTo は PDF をシリアライズして書き出します。
func (d *Document) WriteTo(out io.Writer) (int64, error) {
	w := &docWriter{writer: &writer{}, doc: d, resources: map[string]map[string]int{"Font": {}, "XObject": {}}, copiers: map[*Reader]*copier{}}
	infoID := w.writeInfo()
	catalogID := w.alloc()
	w.pagesID = w.alloc()
	for range d.Pages {
		w.pageIDs = append(w.pageIDs, w.alloc())
	}
	for _, f := range d.fonts {
		if len(f.used) > 0 {
			w.resources["Font"][f.resName] = d.writeFont(w.writer, f)
		}
	}
	for _, src := range d.images {
		src.id = 0
	}
	for i, src := range d.placed {
		if src.id == 0 {
			src.id = w.writeImage(src)
		}
		w.resources["XObject"][imageName(i)] = src.id
	}
	for _, r := range d.resources {
		r.id = 0
	}
	for i, p := range d.Pages {
		w.writePage(w.pageIDs[i], p)
	}
	for _, cp := range w.copiers {
		cp.flush()
	}
	w.set(w.pagesID, fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", len(w.pageIDs), refs(w.pageIDs)))
	w.set(catalogID, w.catalog())
	version := d.Version
	if version == "" {
		version = "1.4"
	}
	return w.writeFile(out, version, catalogID, infoID)
}

// refs は間接参照を空白区切りで並べます。
func refs(ids []int) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = fmt.Sprintf("%d 0 R", id)
	}
	return strings.Join(parts, " ")
}

// box は矩形を PDF の配列として書き出します。
func box(v [4]float64) string {
	return fmt.Sprintf("[%s %s %s %s]", num(v[0]), num(v[1]), num(v[2]), num(v[3]))
}

func (w *docWriter) writeInfo() int {
	var b strings.Builder
	b.WriteString("<<")
	for _, e := range w.doc.Info {
		value := e.Value
		if !e.Raw {
			value = TextString(value)
		}
		fmt.Fprintf(&b, " /%s %s", e.Key, value)
	}
	b.WriteString(" >>")
	return w.add(b.String())
}

func (w *docWriter) writePage(id int, p *Page) {
	contents, resources := w.pageContents(p)
	media := [4]float64{0, 0, p.W, p.H}
	var imported map[string][4]float64
	rotate := 0
	if p.Import != nil {
		media, imported, rotate = p.Import.MediaBox, p.Import.Boxes, p.Import.Rotate
	}
	var b strings.Builder
	fmt.Fprintf(&b, "<< /Type /Page /Parent %d 0 R /MediaBox %s", w.pagesID, box(media))
	for _, name := range []string{"CropBox", "BleedBox", "TrimBox", "ArtBox"} {
		v, ok := p.Boxes[name]
		if !ok {
			if v, ok = imported[name]; !ok {
				v = media
			}
		}
		fmt.Fprintf(&b, " /%s %s", name, box(v))
	}
	if rotate != 0 {
		fmt.Fprintf(&b, " /Rotate %d", rotate)
	}
	fmt.Fprintf(&b, " /Contents %s /Resources %s", contents, resources)
	if annots := w.writeAnnots(p); len(annots) > 0 {
		fmt.Fprintf(&b, " /Annots [%s]", refs(annots))
	}
	b.WriteString(" >>")
	w.set(id, b.String())
}

// pageContents はページの内容ストリームを書き出し、Contents と Resources の値を返します。
func (w *docWriter) pageContents(p *Page) (contents, resources string) {
	if p.Import != nil && len(p.Chunks) == 0 {
		return w.copyContents(p.Import), w.copier(p.Import.src).serOr(p.Import.resources, "<< >>")
	}
	content := []byte("q\n")
	if p.Import != nil {
		content = append(content, "q\n/"+p.Import.resName+" Do\nQ\n"...)
	}
	for _, c := range p.Chunks {
		content = append(content, c...)
		if c[len(c)-1] != '\n' {
			content = append(content, '\n')
		}
	}
	content, used := finishContent(append(content, "Q\n"...))
	return refs([]int{w.addStream("", content, w.doc.Compress)}), w.resourceDict(used)
}

// resourceDict は内容ストリームが実際に使うリソースだけの辞書を作ります。
func (w *docWriter) resourceDict(used []string) string {
	var b strings.Builder
	b.WriteString("<< /ProcSet [/PDF /Text /ImageB /ImageC /ImageI]")
	for _, kind := range []string{"Font", "XObject", "ExtGState", "Pattern"} {
		entries := ""
		for _, name := range used {
			if id, ok := w.resource(kind, name); ok {
				entries += fmt.Sprintf(" /%s %d 0 R", name, id)
			}
		}
		if entries != "" {
			fmt.Fprintf(&b, " /%s <<%s >>", kind, entries)
		}
	}
	b.WriteString(" >>")
	return b.String()
}

func (w *docWriter) resource(kind, name string) (int, bool) {
	if r, ok := w.doc.resources[name]; ok {
		if r.kind == kind && r.id == 0 {
			r.id = r.build(&Builder{w})
		}
		return r.id, r.kind == kind
	}
	id, ok := w.resources[kind][name]
	return id, ok
}

// Builder は追加のリソースを構成するオブジェクトを書き出します。
type Builder struct{ w *docWriter }

// Add は間接オブジェクトを追加し、その番号を返します。
func (b *Builder) Add(body string) int { return b.w.add(body) }

// Content は内容ストリームを持つオブジェクトを追加し、その番号を返します。使っているリソースの辞書は自動で付きます。
func (b *Builder) Content(dict string, content []byte) int {
	content, used := finishContent(content)
	return b.w.addStream(dict+" /Resources "+b.w.resourceDict(used), content, b.w.doc.Compress)
}

func (w *docWriter) writeAnnots(p *Page) []int {
	var ids []int
	for _, a := range p.Annots {
		target := "/Dest " + destName(a.Dest)
		if a.URI != "" {
			target = "/A << /Type /Action /S /URI /URI " + literalString(asciiURI(a.URI)) + " >>"
		}
		ids = append(ids, w.add(fmt.Sprintf("<< /Type /Annot /Subtype /Link /Border [0 0 0] /Rect %s %s >>", box(a.Rect), target)))
	}
	if p.Import != nil {
		cp := w.copier(p.Import.src)
		for _, a := range p.Import.annots {
			if id := cp.annotation(a); id > 0 {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

// destArray は移動先を配列として書き出します。存在しないページを指す場合は空文字列を返します。
func (w *docWriter) destArray(dst Dest) string {
	if dst.Page < 0 || dst.Page >= len(w.pageIDs) {
		return ""
	}
	if dst.Fit {
		return fmt.Sprintf("[%d 0 R /Fit]", w.pageIDs[dst.Page])
	}
	return fmt.Sprintf("[%d 0 R /XYZ %s %s null]", w.pageIDs[dst.Page], num(dst.X), num(dst.Y))
}

func (w *docWriter) catalog() string {
	d := w.doc
	var b strings.Builder
	fmt.Fprintf(&b, "<< /Type /Catalog /Pages %d 0 R", w.pagesID)
	if id := w.writeDests(); id > 0 {
		fmt.Fprintf(&b, " /Names %d 0 R", id)
	}
	if len(d.Outline) > 0 {
		rootID := w.alloc()
		first, last, count := w.writeOutlineLevel(d.Outline, rootID)
		w.set(rootID, fmt.Sprintf("<< /Type /Outlines /Count %d /First %d 0 R /Last %d 0 R >>", count, first, last))
		fmt.Fprintf(&b, " /Outlines %d 0 R", rootID)
	}
	if len(d.PageLabels) > 0 {
		var labels strings.Builder
		for _, pl := range d.PageLabels {
			fmt.Fprintf(&labels, " %d <<", pl.Start)
			if pl.Style != "" {
				fmt.Fprintf(&labels, " /S /%s /St %d", pl.Style, pl.First)
			}
			if pl.Prefix != "" {
				fmt.Fprintf(&labels, " /P %s", TextString(pl.Prefix))
			}
			labels.WriteString(" >>")
		}
		fmt.Fprintf(&b, " /PageLabels %d 0 R", w.add("<< /Nums ["+labels.String()+" ] >>"))
	}
	if d.PageMode != "" {
		fmt.Fprintf(&b, " /PageMode /%s", d.PageMode)
	}
	if d.NonFullScreenMode != "" {
		fmt.Fprintf(&b, " /NonFullScreenPageMode /%s", d.NonFullScreenMode)
	}
	if d.PageLayout != "" {
		fmt.Fprintf(&b, " /PageLayout /%s", d.PageLayout)
	}
	if len(w.pageIDs) > 0 {
		switch d.OpenAction {
		case "Fit":
			fmt.Fprintf(&b, " /OpenAction [%d 0 R /Fit]", w.pageIDs[0])
		case "FitV":
			fmt.Fprintf(&b, " /OpenAction [%d 0 R /FitV 0]", w.pageIDs[0])
		case "FitH":
			fmt.Fprintf(&b, " /OpenAction [%d 0 R /FitH %s]", w.pageIDs[0], num(d.Pages[0].H))
		}
	}
	if d.DisplayDocTitle {
		b.WriteString(" /ViewerPreferences << /DisplayDocTitle true >>")
	}
	if d.Lang != "" {
		fmt.Fprintf(&b, " /Lang %s", literalString(d.Lang))
	}
	b.WriteString(" >>")
	return b.String()
}

// writeDests は名前付き移動先の名前ツリーを書き出し、Names 辞書の番号を返します (移動先がなければ 0)。
func (w *docWriter) writeDests() int {
	var names []string
	for name, dst := range w.doc.dests {
		if w.destArray(dst) != "" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return 0
	}
	slices.Sort(names)
	var b strings.Builder
	for _, name := range names {
		fmt.Fprintf(&b, " %s %d 0 R", destName(name), w.add(w.destArray(w.doc.dests[name])))
	}
	destsID := w.add(fmt.Sprintf("<< /Names [%s ] >>", b.String()))
	return w.add(fmt.Sprintf("<< /Type /Names /Dests %d 0 R >>", destsID))
}

// writeOutlineLevel はしおりの 1 階層を書き出し、最初と最後の項目の番号と、開いた状態で見える項目数を返します。
func (w *docWriter) writeOutlineLevel(items []*OutlineItem, parent int) (first, last, count int) {
	ids := make([]int, len(items))
	for i := range items {
		ids[i] = w.alloc()
	}
	for i, it := range items {
		var b strings.Builder
		fmt.Fprintf(&b, "<< /Title %s /Parent %d 0 R", utf16String(it.Title), parent)
		if dest := w.destArray(it.Dest); dest != "" {
			fmt.Fprintf(&b, " /Dest %s", dest)
		}
		if i > 0 {
			fmt.Fprintf(&b, " /Prev %d 0 R", ids[i-1])
		}
		if i < len(items)-1 {
			fmt.Fprintf(&b, " /Next %d 0 R", ids[i+1])
		}
		count++
		visible := 0
		if len(it.Children) > 0 {
			var f, l int
			f, l, visible = w.writeOutlineLevel(it.Children, ids[i])
			fmt.Fprintf(&b, " /First %d 0 R /Last %d 0 R", f, l)
			if it.Closed {
				visible = -visible
			} else {
				count += visible
			}
		}
		fmt.Fprintf(&b, " /Count %d >>", visible)
		w.set(ids[i], b.String())
	}
	return ids[0], ids[len(ids)-1], count
}

func destName(name string) string {
	var b strings.Builder
	b.WriteString("<")
	for _, c := range []byte(name) {
		fmt.Fprintf(&b, "%02x", c)
	}
	b.WriteString(">")
	return b.String()
}

// asciiURI は URI 中の非 ASCII 文字をパーセントエンコードします。
func asciiURI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x21 || c > 0x7e {
			fmt.Fprintf(&b, "%%%02X", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}
