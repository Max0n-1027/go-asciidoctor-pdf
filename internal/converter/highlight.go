package converter

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/highlight/coderay"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/highlight/rouge"
)

const defaultHighlightColor = "FFFFCC"

// lineNumbering は、行番号を付けるときに最初の行の番号を返します。
func lineNumbering(node *Block) (start int, ok bool) {
	if !node.Option("linenums") && !node.HasAttr("linenums") {
		return 0, false
	}
	return asciidoc.Int(cmp.Or(node.Attr("start"), "1")), true
}

// linesToHighlight は highlight 属性で強調する行 (1 始まり) を返します。
func linesToHighlight(source, spec string) []int {
	var lines []int
	spec = strings.ReplaceAll(spec, " ", "")
	separator := ";"
	if strings.Contains(spec, ",") {
		separator = ","
	}
	for _, entry := range strings.Split(spec, separator) {
		entry, negated := strings.CutPrefix(entry, "!")
		delimiter := "-"
		if strings.Contains(entry, "..") {
			delimiter = ".."
		}
		first, last, isRange := strings.Cut(entry, delimiter)
		from := asciidoc.Int(first)
		to := from
		if isRange {
			if to = asciidoc.Int(last); last == "" || to < 0 {
				to = strings.Count(source, "\n") + 1
			}
		}
		for n := from; n <= to; n++ {
			if negated {
				lines = slices.DeleteFunc(lines, func(line int) bool { return line == n })
			} else if !slices.Contains(lines, n) {
				lines = append(lines, n)
			}
		}
	}
	return lines
}

// ---------------------------------------------------------------------------
// Rouge

// rougeFormatter は、Rouge の字句を書式付きの断片に変換します。
type rougeFormatter struct {
	theme      rouge.Theme
	background string
	lineGap    float64
	highlight  clr
}

// rougeStyle は書式の設定です。文書で最初に使われたテーマを、最後まで使います。
func (c *Converter) rougeStyle(node *Block) *rougeFormatter {
	if c.rouge == nil {
		theme := rouge.FindTheme(node.Doc.Attr("rouge-style"))
		if theme == nil {
			theme = rouge.FindTheme("asciidoctor_pdf_default")
		}
		c.rouge = &rougeFormatter{theme: theme, background: theme.Style("Text").BG, lineGap: c.theme.Float("code_line_gap", 0),
			highlight: c.themeClr("code_highlight_background_color")}
		if !c.rouge.highlight.set {
			c.rouge.highlight = hexClr(defaultHighlightColor)
		}
	}
	return c.rouge
}

func (c *Converter) highlightWithRouge(node *Block, source string, conums conumMap) codeBlock {
	formatter := c.rougeStyle(node)
	code := codeBlock{source: source}
	if formatter.background != "" {
		code.background = hexClr(formatter.background)
	}
	if source == "" && len(conums) == 0 {
		return code
	}
	tokens, err := rougeLexer(node).Lex(source)
	if err != nil {
		code.frags = []frag{{text: source}}
	} else {
		start, numbered := lineNumbering(node)
		var highlights []int
		if spec, ok := node.Attrs["highlight"]; ok {
			highlights = linesToHighlight(source, spec)
		}
		if numbered || len(highlights) > 0 {
			code.frags = formatter.formatLines(tokens, numbered, max(start, 1), highlights)
		} else {
			code.frags = formatter.format(tokens)
		}
	}
	if conums != nil {
		code.frags = c.restoreConums(code.frags, conums, nil, nil)
	}
	return code
}

func rougeLexer(node *Block) *rouge.Lexer {
	lexer := rouge.Find(node.Attr("language"))
	if lexer == nil {
		return rouge.PlainText()
	}
	if lexer.Tag() == "php" && !node.Option("mixed") && !lexer.HasOption("start_inline") {
		lexer = lexer.With("start_inline", true)
	}
	return lexer
}

