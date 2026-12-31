package asciidoc

import (
	"strconv"
	"strings"
	"unicode"
)

// ParseAttributes は属性リスト (例: `source,ruby,role="x"`) を解析します。
// 位置属性は "1" "2" … のキーで格納され、posattrs で指定した名前にも割り当てられます。
func (d *Document) ParseAttributes(attrlist string, posattrs []string, block *Block, into map[string]string) map[string]string {
	if into == nil {
		into = map[string]string{}
	}
	if attrlist == "" {
		return into
	}
	p := &attrListParser{src: []rune(attrlist), doc: d, block: block, attrs: into}
	index := 0
	for p.parseAttribute(index, posattrs) {
		if p.eos() {
			break
		}
		p.skipDelimiter()
		index++
	}
	return into
}

type attrListParser struct {
	src   []rune
	pos   int
	doc   *Document
	block *Block
	attrs map[string]string
}

func (p *attrListParser) eos() bool { return p.pos >= len(p.src) }

func (p *attrListParser) peek() rune {
	if p.eos() {
		return 0
	}
	return p.src[p.pos]
}

func (p *attrListParser) skipBlank() int {
	start := p.pos
	for !p.eos() && (p.src[p.pos] == ' ' || p.src[p.pos] == '\t') {
		p.pos++
	}
	return p.pos - start
}

func (p *attrListParser) skipDelimiter() {
	// /[ \t]*,[ \t]*/ 相当
	save := p.pos
	p.skipBlank()
	if !p.eos() && p.src[p.pos] == ',' {
		p.pos++
		p.skipBlank()
		return
	}
	p.pos = save
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) || unicode.Is(unicode.Pc, r)
}

func (p *attrListParser) scanName() (string, bool) {
	if p.eos() || !isWordRune(p.src[p.pos]) {
		return "", false
	}
	start := p.pos
	p.pos++
	for !p.eos() && (isWordRune(p.src[p.pos]) || p.src[p.pos] == '-' || p.src[p.pos] == '.') {
		p.pos++
	}
	return string(p.src[start:p.pos]), true
}

// scanToDelimiter は /.*?(?=[ \t]*(,|$))/ 相当の読み取りを行います。
func (p *attrListParser) scanToDelimiter() string {
	start := p.pos
	end := len(p.src)
	for i := p.pos; i < len(p.src); i++ {
		if p.src[i] == ',' {
			end = i
			break
		}
	}
	// 末尾の空白は含めない
	trimmed := end
	for trimmed > start && (p.src[trimmed-1] == ' ' || p.src[trimmed-1] == '\t') {
		trimmed--
	}
	p.pos = trimmed
	return string(p.src[start:trimmed])
}

// scanToQuote は /.*?[^\\](?=quote)/m 相当の読み取りを行います。
func (p *attrListParser) scanToQuote(quote rune) (string, bool) {
	for i := p.pos + 1; i < len(p.src); i++ {
		if p.src[i] == quote && p.src[i-1] != '\\' {
			s := string(p.src[p.pos:i])
			p.pos = i
			return s, true
		}
	}
	return "", false
}

func (p *attrListParser) parseAttributeValue(quote rune) string {
	if p.peek() == quote {
		p.pos++
		return ""
	}
	if value, ok := p.scanToQuote(quote); ok {
		p.pos++
		esc := "\\" + string(quote)
		if strings.Contains(value, esc) {
			value = strings.ReplaceAll(value, esc, string(quote))
		}
		return value
	}
	return string(quote) + p.scanToDelimiter()
}

// attribute は属性リストの 1 項目です。
type attribute struct {
	name, value string
	// named は「名前=値」の形かどうか、blank は値のない位置属性かどうかです。
	named, blank bool
	// ignored は、値が None なので保存しないことを示します。
	ignored bool
	// formatted は、単一引用符で囲まれ、値の書式を処理するかどうかです。
	formatted bool
}

// parseAttribute は次の項目を読み取って保存します。続きがなければ false を返します。
func (p *attrListParser) parseAttribute(index int, posattrs []string) bool {
	p.skipBlank()
	a, ok := p.scanAttribute()
	if ok {
		p.store(a, index, posattrs)
	}
	return ok
}

