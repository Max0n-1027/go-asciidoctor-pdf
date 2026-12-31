// Package rubyast は、Ruby のコードの構文木を解釈して実行します。
//
// Rouge と CodeRay の字句解析器は Ruby で書かれています。scripts/highlight のスクリプトが、その構文木を
// JSON のデータに書き出し、このパッケージが実行します。対応しているのは、字句解析器が使う書き方とメソッドだけです。
package rubyast

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Error は、コードの誤りや未対応の処理のために実行を続けられないことを表します。
type Error struct{ msg string }

func (e Error) Error() string { return e.msg }

// Fail は実行を中断します。Catch で受け取るまで呼び出し元をさかのぼります。
func Fail(format string, args ...any) { panic(Error{fmt.Sprintf(format, args...)}) }

// Catch は Fail による中断をエラーに変えます。defer で呼び出します。
func Catch(err *error) {
	switch r := recover().(type) {
	case nil:
	case Error:
		*err = r
	default:
		panic(r)
	}
}

// Object は、メソッドを Go で実装したオブジェクトです。
type Object interface {
	// Send はメソッドを呼び出します。対応していないメソッドなら ok は false です。
	Send(f *Frame, name string, args []any, block *Proc) (result any, ok bool)
}

// Self は、コードの self になれるオブジェクトです。
type Self interface {
	Object
	// Var と SetVar はインスタンス変数 (名前は @ から始まる) を読み書きします。
	Var(name string) any
	SetVar(name string, value any)
}

// Vars はインスタンス変数です。
type Vars map[string]any

func (v Vars) Var(name string) any           { return v[name] }
func (v Vars) SetVar(name string, value any) { v[name] = value }

// ---------------------------------------------------------------------------
// 実行時の状態

// scope は局所変数の有効範囲です。ブロックの中からは外側の変数も見えます。
type scope struct {
	vars  map[string]any
	outer *scope
}

func (s *scope) lookup(name string) (any, *scope) {
	for ; s != nil; s = s.outer {
		if v, ok := s.vars[name]; ok {
			return v, s
		}
	}
	return nil, nil
}

// jump は、文の途中で実行の流れを変えたことを示します。
type jump int

const (
	jumpReturn jump = iota + 1
	jumpNext
	jumpBreak
)

// Frame はブロックまたはメソッドの 1 回の呼び出しです。
type Frame struct {
	Self Self
	// Context は、呼び出し元が自由に使える値です。中で作られたブロックにも引き継がれます。
	Context any

	scope   *scope
	super   func() any
	matched *Match
	jump    jump
	result  any
}

// Block は引数を取るコードです。
type Block struct {
	params []string
	body   expr
}

// Call は、self を指定してブロックを実行します。
func (b *Block) Call(self Self, args ...any) any {
	return (&Frame{Self: self, scope: &scope{}}).run(b, args)
}

func (f *Frame) run(b *Block, args []any) any {
	if len(b.params) > 1 && len(args) == 1 {
		if l, ok := args[0].(*List); ok {
			args = l.Items
		}
	}
	f.scope.vars = make(map[string]any, len(b.params))
	for i, name := range b.params {
		if i < len(args) {
			f.scope.vars[name] = args[i]
		}
	}
	return f.finish(b.body(f))
}

func (f *Frame) finish(value any) any {
	if f.jump != 0 {
		return f.result
	}
	return value
}

// Proc は、作られた場所の変数を参照できるブロックです。
type Proc struct {
	block *Block
	outer *Frame
	// symbol は、メソッド名を渡した場合 (&:name) の名前です。
	symbol string
}

// Call はブロックを実行します。
func (p *Proc) Call(args ...any) any {
	if p.symbol != "" {
		return Send(p.outer, args[0], p.symbol, args[1:], nil)
	}
	return p.CallWith(p.outer.Self, p.outer.Context, args...)
}

// CallWith は self と Context を変えてブロックを実行します。
func (p *Proc) CallWith(self Self, context any, args ...any) any {
	f := &Frame{Self: self, Context: context, scope: &scope{outer: p.outer.scope}}
	return f.run(p.block, args)
}

// Method はメソッドです。
type Method struct {
	params []param
	body   expr
}

// param は引数です。fallback は省略したときの値です。
type param struct {
	name     string
	fallback expr
}

