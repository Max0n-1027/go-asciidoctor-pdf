package rouge

import (
	"bufio"
	"encoding/json"
	"os"
	"testing"
)

// testdata/tokens.jsonl は、Rouge がコードの例を字句に分けた結果です。
func TestLex(t *testing.T) {
	f, err := os.Open("testdata/tokens.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	lines := bufio.NewScanner(f)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		var sample struct {
			Language, Source string
			Tokens           [][2]string
		}
		if err := json.Unmarshal(lines.Bytes(), &sample); err != nil {
			t.Fatal(err)
		}
		t.Run(sample.Language, func(t *testing.T) {
			lexer := Find(sample.Language)
			if lexer == nil {
				t.Fatal("no lexer")
			}
			tokens, err := lexer.Lex(sample.Source)
			if err != nil {
				t.Fatal(err)
			}
			for i := range max(len(tokens), len(sample.Tokens)) {
				var got, want [2]string
				if i < len(tokens) {
					got = [2]string{tokens[i].Type, tokens[i].Text}
				}
				if i < len(sample.Tokens) {
					want = sample.Tokens[i]
				}
				if got != want {
					t.Fatalf("token %d: got %q, want %q", i, got, want)
				}
			}
		})
	}
	if err := lines.Err(); err != nil {
		t.Fatal(err)
	}
}

// すべての字句解析器の規則を読み取り、正規表現をコンパイルできることを確かめます。
func TestAllRules(t *testing.T) {
	for name := range index().Lexers {
		c := classByName(name)
		for state, rules := range c.definitions {
			for _, raw := range rules {
				var mixin string
				if json.Unmarshal(raw, &mixin) == nil {
					continue
				}
				r := c.decodeRule(raw, c)
				if err := r.re.Err(); err != nil {
					t.Errorf("%s/%s: %v", name, state, err)
				}
			}
		}
	}
}
