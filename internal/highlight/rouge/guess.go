package rouge

import (
	"slices"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/highlight/rubyast"
)

// guess は、ソースコードの内容から言語を推測します。1 つに決まらなければ plaintext とみなします。
func guess(source string) *class {
	var found []*class
	for _, name := range index().Detectable {
		c := classByName(name)
		m := c.classMethod("detect?")
		if rubyast.Truthy(m.Call(c, []any{&sourceText{source}}, nil)) && !slices.Contains(found, c) {
			found = append(found, c)
		}
	}
	if len(found) == 1 {
		return found[0]
	}
	return classByName("PlainText")
}

// sourceText は、推測の対象のソースコードです。
type sourceText struct{ text string }

// Text はソースコードを返します。
func (s *sourceText) Text() string { return s.text }

var (
	shebangRx = rubyast.NewRegex(`\A\s*#!(.*)$`, 0)
	doctypeRx = rubyast.NewRegex(`\A\s*(?:<\?.*?\?>\s*)?<!DOCTYPE\s+(.+?)>`, rubyast.DotAll)
)

// Send は TextAnalyzer のメソッドを呼び出します。
func (s *sourceText) Send(f *rubyast.Frame, name string, args []any, _ *rubyast.Proc) (any, bool) {
	firstLine := func(re *rubyast.Regex) (string, bool) { return re.Match(s.text).Group(1) }
	switch name {
	case "shebang?":
		line, ok := firstLine(shebangRx)
		return ok && rubyast.NewRegex(`\b`+rubyast.ToString(args[0])+`(\s|$)`, 0).Match(line) != nil, true
	case "doctype?":
		doctype, ok := firstLine(doctypeRx)
		return ok && (len(args) == 0 || args[0].(*rubyast.Regex).Match(doctype) != nil), true
	}
	return f.SendString(s.text, name, args)
}