// Call はメソッドを実行します。super は、中で super が呼ばれたときの処理です。
func (m *Method) Call(self Self, args []any, super func() any) any {
	f := &Frame{Self: self, super: super, scope: &scope{vars: make(map[string]any, len(m.params))}}
	var keywords *Hash
	if n := len(args); n > 0 {
		keywords, _ = args[n-1].(*Hash)
	}
	for i, p := range m.params {
		name, keyword := strings.CutSuffix(p.name, ":")
		switch {
		case p.name == "*":
		case keyword && keywords.Has(name):
			f.scope.vars[name] = keywords.Get(name)
		case !keyword && i < len(args):
			f.scope.vars[name] = args[i]
		case p.fallback != nil:
			f.scope.vars[name] = p.fallback(f)
		}
	}
	return f.finish(m.body(f))
}

func (f *Frame) get(name string) any {
	if strings.HasPrefix(name, "@") {
		return f.Self.Var(name)
	}
	value, _ := f.scope.lookup(name)
	return value
}

func (f *Frame) set(name string, value any) any {
	if strings.HasPrefix(name, "@") {
		f.Self.SetVar(name, value)
		return value
	}
	_, owner := f.scope.lookup(name)
	if owner == nil {
		owner = f.scope
	}
	owner.vars[name] = value
	return value
}

// assign は多重代入です。
func (f *Frame) assign(names []any, value any) {
	values, ok := value.(*List)
	if !ok {
		values = &List{Items: []any{value}}
	}
	for i, name := range names {
		f.set(name.(string), values.at(i))
	}
}

func (f *Frame) search(re *Regex, text string) any {
	if f.matched = re.Match(text); f.matched != nil {
		return f.matched
	}
	return nil
}

// ---------------------------------------------------------------------------
// 構文木の変換

// expr は構文木の節を変換したものです。
type expr func(f *Frame) any

// Decoder は、1 つのクラスから書き出したデータを読み取ります。
type Decoder struct {
	// Pool は、クラスで共有する配列、集合、ハッシュです。
	Pool []any
	// Class は字句解析器のクラスを返します。
	Class func(name string) any
	// Const は、その他の定数の値を返します。
	Const func(name string) any
}

// Load は Pool の内容をすべて読み取ります。
func (d *Decoder) Load() {
	for i := range d.Pool {
		d.collection(i)
	}
}

func decodeJSON(raw json.RawMessage) any {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		panic(err)
	}
	return v
}

// Block はブロックのデータを読み取ります。
func (d *Decoder) Block(raw json.RawMessage) *Block { return d.block(decodeJSON(raw).([]any)) }

func (d *Decoder) block(parts []any) *Block {
	block := &Block{body: d.expr(parts[1])}
	for _, name := range parts[0].([]any) {
		block.params = append(block.params, name.(string))
	}
	return block
}

// Method はメソッドのデータを読み取ります。
func (d *Decoder) Method(raw json.RawMessage) *Method {
	parts := decodeJSON(raw).([]any)
	m := &Method{body: d.expr(parts[1])}
	for _, item := range parts[0].([]any) {
		spec := item.([]any)
		p := param{name: spec[0].(string)}
		if len(spec) > 1 {
			p.fallback = d.expr(spec[1])
		}
		m.params = append(m.params, p)
	}
	return m
}

func constant(value any) expr { return func(*Frame) any { return value } }

func (d *Decoder) exprs(nodes []any) []expr {
	list := make([]expr, len(nodes))
	for i, node := range nodes {
		list[i] = d.expr(node)
	}
	return list
}

func evalAll(f *Frame, list []expr) []any {
	if len(list) == 0 {
		return nil
	}
	values := make([]any, len(list))
	for i, e := range list {
		values[i] = e(f)
	}
	return values
}

