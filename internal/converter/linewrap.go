package converter

import (
	"strings"
	"unicode/utf8"
)

// arranger は未配置の断片と、組んでいる途中の行の断片を管理します。
type arranger struct {
	b *textBox
	// pending は未配置の断片を逆順に並べたもの (末尾が次の断片)
	pending  []frag
	consumed []frag
	// current は直近に取り出した断片の書式
	current frag
}

func newArranger(b *textBox, frags []frag) arranger {
	q := arranger{b: b}
	for i := range frags {
		text := frags[i].text
		for text != "" {
			n := strings.IndexByte(text, '\n')
			switch n {
			case -1:
				n = len(text)
			case 0:
				n = 1
			}
			f := frags[i]
			f.text = text[:n]
			q.pending = append(q.pending, f)
			text = text[n:]
		}
	}
	for i, j := 0, len(q.pending)-1; i < j; i, j = i+1, j-1 {
		q.pending[i], q.pending[j] = q.pending[j], q.pending[i]
	}
	return q
}

func (q *arranger) finished() bool { return len(q.pending) == 0 }

func (q *arranger) peek(i int) *frag {
	if n := len(q.pending) - 1 - i; n >= 0 {
		return &q.pending[n]
	}
	return nil
}

func (q *arranger) unshift(f frag) { q.pending = append(q.pending, f) }

func (q *arranger) next() (string, bool) {
	n := len(q.pending) - 1
	if n < 0 {
		return "", false
	}
	f := q.pending[n]
	q.pending = q.pending[:n]
	q.consumed = append(q.consumed, f)
	q.current = f
	return f.text, true
}

func (q *arranger) newlineNext() bool {
	f := q.peek(0)
	return f != nil && f.text == "\n"
}

// updateLast は直近の断片のうち行に入った部分と残りを記録します。
func (q *arranger) updateLast(printed, rest string, hyphenated bool) {
	n := len(q.consumed)
	if printed == "" {
		q.consumed = q.consumed[:n-1]
	} else {
		q.consumed[n-1].text = printed
		if hyphenated {
			q.consumed[n-1].hyphenated = true
		}
	}
	if rest != "" {
		f := q.current
		f.text = rest
		q.unshift(f)
	}
	if printed == "" {
		q.current = frag{}
		if n > 1 {
			q.current = q.consumed[n-2]
		}
	}
}

// joinedWord は次の断片が直前の単語と分割できない場合に、続けて配置する文字列を返します。
func (q *arranger) joinedWord() string {
	next := q.peek(0)
	if next == nil || !next.wj || len(q.consumed) > 0 && q.consumed[len(q.consumed)-1].wj {
		return ""
	}
	var s strings.Builder
	for i := 0; ; i++ {
		if next = q.peek(i); next == nil || !next.wj {
			return s.String()
		}
		if next.text != dummyText {
			s.WriteString(next.text)
		}
	}
}

// repack は配置できなかった行の断片を未配置に戻します。
func (q *arranger) repack(line *textLine) {
	for i := len(line.frags) - 1; i >= 0; i-- {
		f := *line.frags[i].frag
		f.text = strings.ReplaceAll(f.text, zwsp, "")
		f.hyphenated = false
		if f.text != "" {
			q.unshift(f)
		}
	}
}

func (q *arranger) rest() []frag {
	if len(q.pending) == 0 {
		return nil
	}
	out := make([]frag, 0, len(q.pending))
	for i := len(q.pending) - 1; i >= 0; i-- {
		out = append(out, q.pending[i])
	}
	return out
}

// finalize は行に入った断片の寸法を確定します。
func (q *arranger) finalize() textLine {
	b := q.b
	frags := make([]lineFrag, 0, len(q.consumed)+1)
	if b.o.normalizeLineHeight {
		frags = append(frags, lineFrag{frag: &frag{text: zwsp}})
	}
	for i := range q.consumed {
		frags = append(frags, lineFrag{frag: &q.consumed[i]})
	}
	for i := len(frags) - 1; i >= 0; i-- {
		if frags[i].text == "\n" {
			break
		}
		frags[i].excludeTrailing = true
		if !isBlank(frags[i].text) || len(frags) == 1 {
			break
		}
	}
	line := textLine{frags: frags}
	for i := range frags {
		f := &frags[i]
		f.shown = f.visibleText()
		f.font, f.size = b.face(f.frag)
		f.spacing = b.spacingOf(f.frag)
		f.width = measureText(f.font, f.size, f.spacing, f.shown, b.kerning)
		if f.frag.width != "" {
			f.width = b.c.fragWidth(f.frag.width)
		}
		if f.image != nil && f.image.placed {
			f.width = f.image.w
		}
		if f.borderOffset.set {
			f.width += f.borderOffset.value * 2
		}
		f.height = fontHeight(f.font, f.size)
		f.asc, f.desc = ascender(f.font, f.size), descender(f.font, f.size)
		if f.image != nil && f.image.enlarged {
			f.asc, f.desc = f.image.asc, f.image.desc
		}
		line.width += f.width
		line.spaces += strings.Count(f.shown, " ")
		line.height = max(line.height, f.height)
		line.asc = max(line.asc, f.asc)
		line.desc = max(line.desc, f.desc)
	}
	return line
}

// lineWrap は 1 行分の断片を取り出します。
type lineWrap struct {
	b          *textBox
	q          *arranger
	noCharWrap bool

	width       float64
	accumulated float64
	output      string
	// multiword は行に 2 語以上あり、行の途中で区切れることを示す
	multiword, newline, full bool
	previous                 string
	previousBreakable        bool
	previousWithoutLastWord  string
}

