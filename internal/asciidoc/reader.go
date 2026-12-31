package asciidoc

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// frame は読み込み中のファイル (または行の並び) です。
type frame struct {
	lines []string
	pos   int
	// file は表示用のパス、dir は include の対象を探す起点、lineno は次に読む行の番号
	file, dir string
	lineno    int
	// process は前処理ディレクティブを解釈するかどうか
	process bool
	depth   includeDepth
}

// Reader は前処理 (include / 条件ディレクティブ) を行いながら行を供給します。
type Reader struct {
	doc *Document
	cur *frame
	// stack は include の取り込み元です
	stack        []*frame
	conditionals []conditional
	skipping     bool
	// lookAhead は現在位置から何行分が前処理済みかを表します
	lookAhead int
}

// whitespace は Ruby の String#strip が取り除く文字です。
const whitespace = " \t\n\v\f\r\x00"

// strip は前後の空白を取り除きます。strings.TrimSpace と違い、全角空白や NBSP は残します。
func strip(s string) string { return strings.Trim(s, whitespace) }

// Downcase は Ruby の String#downcase と同じ規則で小文字に変換します。
func Downcase(s string) string {
	return strings.ToLower(strings.ReplaceAll(s, "İ", "i\u0307"))
}

// fields は空白で区切られた語を返します。strings.Fields と違い、全角空白や NBSP では区切りません。
func fields(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(whitespace, r) })
}

// newReader は文書のソースを前処理しながら読む Reader を返します。
func newReader(doc *Document, lines []string, at location) *Reader {
	limit := Int(doc.AttrOr("max-include-depth", "64"))
	r := &Reader{doc: doc}
	r.cur = &frame{file: at.file, dir: at.dir, lineno: at.line, process: true, depth: includeDepth{limit, limit, limit}}
	r.cur.lines = r.prepareLines(lines, r.cur)
	return r
}

// newBlockReader は前処理の済んだ行 (ブロックの中身など) を読む Reader を返します。
func newBlockReader(doc *Document, lines []string, at location) *Reader {
	return &Reader{doc: doc, cur: &frame{lines: lines, file: at.file, dir: at.dir, lineno: at.line}}
}

// prepareLines はファイルから読んだ行の行末の空白と、文書の先頭にあるフロントマターを取り除きます。
func (r *Reader) prepareLines(lines []string, f *frame) []string {
	for i, line := range lines {
		if !utf8.ValidString(line) {
			panic(parseError("source is either binary or contains invalid Unicode data"))
		}
		if f.process {
			lines[i] = strings.TrimRight(line, whitespace)
		} else {
			lines[i] = strings.TrimSuffix(line, "\r")
		}
	}
	if _, ok := r.doc.Attributes["skip-front-matter"]; ok && len(lines) > 0 && lines[0] == "---" {
		if end := slices.Index(lines[1:], "---"); end >= 0 {
			r.doc.Attributes["front-matter"] = strings.Join(lines[1:end+1], "\n")
			lines = lines[end+2:]
			f.lineno += end + 2
		}
	}
	return lines
}

// parseError はソースを読み取れないことを示します。
type parseError string

func (e parseError) Error() string { return string(e) }

// decodeBOM は BOM を取り除きます。UTF-16 の内容は UTF-8 に変換します。
func decodeBOM(data []byte) []byte {
	var order binary.ByteOrder
	switch {
	case bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}):
		return data[3:]
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}):
		order = binary.LittleEndian
	case bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
		order = binary.BigEndian
	default:
		return data
	}
	units := make([]uint16, 0, len(data)/2)
	for data = data[2:]; len(data) > 1; data = data[2:] {
		units = append(units, order.Uint16(data))
	}
	return []byte(string(utf16.Decode(units)))
}

// path は現在のファイルの表示用のパスを返します。
func (r *Reader) path() string { return displayPath(r.cur.file) }

func displayPath(file string) string {
	if file == "" {
		return "<stdin>"
	}
	return file
}

// location はソース上の位置です。dir は、その位置にある include の対象を探す起点です。
type location struct {
	file, dir string
	line      int
}

func (l location) String() string { return fmt.Sprintf("%s: line %d", displayPath(l.file), l.line) }

// at は位置を付けたメッセージを返します。
func (l location) at(format string, args ...any) string {
	return l.String() + ": " + fmt.Sprintf(format, args...)
}

