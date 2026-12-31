package rubyast

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/dlclark/regexp2"
)

// Ruby の正規表現のオプション (Regexp#options)
const (
	IgnoreCase = 1 << iota
	Extended
	DotAll
)

// Regex は Ruby の正規表現です。最初に使うときにコンパイルします。
type Regex struct {
	source  string
	options int
	// LineStart は ^ で始まることを示します。このときは行頭でだけ一致を試みます。
	LineStart bool

	compileAnchored, compileFree sync.Once
	anchored, free               *regexp2.Regexp
	err                          error
}

var regexes sync.Map

// NewRegex は正規表現を返します。同じものは 1 度だけコンパイルします。
func NewRegex(source string, options int) *Regex {
	key := struct {
		source  string
		options int
	}{source, options}
	if re, ok := regexes.Load(key); ok {
		return re.(*Regex)
	}
	re, _ := regexes.LoadOrStore(key, &Regex{source: source, options: options, LineStart: strings.HasPrefix(source, "^")})
	return re.(*Regex)
}

func (r *Regex) compile(anchor string) *regexp2.Regexp {
	pattern, named := translate(r.source, r.options&Extended != 0)
	// Ruby の ^ と $ は常に行頭と行末に一致し、\d や \w は ASCII だけに一致する
	flags := regexp2.RegexOptions(regexp2.Multiline | regexp2.RE2)
	if r.options&IgnoreCase != 0 {
		flags |= regexp2.IgnoreCase
	}
	if r.options&Extended != 0 {
		flags |= regexp2.IgnorePatternWhitespace
		pattern += "\n"
	}
	if r.options&DotAll != 0 {
		flags |= regexp2.Singleline
	}
	if named {
		// 名前付きグループがあるとき、Ruby は名前のないグループを番号に数えない
		flags |= regexp2.ExplicitCapture
	}
	re, err := regexp2.Compile(anchor+"(?:"+pattern+")", flags)
	if err != nil {
		r.err = err
	}
	return re
}

// MatchAt は text の先頭での一致を返します (なければ nil)。
func (r *Regex) MatchAt(text []rune) *Match {
	r.compileAnchored.Do(func() { r.anchored = r.compile(`\A`) })
	return r.find(r.anchored, text)
}

// Match は text の中で最初に一致する箇所を返します (なければ nil)。
func (r *Regex) Match(text string) *Match {
	r.compileFree.Do(func() { r.free = r.compile("") })
	return r.find(r.free, []rune(text))
}

func (r *Regex) find(re *regexp2.Regexp, text []rune) *Match {
	if r.err != nil {
		Fail("invalid regular expression: %v", r.err)
	}
	m, err := re.FindRunesMatch(text)
	if err != nil {
		Fail("%v", err)
	}
	if m == nil {
		return nil
	}
	return &Match{m}
}

// Match は一致の結果です。
type Match struct{ m *regexp2.Match }

// Group は n 番目のグループの文字列を返します。一致していなければ ok は false です。
func (m *Match) Group(n int) (text string, ok bool) {
	if m == nil || n >= m.m.GroupCount() {
		return "", false
	}
	g := m.m.GroupByNumber(n)
	if g == nil || len(g.Captures) == 0 {
		return "", false
	}
	return g.String(), true
}

// value は n 番目のグループを返します。一致していなければ nil です。
func (m *Match) value(n int) any {
	if text, ok := m.Group(n); ok {
		return text
	}
	return nil
}

// Start は一致の開始位置、Len は長さを文字数で返します。
func (m *Match) Start() int     { return m.m.Index }
func (m *Match) Len() int       { return m.m.Length }
func (m *Match) String() string { return m.m.String() }

// Err は、コンパイルできない正規表現ならその理由を返します。
func (r *Regex) Err() (err error) {
	defer Catch(&err)
	r.Match("")
	return nil
}

// backreference は、置き換える文字列の中の \1 などです。
var backreference = regexp.MustCompile(`\\(\d)`)

