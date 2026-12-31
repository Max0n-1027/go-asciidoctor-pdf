package coderay

import (
	"bufio"
	"encoding/json"
	"os"
	"testing"
)

// testdata/tokens.jsonl は、CodeRay がコードの例を字句に分けた結果です。
// 種類の先頭の記号は、グループ (< と >) と行 ({ と }) の始まりと終わりを表します。
func TestTokenize(t *testing.T) {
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
			tokens, err := Tokenize(sample.Source, sample.Language)
			if err != nil {
				t.Fatal(err)
			}
			for i := range max(len(tokens), len(sample.Tokens)) {
				var got, want [2]string
				if i < len(tokens) {
					tok := tokens[i]
					got = [2]string{[...]string{"", "<", ">", "{", "}"}[tok.Action] + tok.Kind, tok.Text}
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

// 対応していない言語のコードは、全体が 1 つの字句になる。
func TestUnknownLanguage(t *testing.T) {
	tokens, err := Tokenize("a b\n", "no-such-language")
	if err != nil || len(tokens) != 1 || tokens[0].Text != "a b\n" {
		t.Errorf("got %v, %v", tokens, err)
	}
}
