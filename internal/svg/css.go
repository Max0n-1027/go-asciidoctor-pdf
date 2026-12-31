package svg

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// declaration は CSS の宣言です。
type declaration struct {
	name, value string
	important   bool
}

// styleRule は CSS の規則です。
type styleRule struct {
	selectors []string
	decls     []declaration
}

var (
	cssCommentRx  = regexp.MustCompile(`(?s)/\*.*?\*/`)
	htmlCommentRx = regexp.MustCompile(`<!--|-->`)
	importRx      = regexp.MustCompile(`(?i)@import\s+(?:url\()?\s*["']?([^"'()\s;]+)["']?\s*\)?[^;]*;?`)
	importantRx   = regexp.MustCompile(`(?i)!\s*important\s*$`)
	declRx        = regexp.MustCompile(`(?:"[^"]*"|'[^']*'|\([^)]*\)?|[^;"'(])+`)
)

func parseDeclarations(s string) []declaration {
	var out []declaration
	for _, decl := range declRx.FindAllString(s, -1) {
		name, value, ok := strings.Cut(decl, ":")
		name = strings.ToLower(strings.TrimSpace(name))
		if !ok || name == "" {
			continue
		}
		stripped := importantRx.ReplaceAllString(value, "")
		out = append(out, declaration{name, strings.TrimSpace(stripped), stripped != value})
	}
	return out
}

// parseCSS はスタイルシートを規則の一覧にします (@media などの中の規則も含める)。
func parseCSS(css string) []styleRule {
	var rules []styleRule
	for {
		open := strings.IndexByte(css, '{')
		if open < 0 {
			return rules
		}
		prelude := css[:open]
		if i := strings.LastIndexAny(prelude, ";}"); i >= 0 {
			prelude = prelude[i+1:]
		}
		prelude = strings.TrimSpace(prelude)
		depth, end := 0, len(css)
		for i := open; i < len(css); i++ {
			if css[i] == '{' {
				depth++
			} else if css[i] == '}' {
				if depth--; depth == 0 {
					end = i
					break
				}
			}
		}
		body := css[open+1 : end]
		if strings.HasPrefix(prelude, "@media") || strings.HasPrefix(prelude, "@supports") {
			rules = append(rules, parseCSS(body)...)
		} else if prelude != "" {
			rules = append(rules, styleRule{strings.Split(prelude, ","), parseDeclarations(body)})
		}
		if end >= len(css) {
			return rules
		}
		css = css[end+1:]
	}
}

// loadStyles は文書内の <style> 要素を読み込み、要素ごとの宣言を詳細度の低い順に並べて返します。
func (d *Document) loadStyles(root *node) map[*node][]declaration {
	var rules []styleRule
	var load func(css, base string, depth int)
	load = func(css, base string, depth int) {
		css = htmlCommentRx.ReplaceAllString(cssCommentRx.ReplaceAllString(css, ""), "")
		for _, m := range importRx.FindAllStringSubmatch(css, -1) {
			url := resolveURL(base, m[1])
			if depth >= 16 {
				d.issue("@import of " + url + " is nested more than 16 deep")
				continue
			}
			data, err := d.load(url)
			if err != nil {
				d.issue("Failed to load @import CSS from " + url + ": " + err.Error())
				continue
			}
			load(string(data), url, depth+1)
		}
		rules = append(rules, parseCSS(importRx.ReplaceAllString(css, ""))...)
	}
	root.walk(func(n *node) bool {
		if n.name == "style" {
			var css strings.Builder
			for _, c := range n.children {
				css.WriteString(c.text)
			}
			load(css.String(), "", 0)
		}
		return true
	})
	if len(rules) == 0 {
		return nil
	}
	type style struct {
		sel         []compound
		decls       []declaration
		specificity [3]int
	}
	var styles []style
	for _, r := range rules {
		for _, text := range r.selectors {
			text = strings.TrimSpace(text)
			if text == "@font-face" {
				d.fontFace(r.decls)
				continue
			}
			if strings.HasPrefix(text, "@") {
				continue
			}
			sel := parseSelector(text)
			if sel == nil {
				d.issue("CSS selector '" + text + "' could not be parsed")
				continue
			}
			var spec [3]int
			for _, c := range sel {
				spec[0] += len(c.ids)
				spec[1] += len(c.classes) + len(c.attrs) + len(c.pseudo)
				if c.name != "" && c.name != "*" {
					spec[2]++
				}
			}
			styles = append(styles, style{sel, r.decls, spec})
		}
	}
	slices.SortStableFunc(styles, func(a, b style) int { return slices.Compare(a.specificity[:], b.specificity[:]) })
	out := map[*node][]declaration{}
	root.walk(func(n *node) bool {
		for _, s := range styles {
			if matchSelector(n, s.sel) {
				out[n] = append(out[n], s.decls...)
			}
		}
		return true
	})
	return out
}

