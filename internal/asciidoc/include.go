package asciidoc

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/text/encoding/ianaindex"
)

// asciidocExtensions は AsciiDoc のソースとして前処理するファイルの拡張子です。
var asciidocExtensions = []string{".adoc", ".asciidoc", ".asc", ".ad", ".txt"}

func isASCIIDocFile(name string) bool {
	return slices.ContainsFunc(asciidocExtensions, func(ext string) bool { return strings.HasSuffix(name, ext) })
}

func isURI(s string) bool { return strings.Contains(s, ":") && uriSniffRx.Match(s) != nil }

// includeDepth は include の入れ子の深さの上限です。
type includeDepth struct {
	absolute, current, relative int
}

// includeSource は取り込む対象です。
type includeSource struct {
	// kind は対象の種類 (file または uri)、location はその場所、name は表示用のパス
	kind, location, name string
}

func (s includeSource) read(encoding string) ([]byte, error) {
	var data []byte
	var err error
	if s.kind == "uri" {
		data, err = readURI(s.location)
	} else {
		data, err = os.ReadFile(s.location)
	}
	if err != nil || encoding == "" {
		return data, err
	}
	if enc, _ := ianaindex.MIME.Encoding(encoding); enc != nil {
		return enc.NewDecoder().Bytes(data)
	}
	return data, nil
}

func readURI(uri string) ([]byte, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get(uri)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(resp.Status)
	}
	return io.ReadAll(resp.Body)
}

// includeDirective は、処理中の include ディレクティブです。
type includeDirective struct {
	target, attrlist string
	attrs            map[string]string
}

func (d includeDirective) String() string { return "include::" + d.target + "[" + d.attrlist + "]" }

func (d includeDirective) optional() bool {
	_, ok := d.attrs["optional-option"]
	return ok
}

// preprocessInclude は include ディレクティブを処理します。
// 今の行をそのまま読める状態なら true、行を消費したなら false を返します。
func (r *Reader) preprocessInclude(target, attrlist string) bool {
	doc := r.doc
	d := includeDirective{target: target, attrlist: attrlist, attrs: map[string]string{}}
	parseAttrs := func() {
		if attrlist != "" {
			doc.ParseAttributes(doc.SubAttributes(attrlist), nil, nil, d.attrs)
		}
	}
	if strings.Contains(target, "{") {
		missing := doc.AttrOr("attribute-missing", "skip")
		mode := missing
		if mode == "warn" {
			mode = "drop-line"
		}
		expanded := doc.subAttributesOpts(target, attrSubOpts{missing: mode})
		if expanded == "" {
			parseAttrs()
			return r.dropInclude(d, missing)
		}
		d.target = expanded
	}
	switch {
	case doc.Safe >= SafeSecure:
		r.linkInclude(d.target)
		return true
	case r.cur.depth.absolute <= 0:
		return true
	case len(r.stack) >= r.cur.depth.current:
		r.error(fmt.Sprintf("maximum include depth of %d exceeded", r.cur.depth.relative))
		return true
	}
	parseAttrs()
	src, ok := r.includeSource(d.target)
	if !ok {
		r.linkInclude(src.location)
		return true
	}
	if src.kind == "file" {
		if info, err := os.Stat(src.location); err != nil || !info.Mode().IsRegular() {
			if d.optional() {
				r.info("optional include dropped because include file not found: " + src.location)
				r.shift()
				return false
			}
			r.error("include file not found: " + src.location)
			r.unresolvedInclude(d)
			return true
		}
	}
	data, err := src.read(d.attrs["encoding"])
	if err != nil {
		r.error("include " + src.kind + " not readable: " + src.location)
		r.unresolvedInclude(d)
		return true
	}
	r.include(rawLines(data), src, d.attrs)
	return false
}

