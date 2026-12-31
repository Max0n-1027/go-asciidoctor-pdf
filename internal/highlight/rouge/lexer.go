package rouge

import (
	"encoding/json"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/highlight/rubyast"
)

// Lexer は、状態のスタックを持つ字句解析器です。
type Lexer struct {
	rubyast.Vars
	class   *class
	options Options

	stack   *stack
	scanner *rubyast.Scanner
	output  func(kind, text string)
}

// stack は状態のスタックです。複製した字句解析器とは共有します。
type stack struct{ states []*state }

// state は規則の集まりです。
type state struct {
	name  string
	rules []rule
}

// rule は 1 つの規則、または他の状態の規則の取り込み (mixin) です。
type rule struct {
	mixin *state
	re    *rubyast.Regex
	// kind は一致した文字列の種類、next は続けて行う状態の操作です。
	kind string
	next []string
	do   *rubyast.Block
	// dynamic は、実行中に定義された状態の規則のブロックです。
	dynamic *rubyast.Proc
}

// group は直前の一致のグループを返します。
func (l *Lexer) group(n int) (text string, ok bool) { return l.scanner.Match.Group(n) }

// Var はインスタンス変数を返します。
func (l *Lexer) Var(name string) any {
	if name == "@options" {
		return hashFromOptions(l.options)
	}
	return l.Vars[name]
}

// call は、Ruby で書かれたメソッドを呼び出します。
func (l *Lexer) call(m *method, args []any) any {
	return m.Call(l, args, func() any {
		if parent := m.owner.parent.method(m.name); parent != nil {
			return l.call(parent, args)
		}
		if m.name == "reset!" {
			l.baseReset()
		}
		return nil
	})
}

func (c *class) new(options Options) *Lexer {
	l := &Lexer{class: c, options: Options{}, Vars: rubyast.Vars{}}
	for name, value := range options {
		l.options[name] = value
	}
	if m := c.method("initialize"); m != nil {
		l.call(m, []any{hashFromOptions(options)})
	}
	return l
}

// state は名前から状態を返します。規則は最初に使うときに読み取ります。
func (c *class) state(name string) *state {
	classesMu.Lock()
	defer classesMu.Unlock()
	return c.loadState(name)
}

func (c *class) loadState(name string) *state {
	if s, ok := c.states[name]; ok {
		return s
	}
	owner, definitions := c.definition(name)
	if definitions == nil {
		rubyast.Fail("unknown state: %s (%s)", name, c.name)
	}
	s := &state{name: name}
	c.states[name] = s
	for _, raw := range definitions {
		s.rules = append(s.rules, owner.decodeRule(raw, c))
	}
	return s
}

// decodeRule は規則のデータを読み取ります。取り込む状態は、規則を定義したクラスではなく self のクラスから探します。
func (c *class) decodeRule(raw json.RawMessage, self *class) rule {
	var mixin string
	if json.Unmarshal(raw, &mixin) == nil {
		return rule{mixin: self.loadState(mixin)}
	}
	var parts []json.RawMessage
	if err := json.Unmarshal(raw, &parts); err != nil {
		panic(err)
	}
	var source string
	var options int
	json.Unmarshal(parts[0], &source)
	json.Unmarshal(parts[1], &options)
	r := rule{re: rubyast.NewRegex(source, options)}
	if json.Unmarshal(parts[2], &r.kind) != nil {
		var block struct{ Do json.RawMessage }
		json.Unmarshal(parts[2], &block)
		r.do = c.Block(block.Do)
	}
	if len(parts) > 3 {
		json.Unmarshal(parts[3], &r.next)
	}
	return r
}

// reset は最初の状態に戻します。
func (l *Lexer) reset() {
	if m := l.class.method("reset!"); m != nil {
		l.call(m, nil)
		return
	}
	l.baseReset()
}

func (l *Lexer) baseReset() {
	l.stack = nil
	l.runStart(l.class)
}

func (l *Lexer) runStart(c *class) {
	if c == nil {
		return
	}
	l.runStart(c.parent)
	for _, callback := range c.start {
		callback.Call(l)
	}
}

func (l *Lexer) states() []*state {
	if l.stack == nil {
		l.stack = &stack{[]*state{l.class.state("root")}}
	}
	return l.stack.states
}

func (l *Lexer) push(s *state) { l.stack.states = append(l.states(), s) }

func (l *Lexer) pop(n int) {
	states := l.states()
	l.stack.states = states[:max(len(states)-n, 0)]
}

func (l *Lexer) current() *state {
	states := l.states()
	if len(states) == 0 {
		rubyast.Fail("empty stack")
	}
	return states[len(states)-1]
}

