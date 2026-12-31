package asciidoc

import (
	"strings"
)

type delimitedBlock struct {
	context string
	// masq は、ブロックに指定して種類を変えられるスタイルです。
	masq map[string]bool
}

func set(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

var delimitedBlocks = map[string]delimitedBlock{
	"--":   {"open", set("comment", "example", "literal", "listing", "pass", "quote", "sidebar", "source", "verse", "admonition", "abstract", "partintro")},
	"----": {"listing", set("literal", "source")},
	"....": {"literal", set("listing", "source")},
	"====": {"example", set("admonition")},
	"****": {"sidebar", nil},
	"____": {"quote", set("verse")},
	"++++": {"pass", set("stem", "latexmath", "asciimath")},
	"|===": {"table", nil},
	",===": {"table", nil},
	":===": {"table", nil},
	"!===": {"table", nil},
	"////": {"comment", nil},
	"```":  {"fenced_code", nil},
}

// matchDelimitedBlock は行が区切りブロックの開始行かどうかを判定します。terminator は終わりの行です。
func matchDelimitedBlock(line string) (block delimitedBlock, terminator string, ok bool) {
	tip := line
	switch {
	case len(line) < 2:
		return delimitedBlock{}, "", false
	case strings.HasPrefix(line, "```"):
		if strings.HasPrefix(line, "````") {
			return delimitedBlock{}, "", false
		}
		return delimitedBlocks["```"], "```", true
	case len(line) > 4:
		tip = line[:4]
	}
	block, ok = delimitedBlocks[tip]
	if !ok || len(line) > 4 && !uniform(line[4:], tip[3]) {
		return delimitedBlock{}, "", false
	}
	return block, line, true
}

func isDelimitedBlock(line string) bool {
	_, _, ok := matchDelimitedBlock(line)
	return ok
}

// resolveDelimitedStyle は、指定されたスタイルから区切りブロックの種類を決めます。
func (p *parser) resolveDelimitedStyle(s *blockStart, delimited delimitedBlock, terminator string) {
	s.context, s.cloaked, s.terminator = delimited.context, delimited.context, terminator
	switch {
	case s.style == "":
		s.style = s.context
		s.attrs["style"] = s.style
	case s.style == s.context:
	case delimited.masq[s.style]:
		s.context = s.style
	case delimited.masq["admonition"] && admonitionStyles[s.style]:
		s.context = "admonition"
	default:
		p.doc.Debug(s.at.at("unknown style for %s block: %s", s.context, s.style))
		s.style = s.context
	}
}
