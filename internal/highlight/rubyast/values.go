package rubyast

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// 規則の中で使われる Ruby の値と、そのメソッドのうち必要なものです。
// nil、true、false、整数、文字列 (シンボルを含む) は、Go の同じ意味の値で表します。

type (
	// Token は Rouge の字句の種類です。
	Token string
	// constName はその他の定数です。
	constName string
	// span は範囲です。
	span struct {
		low, high any
		exclusive bool
	}
)

func (s span) covers(v any) bool {
	order := func(a, b any) int {
		if x, ok := a.(int); ok {
			y, _ := b.(int)
			return x - y
		}
		return strings.Compare(ToString(a), ToString(b))
	}
	if v == nil || order(s.low, v) > 0 {
		return false
	}
	n := order(v, s.high)
	return n < 0 || n == 0 && !s.exclusive
}

// List は配列または集合です。
type List struct {
	Items []any
	set   map[any]bool
}

// index は include? を速くするための索引を作ります。
func (l *List) index() {
	l.set = make(map[any]bool, len(l.Items))
	for _, item := range l.Items {
		l.set[item] = true
	}
}

func (l *List) at(i int) any {
	if l == nil {
		return nil
	}
	if i < 0 {
		i += len(l.Items)
	}
	if i < 0 || i >= len(l.Items) {
		return nil
	}
	return l.Items[i]
}

// Clone は複製を返します。
func (l *List) Clone() *List { return &List{Items: slices.Clone(l.Items)} }

// Add は要素を追加します。
func (l *List) Add(items ...any) {
	l.Items = append(l.Items, items...)
	l.set = nil
}

// Hash は、追加した順序を保つハッシュです。
type Hash struct {
	Keys   []any
	values map[any]any
	// fallback は値がないときの値、compute は値がないときに値を作るブロックです。
	fallback any
	compute  func(h *Hash, key any) any
	// ignoreCase は、キーの大文字と小文字を区別しないことを示します。
	ignoreCase bool
}

// Has はキーがあるかどうかを返します。
func (h *Hash) Has(key any) bool {
	if h == nil {
		return false
	}
	_, ok := h.values[h.normalize(key)]
	return ok
}

func (h *Hash) normalize(key any) any {
	if s, ok := key.(string); ok && h.ignoreCase {
		return strings.ToLower(s)
	}
	return key
}

// Get は値を返します。
func (h *Hash) Get(key any) any {
	key = h.normalize(key)
	if value, ok := h.values[key]; ok {
		return value
	}
	if h.compute != nil {
		return h.compute(h, key)
	}
	return h.fallback
}

// Set は値を入れます。
func (h *Hash) Set(key, value any) {
	key = h.normalize(key)
	if h.values == nil {
		h.values = map[any]any{}
	}
	if !h.Has(key) {
		h.Keys = append(h.Keys, key)
	}
	h.values[key] = value
}

// Clone は複製を返します。
func (h *Hash) Clone() *Hash {
	c := &Hash{fallback: h.fallback}
	for _, key := range h.Keys {
		c.Set(key, h.values[key])
	}
	return c
}

// Send はメソッドを呼び出します。
func Send(f *Frame, target any, name string, args []any, block *Proc) any {
	switch name {
	case "==":
		return target == args[0]
	case "!=":
		return target != args[0]
	case "!":
		return !Truthy(target)
	case "nil?":
		return target == nil
	case "tap":
		// 共有しているリテラルを書き換えないように、複製したものを渡す
		if l, ok := target.(*List); ok {
			target = l.Clone()
		}
		block.Call(target)
		return target
	}
	result, ok := f.send(target, name, args, block)
	if !ok {
		Fail("unsupported method: %s (%T)", name, target)
	}
	return result
}

func (f *Frame) send(target any, name string, args []any, block *Proc) (any, bool) {
	switch t := target.(type) {
	case Object:
		return t.Send(f, name, args, block)
	case nil:
		switch name {
		case "to_i":
			return 0, true
		case "is_a?", "instance_of?":
			return false, true
		}
	case string:
		return f.SendString(t, name, args)
	case int:
		return sendInt(t, name, args, block)
	case *List:
		return sendList(t, name, args, block)
	case *Hash:
		return sendHash(t, name, args, block)
	case *Match:
		if name == "[]" {
			return t.value(args[0].(int)), true
		}
	case *Regex:
		return f.sendRegex(t, name, args)
	case span:
		if name == "cover?" || name == "include?" {
			return t.covers(args[0]), true
		}
	case Token:
		if name == "<=" {
			parent := args[0].(Token)
			return t == parent || strings.HasPrefix(string(t), string(parent)+"."), true
		}
	case constName:
		return t.send(name, args, block)
	}
	return nil, false
}

// Text は、文字列のように正規表現で調べられるオブジェクトです。
type Text interface{ Text() string }