// goTo は rule の next に書かれた状態の操作を行います。
func (l *Lexer) goTo(next string) {
	switch next {
	case "pop!":
		l.pop(1)
	case "push":
		l.push(l.current())
	default:
		l.push(l.class.state(next))
	}
}

func (l *Lexer) emit(kind, text string) {
	if text != "" {
		l.output(kind, text)
	}
}

// continueLex は、状態のスタックを保ったまま text を解析します。
func (l *Lexer) continueLex(text string, output func(kind, text string)) {
	if native := nativeLexers[l.class.name]; native != nil {
		native(l, text, output)
		return
	}
	savedScanner, savedOutput := l.scanner, l.output
	defer func() { l.scanner, l.output = savedScanner, savedOutput }()
	l.scanner, l.output = rubyast.NewScanner(text), output
	nullSteps := 0
	for !l.scanner.AtEnd() {
		if !l.step(l.current(), &nullSteps) {
			l.emit("Error", l.scanner.Next())
		}
	}
}

// maxNullSteps は、入力を読み進めない一致を続けて許す回数です。
const maxNullSteps = 5

func (l *Lexer) step(s *state, nullSteps *int) bool {
	for i := range s.rules {
		r := &s.rules[i]
		if r.mixin != nil {
			if l.step(r.mixin, nullSteps) {
				return true
			}
			continue
		}
		if r.re.LineStart && !l.scanner.AtLineStart() {
			continue
		}
		size, ok := l.scanner.Skip(r.re)
		if !ok {
			continue
		}
		if r.dynamic != nil {
			r.dynamic.CallWith(l, nil, l.scanner.Match)
		} else if r.do != nil {
			r.do.Call(l, l.scanner.Match)
		} else {
			text, _ := l.group(0)
			l.emit(r.kind, text)
			for _, next := range r.next {
				l.goTo(next)
			}
		}
		if size > 0 {
			*nullSteps = 0
			return true
		}
		*nullSteps++
		return *nullSteps <= maxNullSteps
	}
	return false
}

// ---------------------------------------------------------------------------
// 規則を持たない字句解析器

// nativeLexers は Go で書いた字句解析器です。
var nativeLexers map[string]func(l *Lexer, text string, output func(kind, text string))

func init() {
	nativeLexers = map[string]func(l *Lexer, text string, output func(kind, text string)){
		"PlainText": func(l *Lexer, text string, output func(kind, text string)) {
			output(l.stringOption("token", "Text"), text)
		},
		"Escape":       lexEscape,
		"ConsoleLexer": lexConsole,
		"IRBLexer":     lexConsole,
	}
}

func (l *Lexer) stringOption(name, fallback string) string {
	switch v := l.options[name].(type) {
	case string:
		return v
	case rubyast.Token:
		return string(v)
	case *rubyast.List:
		if n := len(v.Items); n > 0 {
			return rubyast.ToString(v.Items[n-1])
		}
	}
	return fallback
}

func (l *Lexer) lexerOption(name string, fallback func() *Lexer) *Lexer {
	switch v := l.options[name].(type) {
	case *Lexer:
		return v
	case string, *rubyast.List:
		if c := findClass(l.stringOption(name, "")); c != nil {
			return c.new(l.options)
		}
	}
	return fallback()
}

func (l *Lexer) listOption(name string) (items []string) {
	switch v := l.options[name].(type) {
	case string:
		if v != "" {
			items = strings.Split(strings.TrimRight(v, ","), ",")
		}
	case *rubyast.List:
		for _, item := range v.Items {
			items = append(items, strings.Split(rubyast.ToString(item), ",")...)
		}
	}
	return items
}

func (l *Lexer) boolOption(name string) (value, given bool) {
	v, given := l.options[name]
	if items, ok := v.(*rubyast.List); ok && len(items.Items) > 0 {
		v = items.Items[len(items.Items)-1]
	}
	switch v {
	case nil, false, 0, "0", "false", "off":
		return false, given
	}
	return true, given
}

// lexEscape は、印で囲まれた部分だけを加工せずに出力します。
func lexEscape(l *Lexer, text string, output func(kind, text string)) {
	begin, end := l.stringOption("start", "<!"), l.stringOption("end", "!>")
	lang := l.lexerOption("lang", PlainText)
	for {
		before, rest, found := strings.Cut(text, begin)
		lang.continueLex(before, output)
		if !found {
			return
		}
		escaped, after, closed := strings.Cut(rest, end)
		output("Escape", escaped)
		if !closed {
			return
		}
		text = after
	}
}