// compound は単体セレクターの組と、その前の組との関係です。
type compound struct {
	combinator byte // ' ', '>', '+', '~' (最初の組では 0)
	name       string
	ids        []string
	classes    []string
	pseudo     []string
	attrs      []attrTest
}

type attrTest struct{ key, op, value string }

var (
	identifierRx = regexp.MustCompile(`^[a-zA-Z_\x{a0}-\x{ffff}-][a-zA-Z0-9_\x{a0}-\x{ffff}-]*`)
	attrTestRx   = regexp.MustCompile(`^\[\s*([a-zA-Z0-9_\x{a0}-\x{ffff}-]+)\s*(?:([*~^|$]?=)\s*(?:"((?:[^"\\]|\\.)*)"|'((?:[^'\\]|\\.)*)'|([^\]]*?)))?\s*\]`)
	escapeRx     = regexp.MustCompile(`\\(.)`)
	combinatorRx = regexp.MustCompile(`^\s*([>+~])\s*|^\s+`)
)

// parseSelector はセレクターを解析します。未対応の書式なら nil を返します。
func parseSelector(s string) []compound {
	s = strings.TrimSpace(s)
	out := []compound{{}}
	empty := true
	for s != "" {
		cur := &out[len(out)-1]
		if m := combinatorRx.FindStringSubmatch(s); m != nil {
			if empty {
				return nil
			}
			next := compound{combinator: ' '}
			if m[1] != "" {
				next.combinator = m[1][0]
			}
			out = append(out, next)
			s, empty = s[len(m[0]):], true
			continue
		}
		switch s[0] {
		case '*':
			if !empty {
				return nil
			}
			cur.name, s = "*", s[1:]
		case '[':
			m := attrTestRx.FindStringSubmatch(s)
			if m == nil {
				return nil
			}
			value := m[5]
			if m[3] != "" || m[4] != "" {
				value = escapeRx.ReplaceAllString(m[3]+m[4], "$1")
			}
			cur.attrs = append(cur.attrs, attrTest{m[1], m[2], value})
			s = s[len(m[0]):]
		case '.', '#', ':':
			id := identifierRx.FindString(s[1:])
			if id == "" {
				return nil
			}
			kind := s[0]
			s = s[1+len(id):]
			switch kind {
			case '.':
				cur.classes = append(cur.classes, id)
			case '#':
				cur.ids = append(cur.ids, id)
			default:
				if strings.HasPrefix(s, "(") {
					end := strings.IndexByte(s, ')')
					if end < 0 {
						return nil
					}
					id, s = id+s[:end+1], s[end+1:]
				}
				cur.pseudo = append(cur.pseudo, id)
			}
		default:
			id := identifierRx.FindString(s)
			if id == "" || !empty {
				return nil
			}
			cur.name, s = id, s[len(id):]
		}
		empty = false
	}
	if empty {
		return nil
	}
	return out
}

func matchSelector(n *node, sel []compound) bool {
	last := sel[len(sel)-1]
	if !last.matches(n) {
		return false
	}
	rest := sel[:len(sel)-1]
	if len(rest) == 0 {
		return true
	}
	switch last.combinator {
	case '>':
		return n.parent != nil && matchSelector(n.parent, rest)
	case '+':
		prev := n.previous()
		return prev != nil && matchSelector(prev, rest)
	case '~':
		for prev := n.previous(); prev != nil; prev = prev.previous() {
			if matchSelector(prev, rest) {
				return true
			}
		}
	default:
		for p := n.parent; p != nil; p = p.parent {
			if matchSelector(p, rest) {
				return true
			}
		}
	}
	return false
}

func (n *node) siblings() []*node {
	if n.parent == nil {
		return []*node{n}
	}
	return n.parent.elements()
}

func (n *node) previous() *node {
	siblings := n.siblings()
	if i := slices.Index(siblings, n); i > 0 {
		return siblings[i-1]
	}
	return nil
}