func (r *Regex) replaceAll(text, replacement string) string {
	r.Match("")
	replacement = backreference.ReplaceAllString(strings.ReplaceAll(replacement, "$", "$$"), "$${$1}")
	result, err := r.free.Replace(text, replacement, -1, -1)
	if err != nil {
		Fail("%v", err)
	}
	return result
}

// String は他の正規表現に埋め込める形の文字列を返します (Regexp#to_s)。
func (r *Regex) String() string {
	on, off := "", ""
	for _, f := range []struct {
		option int
		letter string
	}{{DotAll, "m"}, {IgnoreCase, "i"}, {Extended, "x"}} {
		if r.options&f.option != 0 {
			on += f.letter
		} else {
			off += f.letter
		}
	}
	if off != "" {
		off = "-" + off
	}
	return "(?" + on + off + ":" + r.source + ")"
}

// ---------------------------------------------------------------------------
// Ruby (Onigmo) の書式から regexp2 (.NET) の書式への変換

// properties は Unicode プロパティや POSIX ブラケットの名前に対応する文字クラスの中身です。
var properties = map[string]string{
	"alpha": `\p{L}\p{M}\p{Nl}`, "alnum": `\p{L}\p{M}\p{Nl}\p{Nd}`, "word": `\p{L}\p{M}\p{Nd}\p{Nl}\p{Pc}`,
	"upper": `\p{Lu}`, "lower": `\p{Ll}`, "digit": `\p{Nd}`, "space": `\s\x0b\x85\p{Z}`, "blank": `\t\p{Zs}`,
	"punct": `\p{P}$+<=>^` + "`" + `|~`, "xdigit": `0-9a-fA-F`, "cntrl": `\p{Cc}`,
	"xid_start": `\p{L}\p{Nl}`, "xid_continue": `\p{L}\p{Nl}\p{M}\p{Nd}\p{Pc}`,
	"graph": `\p{L}\p{M}\p{N}\p{P}\p{S}`, "print": `\p{L}\p{M}\p{N}\p{P}\p{S}\p{Zs}`,
}

type translator struct {
	src      []rune
	pos      int
	out      strings.Builder
	extended bool
	named    bool
}

// translate は正規表現の書式を変換します。named は名前付きグループを含むことを示します。
func translate(source string, extended bool) (pattern string, named bool) {
	t := &translator{src: []rune(expandRecursion(source)), extended: extended}
	t.sequence()
	return t.out.String(), t.named
}

// expandRecursion は再帰 (\g<0>) を、実用上十分な深さまで展開します。
func expandRecursion(source string) string {
	const recursion, depth = `\g<0>`, 4
	if !strings.Contains(source, recursion) {
		return source
	}
	inner := strings.ReplaceAll(strings.NewReplacer(`\(`, `\(`, `(?`, `(?`, `(`, `(?:`).Replace(source), `(?:\g<0>)`, recursion)
	expanded := source
	for range depth {
		expanded = strings.ReplaceAll(expanded, recursion, "(?:"+inner+")")
	}
	return strings.ReplaceAll(expanded, recursion, "(?!)")
}

func (t *translator) more() bool { return t.pos < len(t.src) }

func (t *translator) ahead(s string) bool {
	return strings.HasPrefix(string(t.src[t.pos:min(t.pos+len(s), len(t.src))]), s)
}

// sequence は、グループの終わり (またはパターンの終わり) までを変換します。
func (t *translator) sequence() {
	saved := t.extended
	defer func() { t.extended = saved }()
	for t.more() && t.src[t.pos] != ')' {
		start := t.out.Len()
		if !t.atom() {
			continue
		}
		t.quantifier(start)
	}
}

