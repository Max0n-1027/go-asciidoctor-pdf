package pdf

import (
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// keyword は値ではない字句 (obj / endobj / stream / ] / >> など) です。
type keyword string

type lexer struct {
	b   []byte
	pos int
}

func isSpace(c byte) bool {
	return c == 0 || c == '\t' || c == '\n' || c == '\f' || c == '\r' || c == ' '
}

func isDelim(c byte) bool {
	switch c {
	case '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	}
	return false
}

func (l *lexer) skip() {
	for l.pos < len(l.b) {
		c := l.b[l.pos]
		switch {
		case isSpace(c):
			l.pos++
		case c == '%':
			for l.pos < len(l.b) && l.b[l.pos] != '\n' && l.b[l.pos] != '\r' {
				l.pos++
			}
		default:
			return
		}
	}
}

// regular は区切り文字・空白以外が続く字句を読み取ります。
func (l *lexer) regular() string {
	start := l.pos
	for l.pos < len(l.b) && !isSpace(l.b[l.pos]) && !isDelim(l.b[l.pos]) {
		l.pos++
	}
	return string(l.b[start:l.pos])
}

func decodeName(s string) string {
	if !strings.Contains(s, "#") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '#' && i+2 < len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
				b.WriteByte(byte(v))
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isInteger(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// object は次の値を読み取ります。
func (l *lexer) object(depth int) (any, error) {
	if depth > 200 {
		return nil, errors.New("objects are nested too deeply")
	}
	l.skip()
	if l.pos >= len(l.b) {
		return nil, io.ErrUnexpectedEOF
	}
	c := l.b[l.pos]
	doubled := l.pos+1 < len(l.b) && l.b[l.pos+1] == c
	switch c {
	case '/':
		l.pos++
		return Name(decodeName(l.regular())), nil
	case '(':
		l.pos++
		return l.literal()
	case '<':
		if doubled {
			l.pos += 2
			return l.dict(depth)
		}
		l.pos++
		return l.hexString()
	case '[':
		l.pos++
		return l.array(depth)
	case '>':
		if doubled {
			l.pos += 2
			return keyword(">>"), nil
		}
		l.pos++
		return keyword(">"), nil
	case ']', ')', '{', '}':
		l.pos++
		return keyword(string(c)), nil
	}
	switch token := l.regular(); token {
	case "true":
		return true, nil
	case "false":
		return false, nil
	case "null":
		return nil, nil
	default:
		if v := l.number(token); v != nil {
			return v, nil
		}
		return keyword(token), nil
	}
}

// number は字句 token を数値か間接参照として解釈します。どちらでもなければ nil を返します。
func (l *lexer) number(token string) any {
	if isInteger(token) {
		n, err := strconv.ParseInt(token, 10, 64)
		if err != nil {
			f, _ := strconv.ParseFloat(token, 64)
			return f
		}
		if gen, ok := l.refSuffix(); ok {
			return Ref{Num: int(n), Gen: gen}
		}
		return n
	}
	if !strings.ContainsRune("+-.0123456789", rune(token[0])) {
		return nil
	}
	if f, err := strconv.ParseFloat(token, 64); err == nil {
		return f
	}
	// "--5" や "4.-2" のような不正な数値は 0 として扱う (pdf.js と同じ)
	if strings.Trim(token, "+-.0123456789") == "" {
		return int64(0)
	}
	return nil
}

// refSuffix は、間接参照 "n g R" の n に続く部分を読み取ります。間接参照でなければ位置を戻します。
func (l *lexer) refSuffix() (gen int, ok bool) {
	start := l.pos
	l.skip()
	if token := l.regular(); isInteger(token) {
		l.skip()
		if l.regular() == "R" {
			gen, _ = strconv.Atoi(token)
			return gen, true
		}
	}
	l.pos = start
	return 0, false
}

func (l *lexer) array(depth int) (Array, error) {
	arr := Array{}
	for {
		v, err := l.object(depth + 1)
		if err != nil {
			return arr, err
		}
		if kw, ok := v.(keyword); ok {
			if kw == "]" {
				return arr, nil
			}
			return arr, fmt.Errorf("unexpected %q in array", string(kw))
		}
		arr = append(arr, v)
	}
}

func (l *lexer) dict(depth int) (Dict, error) {
	d := Dict{}
	for {
		k, err := l.object(depth + 1)
		if err != nil {
			return d, err
		}
		key, ok := k.(Name)
		if !ok {
			if kw, isKw := k.(keyword); isKw && kw == ">>" {
				return d, nil
			}
			// キーではない値は読み飛ばす
			continue
		}
		v, err := l.object(depth + 1)
		if err != nil {
			return d, err
		}
		if kw, isKw := v.(keyword); isKw {
			if kw == ">>" {
				d[key] = nil
				return d, nil
			}
			continue
		}
		d[key] = v
	}
}

// literal は (…) 形式の文字列を、開き括弧の後ろから読み取ります。
func (l *lexer) literal() (String, error) {
	var out []byte
	for depth := 1; l.pos < len(l.b); {
		c := l.b[l.pos]
		l.pos++
		switch c {
		case '(':
			depth++
		case ')':
			if depth--; depth == 0 {
				return out, nil
			}
		case '\\':
			out = l.escape(out)
			continue
		case '\r':
			c = '\n'
			l.accept('\n')
		}
		out = append(out, c)
	}
	return out, io.ErrUnexpectedEOF
}

// accept は次のバイトが c なら読み進めます。
func (l *lexer) accept(c byte) {
	if l.pos < len(l.b) && l.b[l.pos] == c {
		l.pos++
	}
}

// escape は文字列の \ に続く部分を読み取り、表す文字を out に加えます。
func (l *lexer) escape(out []byte) []byte {
	if l.pos >= len(l.b) {
		return out
	}
	c := l.b[l.pos]
	l.pos++
	switch c {
	case '\r':
		// 行末の \ は改行を取り消す
		l.accept('\n')
		return out
	case '\n':
		return out
	}
	if i := strings.IndexByte("nrtbf", c); i >= 0 {
		return append(out, "\n\r\t\b\f"[i])
	}
	if c < '0' || c > '7' {
		return append(out, c)
	}
	code := int(c - '0')
	for i := 0; i < 2 && l.pos < len(l.b) && l.b[l.pos] >= '0' && l.b[l.pos] <= '7'; i++ {
		code = code*8 + int(l.b[l.pos]-'0')
		l.pos++
	}
	return append(out, byte(code))
}

func (l *lexer) hexString() (String, error) {
	var digits []byte
	for l.pos < len(l.b) {
		c := l.b[l.pos]
		l.pos++
		if c == '>' {
			if len(digits)%2 == 1 {
				digits = append(digits, '0')
			}
			out := make([]byte, len(digits)/2)
			_, err := hex.Decode(out, digits)
			return out, err
		}
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') {
			digits = append(digits, c)
		}
	}
	return nil, io.ErrUnexpectedEOF
}
