package coderay

import (
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/highlight/rubyast"
)

// classRef は、名前で参照する字句解析器のクラスです。
type classRef string

// Send はクラスのメソッドを呼び出します。
func (r classRef) Send(_ *rubyast.Frame, name string, args []any, _ *rubyast.Proc) (any, bool) {
	if name != "new" {
		return nil, false
	}
	return newScanner(string(r), args[0], args[1:]), true
}

func newScanner(name string, source any, args []any) *scanner {
	c := findClass(name)
	if c == nil {
		rubyast.Fail("unknown scanner: %s", name)
	}
	var options *rubyast.Hash
	if len(args) > 0 {
		options = args[0].(*rubyast.Hash)
	}
	return c.new(rubyast.ToString(source), options)
}

const stringStateClass = constObject("CodeRay::Scanners::Ruby::StringState")

// constObject は、字句解析器から参照される CodeRay のモジュールとクラスです。
type constObject string

// Send はモジュールとクラスのメソッドを呼び出します。
func (c constObject) Send(_ *rubyast.Frame, name string, args []any, _ *rubyast.Proc) (any, bool) {
	switch string(c) + "." + name {
	case "CodeRay.scanner":
		return newScanner(rubyast.ToString(args[0]), "", args[1:]), true
	case "CodeRay::Scanners.[]":
		return classRef(rubyast.ToString(args[0])), true
	case "CodeRay::FileType.fetch":
		if language := fileType(rubyast.ToString(args[0])); language != "" {
			return language, true
		}
		return args[1], true
	case "CodeRay::Tokens.new":
		return &tokenList{}, true
	case string(stringStateClass) + ".new":
		var heredoc any = false
		if len(args) > 3 {
			heredoc = args[3]
		}
		return newStringState(args[0], args[1] == true, args[2].(string), heredoc), true
	case string(stringStateClass) + ".simple_key_pattern":
		return simpleKeyPattern(args[0].(string)), true
	}
	return nil, false
}

// stringState は、Ruby の文字列リテラルを読んでいる間の状態です (CodeRay::Scanners::Ruby::StringState)。
type stringState map[string]any

// Send は属性を読み書きします。
func (s stringState) Send(_ *rubyast.Frame, name string, args []any, _ *rubyast.Proc) (any, bool) {
	if name == "is_a?" || name == "instance_of?" {
		return args[0] == any(stringStateClass), true
	}
	if attr, ok := strings.CutSuffix(name, "="); ok {
		s[attr] = args[0]
		return args[0], true
	}
	value, ok := s[name]
	return value, ok
}

var closingParen = map[string]string{"(": ")", "[": "]", "<": ">", "{": "}"}

func newStringState(kind any, interpreted bool, delim string, heredoc any) *stringState {
	s := stringState{
		"type": kind, "interpreted": interpreted, "delim": delim, "heredoc": heredoc,
		"opening_paren": nil, "paren_depth": nil, "next_state": "initial",
	}
	const options = rubyast.Extended | rubyast.DotAll
	if rubyast.Truthy(heredoc) {
		indent := ""
		if heredoc == "indented" {
			indent = `(?>[ \t]*)`
		}
		end := `(?:\A|\n)` + indent + `(?-mix:` + rubyast.EscapeRegex(delim) + `)$`
		interpolation := ""
		if interpreted {
			interpolation = `| \# [{$@]`
		}
		s["pattern"] = rubyast.NewRegex(`(?= `+end+`() | \\ `+interpolation+` )`, options)
		s["delim"] = nil
		return &s
	}
	chars := rubyast.EscapeRegex(delim)
	closing := closingParen[delim]
	if closing != "" {
		chars += rubyast.EscapeRegex(closing)
		s["opening_paren"], s["delim"], s["paren_depth"] = delim, closing, 1
	}
	if delim != `\` {
		chars += `\\`
	}
	interpolation := ""
	if interpreted && delim != "#" {
		interpolation = `| \# [{$@]`
	}
	s["pattern"] = rubyast.NewRegex(`(?= [`+chars+`] `+interpolation+` )`, options)
	return &s
}

func simpleKeyPattern(delim string) *rubyast.Regex {
	const options = rubyast.Extended | rubyast.DotAll
	if delim == "'" {
		return rubyast.NewRegex(`(?> (?: [^\\']+ | \\. )* ) ' :`, options)
	}
	return rubyast.NewRegex(`(?> (?: [^\\"\#]+ | \\. | \#\$[\\"] | \#\{[^\{\}]+\} | \#(?!\{) )* ) " :`, options)
}
