package asciidoc

import "strings"

// quoteSub は書式を付ける記号の規則です。constrained は前後が単語の区切りのときだけ有効なことを示します。
type quoteSub struct {
	typ         string
	constrained bool
	rx          *Rx
}

const (
	quoteAttrs = `(?:\[([^\]]+)\])?`
	wordEnd    = `(?!` + cgWord + `)`
)

// unconstrained は単語の途中でも使える記号の規則を作ります。
func unconstrained(typ, mark string) quoteSub {
	return quoteSub{typ, false, rx(`\\?`+quoteAttrs+mark+`(.+?)`+mark, "m")}
}

// constrained は単語の区切りでだけ使える記号の規則を作ります。直前に来てはいけない文字を notAfter に加えます。
func constrained(typ, notAfter, open, end, following string) quoteSub {
	return quoteSub{typ, true, rx(`(^|[^`+ccWord+notAfter+`;:}])`+quoteAttrs+open+`(\S|\S.*?\S)`+end+following, "m")}
}

var (
	quoteSubs = []quoteSub{
		unconstrained("strong", `\*\*`),
		constrained("strong", "", `\*`, `\*`, wordEnd),
		constrained("double", "", "\"`", "`\"", wordEnd),
		constrained("single", "`", "'`", "`'", wordEnd),
		unconstrained("monospaced", "``"),
		constrained("monospaced", "\"'`", "`", "`", "(?!["+ccWord+"\"'`])"),
		unconstrained("emphasis", "__"),
		constrained("emphasis", "", "_", "_", wordEnd),
		unconstrained("mark", "##"),
		constrained("mark", "&", "#", "#", wordEnd),
		superscript,
		subscript,
	}
	// compatQuoteSubs は compat-mode の規則です。
	compatQuoteSubs = []quoteSub{
		unconstrained("strong", `\*\*`),
		constrained("strong", "", `\*`, `\*`, wordEnd),
		constrained("double", "", "``", "''", wordEnd),
		constrained("single", "", "`", "'", wordEnd),
		unconstrained("monospaced", `\+\+`),
		constrained("monospaced", "", `\+`, `\+`, wordEnd),
		unconstrained("emphasis", "__"),
		constrained("emphasis", "", "_", "_", wordEnd),
		constrained("emphasis", "", "'", "'", wordEnd),
		unconstrained("mark", "##"),
		constrained("mark", "&", "#", "#", wordEnd),
		superscript,
		subscript,
	}
	superscript = quoteSub{"superscript", false, rx(`\\?` + quoteAttrs + `\^(\S+?)\^`)}
	subscript   = quoteSub{"subscript", false, rx(`\\?` + quoteAttrs + `~(\S+?)~`)}
)

func (c *subCtx) subQuotes(text string) string {
	marks, rules := "*_`#^~", quoteSubs
	if c.doc.Compat {
		marks, rules = "*_`#^~+'", compatQuoteSubs
	}
	if !strings.ContainsAny(text, marks) {
		return text
	}
	for _, rule := range rules {
		text = rule.rx.Gsub(text, func(m *M) string { return c.quoted(m, rule) })
	}
	return text
}

func (c *subCtx) quoted(m *M, rule quoteSub) string {
	before, attrlist := "", 1
	if rule.constrained {
		before, attrlist = m.S(1), 2
	}
	n := &Inline{Context: "quoted", Type: rule.typ, Text: m.S(attrlist + 1)}
	hasAttrs := m.Has(attrlist)
	if rest, ok := strings.CutPrefix(m.All(), `\`); ok {
		if !rule.constrained || !hasAttrs {
			return rest
		}
		// 属性の指定だけをエスケープする
		return "[" + m.S(attrlist) + "]" + c.inline(n)
	}
	if hasAttrs {
		n.Attrs = c.parseQuotedTextAttributes(m.S(attrlist))
		n.ID = n.Attrs["id"]
		if n.Type == "mark" {
			n.Type = "unquoted"
		}
	}
	return before + c.inline(n)
}

// parseQuotedTextAttributes は書式の前の [ ] で指定した役割と ID (.role#id) を返します。
func (c *subCtx) parseQuotedTextAttributes(str string) map[string]string {
	str, _, _ = strings.Cut(c.doc.SubAttributes(str), ",")
	str = strip(str)
	attrs := map[string]string{}
	if str == "" {
		return attrs
	}
	if !strings.HasPrefix(str, ".") && !strings.HasPrefix(str, "#") {
		attrs["role"] = str
		return attrs
	}
	before, after, _ := strings.Cut(str, "#")
	id, roles, _ := strings.Cut(after, ".")
	if id != "" {
		attrs["id"] = id
	}
	if len(before) > 1 {
		if roles != "" {
			before += "." + roles
		}
		attrs["role"] = strings.TrimLeft(strings.ReplaceAll(before, ".", " "), " ")
	} else if roles != "" {
		attrs["role"] = strings.ReplaceAll(roles, ".", " ")
	}
	return attrs
}
