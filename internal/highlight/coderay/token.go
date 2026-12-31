package coderay

import (
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/highlight/rubyast"
)

// Action は字句の働きです。
type Action int

const (
	// Text は文字列です。
	Text Action = iota
	// BeginGroup から対応する EndGroup までは、1 つのまとまり (文字列リテラルなど) です。
	BeginGroup
	EndGroup
	// BeginLine から対応する EndLine までは、特別な意味を持つ行 (diff で追加された行など) です。
	BeginLine
	EndLine
)

// Token は字句です。Kind は "keyword" のような種類の名前です。
type Token struct {
	Action Action
	Text   string
	Kind   string
}

// tokenList は字句の列です (CodeRay::Tokens)。
type tokenList struct{ tokens []Token }

var actions = map[string]Action{"text_token": Text, "begin_group": BeginGroup, "end_group": EndGroup, "begin_line": BeginLine, "end_line": EndLine}

// add は、字句解析器が出力した字句を追加します。文字列でないものが渡されたときは、text に nil が入ります。
func (l *tokenList) add(action Action, args []any) (text any) {
	token := Token{Action: action}
	if action == Text {
		// 字句解析の誤りで、文字列がないことがある
		if text = args[0]; text == nil {
			return nil
		}
		token.Text, args = rubyast.ToString(text), args[1:]
	}
	token.Kind, _ = args[0].(string)
	l.tokens = append(l.tokens, token)
	return text
}

// Send は字句を追加するメソッドなどを呼び出します。
func (l *tokenList) Send(_ *rubyast.Frame, name string, args []any, _ *rubyast.Proc) (any, bool) {
	if action, ok := actions[name]; ok {
		l.add(action, args)
		return l, true
	}
	switch name {
	case "tokens":
		l.tokens = append(l.tokens, args[0].(*tokenList).tokens...)
		return l, true
	case "empty?":
		return len(l.tokens) == 0, true
	}
	return nil, false
}

// encoder は、字句解析の結果を受け取る出力先です (Asciidoctor PDF の CodeRayEncoder)。
//
// 字句を追加するメソッドの戻り値を条件に使う字句解析器があるため、戻り値も合わせています。
type encoder struct {
	tokenList
	open int
}

// Send は字句を追加するメソッドを呼び出します。
func (e *encoder) Send(_ *rubyast.Frame, name string, args []any, _ *rubyast.Proc) (any, bool) {
	action, ok := actions[name]
	if !ok {
		if name == "tokens" {
			e.tokens = append(e.tokens, args[0].(*tokenList).tokens...)
			return nil, true
		}
		return nil, false
	}
	text := e.add(action, args)
	switch action {
	case Text:
		return text != nil && strings.HasSuffix(rubyast.ToString(text), "\n"), true
	case BeginGroup:
		e.open++
		return true, true
	case EndGroup:
		if e.open == 0 {
			return nil, true
		}
		e.open--
		return true, true
	}
	return nil, true
}

// split は、文字数が sizes になるように分割します。分割した位置で開いているまとまりは、いったん閉じて開き直します。
func (l *tokenList) split(sizes []int) *rubyast.List {
	parts := &rubyast.List{}
	part, partSize, i := &tokenList{}, 0, 0
	var opened []Token
	if len(l.tokens) == 1 && l.tokens[0].Action == Text && l.tokens[0].Text == "" {
		l = &tokenList{}
	}
	for _, token := range l.tokens {
		switch token.Action {
		case BeginGroup, BeginLine:
			opened = append(opened, token)
		case EndGroup, EndLine:
			if len(opened) > 0 {
				opened = opened[:len(opened)-1]
			}
		default:
			text := []rune(token.Text)
			for i < len(sizes) && partSize+len(text) > sizes[i] {
				if rest := sizes[i] - partSize; rest > 0 {
					part.tokens = append(part.tokens, Token{Text: string(text[:rest]), Kind: token.Kind})
					text = text[rest:]
				}
				for j := len(opened) - 1; j >= 0; j-- {
					part.tokens = append(part.tokens, Token{Action: opened[j].Action + 1, Kind: opened[j].Kind})
				}
				for {
					parts.Add(part)
					part = &tokenList{}
					if i++; i >= len(sizes) || sizes[i] > 0 {
						break
					}
				}
				part.tokens = append(part.tokens, opened...)
				partSize = 0
			}
			if len(text) == 0 {
				continue
			}
			token.Text = string(text)
			partSize += len(text)
		}
		part.tokens = append(part.tokens, token)
	}
	parts.Add(part)
	for len(parts.Items) < len(sizes) {
		parts.Add(&tokenList{})
	}
	return parts
}