// here は次に読む行の位置、previous は最後に読んだ行の位置を返します。
func (r *Reader) here() location { return location{r.cur.file, r.cur.dir, r.cur.lineno} }
func (r *Reader) previous() location {
	at := r.here()
	at.line--
	return at
}

func (r *Reader) info(msg string)  { r.doc.Info(r.here().at("%s", msg)) }
func (r *Reader) warn(msg string)  { r.doc.Warn(r.here().at("%s", msg)) }
func (r *Reader) error(msg string) { r.doc.Error(r.here().at("%s", msg)) }

// peek は次の行を返します (消費しません)。
func (r *Reader) peek() (string, bool) {
	for {
		if r.cur.pos >= len(r.cur.lines) {
			if len(r.stack) == 0 {
				return "", false
			}
			r.cur = r.stack[len(r.stack)-1]
			r.stack = r.stack[:len(r.stack)-1]
			r.lookAhead = 0
			continue
		}
		if r.lookAhead > 0 || !r.cur.process {
			line := r.cur.lines[r.cur.pos]
			if line == continuationPlaceholder {
				line = ""
			}
			return line, true
		}
		line := r.cur.lines[r.cur.pos]
		if r.processLine(line) {
			r.lookAhead = 1
			return r.cur.lines[r.cur.pos], true
		}
	}
}

// processLine は行を前処理します。現在位置の行をそのまま返せる状態なら true、
// 行が消費された (もしくは再度前処理が必要な) 場合は false を返します。
func (r *Reader) processLine(line string) bool {
	if strings.HasSuffix(line, "]") && strings.Contains(line, "::") {
		if strings.Contains(line, "if") {
			if m := conditionalDirectiveRx.Match(line); m != nil {
				if m.Has(1) {
					if r.skipping {
						r.shift()
						return false
					}
					// エスケープされたディレクティブ
					r.cur.lines[r.cur.pos] = line[1:]
					return true
				}
				return r.preprocessConditional(condition{keyword: m.S(2), target: m.S(3), delimiter: m.S(4), text: m.S(5), hasText: m.Has(5)})
			}
		}
		if r.skipping {
			r.shift()
			return false
		}
		if strings.HasPrefix(line, "inc") || strings.HasPrefix(line, "\\inc") {
			if m := includeDirectiveRx.Match(line); m != nil {
				if m.Has(1) {
					r.cur.lines[r.cur.pos] = line[1:]
					return true
				}
				return r.preprocessInclude(m.S(2), m.S(3))
			}
		}
		return true
	}
	if r.skipping {
		r.shift()
		return false
	}
	return true
}

// shift は現在行を消費します。
func (r *Reader) shift() {
	r.cur.pos++
	r.cur.lineno++
	if r.lookAhead > 0 {
		r.lookAhead--
	}
}

// read は次の行を読み取ります。
func (r *Reader) read() (string, bool) {
	line, ok := r.peek()
	if !ok {
		return "", false
	}
	r.shift()
	return line, true
}

// readMarked は次の行を読み取ります。read と違い、連結の行の置き換え (continuationPlaceholder) をそのまま返します。
func (r *Reader) readMarked() string {
	line, ok := r.peek()
	if ok {
		line = r.cur.lines[r.cur.pos]
		r.shift()
	}
	return line
}

// rawSecondLine は次の次の行を前処理せずに返します。
func (r *Reader) rawSecondLine() string {
	if next := r.cur.pos + 1; next < len(r.cur.lines) {
		return r.cur.lines[next]
	}
	return ""
}

func (r *Reader) advance() bool {
	_, ok := r.read()
	return ok
}

// unshift は行を先頭に戻します (前処理済みとして扱います)。
func (r *Reader) unshift(line string) {
	f := r.cur
	if f.pos > 0 {
		f.pos--
		if line != "" || f.lines[f.pos] != continuationPlaceholder {
			f.lines[f.pos] = line
		}
	} else {
		f.lines = append([]string{line}, f.lines...)
	}
	f.lineno--
	r.lookAhead++
}

func (r *Reader) unshiftAll(lines []string) {
	for i := len(lines) - 1; i >= 0; i-- {
		r.unshift(lines[i])
	}
}

// replaceNext は次の行を置き換えます。
func (r *Reader) replaceNext(line string) {
	r.cur.lines[r.cur.pos] = line
}

