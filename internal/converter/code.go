package converter

import (
	"slices"
	"strconv"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
)

// このファイルはソースコードなどの整形済みテキスト (listing と literal) の変換です。

var (
	calloutExtractRx  = asciidoc.NewRx(`(?:(?://|#|--|;;) ?)?(\\)?<!?(|--)(\d+|\.)\2> ?(?=(?:\\?<!?\2(?:\d+|\.)\2> ?)*$)`)
	calloutConflictRx = asciidoc.NewRx(`([<>&])(; *<!?(|--)(?:\d+|\.)\3>)`)
)

// codeBlock は、配置できる形にしたソースコードです。
type codeBlock struct {
	source string
	frags  []frag
	// background と color は、色付けのテーマが決める背景と文字の色です (なければ未設定)。
	background, color clr
}

func (c *Converter) convertCode(node *Block) {
	t := c.theme
	var code codeBlock
	size := 0.0
	c.themeFont("code", -1, func() {
		code = c.prepareCode(node)
		if node.Option("autofit") || node.Doc.HasAttr("autofit-option") {
			size = c.autofitFontSize(code.frags, "code")
		}
	})
	unbreakable, toggled := node.Option("unbreakable"), false
	if !unbreakable {
		if minLines, ok := t.Num("code_breakable_min_lines"); ok && float64(strings.Count(code.source, "\n")+1) < minLines {
			node.Options["unbreakable"] = true
			toggled = true
		}
	}
	captionBottom := t.Str("code_caption_end") == "bottom"
	c.arrangeBlock(node, func(ext *extent) {
		c.addDestForBlock(node)
		capNode := node
		if captionBottom {
			capNode = nil
		}
		c.tareFirstPage(func() { c.inkBox("code", ext, boxOpts{caption: capNode, background: code.background}) })
		if ext == nil && !unbreakable && c.cursor() < t.Float("code_orphans_min_height", 0) {
			// 残りが少ないときは次のページから始める
			c.deleteCurrentPage()
			panic(errNewPage)
		}
		c.padBox(c.themePadding("code_padding"), node, func() {
			c.themeFont("code", -1, func() {
				o := prose{align: "left", bottomGutter: c.bottomGutter(node), size: size, color: code.color}
				if v := t.Get("code_font_color"); v != nil && !o.color.set {
					o.color = toClr(v)
				}
				c.typesetFragments(code.frags, c.calcLineMetrics(c.baseLineHeight), o)
			})
		})
	})
	if toggled {
		delete(node.Options, "unbreakable")
	}
	if captionBottom {
		// タイトルがなくても、キャプションの余白は付く
		c.inkCaption(node.CaptionedTitle(), captionOpts{category: "code", bottom: true})
	}
	c.marginAfter("block", node)
}

// prepareCode はソースコードに置換と色付けを適用します。
func (c *Converter) prepareCode(node *Block) codeBlock {
	highlighter := ""
	if node.Style == "source" {
		highlighter = node.Doc.SyntaxHighlighter()
	}
	callouts := slices.Contains(node.Subs, "callouts")
	if highlighter == "" {
		if callouts && calloutConflictRx.Test(node.Source()) {
			// 文字参照の終わりと番号の間のセミコロンを、行コメントの記号と区別する
			for i, line := range node.Lines {
				node.Lines[i] = calloutConflictRx.Gsub(line, func(m *asciidoc.M) string { return m.S(1) + zwsp + m.S(2) })
			}
		}
		return c.formatCode(node.Content())
	}
	if c.scratch > 0 || !slices.Contains(node.Subs, "highlight") {
		// 下書きでは色を付けない
		return c.formatCode(node.Content())
	}
	source := ""
	var conums conumMap
	if extra := slices.ContainsFunc(node.Subs, func(sub string) bool { return sub != "highlight" && sub != "callouts" }); extra {
		// 他の置換も行うときは、置換の結果からタグを取り除いたものに色を付ける
		lines, subs := node.Lines, node.Subs
		if callouts {
			node.Subs = nil
			source, conums = extractConums(node.Content())
			node.Lines = strings.Split(source, "\n")
			node.Subs = slices.DeleteFunc(slices.Clone(subs), func(sub string) bool { return sub == "callouts" })
		}
		source = expandTabs(unescapeXML(stripMarkup(node.Content())))
		node.Lines, node.Subs = lines, subs
		if source == "" {
			conums = nil
		}
	} else {
		subs := node.Subs
		node.Subs = nil
		source = expandTabs(node.Content())
		node.Subs = subs
		if callouts {
			source, conums = extractConums(source)
		}
	}
	switch highlighter {
	case "pygments":
		return c.highlightWithPygments(node, source, conums)
	case "coderay":
		return c.highlightWithCodeRay(node, source, conums)
	}
	return c.highlightWithRouge(node, source, conums)
}

// formatCode は、置換を適用した内容を書式付きテキストとして読み取ります。
func (c *Converter) formatCode(content string) codeBlock {
	source := guardIndentation(content)
	if !strings.ContainsAny(source, "<&") {
		return codeBlock{source: source, frags: []frag{{text: source}}}
	}
	return codeBlock{source: source, frags: c.parseText(source, false, nil)}
}

// autofitFontSize は、最も長い行が収まるフォントサイズを返します。今のサイズで収まるなら 0 を返します。
func (c *Converter) autofitFontSize(frags []frag, category string) float64 {
	padding := c.themePadding(category + "_padding")
	actual := c.widthOfFragments(frags)
	available := c.width - padding[1] - padding[3]
	if actual <= available {
		return 0
	}
	size := float64(int(available*c.fontSize/actual*10000)) / 10000
	smallest := c.theme.Get(category + "_font_size_min")
	if smallest == nil {
		smallest = c.theme.Get("base_font_size_min")
	}
	switch v := smallest.(type) {
	case float64:
		size = max(size, v)
	case string:
		size = max(size, c.resolveSize(v, c.fontSize))
	}
	return size
}

