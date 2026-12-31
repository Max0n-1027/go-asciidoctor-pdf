package rubyast

import (
	"reflect"
	"testing"
)

func list(items ...any) *List { return &List{Items: items} }

// 期待値は Ruby で同じ式を実行した結果です。
func TestStringMethods(t *testing.T) {
	f := &Frame{}
	for _, test := range []struct {
		target any
		name   string
		args   []any
		want   any
	}{
		{"éa", "index", []any{NewRegex(`\w`, 0)}, 1},
		{"a\nb", "index", []any{NewRegex("^b$", 0)}, 2},
		{"ab", "index", []any{"b"}, 1},
		{"a\n", "[]", []any{NewRegex("a$", 0)}, "a"},
		{"aab", "[]", []any{NewRegex("a++b", 0)}, "aab"},
		{"x-y", "[]", []any{1}, "-"},
		{"xyz", "[]", []any{-1}, "z"},
		{"aXb", "gsub", []any{NewRegex("x", IgnoreCase), `-\0-`}, "a-X-b"},
		{"a,b,,", "split", []any{","}, list("a", "b")},
		{"k = v", "partition", []any{"="}, list("k ", "=", " v")},
		{"AbC", "casecmp", []any{"aBc"}, 0},
		{" x ", "strip", nil, "x"},
		{"ab\n", "chomp", nil, "ab"},
		{"12ab", "to_i", nil, 12},
		{constName("Regexp"), "escape", []any{"a.b*c"}, `a\.b\*c`},
	} {
		if got := Send(f, test.target, test.name, test.args, nil); !reflect.DeepEqual(got, test.want) {
			t.Errorf("%#v.%s(%v): got %#v, want %#v", test.target, test.name, test.args, got, test.want)
		}
	}
}

func TestRegex(t *testing.T) {
	// 名前付きグループがあれば、名前のないグループは番号に数えない
	if text, _ := NewRegex("(a)?(?<x>b)", 0).Match("ab").Group(1); text != "b" {
		t.Errorf("group 1 = %q, want b", text)
	}
	if got := NewRegex("a", IgnoreCase).String(); got != "(?i-mx:a)" {
		t.Errorf("got %s, want (?i-mx:a)", got)
	}
	if NewRegex("b", 0).MatchAt([]rune("ab")) != nil {
		t.Error("MatchAt must match only at the start")
	}
	if NewRegex("[", 0).Err() == nil {
		t.Error("an invalid regular expression must be an error")
	}
}

func TestCatch(t *testing.T) {
	run := func() (err error) {
		defer Catch(&err)
		Send(&Frame{}, "a", "no_such_method", nil, nil)
		return nil
	}
	if err := run(); err == nil {
		t.Error("an unsupported method must be an error")
	}
}

func TestScanner(t *testing.T) {
	s := NewScanner("ab\ncd")
	if n, ok := s.Skip(NewRegex("a", 0)); !ok || n != 1 {
		t.Errorf("Skip = %d, %v", n, ok)
	}
	if s.AtLineStart() {
		t.Error("the scanner is not at the start of a line")
	}
	if text, ok := s.ScanUntil(NewRegex(`\n`, 0)); !ok || text != "b\n" {
		t.Errorf("ScanUntil = %q, %v", text, ok)
	}
	if !s.AtLineStart() || s.Rest() != "cd" {
		t.Errorf("rest = %q", s.Rest())
	}
}