// quantifier は量指定子を変換します。start は直前の要素の開始位置です。
func (t *translator) quantifier(start int) {
	for t.more() {
		switch c := t.src[t.pos]; {
		case c == '*' || c == '+' || c == '?':
			t.pos++
			t.out.WriteRune(c)
			if t.more() && t.src[t.pos] == '+' {
				// 強欲な量指定子は、後戻りしないグループで表す
				t.pos++
				atom := t.out.String()
				t.out.Reset()
				t.out.WriteString(atom[:start] + "(?>" + atom[start:] + ")")
			} else if t.more() && t.src[t.pos] == '?' {
				t.pos++
				t.out.WriteByte('?')
			}
		case c == '{':
			end := slices.Index(t.src[t.pos:], '}')
			if end < 0 {
				return
			}
			low, high, isRange := strings.Cut(string(t.src[t.pos+1:t.pos+end]), ",")
			if !isDigits(low) || !isDigits(high) || low == "" && high == "" {
				return
			}
			t.pos += end + 1
			if low == "" {
				low = "0"
			}
			t.out.WriteString("{" + low)
			if isRange {
				t.out.WriteString("," + high)
			}
			t.out.WriteByte('}')
			if t.more() && t.src[t.pos] == '?' && isRange {
				t.pos++
				t.out.WriteByte('?')
			}
		default:
			return
		}
	}
}

func isDigits(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r < '0' || r > '9' }) < 0
}

// atom は 1 つの要素を変換します。量指定子の対象にならないもの (コメントや空白など) なら false を返します。
func (t *translator) atom() bool {
	c := t.src[t.pos]
	switch {
	case c == '(':
		return t.group()
	case c == '[':
		t.class()
	case c == '\\':
		t.escape()
	case t.extended && c == '#':
		for t.more() && t.src[t.pos] != '\n' {
			t.pos++
		}
		return false
	case t.extended && unicode.IsSpace(c), c == '|':
		t.pos++
		t.out.WriteRune(c)
		return false
	case c == '{':
		// 量指定子でない波括弧は文字として扱う
		t.pos++
		t.out.WriteString(`\{`)
	default:
		t.pos++
		t.out.WriteRune(c)
	}
	return true
}

func (t *translator) group() bool {
	head := "("
	saved := t.extended
	switch {
	case t.ahead("(?#"):
		for t.more() && t.src[t.pos] != ')' {
			t.pos++
		}
		t.pos++
		return false
	case t.ahead("(?<=") || t.ahead("(?<!"):
		head = string(t.src[t.pos : t.pos+4])
	case t.ahead("(?<"):
		t.named = true
		head = "(?<"
	case t.ahead("(?:") || t.ahead("(?=") || t.ahead("(?!") || t.ahead("(?>"):
		head = string(t.src[t.pos : t.pos+3])
	case t.ahead("(?"):
		end := t.pos + 2
		on := true
		for ; t.src[end] != ':' && t.src[end] != ')'; end++ {
			switch t.src[end] {
			case '-':
				on = false
			case 'x':
				t.extended = on
			}
		}
		// Ruby の m は .NET の s に当たる
		head = strings.ReplaceAll(string(t.src[t.pos:end+1]), "m", "s")
		t.pos = end + 1
		t.out.WriteString(head)
		if strings.HasSuffix(head, ")") {
			return false
		}
		t.closeGroup(saved)
		return true
	}
	t.pos += len(head)
	t.out.WriteString(head)
	t.closeGroup(saved)
	return true
}

func (t *translator) closeGroup(savedExtended bool) {
	t.sequence()
	if t.extended {
		t.out.WriteByte('\n')
	}
	t.out.WriteByte(')')
	t.pos++
	t.extended = savedExtended
}

func (t *translator) escape() {
	if t.ahead(`\Z`) {
		t.pos += 2
		t.out.WriteString(`(?=\n?\z)`)
		return
	}
	if set, negated, ok := t.setEscape(); ok {
		if negated {
			t.out.WriteString("[^" + set + "]")
		} else {
			t.out.WriteString("[" + set + "]")
		}
		return
	}
	t.out.WriteString(t.plainEscape())
}