// ---------------------------------------------------------------------------
// 字下げ

// guardIndentation はタブを空白に直し、行頭の空白が取り除かれないように最初の 1 つを NBSP に置き換えます。
func guardIndentation(s string) string {
	s = expandTabs(s)
	if strings.HasPrefix(s, " ") {
		s = nbsp + s[1:]
	}
	return strings.ReplaceAll(s, "\n ", "\n"+nbsp)
}

// guardFragments は、断片の列に guardIndentation と同じ処理をします。
func guardFragments(frags []frag) []frag {
	lineStart := true
	for i := range frags {
		text := frags[i].text
		if text == "" {
			continue
		}
		if lineStart && text[0] == ' ' {
			text = nbsp + text[1:]
		}
		frags[i].text = strings.ReplaceAll(text, "\n ", "\n"+nbsp)
		lineStart = strings.HasSuffix(text, "\n")
	}
	return frags
}

const tabSize = 4

// expandTabs は、タブを次のタブ位置までの空白に置き換えます。
func expandTabs(s string) string {
	if !strings.Contains(s, "\t") {
		return s
	}
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if !strings.Contains(line, "\t") {
			continue
		}
		var out strings.Builder
		column := 0
		for _, r := range line {
			if r != '\t' {
				out.WriteRune(r)
				column++
				continue
			}
			spaces := tabSize - column%tabSize
			out.WriteString(strings.Repeat(" ", spaces))
			column += spaces
		}
		lines[i] = out.String()
	}
	return strings.Join(lines, "\n")
}

// ---------------------------------------------------------------------------
// ソースコードに付けた番号

// conumMap は、行 (0 始まり) と、その行に付けた番号の対応です。
type conumMap map[int]*lineConums

type lineConums struct {
	// space は番号の前の空白です。
	space   string
	numbers []int
}

// extractConums は各行の番号を取り除き、行との対応を返します。番号がなければ対応は nil です。
func extractConums(source string) (string, conumMap) {
	conums := conumMap{}
	auto := 0
	lines := strings.Split(strings.TrimRight(source, "\n"), "\n")
	for i, line := range lines {
		if !strings.Contains(line, "<") {
			continue
		}
		line = calloutExtractRx.Gsub(line, func(m *asciidoc.M) string {
			if m.Has(1) {
				// エスケープされた番号はそのまま残す
				return strings.Replace(m.All(), `\`, "", 1)
			}
			if conums[i] == nil {
				conums[i] = &lineConums{}
			}
			number := asciidoc.Int(m.S(3))
			if m.S(3) == "." {
				auto++
				number = auto
			}
			conums[i].numbers = append(conums[i].numbers, number)
			return ""
		})
		if mark := conums[i]; mark != nil && strings.HasSuffix(line, " ") {
			trimmed := strings.TrimRight(line, rubySpace)
			mark.space = line[len(trimmed):]
			line = trimmed
		}
		lines[i] = line
	}
	if len(conums) == 0 {
		conums = nil
	}
	return strings.Join(lines, "\n"), conums
}

// lineNumbers は行番号の付け方です。
type lineNumbers struct {
	start int
	color clr
}

// restoreConums は、色付けした断片の各行に番号を戻します。
// numbers があれば行番号を付け、highlights に含まれる行には背景色を付けます。
func (c *Converter) restoreConums(frags []frag, conums conumMap, numbers *lineNumbers, highlights map[int]clr) []frag {
	lines := splitLines(frags)
	family := c.theme.Str("conum_font_family")
	if family == c.fontFamily {
		family = ""
	}
	var out []frag
	for i, line := range lines {
		number := i + 1
		if numbers != nil {
			number = i + numbers.start
			label := strconv.Itoa(number)
			width := len(strconv.Itoa(len(lines)))
			out = append(out, frag{text: strings.Repeat(" ", max(width-len(label), 0)) + label + " ", linenum: true, color: numbers.color})
		}
		if color, ok := highlights[number]; ok {
			out = append(out, highlightMark(color, 0))
		}
		out = append(out, line...)
		if mark := conums[i]; mark != nil {
			if mark.space != "" {
				out = append(out, frag{text: mark.space})
			}
			glyphs := make([]string, len(mark.numbers))
			for i, n := range mark.numbers {
				glyphs[i] = c.conumGlyph(n)
			}
			out = append(out, frag{text: strings.Join(glyphs, " "), color: c.themeClr("conum_font_color"), family: family})
		}
		if i < len(lines)-1 {
			out = append(out, frag{text: "\n"})
		}
	}
	return out
}

// splitLines は断片の列を行ごとに分けます。断片がなければ行もありません。
func splitLines(frags []frag) [][]frag {
	if len(frags) == 0 {
		return nil
	}
	lines := [][]frag{nil}
	for _, f := range frags {
		for i, text := range strings.Split(f.text, "\n") {
			if i > 0 {
				lines = append(lines, nil)
			}
			if text != "" {
				part := f
				part.text = text
				lines[len(lines)-1] = append(lines[len(lines)-1], part)
			}
		}
	}
	return lines
}

// highlightMark は、行全体に背景色を付けるための幅のない断片です。
func highlightMark(color clr, gap float64) frag {
	return frag{text: dummyText, box: box{bg: color}, highlight: true, lineBg: true, extend: true, lineGap: gap, width: "0"}
}