// dropInclude は、対象の属性参照を解決できなかった include ディレクティブを処理します。
func (r *Reader) dropInclude(d includeDirective, missing string) bool {
	unresolved := r.doc.subAttributesOpts(d.target+" ", attrSubOpts{missing: "drop-line", quiet: true}) == ""
	reason := "because resolved target is blank"
	if missing == "warn" && unresolved {
		reason = "due to missing attribute"
	}
	switch {
	case missing == "drop-line" && unresolved:
		r.info("include dropped due to missing attribute: " + d.String())
	case d.optional():
		r.info("optional include dropped " + reason + ": " + d.String())
	default:
		r.warn("include dropped " + reason + ": " + d.String())
		r.unresolvedInclude(d)
		return true
	}
	r.shift()
	return false
}

// includeSource は取り込む対象を決めます。URI の読み取りが許可されていなければ ok は false です。
func (r *Reader) includeSource(target string) (src includeSource, ok bool) {
	if !isURI(target) && !isURI(r.cur.dir) {
		file := r.doc.SystemPath(target, r.cur.dir, "include file")
		return includeSource{kind: "file", location: file, name: r.doc.relativePath(file)}, true
	}
	if !isURI(target) {
		target = r.cur.dir + "/" + target
	}
	return includeSource{kind: "uri", location: target, name: target}, r.doc.HasAttr("allow-uri-read")
}

// include は、lines 属性か tag 属性で選ばれた行を、今の行の代わりに読むようにします。
func (r *Reader) include(lines []string, src includeSource, attrs map[string]string) {
	start := 1
	if numbers := parseLineNumbers(attrs); numbers != nil {
		lines, start = selectLines(lines, numbers)
		attrs["partial-option"] = ""
	} else if tags := parseTagFilter(attrs); tags != nil {
		whole := false
		lines, start, whole = r.selectTags(lines, tags, src)
		if !whole {
			// 一部だけの取り込みは、文書全体への相互参照の対象にならない
			attrs["partial-option"] = ""
		}
	}
	r.shift()
	if start > 0 {
		r.pushInclude(lines, src, start, attrs)
	}
}

// unresolvedInclude は、解決できなかった include ディレクティブを、その旨の文に置き換えます。
func (r *Reader) unresolvedInclude(d includeDirective) {
	r.replaceNext("Unresolved directive in " + r.path() + " - " + d.String())
}

// linkInclude は取り込めない include ディレクティブを、対象へのリンクに置き換えます。
func (r *Reader) linkInclude(target string) {
	if strings.Contains(target, " ") {
		target = "pass:c[" + target + "]"
	}
	r.replaceNext("link:" + target + "[role=include]")
}

// pushInclude は取り込んだ行を、次に読む行として積みます。
func (r *Reader) pushInclude(lines []string, src includeSource, lineno int, attrs map[string]string) {
	doc := r.doc
	r.stack = append(r.stack, r.cur)
	f := &frame{file: src.name, lineno: lineno, depth: r.cur.depth, process: isASCIIDocFile(src.location)}
	if src.kind == "uri" {
		f.dir = path.Dir(src.location)
		f.dir = strings.Replace(f.dir, ":/", "://", 1)
	} else {
		f.dir = path.Dir(filepath.ToSlash(src.location))
	}
	if f.process {
		name := strings.TrimSuffix(src.name, path.Ext(src.name))
		if _, partial := attrs["partial-option"]; !doc.includes[name] {
			doc.includes[name] = !partial
		}
	}
	if v, ok := attrs["depth"]; ok {
		depth := &f.depth
		if depth.relative = Int(v); depth.relative > 0 {
			if depth.current = len(r.stack) + depth.relative; depth.current > depth.absolute {
				depth.current, depth.relative = depth.absolute, depth.absolute
			}
		} else {
			depth.current, depth.relative = len(r.stack), 0
		}
	}
	lines = r.prepareLines(lines, f)
	if v, ok := attrs["indent"]; ok {
		lines = adjustIndentation(lines, Int(v), doc.tabSize())
	}
	if len(lines) == 0 {
		r.stack = r.stack[:len(r.stack)-1]
		r.lookAhead = 0
		return
	}
	if v, ok := attrs["leveloffset"]; ok {
		// leveloffset を取り込んだ範囲だけに適用する
		restore := ":leveloffset!:"
		if prev, ok := doc.Attributes["leveloffset"]; ok {
			restore = ":leveloffset: " + prev
		}
		lines = slices.Concat([]string{":leveloffset: " + v, ""}, lines, []string{"", restore})
		f.lineno -= 2
	}
	f.lines = lines
	r.cur, r.lookAhead = f, 0
}

