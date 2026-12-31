package asciidoc

import (
	"slices"
	"strconv"
	"unicode"
)

// HasAttr は文書属性が定義されているかを返します。
func (d *Document) HasAttr(name string) bool {
	_, ok := d.Attributes[name]
	return ok
}

// Attr は文書属性の値を返します。
func (d *Document) Attr(name string) string { return d.Attributes[name] }

// AttrOr は文書属性の値を返し、未定義なら def を返します。
func (d *Document) AttrOr(name, def string) string {
	if v, ok := d.Attributes[name]; ok {
		return v
	}
	return def
}

// AttrIs は文書属性が指定の値かどうかを返します。
func (d *Document) AttrIs(name, val string) bool {
	v, ok := d.Attributes[name]
	return ok && v == val
}

// AttrUnspecified は、属性が API、CLI、文書のどこでも設定も解除もされていないかどうかを返します。
func (d *Document) AttrUnspecified(name string) bool {
	if d.locked[name] || d.modified[name] {
		return false
	}
	if d.ParentDoc != nil {
		return d.ParentDoc.AttrUnspecified(name)
	}
	return !d.specified[name]
}

// AttributeLocked は属性が API / CLI によってロックされているかを返します。
func (d *Document) AttributeLocked(name string) bool { return d.locked[name] }

// SetAttr は置換を適用した値を属性に設定します (固定された属性なら false)。
func (d *Document) SetAttr(name, value string) bool {
	if d.locked[name] {
		return false
	}
	value = d.attributeValue(value)
	if name == "doctype" && d.headerAttributes == nil {
		d.setDoctype(value)
	} else {
		d.Attributes[name] = value
	}
	d.modified[name] = true
	return true
}

// UnsetAttr は文書属性を削除します (ロックされていれば false)。
func (d *Document) UnsetAttr(name string) bool {
	if d.locked[name] {
		return false
	}
	delete(d.Attributes, name)
	d.modified[name] = true
	return true
}

// Doctype は文書タイプを返します。本文で doctype 属性を変更しても変わりません。
func (d *Document) Doctype() string { return d.doctype }

// OutfileSuffix は出力ファイルの拡張子を返します。ヘッダーの outfilesuffix 属性で変更できます。
func (d *Document) OutfileSuffix() string { return d.headerAttributes["outfilesuffix"] }

// Counter はカウンターを進めて現在の値を返します。最初の値は seed で指定できます (省略時は 1)。
func (d *Document) Counter(name string, seed ...string) string {
	if d.ParentDoc != nil {
		return d.ParentDoc.Counter(name, seed...)
	}
	locked := d.locked[name]
	current, counted := d.counters[name]
	if !locked || !counted {
		current = d.Attributes[name]
		counted = current != ""
	}
	next := "1"
	switch {
	case counted:
		next = nextCounterValue(current)
	case len(seed) > 0:
		next = seed[0]
	}
	if d.counters == nil {
		d.counters = map[string]string{}
	}
	d.counters[name] = next
	if !locked {
		d.Attributes[name] = next
	}
	return next
}

// nextCounterValue は次の値を返します。数でなければ、Ruby の String#succ と同じように末尾の英数字から進めます。
func nextCounterValue(current string) string {
	if n := Int(current); strconv.Itoa(n) == current {
		return strconv.Itoa(n + 1)
	}
	r := []rune(current)
	isDigit := func(c rune) bool { return c >= '0' && c <= '9' }
	last, gap := -1, false
	for i := len(r) - 1; i >= 0; i-- {
		c := r[i]
		if !isDigit(c) && !unicode.IsLetter(c) {
			gap = true
			continue
		}
		if last >= 0 && gap && isDigit(c) != isDigit(r[last]) {
			break
		}
		last, gap = i, false
		switch c {
		case 'z':
			r[i] = 'a'
		case 'Z':
			r[i] = 'A'
		case '9':
			r[i] = '0'
		default:
			r[i]++
			return string(r)
		}
	}
	if last < 0 {
		r[len(r)-1]++
		return string(r)
	}
	carry := r[last]
	if carry == '0' {
		carry = '1'
	}
	return string(slices.Insert(r, last, carry))
}
