package asciidoc

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// 置換グループ
var (
	NormalSubs   = []string{"specialcharacters", "quotes", "attributes", "replacements", "macros", "post_replacements"}
	HeaderSubs   = []string{"specialcharacters", "attributes"}
	TitleSubs    = NormalSubs
	ReftextSubs  = []string{"specialcharacters", "quotes", "replacements"}
	VerbatimSubs = []string{"specialcharacters", "callouts"}
	BasicSubs    = []string{"specialcharacters"}
	NoSubs       = []string{}
)

// subGroups は置換の組、subHints はインラインの指定で使える 1 文字の略記です。
var (
	subGroups = map[string][]string{"none": NoSubs, "normal": NormalSubs, "verbatim": VerbatimSubs, "specialchars": BasicSubs}
	subHints  = map[string][]string{
		"a": {"attributes"}, "m": {"macros"}, "n": NormalSubs, "p": {"post_replacements"}, "q": {"quotes"},
		"r": {"replacements"}, "c": {"specialcharacters"}, "v": BasicSubs, "verbatim": BasicSubs,
	}
)

type subCtx struct {
	doc    *Document
	node   *Block
	passes []passthru
}

// SyntaxHighlighter は、ソースコードの色付けに使うライブラリーの名前を返します (色付けしないなら空)。
func (d *Document) SyntaxHighlighter() string {
	for d.ParentDoc != nil {
		d = d.ParentDoc
	}
	switch d.highlighter {
	case "rouge", "coderay", "pygments":
		return d.highlighter
	}
	return ""
}

// ApplySubs はテキストに置換を適用します。
func (d *Document) ApplySubs(text string, subs []string, node *Block) string {
	if text == "" || len(subs) == 0 {
		return text
	}
	c := &subCtx{doc: d, node: node}
	return c.apply(text, subs)
}

func (c *subCtx) apply(text string, subs []string) string {
	if text == "" || len(subs) == 0 {
		return text
	}
	hasMacros := slices.Contains(subs, "macros")
	if hasMacros {
		text = c.extractPassthroughs(text)
	}
	for _, typ := range subs {
		switch typ {
		case "specialcharacters":
			text = subSpecialChars(text)
		case "quotes":
			text = c.subQuotes(text)
		case "attributes":
			if strings.Contains(text, "{") {
				text = c.doc.SubAttributes(text)
			}
		case "replacements":
			text = subReplacements(text)
		case "macros":
			text = c.subMacros(text)
		case "highlight":
			// 色付けは変換側で行う。ここでは色付けしない場合の処理だけを行う
			text = subSpecialChars(text)
		case "callouts":
			text = c.subCallouts(text)
		case "post_replacements":
			text = c.subPostReplacements(text)
		}
	}
	if hasMacros {
		text = c.restorePassthroughs(text)
	}
	return text
}

var specialCharsReplacer = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func subSpecialChars(text string) string { return specialCharsReplacer.Replace(text) }

func (c *subCtx) inline(n *Inline) string {
	n.Parent = c.node
	n.Doc = c.doc
	if n.Attrs == nil {
		n.Attrs = map[string]string{}
	}
	if c.doc.Inline == nil {
		return n.Text
	}
	return c.doc.Inline.ConvertInline(n)
}

// ---------------------------------------------------------------------------
// 文字置換 (replacements)

// replacement は記号の置換です。repl の前には 1 番目、後ろには 2 番目のグループの文字列を残します。
type replacement struct {
	rx   *Rx
	repl string
}

var replacements = []replacement{
	{rx(`\\?\(C\)`), "&#169;"},
	{rx(`\\?\(R\)`), "&#174;"},
	{rx(`\\?\(TM\)`), "&#8482;"},
	{rx(`(?: |\n|^|\\)--(?: |\n|$)`), "&#8201;&#8212;&#8201;"},
	{rx(`(` + cgWord + `)\\?--(?=` + cgWord + `)`), "&#8212;&#8203;"},
	{rx(`\\?\.\.\.`), "&#8230;&#8203;"},
	{rx("\\\\?`'"), "&#8217;"},
	{rx(`(` + cgAlnum + `)\\?'(?=` + cgAlpha + `)`), "&#8217;"},
	{rx(`\\?-&gt;`), "&#8594;"},
	{rx(`\\?=&gt;`), "&#8658;"},
	{rx(`\\?&lt;-`), "&#8592;"},
	{rx(`\\?&lt;=`), "&#8656;"},
	{rx(`\\?(&)amp;((?:[a-zA-Z][a-zA-Z]+\d{0,2}|#\d\d\d{0,4}|#x[\da-fA-F][\da-fA-F][\da-fA-F]{0,3});)`), ""},
}

var replaceableTextRx = rx(`[&']|--|\.\.\.|\([CRT]M?\)`)