// splitDelimited はカンマ (なければセミコロン) で区切った値を分けます。末尾の空の値は無視します。
func splitDelimited(value string) []string {
	sep := ","
	if !strings.Contains(value, sep) {
		sep = ";"
	}
	if value = strings.TrimRight(value, sep); value == "" {
		return nil
	}
	return strings.Split(value, sep)
}

// lineRange は lines 属性の行の範囲です。to が負なら末尾まで続きます。
type lineRange struct{ from, to int }

// parseLineNumbers は lines 属性を行の範囲として読み取ります。指定がなければ nil を返します。
func parseLineNumbers(attrs map[string]string) (ranges []lineRange) {
	value, ok := attrs["lines"]
	if !ok {
		return nil
	}
	for _, def := range splitDelimited(value) {
		from, to, isRange := strings.Cut(def, "..")
		switch first := Int(from); {
		case !isRange:
			ranges = append(ranges, lineRange{first, first})
		case to == "" || Int(to) < 0:
			ranges = append(ranges, lineRange{first, -1})
		case Int(to) >= first:
			ranges = append(ranges, lineRange{first, Int(to)})
		}
	}
	return ranges
}

// selectLines は指定された範囲の行と、最初に選んだ行の番号 (なければ 0) を返します。
func selectLines(lines []string, ranges []lineRange) (selected []string, start int) {
	for _, r := range ranges {
		if r.from < 1 {
			// 行番号は 1 から始まるため、1 未満の番号が先頭にあると何も選ばれない
			return nil, 0
		}
	}
	for i, line := range lines {
		n := i + 1
		if slices.ContainsFunc(ranges, func(r lineRange) bool { return n >= r.from && (r.to < 0 || n <= r.to) }) {
			if start == 0 {
				start = n
			}
			selected = append(selected, line)
		}
	}
	return selected, start
}

// tagFilter は tag / tags 属性の指定です。names は指定された順のタグ名、want は選ぶかどうかです。
type tagFilter struct {
	names []string
	want  map[string]bool
}

func (f *tagFilter) add(def string) {
	name, exclude := strings.CutPrefix(def, "!")
	if name == "" {
		return
	}
	if _, ok := f.want[name]; !ok {
		f.names = append(f.names, name)
	}
	f.want[name] = !exclude
}

// take は名前の指定を取り除き、その値を返します。
func (f *tagFilter) take(name string) (want, ok bool) {
	if want, ok = f.want[name]; ok {
		delete(f.want, name)
		f.names = slices.DeleteFunc(f.names, func(n string) bool { return n == name })
	}
	return
}

func parseTagFilter(attrs map[string]string) *tagFilter {
	f := &tagFilter{want: map[string]bool{}}
	if _, ok := attrs["lines"]; ok {
		return nil
	}
	if tag, ok := attrs["tag"]; ok {
		f.add(tag)
	} else if tags, ok := attrs["tags"]; ok {
		for _, tag := range splitDelimited(tags) {
			f.add(tag)
		}
	}
	if len(f.names) == 0 {
		return nil
	}
	return f
}

// defaults は、タグの外の行を選ぶかどうかと、指定にないタグの範囲を選ぶかどうかを返します。
// 後者は、指定がなければ nil です。
func (f *tagFilter) defaults() (outside bool, others *bool) {
	if want, ok := f.take("**"); ok {
		if others, ok := f.take("*"); ok {
			return want, &others
		}
		if !want && len(f.names) > 0 && !f.want[f.names[0]] {
			others := true
			return want, &others
		}
		return want, nil
	}
	if _, ok := f.want["*"]; ok {
		first := f.names[0] == "*"
		others, _ := f.take("*")
		return first && !others, &others
	}
	for _, want := range f.want {
		if want {
			return false, nil
		}
	}
	return true, nil
}