func (c constName) send(name string, args []any, block *Proc) (any, bool) {
	switch string(c) + "." + name {
	case "Regexp.escape":
		return EscapeRegex(ToString(args[0])), true
	case "Regexp.union":
		alternatives := make([]string, len(args))
		for i, arg := range args {
			alternatives[i] = EscapeRegex(ToString(arg))
		}
		return NewRegex(strings.Join(alternatives, "|"), 0), true
	case "Regexp.new", "Regexp.compile":
		return NewRegex(ToString(args[0]), 0), true
	case "Hash.new":
		return &Hash{compute: func(h *Hash, key any) any { return block.Call(h, key) }}, true
	case "Array.new":
		l := &List{}
		for i := range args[0].(int) {
			l.Add(block.Call(i))
		}
		return l, true
	}
	return nil, false
}

func (f *Frame) sendRegex(re *Regex, name string, args []any) (result any, ok bool) {
	switch name {
	case "===", "=~", "match", "match?":
		switch s := args[0].(type) {
		case string:
			result = f.search(re, s)
		case Text:
			result = f.search(re, s.Text())
		}
		if name != "match" {
			result = result != nil
		}
		return result, true
	}
	return nil, false
}

// SendString は文字列のメソッドを呼び出します。
func (f *Frame) SendString(s, name string, args []any) (any, bool) {
	switch name {
	case "[]":
		if re, ok := args[0].(*Regex); ok {
			if m, ok := f.search(re, s).(*Match); ok {
				return m.String(), true
			}
			return nil, true
		}
		return substring([]rune(s), args), true
	case "+":
		return s + ToString(args[0]), true
	case "=~", "match", "match?":
		return f.sendRegex(args[0].(*Regex), name, []any{s})
	case "!~":
		return f.search(args[0].(*Regex), s) == nil, true
	case "is_a?", "instance_of?":
		return args[0] == constName("Symbol"), true
	case "count":
		return strings.Count(s, ToString(args[0])), true
	case "index":
		if re, ok := args[0].(*Regex); ok {
			if m := re.Match(s); m != nil {
				return m.Start(), true
			}
			return nil, true
		}
		i := strings.Index(s, ToString(args[0]))
		if i < 0 {
			return nil, true
		}
		return utf8.RuneCountInString(s[:i]), true
	case "chr":
		return substring([]rune(s), []any{0}), true
	case "size", "length":
		return len([]rune(s)), true
	case "empty?":
		return s == "", true
	case "include?":
		return strings.Contains(s, ToString(args[0])), true
	case "start_with?":
		return strings.HasPrefix(s, ToString(args[0])), true
	case "end_with?":
		return strings.HasSuffix(s, ToString(args[0])), true
	case "downcase", "downcase!":
		return strings.ToLower(s), true
	case "upcase":
		return strings.ToUpper(s), true
	case "strip":
		return strings.Trim(s, "\x00\t\n\v\f\r "), true
	case "rstrip":
		return strings.TrimRight(s, "\x00\t\n\v\f\r "), true
	case "chomp":
		if len(args) > 0 {
			return strings.TrimSuffix(s, ToString(args[0])), true
		}
		return strings.TrimSuffix(strings.TrimSuffix(s, "\n"), "\r"), true
	case "to_sym", "to_s", "dup":
		return s, true
	case "to_i":
		digits := s[:len(s)-len(strings.TrimLeft(s, "0123456789"))]
		n, _ := strconv.Atoi(digits)
		return n, true
	case "casecmp":
		return strings.Compare(strings.ToLower(s), strings.ToLower(ToString(args[0]))), true
	case "partition":
		before, after, found := strings.Cut(s, ToString(args[0]))
		separator := ""
		if found {
			separator = ToString(args[0])
		}
		return &List{Items: []any{before, separator, after}}, true
	case "split":
		l := &List{}
		for _, part := range strings.Split(s, ToString(args[0])) {
			l.Add(part)
		}
		for len(l.Items) > 0 && l.Items[len(l.Items)-1] == "" {
			// 末尾の空の要素は取り除かれる
			l.Items = l.Items[:len(l.Items)-1]
		}
		return l, true
	case "gsub":
		return args[0].(*Regex).replaceAll(s, ToString(args[1])), true
	}
	return nil, false
}

// substring は String#[] です。引数は位置、位置と長さ、または範囲です。
func substring(s []rune, args []any) any {
	switch at := args[0].(type) {
	case int:
		if at < 0 {
			at += len(s)
		}
		if at < 0 || at > len(s) {
			return nil
		}
		if len(args) > 1 {
			return string(s[at:min(at+args[1].(int), len(s))])
		}
		if at == len(s) {
			return nil
		}
		return string(s[at])
	case span:
		low, _ := at.low.(int)
		high, ok := at.high.(int)
		if !ok {
			high = len(s)
		} else {
			if high < 0 {
				high += len(s)
			}
			if !at.exclusive {
				high++
			}
		}
		if low < 0 {
			low += len(s)
		}
		if low < 0 || low > len(s) {
			return nil
		}
		return string(s[low:max(min(high, len(s)), low)])
	}
	return nil
}