// save は現在の状態を記録し、その状態に戻す関数を返します。
func (r *Reader) save() (restore func()) {
	saved := *r
	saved.stack = slices.Clone(r.stack)
	saved.conditionals = slices.Clone(r.conditionals)
	frames := append(slices.Clone(r.stack), r.cur)
	copies := make([]frame, len(frames))
	for i, f := range frames {
		copies[i] = *f
		copies[i].lines = slices.Clone(f.lines)
	}
	return func() {
		*r = saved
		for i, f := range frames {
			*f = copies[i]
		}
	}
}

func (r *Reader) hasMore() bool {
	_, ok := r.peek()
	return ok
}

// nextLineEmpty は次の行が空 (または入力終端) かを返します。
func (r *Reader) nextLineEmpty() bool {
	line, ok := r.peek()
	return !ok || line == ""
}

// skipBlankLines は空行を読み飛ばします。入力の終わりに達したら false を返します。
func (r *Reader) skipBlankLines() (skipped int, more bool) {
	for {
		line, ok := r.peek()
		if !ok || line != "" {
			return skipped, ok
		}
		r.shift()
		skipped++
	}
}

// atEnd は空行を読み飛ばし、入力の終わりに達したかどうかを返します。
func (r *Reader) atEnd() bool {
	_, more := r.skipBlankLines()
	return !more
}

// skipCommentLines は行コメントとコメントブロックを読み飛ばします。
func (r *Reader) skipCommentLines() {
	for {
		line, ok := r.peek()
		if !ok || line == "" || !strings.HasPrefix(line, "//") {
			return
		}
		if strings.HasPrefix(line, "///") {
			if len(line) > 3 && line == strings.Repeat("/", len(line)) {
				r.readLinesUntil(readOpts{terminator: line, skipFirstLine: true, skipProcessing: true, context: "comment"})
			} else {
				return
			}
		} else {
			r.shift()
		}
	}
}

// skipLineComments は、続いている行コメントを読み飛ばして返します。
func (r *Reader) skipLineComments() []string {
	var comments []string
	for {
		line, ok := r.peek()
		if !ok || !strings.HasPrefix(line, "//") {
			return comments
		}
		comments = append(comments, line)
		r.shift()
	}
}

type readOpts struct {
	terminator              string
	breakOnBlankLines       bool
	breakOnListContinuation bool
	skipLineComments        bool
	skipProcessing          bool
	preserveLastLine        bool
	readLastLine            bool
	skipFirstLine           bool
	// breakIf が true を返した行で読み取りを止めます
	breakIf func(line string) bool
	// context は未終了ブロックの警告に使う名前
	context string
}

// stopsAt は、line で読み取りを止めるかどうかと、その行を読んでいない状態に戻すかどうかを返します。
func (o *readOpts) stopsAt(line string, lineRead bool) (stop, preserve bool) {
	switch {
	case o.terminator != "":
		stop = line == o.terminator
	case o.breakOnBlankLines && line == "":
		stop = true
	case o.breakOnListContinuation && lineRead && line == "+":
		return true, true
	case o.breakIf != nil:
		stop = o.breakIf(line)
	}
	return stop, o.preserveLastLine
}

// readLinesUntil は条件を満たすまで行を読み取ります。
func (r *Reader) readLinesUntil(o readOpts) []string {
	var result []string
	restore := o.skipProcessing && r.cur.process
	if restore {
		r.cur.process = false
	}
	start := r.here()
	terminated := false
	lineRead := false
	if o.skipFirstLine {
		r.shift()
	} else {
		// 開始行は呼び出し側が読み終えている
		start.line--
	}
	for {
		line, ok := r.read()
		if !ok {
			break
		}
		stop, preserve := o.stopsAt(line, lineRead)
		if stop {
			terminated = true
			if o.readLastLine {
				result = append(result, line)
			}
			if preserve {
				r.unshift(line)
				if restore && o.terminator == "" {
					// 戻した行はまだ前処理していない
					r.lookAhead--
				}
			}
			break
		}
		if o.skipLineComments && strings.HasPrefix(line, "//") && !strings.HasPrefix(line, "///") {
			continue
		}
		result = append(result, line)
		lineRead = true
	}
	if restore {
		r.cur.process = true
	}
	if o.terminator != "" && !terminated && o.context != "" {
		r.doc.Warn(start.at("unterminated %s block", o.context))
	}
	return result
}