func (r *rougeFormatter) format(tokens []rouge.Token) []frag {
	frags := make([]frag, 0, len(tokens))
	lineStart := true
	for _, token := range tokens {
		text := token.Text
		if strings.Trim(text, "\n") == "" {
			lineStart = true
			frags = append(frags, frag{text: text})
			continue
		}
		if lineStart && text[0] == ' ' {
			text = nbsp + text[1:]
		}
		text = strings.ReplaceAll(text, "\n ", "\n"+nbsp)
		f := frag{text: text}
		if strings.TrimRight(text, rubySpace) != "" {
			f = r.fragment(token.Type, text)
		}
		// 改行で終わる字句は、行全体を表すものとみなす
		if lineStart = strings.HasSuffix(text, "\n"); lineStart {
			f.lineBg = true
		}
		frags = append(frags, f)
	}
	return frags
}

// formatLines は、行番号や強調する行の印を付けながら変換します。
func (r *rougeFormatter) formatLines(tokens []rouge.Token, numbered bool, number int, highlights []int) []frag {
	var frags []frag
	lineStart := false
	beginLine := func() {
		if numbered {
			f := r.fragment("Generic.Lineno", strconv.Itoa(number)+" ")
			f.linenum = true
			frags = append(frags, f)
		} else {
			lineStart = true
		}
		if slices.Contains(highlights, number) {
			frags = append(frags, highlightMark(r.highlight, r.lineGap))
		}
	}
	guard := func(text string) string {
		if lineStart && strings.HasPrefix(text, " ") {
			text = nbsp + text[1:]
		}
		lineStart = false
		return text
	}
	beginLine()
	for _, token := range tokens {
		if token.Text == "\n" {
			frags = append(frags, frag{text: "\n"})
			number++
			beginLine()
			continue
		}
		wholeLines := strings.HasSuffix(token.Text, "\n")
		for _, line := range strings.SplitAfter(token.Text, "\n") {
			if line == "" {
				continue
			}
			f := r.fragment(token.Type, guard(line))
			f.lineBg = f.lineBg || wholeLines
			frags = append(frags, f)
			if strings.HasSuffix(line, "\n") {
				number++
				beginLine()
			}
		}
	}
	if digits := len(strconv.Itoa(number)); numbered && digits > 1 {
		for i := range frags {
			if f := &frags[i]; f.linenum {
				f.text = strings.Repeat(nbsp, digits+1-utf8.RuneCountInString(f.text)) + f.text
			}
		}
	}
	return frags
}

// lineOriented は、背景を行全体に付ける字句の種類です。
var lineOriented = []string{"Generic.Inserted", "Generic.Deleted", "Generic.Heading", "Generic.Subheading"}

func (r *rougeFormatter) fragment(kind, text string) frag {
	style := r.theme.Style(kind)
	f := frag{text: text, bold: style.Bold, italic: style.Italic}
	f.underline = style.Underline
	if style.BG != "" && style.BG != r.background {
		f.bg, f.lineGap = hexClr(style.BG), r.lineGap
		if slices.Contains(lineOriented, kind) {
			f.lineBg, f.extend = true, true
		}
	}
	if style.FG != "" {
		f.color = hexClr(style.FG)
	}
	return f
}

// ---------------------------------------------------------------------------
// Pygments

