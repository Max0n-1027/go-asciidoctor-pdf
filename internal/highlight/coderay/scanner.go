package coderay

import (
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/highlight/rubyast"
)

// scanner は字句解析器です。
type scanner struct {
	rubyast.Vars
	*rubyast.Scanner
	class   *class
	options *rubyast.Hash
	// matched は直前に一致した文字列です。
	matched any
}

func (c *class) new(source string, options *rubyast.Hash) *scanner {
	merged := c.options.Clone()
	merge(merged, options)
	s := &scanner{Vars: rubyast.Vars{}, class: c, options: merged, Scanner: rubyast.NewScanner(normalize(source))}
	s.Vars["@options"] = merged
	s.Vars["@tokens"] = merged.Get("tokens")
	if s.Vars["@tokens"] == nil {
		s.Vars["@tokens"] = &tokenList{}
	}
	s.call("setup")
	return s
}

var newlines = strings.NewReplacer("\r\n", "\n", "\r", "\n")

// normalize は改行を LF にそろえます。
func normalize(source string) string { return newlines.Replace(source) }

func merge(target, options *rubyast.Hash) {
	if options != nil {
		for _, key := range options.Keys {
			target.Set(key, options.Get(key))
		}
	}
}

// call は、CodeRay のメソッドを呼び出します。Ruby で書かれたものがなければ、基底クラスの処理を行います。
func (s *scanner) call(name string, args ...any) any {
	return s.callFrom(0, name, args)
}

func (s *scanner) callFrom(level int, name string, args []any) any {
	if methods := s.class.methods[name]; level < len(methods) {
		return methods[level].Call(s, args, func() any { return s.callFrom(level+1, name, args) })
	}
	switch name {
	case "reset":
		s.Pos, s.Match = 0, nil
		s.call("reset_instance")
	case "reset_instance":
		if tokens, ok := s.Vars["@tokens"].(*tokenList); ok && !rubyast.Truthy(s.options.Get("keep_tokens")) {
			tokens.tokens = nil
		}
	}
	return nil
}

// tokenize は source を字句に分けます。source が配列なら、結果も同じ長さに分けた配列にします。
func (s *scanner) tokenize(source any, options *rubyast.Hash) any {
	merged := s.options.Clone()
	merge(merged, options)
	if tokens := merged.Get("tokens"); tokens != nil {
		s.Vars["@tokens"] = tokens
	}
	var sizes []int
	switch source := source.(type) {
	case nil:
		s.call("reset")
	case *rubyast.List:
		var joined strings.Builder
		for _, item := range source.Items {
			text := rubyast.ToString(item)
			joined.WriteString(text)
			sizes = append(sizes, len([]rune(text)))
		}
		s.setString(joined.String())
	default:
		s.setString(rubyast.ToString(source))
	}
	tokens := s.Vars["@tokens"]
	s.call("scan_tokens", tokens, merged)
	if list, ok := tokens.(*tokenList); ok && sizes != nil {
		return list.split(sizes)
	}
	return tokens
}

func (s *scanner) setString(source string) {
	s.Scanner = rubyast.NewScanner(normalize(source))
	s.call("reset_instance")
}

// Send は、字句解析器のコードから呼ばれるメソッドを呼び出します。
func (s *scanner) Send(_ *rubyast.Frame, name string, args []any, _ *rubyast.Proc) (any, bool) {
	if s.class.methods[name] != nil {
		return s.call(name, args...), true
	}
	switch name {
	case "tokenize":
		var options *rubyast.Hash
		if len(args) > 1 {
			options = args[1].(*rubyast.Hash)
		}
		return s.tokenize(args[0], options), true
	case "reset":
		return s.call(name), true
	case "state":
		return s.Vars["@state"], true
	case "state=":
		s.Vars["@state"] = args[0]
		return args[0], true
	case "scan", "check", "match?", "skip":
		return s.scan(name, args[0].(*rubyast.Regex)), true
	case "scan_until":
		start := s.Pos
		if _, ok := s.ScanUntil(args[0].(*rubyast.Regex)); !ok {
			s.matched = nil
			return nil, true
		}
		s.matched = s.Match.String()
		return string(s.Src[start:s.Pos]), true
	case "scan_rest":
		rest := s.Rest()
		s.Pos, s.Match, s.matched = len(s.Src), nil, nil
		return rest, true
	case "rest":
		return s.Rest(), true
	case "terminate":
		s.Pos, s.Match, s.matched = len(s.Src), nil, nil
		return s, true
	case "getch":
		s.Match, s.matched = nil, nil
		if !s.AtEnd() {
			s.matched = s.Next()
		}
		return s.matched, true
	case "peek":
		return string(s.Src[s.Pos:min(s.Pos+args[0].(int), len(s.Src))]), true
	case "eos?":
		return s.AtEnd(), true
	case "rest?":
		return !s.AtEnd(), true
	case "bol?":
		return s.AtLineStart(), true
	case "unscan":
		s.Unscan()
		s.Match, s.matched = nil, nil
		return s, true
	case "matched":
		return s.matched, true
	case "[]":
		if text, ok := s.Match.Group(args[0].(int)); ok {
			return text, true
		}
		return nil, true
	case "string":
		return string(s.Src), true
	case "pos":
		return len(string(s.Src[:s.Pos])), true
	case "column":
		// 位置はバイト数で数える
		end := args[0].(int)
		return end - strings.LastIndex(string(s.Src)[:end], "\n"), true
	case "Array":
		if l, ok := args[0].(*rubyast.List); ok {
			return l, true
		}
		return &rubyast.List{Items: args}, true
	}
	return nil, false
}

func (s *scanner) scan(name string, re *rubyast.Regex) any {
	move := name == "scan" || name == "skip"
	var size int
	var ok bool
	if move {
		size, ok = s.Skip(re)
	} else {
		size, ok = s.Check(re)
	}
	if !ok {
		s.matched = nil
		return nil
	}
	s.matched = s.Match.String()
	if name == "scan" || name == "check" {
		return s.matched
	}
	return size
}