// tagRegion は、開いているタグの範囲です。
type tagRegion struct {
	tag      string
	selected bool
	lineno   int
}

// tagScanner は、取り込むファイルのタグをたどり、今の行を選ぶかどうかを決めます。
type tagScanner struct {
	tags    *tagFilter
	outside bool
	others  *bool
	open    []tagRegion
	found   map[string]bool
	warn    func(msg string, lineno int)
}

func (s *tagScanner) selected() bool {
	if len(s.open) == 0 {
		return s.outside
	}
	return s.open[len(s.open)-1].selected
}

func (s *tagScanner) start(tag string, lineno int) {
	selected, known := s.tags.want[tag]
	switch {
	case known:
		if selected {
			s.found[tag] = true
		}
	case s.others != nil:
		selected = *s.others && (len(s.open) == 0 || s.selected())
	default:
		return
	}
	s.open = append(s.open, tagRegion{tag, selected, lineno})
}

func (s *tagScanner) end(tag string, lineno int) {
	last := len(s.open) - 1
	if last >= 0 && s.open[last].tag == tag {
		s.open = s.open[:last]
		return
	}
	if _, known := s.tags.want[tag]; !known {
		return
	}
	for i := last; i >= 0; i-- {
		if s.open[i].tag == tag {
			s.warn("mismatched end tag (expected '"+s.open[last].tag+"' but found '"+tag+"') at ", lineno)
			s.open = slices.Delete(s.open, i, i+1)
			return
		}
	}
	s.warn("unexpected end tag '"+tag+"' at ", lineno)
}

// selectTags はタグで囲まれた範囲の行と、最初に選んだ行の番号 (なければ 0) を返します。
// whole は、タグの指定によって除かれる範囲がないことを示します。
func (r *Reader) selectTags(lines []string, tags *tagFilter, src includeSource) (selected []string, start int, whole bool) {
	warn := func(msg string, lineno int) {
		r.warn(fmt.Sprintf("%sline %d of include %s: %s", msg, lineno, src.kind, src.location))
	}
	outside, others := tags.defaults()
	scanner := &tagScanner{tags: tags, outside: outside, others: others, found: map[string]bool{}, warn: warn}
	for i, line := range lines {
		var m *M
		if strings.Contains(line, "::") && strings.Contains(line, "[]") {
			m = tagDirectiveRx.Match(line)
		}
		switch {
		case m != nil && m.Has(1):
			scanner.end(m.S(2), i+1)
		case m != nil:
			scanner.start(m.S(2), i+1)
		case scanner.selected():
			if start == 0 {
				start = i + 1
			}
			selected = append(selected, line)
		}
	}
	for _, region := range scanner.open {
		warn("detected unclosed tag '"+region.tag+"' starting at ", region.lineno)
	}
	whole = outside && (others == nil || *others)
	var missing []string
	for _, tag := range tags.names {
		if tags.want[tag] {
			whole = false
			if !scanner.found[tag] {
				missing = append(missing, tag)
			}
		}
	}
	if len(missing) > 0 {
		label := "tag"
		if len(missing) > 1 {
			label = "tags"
		}
		r.warn(label + " '" + strings.Join(missing, ", ") + "' not found in include " + src.kind + ": " + src.location)
	}
	return selected, start, whole
}

// rawLines は内容を行に分けます。BOM があれば取り除き、UTF-16 なら UTF-8 に変換します。
func rawLines(data []byte) []string {
	data = decodeBOM(data)
	if len(data) == 0 {
		return nil
	}
	return strings.Split(string(bytes.TrimSuffix(data, []byte("\n"))), "\n")
}