func (w *lineWrap) wrapLine(width float64) textLine {
	q := w.q
	*w = lineWrap{b: w.b, q: q, noCharWrap: w.noCharWrap, width: width}
	q.consumed = nil
	for {
		text, ok := q.next()
		if !ok {
			break
		}
		w.output = ""
		if w.accumulated == 0 && text != "\n" && text != dummyText {
			text = strings.TrimLeft(text, rubySpace)
			q.consumed[len(q.consumed)-1].text = text
		}
		if w.accumulated == 0 && text == "" && q.newlineNext() {
			q.updateLast("", "", true)
			continue
		}
		if im := q.current.image; im != nil && im.placed && im.w != 0 {
			// Prawn は画像の幅を測るために文字間隔の命令を書き出すので、行がページに入らなくても空のページではなくなる
			w.b.c.inked()
		}
		if !w.add(text) {
			break
		}
	}
	paraEnd := w.paragraphFinished()
	line := q.finalize()
	line.paraEnd = paraEnd
	return line
}

func (w *lineWrap) paragraphFinished() bool {
	return w.newline || w.q.newlineNext() || w.q.finished()
}

// add は断片を行に加えます。行が終わったら偽を返します。
func (w *lineWrap) add(text string) bool {
	switch text {
	case "":
		return true
	case "\n":
		w.newline = true
		return false
	}
	f := w.q.current
	b := w.b
	joined := 0.0
	if s := w.q.joinedWord(); s != "" {
		joined = b.measure(&f, tokenize(s)[0], b.kerning)
	}
	segments := []string{text}
	if !f.singleToken {
		segments = tokenize(text)
	}
	for i, seg := range segments {
		width := 0.0
		if seg != zwsp {
			width = b.measure(&f, seg, b.kerning)
		}
		effective := width
		if i == len(segments)-1 && seg != zwsp {
			effective += joined
		}
		if w.accumulated+effective <= w.width {
			w.accumulated += width
			if strings.HasSuffix(seg, shy) {
				w.accumulated -= b.measure(&f, shy, b.kerning)
			}
			w.output += seg
			continue
		}
		if w.accumulated == 0 {
			w.multiword = false
		}
		w.reachEnd(&f, seg)
		w.finish(text)
		return false
	}
	w.finish(text)
	return true
}

// reachEnd は行の終わりに達したときの処理です。行に 1 語しかなければ文字単位で折り返します。
func (w *lineWrap) reachEnd(f *frag, seg string) {
	w.updateMultiword()
	if !w.noCharWrap && !w.multiword {
		for _, r := range seg {
			width := w.b.measure(f, string(r), false)
			if w.accumulated+width > w.width {
				if w.accumulated > 0 || w.output != "" {
					break
				}
				// 1 文字も入らない幅でも、処理を進めるために最初の文字は配置する
				if w.b.c.strictWidth {
					panic(errCannotFit)
				}
			}
			w.accumulated += width
			w.output += string(r)
		}
	}
	w.full = true
}

func (w *lineWrap) updateMultiword() {
	if w.q.current.linenum {
		return
	}
	if strings.ContainsAny(w.output, "\t\n\v\r "+zwsp+shy+"-") {
		w.multiword = true
	}
}

func (w *lineWrap) finish(text string) {
	w.q.updateLast(w.output, text[len(w.output):], true)
	w.updateMultiword()
	if w.output == "" && text != "" && w.multiword && !w.previousBreakable && !isBreakable(firstRune(text)) {
		// 断片をまたぐ単語は、前の断片にある部分も次の行に送る
		w.output = w.previousWithoutLastWord
		w.q.updateLast(w.output, w.previous[len(w.output):], false)
	}
	w.previous = w.output
	last, _ := utf8.DecodeLastRuneInString(w.output)
	w.previousBreakable = w.output != "" && isBreakable(last)
	w.previousWithoutLastWord = strings.TrimRightFunc(w.output, func(r rune) bool { return !isBreakable(r) })
}

func firstRune(s string) rune {
	r, _ := utf8.DecodeRuneInString(s)
	return r
}

func isBreakSpace(r rune) bool { return r == ' ' || r == '\t' || r == '\u200b' }

// isBreakable は行を分割できる文字かどうかを返します。
func isBreakable(r rune) bool { return isBreakSpace(r) || r == '\u00ad' || r == '-' }

// tokenize は文字列を、分割できない単位に分けます。
func tokenize(s string) []string {
	var out []string
	for s != "" {
		word := func(s string) int {
			if n := strings.IndexFunc(s, isBreakable); n >= 0 {
				return n
			}
			return len(s)
		}
		hyphens := func(s string) int { return len(s) - len(strings.TrimLeft(s, "-")) }
		r := firstRune(s)
		n := 0
		switch {
		case r == '-':
			n = hyphens(s)
			n += word(s[n:])
		case strings.HasPrefix(s, shy):
			n = len(shy)
		case isBreakSpace(r):
			n = len(s) - len(strings.TrimLeftFunc(s, isBreakSpace))
		default:
			n = word(s)
			if strings.HasPrefix(s[n:], shy) {
				n += len(shy)
			} else {
				n += hyphens(s[n:])
			}
		}
		out = append(out, s[:n])
		s = s[n:]
	}
	return out
}