func (c *compound) matches(n *node) bool {
	if c.name != "" && c.name != "*" && c.name != n.name {
		return false
	}
	for _, id := range c.ids {
		if n.attrOr("id", "") != id {
			return false
		}
	}
	classes := strings.Fields(n.attrOr("class", ""))
	for _, class := range c.classes {
		if !slices.Contains(classes, class) {
			return false
		}
	}
	for _, t := range c.attrs {
		if v, ok := n.attr(t.key); !ok || !t.matches(v) {
			return false
		}
	}
	for _, p := range c.pseudo {
		if !matchPseudo(n, p) {
			return false
		}
	}
	return true
}

func (t *attrTest) matches(v string) bool {
	switch t.op {
	case "":
		return true
	case "=":
		return v == t.value
	case "~=":
		return slices.Contains(strings.Fields(v), t.value)
	case "|=":
		return v == t.value || strings.HasPrefix(v, t.value+"-")
	case "^=":
		return t.value != "" && strings.HasPrefix(v, t.value)
	case "$=":
		return t.value != "" && strings.HasSuffix(v, t.value)
	case "*=":
		return t.value != "" && strings.Contains(v, t.value)
	}
	return false
}

var nthChildRx = regexp.MustCompile(`^(?:([+-]?\d*)n)?\s*(?:([+-]?)\s*(\d+))?$`)

func matchPseudo(n *node, p string) bool {
	name, arg, _ := strings.Cut(strings.TrimSuffix(p, ")"), "(")
	siblings := n.siblings()
	position := slices.Index(siblings, n) + 1
	switch name {
	case "first-child":
		return position == 1
	case "last-child":
		return position == len(siblings)
	case "link":
		_, ok := n.attr("href")
		_, xlink := n.attr("xlink:href")
		return ok || xlink
	case "lang":
		for e := n; e != nil; e = e.parent {
			if lang, ok := e.attr("xml:lang"); ok {
				lang, arg = strings.ToLower(lang), strings.ToLower(arg)
				return lang == arg || strings.HasPrefix(lang, arg+"-")
			}
		}
	case "nth-child":
		arg = strings.ToLower(strings.TrimSpace(arg))
		switch arg {
		case "odd":
			arg = "2n+1"
		case "even":
			arg = "2n"
		}
		m := nthChildRx.FindStringSubmatch(arg)
		if m == nil {
			return false
		}
		a := 0
		if strings.Contains(arg, "n") {
			switch m[1] {
			case "", "+":
				a = 1
			case "-":
				a = -1
			default:
				a, _ = strconv.Atoi(m[1])
			}
		}
		b, _ := strconv.Atoi(m[2] + m[3])
		if a == 0 {
			return position == b
		}
		return (position-b)%a == 0 && (position-b)/a >= 0
	}
	return false
}

// parseFontFamilies は font-family の値をファミリー名に分割します。
func parseFontFamilies(s string) []string {
	var out []string
	var cur *strings.Builder
	quote := rune(0)
	escaped := false
	for _, ch := range s {
		add := func() {
			if cur == nil {
				cur = &strings.Builder{}
			}
			cur.WriteRune(ch)
		}
		switch {
		case escaped:
			escaped = false
			add()
		case quote == 0 && ch == ',':
			if cur != nil {
				out = append(out, cur.String())
				cur = nil
			}
		case quote != 0 && ch == quote:
			quote = 0
		case quote == 0 && (ch == '"' || ch == '\''):
			quote = ch
		case ch == '\\':
			escaped = true
		case cur != nil || !unicode.IsSpace(ch):
			add()
		}
	}
	if cur != nil {
		out = append(out, cur.String())
	}
	for i := range out {
		out[i] = strings.TrimRightFunc(out[i], unicode.IsSpace)
	}
	return out
}

// splitFontShorthand は font プロパティの値を、空白区切り (カンマの後は続ける) で分割します。
func splitFontShorthand(s string) []string {
	var out []string
	var cur strings.Builder
	quote := rune(0)
	escaped, listing := false, false
	for _, ch := range s {
		switch {
		case escaped:
			escaped = false
			cur.WriteRune(ch)
			continue
		case ch == ',' && quote == 0 && cur.Len() > 0:
			cur.WriteRune(ch)
			listing = true
		case ch == '\\':
			escaped = true
		case quote == 0 && unicode.IsSpace(ch):
			if cur.Len() > 0 && !listing {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			listing = false
			cur.WriteRune(ch)
		}
		if ch == quote {
			quote = 0
		} else if quote == 0 && (ch == '"' || ch == '\'') {
			quote = ch
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}