// scanAttribute は次の項目を読み取ります。項目がなければ ok は false です。
func (p *attrListParser) scanAttribute() (a attribute, ok bool) {
	if quote := p.peek(); quote == '"' || quote == '\'' {
		p.pos++
		a.name = p.parseAttributeValue(quote)
		a.formatted = quote == '\'' && !strings.HasPrefix(a.name, "'")
		return a, true
	}
	name, hasName := p.scanName()
	blanks := 0
	if hasName {
		blanks = p.skipBlank()
	}
	a.name, a.blank = name, !hasName
	switch c := p.peek(); {
	case p.eos():
		// 末尾の空の項目は、カンマの後ろにあるときだけ数える
		return a, hasName || strings.HasSuffix(strings.TrimRight(string(p.src), " \t"), ",")
	case c == ',':
	case hasName && c == '=':
		p.pos++
		p.skipBlank()
		a.named = true
		p.scanValue(&a)
	default:
		p.pos++
		a.name, a.blank = name+strings.Repeat(" ", blanks)+string(c)+p.scanToDelimiter(), false
	}
	return a, true
}

// scanValue は「=」の後ろの値を読み取ります。
func (p *attrListParser) scanValue(a *attribute) {
	switch c := p.peek(); {
	case p.eos() || c == ',':
	case c == '"' || c == '\'':
		p.pos++
		a.value = p.parseAttributeValue(c)
		a.formatted = c == '\'' && !strings.HasPrefix(a.value, "'")
	default:
		a.value = p.scanToDelimiter()
		a.ignored = a.value == "None"
	}
}

// store は読み取った項目を、属性として保存します。
func (p *attrListParser) store(a attribute, index int, posattrs []string) {
	position := strconv.Itoa(index + 1)
	switch {
	case a.ignored:
	case a.blank:
		// 空の位置属性は、先に指定された値を取り消す
		delete(p.attrs, position)
	case !a.named:
		if a.formatted && p.block != nil {
			a.name = p.doc.ApplySubs(a.name, NormalSubs, p.block)
		}
		if index < len(posattrs) && posattrs[index] != "" {
			p.attrs[posattrs[index]] = a.name
		}
		p.attrs[position] = a.name
	case a.name == "options" || a.name == "opts":
		if strings.Contains(a.value, ",") {
			a.value = strings.ReplaceAll(a.value, " ", "")
		}
		for option := range strings.SplitSeq(a.value, ",") {
			if option != "" {
				p.attrs[option+"-option"] = ""
			}
		}
	default:
		if a.formatted && p.block != nil && a.name != "title" && a.name != "reftext" {
			a.value = p.doc.ApplySubs(a.value, NormalSubs, p.block)
		}
		p.attrs[a.name] = a.value
	}
}

// parseStyleAttribute は第 1 位置属性の省略記法 (style#id.role%option) を展開し、スタイルを返します。
func parseStyleAttribute(attrs map[string]string, warn func(msg string)) string {
	raw, ok := attrs["1"]
	if !ok {
		return ""
	}
	if strings.Contains(raw, " ") || !strings.ContainsAny(raw, ".#%") {
		attrs["style"] = raw
		return raw
	}
	style, rest := raw, ""
	if i := strings.IndexAny(raw, ".#%"); i >= 0 {
		style, rest = raw[:i], raw[i:]
	}
	var roles []string
	id := ""
	for rest != "" {
		kind := rest[0]
		value := rest[1:]
		if i := strings.IndexAny(value, ".#%"); i >= 0 {
			value, rest = value[:i], value[i:]
		} else {
			rest = ""
		}
		name := map[byte]string{'.': "role", '#': "id", '%': "option"}[kind]
		switch {
		case value == "":
			warn("invalid empty " + name + " detected in style attribute")
		case kind == '.':
			roles = append(roles, value)
		case kind == '%':
			attrs[value+"-option"] = ""
		default:
			if id != "" {
				warn("multiple ids detected in style attribute")
			}
			id = value
		}
	}
	if style != "" {
		attrs["style"] = style
	}
	if id != "" {
		attrs["id"] = id
	}
	if len(roles) > 0 {
		if existing := attrs["role"]; existing != "" {
			roles = append([]string{existing}, roles...)
		}
		attrs["role"] = strings.Join(roles, " ")
	}
	return style
}