func subReplacements(text string) string {
	if !replaceableTextRx.Test(text) {
		return text
	}
	for _, r := range replacements {
		text = r.rx.Gsub(text, func(m *M) string {
			if strings.Contains(m.All(), `\`) {
				return strings.Replace(m.All(), `\`, "", 1)
			}
			return m.S(1) + r.repl + m.S(2)
		})
	}
	return text
}

// ---------------------------------------------------------------------------
// 後置換 (post_replacements)

func (c *subCtx) subPostReplacements(text string) string {
	if c.doc.HasAttr("hardbreaks-option") || c.node != nil && c.node.HasAttr("hardbreaks-option") {
		lines := strings.Split(text, "\n")
		for i, line := range lines[:len(lines)-1] {
			lines[i] = c.inline(&Inline{Context: "break", Type: "line", Text: strings.TrimSuffix(line, " +")})
		}
		return strings.Join(lines, "\n")
	}
	if strings.Contains(text, " +") {
		return hardLineBreakRx.Gsub(text, func(m *M) string {
			return c.inline(&Inline{Context: "break", Type: "line", Text: m.S(1)})
		})
	}
	return text
}

// ---------------------------------------------------------------------------
// コールアウト (callouts)

// lineCommentCalloutRx は、行コメントの記号を指定したソースコードの番号の書式です。
func lineCommentCalloutRx(comment string) *Rx {
	guard := ""
	if comment != "" {
		guard = regexp.QuoteMeta(comment) + " ?"
	}
	return rx(`(` + guard + `)?(\\)?&lt;()(\d+|\.)&gt;(?=(?: ?\\?&lt;(?:\d+|\.)&gt;)*$)`)
}

func (c *subCtx) subCallouts(text string) string {
	autonum := 0
	sourceRx := calloutSourceRx
	if c.node != nil {
		if comment, ok := c.node.Attrs["line-comment"]; ok {
			sourceRx = lineCommentCalloutRx(comment)
		}
	}
	return sourceRx.Gsub(text, func(m *M) string {
		if m.Has(2) {
			return strings.Replace(m.All(), "\\", "", 1)
		}
		num := m.S(4)
		if num == "." {
			autonum++
			num = strconv.Itoa(autonum)
		}
		attrs := map[string]string{}
		if m.Has(1) {
			attrs["guard"] = m.S(1)
		}
		return c.inline(&Inline{Context: "callout", Text: num, ID: c.doc.callouts.readNextID(), Attrs: attrs})
	})
}

// ---------------------------------------------------------------------------
// 置換の指定

// normalizeText はマクロの角括弧の中の文字列を整えます。normalizeWhitespace は前後の空白を取り除いて改行を空白にすること、
// unescape は \] を ] に戻すことを示します。
func normalizeText(text string, normalizeWhitespace, unescape bool) string {
	if text == "" {
		return text
	}
	if normalizeWhitespace {
		text = strings.ReplaceAll(strip(text), "\n", " ")
	}
	if unescape {
		text = unescapeBrackets(text)
	}
	return text
}

func (d *Document) resolvePassSubs(spec string) []string {
	return d.resolveSubs(spec, true, nil, "passthrough macro")
}

// resolveSubs は置換の指定 (例: "attributes+" "-callouts" "quotes,macros") を置換の一覧に解決します。
// inline はマクロの指定であること、subject は警告に使う対象の名前です。
func (d *Document) resolveSubs(spec string, inline bool, defaults []string, subject string) []string {
	if spec == "" {
		return nil
	}
	if spec = strings.TrimRight(strings.ReplaceAll(spec, " ", ""), ","); spec == "" {
		return nil
	}
	modifiers := subModifierSniffRx.Test(spec)
	var candidates []string
	started := false
	for _, key := range strings.Split(spec, ",") {
		op := ""
		if modifiers {
			switch {
			case strings.HasPrefix(key, "+"):
				op, key = "append", key[1:]
			case strings.HasPrefix(key, "-"):
				op, key = "remove", key[1:]
			case strings.HasSuffix(key, "+"):
				op, key = "prepend", key[:len(key)-1]
			}
		}
		resolved, ok := subHints[key]
		if !ok || !inline {
			if resolved, ok = subGroups[key]; !ok {
				resolved = []string{key}
			}
		}
		if op != "" && !started {
			candidates = slices.Clone(defaults)
		}
		started = true
		switch op {
		case "prepend":
			candidates = slices.Concat(resolved, candidates)
		case "remove":
			candidates = slices.DeleteFunc(candidates, func(c string) bool { return slices.Contains(resolved, c) })
		default:
			candidates = append(candidates, resolved...)
		}
	}
	subs, invalid := []string{}, []string{}
	for _, c := range candidates {
		if _, group := subGroups[c]; group || slices.Contains(NormalSubs, c) || c == "callouts" && !inline {
			if !slices.Contains(subs, c) {
				subs = append(subs, c)
			}
		} else {
			invalid = append(invalid, c)
		}
	}
	if len(invalid) > 0 {
		plural := ""
		if len(invalid) > 1 {
			plural = "s"
		}
		d.Warn("invalid substitution type" + plural + " for " + subject + ": " + strings.Join(invalid, ", "))
	}
	return subs
}