// highlightWithPygments は、Pygments から移植された chroma を使って色を付けます。
func (c *Converter) highlightWithPygments(node *Block, source string, conums conumMap) codeBlock {
	style := styles.Registry[node.Doc.Attr("pygments-style")]
	if style == nil {
		style = styles.Get("pastie")
	}
	base := style.Get(chroma.Background)
	code := codeBlock{source: source, background: hexClr("FFFFFF")}
	if base.Background.IsSet() {
		code.background = chromaColor(base.Background)
	}
	if base.Colour.IsSet() {
		code.color = chromaColor(base.Colour)
	}
	if source == "" && len(conums) == 0 {
		return code
	}
	lexer := lexers.Get(node.Attr("language"))
	if lexer == nil {
		lexer = lexers.Fallback
	}
	if lexer.Config().Name == "PHP" && node.Option("mixed") {
		if mixed := lexers.Get("phtml"); mixed != nil {
			lexer = mixed
		}
	}
	tokens, err := chroma.Tokenise(chroma.Coalesce(lexer), nil, source)
	if err != nil {
		tokens = []chroma.Token{{Type: chroma.Text, Value: source}}
	}
	for _, token := range tokens {
		entry := style.Get(token.Type)
		f := frag{text: token.Value, bold: entry.Bold == chroma.Yes, italic: entry.Italic == chroma.Yes}
		f.underline = entry.Underline == chroma.Yes
		if entry.Colour.IsSet() && entry.Colour != base.Colour {
			f.color = chromaColor(entry.Colour)
		}
		if entry.Background.IsSet() && entry.Background != base.Background {
			f.bg = chromaColor(entry.Background)
		}
		code.frags = append(code.frags, f)
	}
	// 字句解析器が末尾に付けた改行を取り除く
	if n := len(code.frags); n > 0 && !strings.HasSuffix(source, "\n") {
		code.frags[n-1].text = strings.TrimSuffix(code.frags[n-1].text, "\n")
	}

	highlights := map[int]clr{}
	if spec, ok := node.Attrs["highlight"]; ok {
		color := hexClr(defaultHighlightColor)
		if style.Has(chroma.LineHighlight) {
			color = chromaColor(style.Get(chroma.LineHighlight).Background)
		}
		for _, line := range linesToHighlight(source, spec) {
			highlights[line] = color
		}
	}
	var numbers *lineNumbers
	if start, ok := lineNumbering(node); ok {
		numbers = &lineNumbers{start: start, color: c.themeClr("code_linenum_font_color")}
	}
	if numbers != nil || conums != nil || len(highlights) > 0 {
		code.frags = c.restoreConums(code.frags, conums, numbers, highlights)
	}
	code.frags = guardFragments(code.frags)
	return code
}

func chromaColor(color chroma.Colour) clr {
	return hexClr(strings.ToUpper(strings.TrimPrefix(color.String(), "#")))
}

// ---------------------------------------------------------------------------
// CodeRay

// codeRayColors は、CodeRay の字句の種類ごとの文字の色です。
var codeRayColors = map[string]string{
	"annotation": "9999FF", "attribute_name": "4F9FCF", "attribute_value": "D44950", "class": "00AA88", "class_variable": "003333",
	"color": "FF6600", "comment": "999999", "constant": "336600", "directive": "006699", "doctype": "009999", "entity": "999999",
	"float": "FF6600", "function": "CC00FF", "important": "9999FF", "inline_delimiter": "EF804F", "instance_variable": "003333",
	"integer": "FF6600", "key": "006699", "keyword": "006699", "method": "CC00FF", "namespace": "00CCFF", "predefined_type": "007788",
	"regexp": "33AAAA", "string": "CC3300", "symbol": "FFCC33", "tag": "2F6F9F", "type": "007788", "value": "336600",
}

const codeRayDefaultColor = "333333"

func (c *Converter) highlightWithCodeRay(node *Block, source string, conums conumMap) codeBlock {
	language, ok := node.Attrs["language"]
	if !ok {
		language = "text"
	}
	code := codeBlock{source: source}
	tokens, err := coderay.Tokenize(source, strings.TrimPrefix(language, "html+"))
	if err != nil {
		tokens = []coderay.Token{{Text: source}}
	}
	var open []string
	lineStart := true
	for _, token := range tokens {
		switch token.Action {
		case coderay.BeginGroup:
			open = append(open, token.Kind)
		case coderay.EndGroup:
			open = open[:max(len(open)-1, 0)]
		case coderay.Text:
			f := frag{text: token.Text}
			if lineStart && strings.HasPrefix(f.text, " ") {
				f.text = nbsp + f.text[1:]
			}
			f.text = strings.ReplaceAll(f.text, "\n ", "\n"+nbsp)
			if strings.TrimRight(f.text, rubySpace) != "" {
				group := ""
				if len(open) > 0 {
					group = open[len(open)-1]
				}
				f.color = hexClr(cmp.Or(codeRayColors[token.Kind], codeRayColors[group], codeRayDefaultColor))
			}
			lineStart = strings.HasSuffix(f.text, "\n")
			code.frags = append(code.frags, f)
		}
	}
	if conums != nil {
		code.frags = c.restoreConums(code.frags, conums, nil, nil)
	}
	return code
}
