// Package rouge は、シンタックスハイライター Rouge の字句解析器とテーマを Go で実行します。
//
// 規則とテーマのデータ (data/) は scripts/highlight/rouge.rb が Rouge のソースコードから作ります。
// 規則に付いた Ruby のコードは構文木として含まれていて、このパッケージが解釈します。
package rouge

import (
	"bytes"
	"compress/zlib"
	_ "embed"
	"encoding/json"
	"io"
	"maps"
	"net/url"
	"strings"
	"sync"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/highlight/rubyast"
)

//go:embed data/lexers.bin
var lexersBin []byte

//go:embed data/index.json
var indexJSON []byte

var index = sync.OnceValue(func() (index struct {
	Registry  map[string]string
	Mimetypes map[string]string
	// Detectable は、ソースコードの内容から推測できる字句解析器です。
	Detectable []string
	Lexers     map[string][2]int
}) {
	if err := json.Unmarshal(indexJSON, &index); err != nil {
		panic(err)
	}
	return index
})

// Token は字句です。Type は "Literal.String.Double" のような、Rouge での種類の名前です。
type Token struct {
	Type, Text string
}

// Options は「php?start_inline=1」のように言語名に続けて指定するオプションです。
type Options map[string]any

// Find は言語名または別名から字句解析器を作ります。見つからなければ nil を返します。
// name には CGI と同じ形式のオプションを付けられます。
func Find(name string) *Lexer {
	name, query, _ := strings.Cut(name, "?")
	class := findClass(name)
	if class == nil {
		return nil
	}
	return class.new(parseOptions(query))
}

func parseOptions(query string) Options {
	options := Options{}
	for _, pair := range strings.Split(query, "&") {
		if pair == "" {
			continue
		}
		key, value, _ := strings.Cut(pair, "=")
		if s, err := url.QueryUnescape(key); err == nil {
			key = s
		}
		if s, err := url.QueryUnescape(value); err == nil {
			value = s
		}
		switch previous := options[key].(type) {
		case nil:
			options[key] = value
		case string:
			options[key] = &rubyast.List{Items: []any{previous, value}}
		case *rubyast.List:
			previous.Items = append(previous.Items, value)
		}
	}
	return options
}

// PlainText は、すべてを 1 つの字句として扱う字句解析器を返します。
func PlainText() *Lexer { return classByName("PlainText").new(nil) }

// Lex はソースコードを字句に分けます。同じ種類の字句が続くときは 1 つにまとめます。
func (l *Lexer) Lex(source string) (tokens []Token, err error) {
	defer rubyast.Catch(&err)
	l.reset()
	l.continueLex(source, func(kind, text string) {
		if text == "" {
			return
		}
		if n := len(tokens); n > 0 && tokens[n-1].Type == kind {
			tokens[n-1].Text += text
			return
		}
		tokens = append(tokens, Token{kind, text})
	})
	return tokens, nil
}

// Tag は字句解析器の名前を返します。
func (l *Lexer) Tag() string { return l.class.tag }

// HasOption はオプションの値が指定されているかどうかを返します。
func (l *Lexer) HasOption(name string) bool { _, ok := l.options[name]; return ok }

// With はオプションを加えた字句解析器を返します。
func (l *Lexer) With(name string, value any) *Lexer {
	options := maps.Clone(l.options)
	options[name] = value
	return l.class.new(options)
}

// ---------------------------------------------------------------------------
// 字句解析器のクラス

// class は字句解析器のクラスです。規則はクラスの継承に従って探します。
type class struct {
	rubyast.Decoder
	rubyast.Vars
	name, tag    string
	parent       *class
	definitions  map[string][]json.RawMessage
	start        []*rubyast.Block
	methods      map[string]*method
	classMethods map[string]*rubyast.Method
	values       map[string]any

	states map[string]*state
}

// method はインスタンスメソッドです。
type method struct {
	*rubyast.Method
	name  string
	owner *class
}

var (
	// classesMu は、classes と、各クラスの states を守る。
	classesMu sync.Mutex
	classes   = map[string]*class{}
)

func findClass(name string) *class {
	if name, ok := index().Registry[name]; ok {
		return classByName(name)
	}
	return nil
}

func classByName(name string) *class {
	classesMu.Lock()
	defer classesMu.Unlock()
	return loadClass(name)
}

func loadClass(name string) *class {
	if c, ok := classes[name]; ok {
		return c
	}
	position, ok := index().Lexers[name]
	if !ok {
		return nil
	}
	r, err := zlib.NewReader(bytes.NewReader(lexersBin[position[0] : position[0]+position[1]]))
	if err != nil {
		panic(err)
	}
	raw, err := io.ReadAll(r)
	if err != nil {
		panic(err)
	}
	var data struct {
		Tag, Parent  string
		States       map[string][]json.RawMessage
		Start        []json.RawMessage
		Methods      map[string]json.RawMessage
		ClassMethods map[string]json.RawMessage `json:"class_methods"`
		Values       map[string]any
		Pool         []any
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		panic(err)
	}
	c := &class{name: name, tag: data.Tag, definitions: data.States, states: map[string]*state{},
		methods: map[string]*method{}, classMethods: map[string]*rubyast.Method{}, values: map[string]any{},
		Decoder: rubyast.Decoder{Pool: data.Pool,
			Class: func(name string) any { return classRef(name) },
			Const: func(name string) any { return constObject(name) }}}
	classes[name] = c
	if data.Parent != "Object" {
		c.parent = loadClass(data.Parent)
	}
	c.Load()
	for _, body := range data.Start {
		c.start = append(c.start, c.Block(body))
	}
	for name, body := range data.Methods {
		c.methods[name] = &method{c.Method(body), name, c}
	}
	for name, body := range data.ClassMethods {
		c.classMethods[name] = c.Method(body)
	}
	for name, value := range data.Values {
		c.values[name] = c.Literal(value)
	}
	return c
}

// isA は、クラスが name またはその子孫かどうかを返します。
func (c *class) isA(name string) bool {
	for ; c != nil; c = c.parent {
		if c.name == name {
			return true
		}
	}
	return false
}

func (c *class) method(name string) *method {
	for ; c != nil; c = c.parent {
		if m := c.methods[name]; m != nil {
			return m
		}
	}
	return nil
}

func (c *class) classMethod(name string) *rubyast.Method {
	for ; c != nil; c = c.parent {
		if m := c.classMethods[name]; m != nil {
			return m
		}
	}
	return nil
}

func (c *class) value(name string) (any, bool) {
	for ; c != nil; c = c.parent {
		if v, ok := c.values[name]; ok {
			return v, true
		}
	}
	return nil, false
}

func (c *class) definition(name string) (owner *class, rules []json.RawMessage) {
	for ; c != nil; c = c.parent {
		if rules, ok := c.definitions[name]; ok {
			return c, rules
		}
	}
	return nil, nil
}