// setEscape は、文字の集合を表すエスケープ (\h や \p{…}) を文字クラスの中身に変換します。
func (t *translator) setEscape() (set string, negated, ok bool) {
	if t.pos+1 >= len(t.src) {
		return "", false, false
	}
	switch c := t.src[t.pos+1]; c {
	case 'h', 'H':
		t.pos += 2
		return properties["xdigit"], c == 'H', true
	case 'p', 'P':
		end := slices.Index(t.src[t.pos:], '}')
		name := string(t.src[t.pos+3 : t.pos+end])
		t.pos += end + 1
		negated = c == 'P'
		if rest, inverted := strings.CutPrefix(name, "^"); inverted {
			name, negated = rest, !negated
		}
		if set, ok = properties[strings.ToLower(name)]; !ok {
			set = `\p{` + name + `}`
		}
		return set, negated, true
	}
	return "", false, false
}

// plainEscape は 1 文字を表すエスケープや後方参照を変換します。
func (t *translator) plainEscape() string {
	if t.pos+1 >= len(t.src) {
		t.pos++
		return `\\`
	}
	c := t.src[t.pos+1]
	if c == 'u' && t.pos+2 < len(t.src) && t.src[t.pos+2] == '{' {
		end := slices.Index(t.src[t.pos:], '}')
		var out strings.Builder
		for _, code := range strings.Fields(string(t.src[t.pos+3 : t.pos+end])) {
			n, _ := strconv.ParseInt(code, 16, 32)
			out.WriteString(regexp2.Escape(string(rune(n))))
		}
		t.pos += end + 1
		return out.String()
	}
	t.pos += 2
	return `\` + string(c)
}

// class は文字クラスを変換します。入れ子の集合や積集合 (&&) は、先読みと選択で表します。
func (t *translator) class() { t.out.WriteString(t.classExpr()) }

func (t *translator) classExpr() string {
	t.pos++
	negated := false
	if t.more() && t.src[t.pos] == '^' {
		negated = true
		t.pos++
	}
	var set strings.Builder
	var alternatives, operands []string
	flush := func() string {
		parts := slices.Clone(alternatives)
		if set.Len() > 0 {
			parts = append([]string{"[" + set.String() + "]"}, parts...)
		}
		set.Reset()
		alternatives = nil
		if len(parts) == 1 {
			return parts[0]
		}
		return "(?:" + strings.Join(parts, "|") + ")"
	}
	for first := true; t.more(); first = false {
		c := t.src[t.pos]
		if c == ']' && !first {
			t.pos++
			break
		}
		switch {
		case t.ahead("[:"):
			name, _, _ := strings.Cut(string(t.src[t.pos+2:]), ":]")
			t.pos += len([]rune(name)) + 4
			if rest, inverted := strings.CutPrefix(name, "^"); inverted {
				alternatives = append(alternatives, "[^"+properties[rest]+"]")
			} else {
				set.WriteString(properties[name])
			}
		case c == '[':
			nested := t.classExpr()
			if inner, simple := strings.CutPrefix(nested, "["); simple && !strings.HasPrefix(inner, "^") {
				set.WriteString(strings.TrimSuffix(inner, "]"))
			} else {
				alternatives = append(alternatives, nested)
			}
		case t.ahead("&&"):
			t.pos += 2
			operands = append(operands, flush())
		case c == '\\':
			if chars, inverted, ok := t.setEscape(); ok {
				if inverted {
					alternatives = append(alternatives, "[^"+chars+"]")
				} else {
					set.WriteString(chars)
				}
			} else {
				set.WriteString(t.plainEscape())
			}
		default:
			t.pos++
			if c == ']' {
				set.WriteByte('\\')
			}
			set.WriteRune(c)
		}
	}
	if len(operands) == 0 && len(alternatives) == 0 {
		if negated {
			return "[^" + set.String() + "]"
		}
		return "[" + set.String() + "]"
	}
	last := flush()
	for i := len(operands) - 1; i >= 0; i-- {
		last = "(?=" + operands[i] + ")" + last
	}
	if negated {
		return `(?:(?!` + last + `)[\s\S])`
	}
	return "(?:" + last + ")"
}
