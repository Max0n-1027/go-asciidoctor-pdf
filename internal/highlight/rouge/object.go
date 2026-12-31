package rouge

import (
	"slices"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/highlight/rubyast"
)

// classRef は、名前で参照する字句解析器のクラスです。互いに参照するクラスがあるため、使うときに読み込みます。
type classRef string

// Send はクラスのメソッドを呼び出します。
func (r classRef) Send(f *rubyast.Frame, name string, args []any, block *rubyast.Proc) (any, bool) {
	return classByName(string(r)).Send(f, name, args, block)
}

// Send は状態のメソッドを呼び出します。
func (s *state) Send(_ *rubyast.Frame, name string, _ []any, _ *rubyast.Proc) (any, bool) {
	return s.name, name == "name"
}

// stringRegister は、開いている文字列の接頭辞と引用符を積むスタックです (Python と Meson の StringRegister)。
type stringRegister struct{ open [][2]string }

// Send は StringRegister のメソッドを呼び出します。
func (s *stringRegister) Send(_ *rubyast.Frame, name string, args []any, _ *rubyast.Proc) (any, bool) {
	if name == "register" {
		h := args[0].(*rubyast.Hash)
		s.open = append(s.open, [2]string{rubyast.ToString(h.Get("type")), rubyast.ToString(h.Get("delim"))})
		return nil, true
	}
	last := len(s.open) - 1
	if last < 0 {
		rubyast.Fail("no open string")
	}
	switch name {
	case "delim?":
		return s.open[last][1] == args[0], true
	case "type?":
		return strings.Contains(s.open[last][0], rubyast.ToString(args[0])), true
	case "remove":
		s.open = s.open[:last]
		return nil, true
	}
	return nil, false
}

// constObject は、規則から参照される Ruby のクラスです。
type constObject string

// Send はクラスのメソッドを呼び出します。
func (c constObject) Send(_ *rubyast.Frame, name string, _ []any, _ *rubyast.Proc) (any, bool) {
	if name != "new" {
		return nil, false
	}
	if strings.HasSuffix(string(c), "StringRegister") {
		return &stringRegister{}, true
	}
	return &rubyast.List{}, true
}

func hashFromOptions(options Options) *rubyast.Hash {
	h := &rubyast.Hash{}
	for name, value := range options {
		h.Set(name, value)
	}
	return h
}

func optionsFromHash(v any) Options {
	options := Options{}
	if h, ok := v.(*rubyast.Hash); ok {
		for _, key := range h.Keys {
			options[rubyast.ToString(key)] = h.Get(key)
		}
	}
	return options
}

// Send は字句解析器のクラスのメソッドを呼び出します。
func (c *class) Send(_ *rubyast.Frame, name string, args []any, _ *rubyast.Proc) (any, bool) {
	switch name {
	case "new":
		var options Options
		if len(args) > 0 {
			options = optionsFromHash(args[0])
		}
		return c.new(options), true
	case "find":
		return classValue(findClass(rubyast.ToString(args[0]))), true
	case "find_fancy":
		return findFancy(args), true
	case "guess_by_mimetype":
		if name, ok := index().Mimetypes[rubyast.ToString(args[0])]; ok {
			return classRef(name), true
		}
		return classRef("PlainText"), true
	}
	if m := c.classMethod(name); m != nil {
		return m.Call(c, args, nil), true
	}
	return c.value(name)
}

func classValue(c *class) any {
	if c == nil {
		return nil
	}
	return c
}

// findFancy は、Markdown のコードブロックのように、名前またはソースコードから字句解析器を選びます。
func findFancy(args []any) any {
	options := Options{}
	if len(args) > 2 {
		options = optionsFromHash(args[2])
	}
	name, query, _ := strings.Cut(rubyast.ToString(args[0]), "?")
	c := findClass(name)
	if name == "guess" {
		c = guess(rubyast.ToString(args[1]))
	}
	if c == nil {
		return nil
	}
	for key, value := range parseOptions(query) {
		options[key] = value
	}
	return c.new(options)
}

