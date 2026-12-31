// Package hyphen は、TeX のハイフネーションアルゴリズムで単語を区切れる位置を探します。
//
// 辞書 (data/) は scripts/hyphen/export.rb が Ruby の Text::Hyphen から作ります。
// ライセンスは言語ごとに異なり、各ファイルの先頭に書かれています。
package hyphen

import (
	"archive/zip"
	"bufio"
	"bytes"
	_ "embed"
	"fmt"
	"strconv"
	"strings"
)

//go:embed data/patterns.zip
var archive []byte

// aliases は、他の言語の辞書を使う名前です。
var aliases = map[string]string{"de": "de1", "hu": "hu1"}

// Hyphenator は 1 つの言語の辞書です。
type Hyphenator struct {
	// left と right は、区切りの前後に残す最小の文字数です。
	left, right int
	// anywhere、start、stop、whole は、単語の途中、先頭、末尾、全体に一致するパターンです。
	// 値は、文字の前後の区切りやすさを表す数字の列です。
	anywhere, start, stop, whole map[string][]int
	longest                      int
	// exceptions は、パターンを使わずに区切る単語と、その区切りの位置です。
	exceptions map[string][]int
	cache      map[string][]int
}

// New は、language (en_us など) の辞書を読み込みます。
func New(language string) (*Hyphenator, error) {
	name := language
	if alias, ok := aliases[name]; ok {
		name = alias
	}
	r, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, err
	}
	f, err := r.Open(name + ".txt")
	if err != nil {
		return nil, fmt.Errorf("unknown language: %q", language)
	}
	defer f.Close()
	h := &Hyphenator{
		anywhere: map[string][]int{}, start: map[string][]int{}, stop: map[string][]int{}, whole: map[string][]int{},
		exceptions: map[string][]int{}, cache: map[string][]int{},
	}
	add := func(string) {}
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		line := lines.Text()
		if strings.HasPrefix(line, "#") {
			continue
		}
		key, value, _ := strings.Cut(line, " ")
		switch key {
		case "left":
			h.left, err = strconv.Atoi(value)
		case "right":
			h.right, err = strconv.Atoi(value)
		case "patterns":
			add = h.addPattern
		case "exceptions":
			add = h.addException
		default:
			for _, word := range strings.Fields(line) {
				add(word)
			}
		}
		if err != nil {
			return nil, err
		}
	}
	return h, lines.Err()
}

// addPattern は、「.ach4」のようなパターンを追加します。「.」は単語の端、数字はその位置の区切りやすさです。
func (h *Hyphenator) addPattern(pattern string) {
	pattern, atStart := strings.CutPrefix(pattern, ".")
	pattern, atStop := strings.CutSuffix(pattern, ".")
	var letters []rune
	var values []int
	digit := false
	for _, r := range pattern {
		if r >= '0' && r <= '9' {
			values = append(values, int(r-'0'))
			digit = true
			continue
		}
		if !digit {
			values = append(values, 0)
		}
		letters = append(letters, r)
		digit = false
	}
	patterns := h.anywhere
	switch {
	case atStart && atStop:
		patterns = h.whole
	case atStart:
		patterns = h.start
	case atStop:
		patterns = h.stop
	}
	patterns[string(letters)] = values
	h.longest = max(h.longest, len(letters))
}

// addException は、区切れる位置を「-」で示した単語を追加します。
func (h *Hyphenator) addException(word string) {
	points := []int{}
	letters := 0
	for _, r := range word {
		if r != '-' {
			letters++
		} else if letters > 0 {
			points = append(points, letters)
		}
	}
	h.exceptions[strings.ReplaceAll(word, "-", "")] = points
}

// Hyphenate は、単語の区切れる位置に mark を挿入します。
func (h *Hyphenator) Hyphenate(word, mark string) string {
	points := h.points(strings.ToLower(word))
	if len(points) == 0 {
		return word
	}
	var out strings.Builder
	letters := []rune(word)
	previous := 0
	for _, point := range points {
		if point >= len(letters) {
			break
		}
		out.WriteString(string(letters[previous:point]) + mark)
		previous = point
	}
	return out.String() + string(letters[previous:])
}

// points は、区切れる位置を文字数で返します。
func (h *Hyphenator) points(word string) []int {
	if points, ok := h.exceptions[word]; ok {
		return points
	}
	if points, ok := h.cache[word]; ok {
		return points
	}
	letters := []rune(word)
	size := len(letters)
	values := make([]int, size+1)
	update := func(patterns map[string][]int, part string, pos int) {
		for i, value := range patterns[part] {
			values[pos+i] = max(values[pos+i], value)
		}
	}
	for pos := 0; pos <= size-h.right; pos++ {
		for end := pos + 1; end <= min(size, pos+h.longest); end++ {
			part := string(letters[pos:end])
			update(h.anywhere, part, pos)
			if pos == 0 {
				update(h.start, part, pos)
			}
			if end == size {
				update(h.stop, part, pos)
			}
		}
	}
	update(h.whole, word, 0)
	var points []int
	for i := h.left + 1; i < size-h.right; i++ {
		if values[i]%2 == 1 {
			points = append(points, i)
		}
	}
	h.cache[word] = points
	return points
}