func sendInt(n int, name string, args []any, block *Proc) (any, bool) {
	switch name {
	case "times":
		for i := range n {
			block.Call(i)
		}
		return n, true
	case "to_i":
		return n, true
	case "zero?":
		return n == 0, true
	}
	if len(args) != 1 {
		return nil, false
	}
	m, ok := args[0].(int)
	if !ok {
		Fail("%v is not a number", args[0])
	}
	switch name {
	case "+":
		return n + m, true
	case "-":
		return n - m, true
	case "<":
		return n < m, true
	case "<=":
		return n <= m, true
	case ">":
		return n > m, true
	case ">=":
		return n >= m, true
	}
	return nil, false
}

func sendList(l *List, name string, args []any, block *Proc) (any, bool) {
	switch name {
	case "include?":
		return l.Contains(args[0]), true
	case "is_a?", "instance_of?":
		return args[0] == constName("Array"), true
	case "[]":
		return l.at(args[0].(int)), true
	case "[]=":
		i := args[0].(int)
		if i < 0 {
			i += len(l.Items)
		}
		l.Items[i], l.set = args[1], nil
		return args[1], true
	case "dup":
		return l.Clone(), true
	case "size", "length", "count":
		return len(l.Items), true
	case "empty?":
		return len(l.Items) == 0, true
	case "unshift":
		l.Items, l.set = slices.Insert(l.Items, 0, args...), nil
		return l, true
	case "zip":
		pairs := &List{}
		for i, item := range l.Items {
			pairs.Add(&List{Items: []any{item, args[0].(*List).at(i)}})
		}
		return pairs, true
	case "min":
		lowest := l.at(0)
		for _, item := range l.Items {
			lowest = min(lowest.(int), item.(int))
		}
		return lowest, true
	case "first":
		return l.at(0), true
	case "last":
		return l.at(-1), true
	case "<<", "push":
		l.Add(args...)
		return l, true
	case "pop", "shift":
		if len(l.Items) == 0 {
			return nil, true
		}
		i := len(l.Items) - 1
		if name == "shift" {
			i = 0
		}
		item := l.Items[i]
		l.Items = slices.Delete(slices.Clone(l.Items), i, i+1)
		l.set = nil
		return item, true
	case "|", "merge":
		if name == "|" {
			l = l.Clone()
		}
		l.Add(args[0].(*List).Items...)
		return l, true
	case "index":
		if i := slices.Index(l.Items, args[0]); i >= 0 {
			return i, true
		}
		return nil, true
	case "uniq":
		u := &List{}
		for _, item := range l.Items {
			if !slices.Contains(u.Items, item) {
				u.Add(item)
			}
		}
		return u, true
	case "join":
		var out strings.Builder
		for i, item := range l.Items {
			if i > 0 && len(args) > 0 {
				out.WriteString(ToString(args[0]))
			}
			out.WriteString(ToString(item))
		}
		return out.String(), true
	case "each":
		for _, item := range l.Items {
			block.Call(item)
		}
		return l, true
	case "any?", "all?":
		all := name == "all?"
		for _, item := range l.Items {
			if (block == nil && Truthy(item) || block != nil && Truthy(block.Call(item))) != all {
				return !all, true
			}
		}
		return all, true
	}
	return nil, false
}

func sendHash(h *Hash, name string, args []any, block *Proc) (any, bool) {
	switch name {
	case "[]":
		return h.Get(args[0]), true
	case "[]=":
		h.Set(args[0], args[1])
		return args[1], true
	case "include?", "has_key?", "key?":
		return h.Has(args[0]), true
	case "delete":
		if value := h.Get(args[0]); h.Has(args[0]) {
			delete(h.values, args[0])
			h.Keys = slices.DeleteFunc(h.Keys, func(key any) bool { return key == args[0] })
			return value, true
		}
		if block != nil {
			return block.Call(), true
		}
		return nil, true
	case "merge":
		merged := h.Clone()
		if other, ok := args[0].(*Hash); ok {
			for _, key := range other.Keys {
				merged.Set(key, other.values[key])
			}
		}
		return merged, true
	case "keys":
		return &List{Items: slices.Clone(h.Keys)}, true
	case "values":
		l := &List{}
		for _, key := range h.Keys {
			l.Add(h.values[key])
		}
		return l, true
	case "each":
		for _, key := range h.Keys {
			block.Call(key, h.values[key])
		}
		return h, true
	}
	return nil, false
}

// EscapeRegex は Regexp.escape です。
func EscapeRegex(s string) string {
	var out strings.Builder
	for _, r := range s {
		switch r {
		case '\n':
			out.WriteString(`\n`)
		case '\t':
			out.WriteString(`\t`)
		case '\r':
			out.WriteString(`\r`)
		case '\f':
			out.WriteString(`\f`)
		case '\v':
			out.WriteString(`\v`)
		default:
			if strings.ContainsRune(`[]{}()|-*.\?+^$# `, r) {
				out.WriteByte('\\')
			}
			out.WriteRune(r)
		}
	}
	return out.String()
}