func (d *Decoder) expr(node any) expr {
	parts, ok := node.([]any)
	if !ok {
		return constant(d.Literal(node))
	}
	args := parts[1:]
	switch op := parts[0].(string); op {
	case "seq":
		list := d.exprs(args)
		return func(f *Frame) (value any) {
			for _, e := range list {
				if value = e(f); f.jump != 0 {
					break
				}
			}
			return value
		}
	case "call":
		return d.call(args)
	case "self":
		return func(f *Frame) any { return f.Self }
	case "var":
		name := args[0].(string)
		return func(f *Frame) any { return f.get(name) }
	case "set":
		name, value := args[0].(string), d.expr(args[1])
		return func(f *Frame) any { return f.set(name, value(f)) }
	case "mset":
		value := d.expr(args[1])
		return func(f *Frame) any {
			result := value(f)
			f.assign(args[0].([]any), result)
			return result
		}
	case "if":
		test, yes, no := d.expr(args[0]), d.expr(args[1]), d.expr(args[2])
		return func(f *Frame) any {
			switch value := test(f); {
			case f.jump != 0:
				return nil
			case Truthy(value):
				return yes(f)
			}
			return no(f)
		}
	case "and", "or":
		left, right := d.expr(args[0]), d.expr(args[1])
		return func(f *Frame) any {
			if value := left(f); f.jump != 0 || Truthy(value) == (op == "or") {
				return value
			}
			return right(f)
		}
	case "while":
		test, body := d.expr(args[0]), d.expr(args[1])
		return func(f *Frame) any {
			for f.jump == 0 && Truthy(test(f)) {
				body(f)
				if f.jump == jumpNext {
					f.jump = 0
				}
			}
			if f.jump == jumpBreak {
				f.jump = 0
			}
			return nil
		}
	case "for":
		items, body := d.expr(args[1]), d.expr(args[2])
		return func(f *Frame) any {
			for _, item := range items(f).(*List).Items {
				f.assign(args[0].([]any), item)
				body(f)
			}
			return nil
		}
	case "case":
		return d.caseOf(args)
	case "return", "next", "break":
		kind := map[string]jump{"return": jumpReturn, "next": jumpNext, "break": jumpBreak}[op]
		value := constant(nil)
		if len(args) > 0 {
			value = d.expr(args[0])
		}
		return func(f *Frame) any {
			f.result = value(f)
			f.jump = kind
			return f.result
		}
	case "super":
		return func(f *Frame) any { return f.super() }
	case "defined":
		value := d.expr(args[0])
		return func(f *Frame) any { return value(f) != nil }
	case "raise":
		return func(*Frame) any {
			Fail("%s", args[0])
			return nil
		}
	case "nth":
		n := int(args[0].(float64))
		return func(f *Frame) any { return f.matched.value(n) }
	case "arr":
		items := d.exprs(args)
		return func(f *Frame) any { return &List{Items: evalAll(f, items)} }
	case "hash":
		var pairs [][2]expr
		for _, arg := range args {
			pair := arg.([]any)
			pairs = append(pairs, [2]expr{d.expr(pair[0]), d.expr(pair[1])})
		}
		return func(f *Frame) any {
			h := &Hash{}
			for _, pair := range pairs {
				h.Set(pair[0](f), pair[1](f))
			}
			return h
		}
	case "copy":
		value := d.expr(args[0])
		return func(f *Frame) any {
			switch v := value(f).(type) {
			case *List:
				return v.Clone()
			case *Hash:
				return v.Clone()
			default:
				return v
			}
		}
	case "range":
		low, high, exclusive := d.expr(args[0]), d.expr(args[1]), args[2].(bool)
		return func(f *Frame) any { return span{low(f), high(f), exclusive} }
	case "dstr":
		items := d.exprs(args)
		return func(f *Frame) any { return interpolate(f, items) }
	case "dre":
		options, items := int(args[0].(float64)), d.exprs(args[1:])
		return func(f *Frame) any { return NewRegex(interpolate(f, items), options) }
	}
	return constant(d.Literal(node))
}

func interpolate(f *Frame, items []expr) string {
	var out strings.Builder
	for _, item := range items {
		out.WriteString(ToString(item(f)))
	}
	return out.String()
}

func (d *Decoder) call(parts []any) expr {
	receiver, name, args := d.expr(parts[0]), parts[1].(string), d.exprs(parts[2].([]any))
	var body *Block
	var passed expr
	if len(parts) > 3 && parts[3] != nil {
		block := parts[3].([]any)
		if _, isBlock := block[0].([]any); isBlock {
			body = d.block(block)
		} else {
			passed = d.expr(block)
		}
	}
	safe := len(parts) > 4
	variable := ""
	if node, ok := parts[0].([]any); ok && node[0] == "var" && name == "<<" {
		variable = node[1].(string)
	}
	return func(f *Frame) any {
		target := receiver(f)
		if safe && target == nil {
			return nil
		}
		values := evalAll(f, args)
		if s, ok := target.(string); ok && variable != "" {
			// Go の文字列は変更できないので、追加した結果を変数に入れ直す
			return f.set(variable, s+ToString(values[0]))
		}
		var p *Proc
		if body != nil {
			p = &Proc{block: body, outer: f}
		} else if passed != nil {
			switch v := passed(f).(type) {
			case string:
				p = &Proc{outer: f, symbol: v}
			case *Proc:
				p = v
			}
		}
		return Send(f, target, name, values, p)
	}
}

