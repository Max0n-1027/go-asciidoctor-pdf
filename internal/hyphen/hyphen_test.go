package hyphen

import (
	"os"
	"strings"
	"testing"
)

// testdata/words.txt は、Text::Hyphen で区切った単語 (| が区切りの位置) です。
func TestHyphenate(t *testing.T) {
	data, err := os.ReadFile("testdata/words.txt")
	if err != nil {
		t.Fatal(err)
	}
	languages := map[string]*Hyphenator{}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		language, want, _ := strings.Cut(line, " ")
		h := languages[language]
		if h == nil {
			if h, err = New(language); err != nil {
				t.Fatal(err)
			}
			languages[language] = h
		}
		if got := h.Hyphenate(strings.ReplaceAll(want, "|", ""), "|"); got != want {
			t.Errorf("%s: got %s, want %s", language, got, want)
		}
	}
	if len(languages) < 20 {
		t.Errorf("only %d languages were tested", len(languages))
	}
}

func TestUnknownLanguage(t *testing.T) {
	if _, err := New("xx"); err == nil {
		t.Error("New(xx) must fail")
	}
}
