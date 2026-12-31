package rouge

import (
	_ "embed"
	"encoding/json"
	"strings"
	"sync"
)

//go:embed data/themes.json
var themesJSON []byte

var themes = sync.OnceValue(func() (themes map[string]Theme) {
	if err := json.Unmarshal(themesJSON, &themes); err != nil {
		panic(err)
	}
	return themes
})

// Style は字句の書式です。色は 6 桁の 16 進数で、指定がなければ空です。
type Style struct {
	FG, BG                  string
	Bold, Italic, Underline bool
}

// Theme は、字句の種類ごとの書式です。
type Theme map[string]Style

// FindTheme はテーマを返します。見つからなければ nil を返します。
func FindTheme(name string) Theme { return themes()[name] }

// Style は字句の種類に対応する書式を返します。種類に書式がなければ、上位の種類の書式を使います。
func (t Theme) Style(kind string) Style {
	for {
		if style, ok := t[kind]; ok {
			return style.normalize()
		}
		dot := strings.LastIndexByte(kind, '.')
		if dot < 0 {
			return t["Text"].normalize()
		}
		kind = kind[:dot]
	}
}

func (s Style) normalize() Style {
	s.FG, s.BG = expandColor(s.FG), expandColor(s.BG)
	return s
}

// expandColor は 3 桁の色を 6 桁にします。
func expandColor(color string) string {
	if len(color) != 3 {
		return color
	}
	var out strings.Builder
	for _, c := range color {
		out.WriteString(strings.Repeat(string(c), 2))
	}
	return out.String()
}