// Send は、規則のブロックの中で使えるメソッドを呼び出します。
func (l *Lexer) Send(f *rubyast.Frame, name string, args []any, block *rubyast.Proc) (any, bool) {
	if building, ok := f.Context.(*state); ok && f.Self == rubyast.Self(l) {
		switch name {
		case "rule":
			building.rules = append(building.rules, dynamicRule(args, block))
			return nil, true
		case "mixin":
			building.rules = append(building.rules, rule{mixin: l.class.state(rubyast.ToString(args[0]))})
			return nil, true
		}
	}
	if m := l.class.method(name); m != nil && name != "reset!" {
		return l.call(m, args), true
	}
	stateName := func() string { return rubyast.ToString(args[0]) }
	switch name {
	case "token":
		text, ok := "", false
		if len(args) > 1 {
			text, ok = args[1].(string)
		} else {
			text, ok = l.group(0)
		}
		if ok {
			l.emit(kindOf(args[0]), text)
		}
	case "groups":
		for i, kind := range args {
			if text, ok := l.group(i + 1); ok {
				l.emit(kindOf(kind), text)
			}
		}
	case "delegate", "recurse":
		l.delegate(name, args)
	case "push":
		switch {
		case len(args) > 0:
			l.push(l.class.state(stateName()))
		case block != nil:
			s := &state{name: "(block)"}
			block.CallWith(l, s)
			l.push(s)
		default:
			l.push(l.current())
		}
	case "pop!":
		n := 1
		if len(args) > 0 {
			n = args[0].(int)
		}
		l.current()
		l.pop(n)
	case "goto":
		l.current()
		s := l.class.state(stateName())
		l.stack.states[len(l.stack.states)-1] = s
	case "reset_stack":
		l.states()
		l.stack.states = []*state{l.class.state("root")}
	case "state":
		return l.current(), true
	case "state?":
		return l.current().name == stateName(), true
	case "in_state?":
		return slices.ContainsFunc(l.states(), func(s *state) bool { return s.name == stateName() }), true
	case "stack":
		stack := &rubyast.List{}
		for _, s := range l.states() {
			stack.Add(s)
		}
		return stack, true
	case "reset!":
		l.reset()
	case "class":
		return l.class, true
	case "clone":
		c := *l
		return &c, true
	case "options":
		return hashFromOptions(l.options), true
	case "instance_variable_defined?":
		_, ok := l.Vars[stateName()]
		return ok, true
	case "bool_option":
		value, given := l.boolOption(stateName())
		if !given && block != nil {
			return block.Call(), true
		}
		return value, true
	case "list_option":
		items := &rubyast.List{}
		for _, item := range l.listOption(stateName()) {
			items.Add(item)
		}
		return items, true
	case "lexer_option":
		option := l.lexerOption(stateName(), func() *Lexer {
			if block != nil {
				if fallback, ok := block.Call().(*Lexer); ok {
					return fallback
				}
			}
			return nil
		})
		if option == nil {
			return nil, true
		}
		return option, true
	case "hash_option":
		// Haml のフィルター (filters[名前]=言語)
		values := args[1].(*rubyast.Hash).Clone()
		for key, value := range l.options {
			if inner, ok := strings.CutPrefix(key, stateName()+"["); ok {
				values.Set(strings.TrimSuffix(inner, "]"), block.Call(value))
			}
		}
		return values, true
	case "as_lexer":
		if c := findClass(rubyast.ToString(args[0])); c != nil {
			return c.new(l.options), true
		}
		return nil, true
	case "raise":
		rubyast.Fail("%s", rubyast.ToString(args[0]))
	default:
		return nil, false
	}
	return nil, true
}

func kindOf(v any) string {
	kind, ok := v.(rubyast.Token)
	if !ok {
		rubyast.Fail("%v is not a token", v)
	}
	return string(kind)
}

func dynamicRule(args []any, block *rubyast.Proc) rule {
	r := rule{re: args[0].(*rubyast.Regex)}
	if block != nil {
		r.dynamic = block
		return r
	}
	r.kind = kindOf(args[1])
	if len(args) > 2 {
		r.next = []string{rubyast.ToString(args[2])}
	}
	return r
}

// delegate は、一致した文字列の解析を他の字句解析器に任せます。
func (l *Lexer) delegate(name string, args []any) {
	var target any = l.class
	if name == "delegate" {
		target, args = args[0], args[1:]
	}
	text, _ := l.group(0)
	if len(args) > 0 && args[0] != nil {
		text = rubyast.ToString(args[0])
	}
	var lexer *Lexer
	switch t := target.(type) {
	case *Lexer:
		lexer = t
	case *class:
		lexer = t.new(nil)
		lexer.reset()
	case classRef:
		lexer = classByName(string(t)).new(nil)
		lexer.reset()
	default:
		rubyast.Fail("cannot delegate to %v", target)
	}
	output := l.output
	lexer.continueLex(text, func(kind, text string) {
		if text != "" {
			output(kind, text)
		}
	})
}