func (d *Decoder) caseOf(args []any) expr {
	type branch struct {
		tests []expr
		body  expr
	}
	subject, fallback := d.expr(args[0]), d.expr(args[2])
	var branches []branch
	for _, item := range args[1].([]any) {
		b := item.([]any)
		branches = append(branches, branch{d.exprs(b[0].([]any)), d.expr(b[1])})
	}
	hasSubject := args[0] != nil
	return func(f *Frame) any {
		value := subject(f)
		for _, b := range branches {
			for _, test := range b.tests {
				pattern := test(f)
				if f.jump != 0 {
					return nil
				}
				if hasSubject && f.caseEqual(pattern, value) || !hasSubject && Truthy(pattern) {
					return b.body(f)
				}
			}
		}
		return fallback(f)
	}
}

// builtins は、このパッケージで実装している Ruby のクラスです。
var builtins = []string{"Array", "Hash", "Regexp", "Symbol"}

// Literal は値を表すデータを読み取ります。
func (d *Decoder) Literal(data any) any {
	switch v := data.(type) {
	case float64:
		return int(v)
	case []any:
		switch v[0].(string) {
		case "s":
			return v[1].(string)
		case "tok":
			return Token(v[1].(string))
		case "re":
			return NewRegex(v[1].(string), int(v[2].(float64)))
		case "range":
			return span{d.Literal(v[1]), d.Literal(v[2]), v[3].(bool)}
		case "k":
			return d.collection(int(v[1].(float64)))
		case "lexer":
			return d.Class(v[1].(string))
		case "const":
			if name := v[1].(string); slices.Contains(builtins, name) {
				return constName(name)
			}
			return d.Const(v[1].(string))
		}
		Fail("unknown expression: %v", v[0])
	}
	return data
}

// collection は、クラスごとに共有している配列、集合、ハッシュを返します。
func (d *Decoder) collection(i int) any {
	data, pending := d.Pool[i].([]any)
	if !pending {
		return d.Pool[i]
	}
	items := data[1].([]any)
	if data[0] == "hash" {
		h := &Hash{fallback: d.Literal(data[2])}
		if len(data) > 3 && data[3] != nil {
			compute := d.block(data[3].([]any))
			h.compute = func(h *Hash, key any) any { return compute.Call(nil, h, key) }
		}
		h.ignoreCase = len(data) > 4
		for _, item := range items {
			pair := item.([]any)
			h.Set(d.Literal(pair[0]), d.Literal(pair[1]))
		}
		d.Pool[i] = h
		return h
	}
	l := &List{}
	for _, item := range items {
		l.Items = append(l.Items, d.Literal(item))
	}
	l.index()
	d.Pool[i] = l
	return l
}

// Truthy は、値が条件として真かどうかを返します。
func Truthy(v any) bool { return v != nil && v != false }

// ToString は文字列への変換 (to_s) です。
func ToString(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case Token:
		return string(v)
	case int:
		return strconv.Itoa(v)
	case *Regex:
		return v.String()
	}
	Fail("cannot convert %T to a string", v)
	return ""
}

func (f *Frame) caseEqual(pattern, value any) bool {
	switch p := pattern.(type) {
	case *Regex:
		s, ok := value.(string)
		return ok && f.search(p, s) != nil
	case span:
		return p.covers(value)
	case constName:
		return p.matches(value)
	}
	return pattern == value
}

func (c constName) matches(value any) bool {
	switch value.(type) {
	case string:
		return c == "Symbol"
	case *List:
		return c == "Array"
	}
	return false
}

// Contains は、配列に値が含まれるかどうかを返します。
func (l *List) Contains(v any) bool {
	if l.set != nil {
		return l.set[v]
	}
	return slices.Contains(l.Items, v)
}
