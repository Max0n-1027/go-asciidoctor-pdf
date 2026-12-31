package asciidoc

import (
	"strconv"
	"strings"
)

func (p *parser) processAttributeEntries(reader *Reader, m *meta) {
	reader.skipCommentLines()
	for p.processAttributeEntry(reader, m, nil) {
		reader.shift()
		reader.skipCommentLines()
	}
}

func (p *parser) processAttributeEntry(reader *Reader, blockMeta *meta, match *M) bool {
	if match == nil {
		line, ok := reader.peek()
		if !ok || !strings.HasPrefix(line, ":") {
			return false
		}
		if match = attributeEntryRx.Match(line); match == nil {
			return false
		}
	}
	value := match.S(2)
	if strings.HasSuffix(value, " \\") || strings.HasSuffix(value, " +") {
		con := value[len(value)-2:]
		value = strings.TrimRight(value[:len(value)-2], " \t")
		for reader.advance() {
			next, ok := reader.peek()
			if !ok || next == "" {
				break
			}
			next = strings.TrimLeft(next, " \t")
			keepOpen := strings.HasSuffix(next, con)
			if keepOpen {
				next = strings.TrimRight(next[:len(next)-2], " \t")
			}
			sep := " "
			if strings.HasSuffix(value, " +") {
				sep = "\n"
			}
			value += sep + next
			if !keepOpen {
				break
			}
		}
	}
	p.doc.storeAttribute(match.S(1), value, blockMeta)
	return true
}

func sanitizeAttributeName(name string) string {
	return Downcase(invalidAttributeNameRx.Gsub(name, func(*M) string { return "" }))
}

// storeAttribute は属性の定義 (name、name!、!name) を文書に反映し、blockMeta があれば記録します。
// 属性を解除する定義なら set は false です。
func (d *Document) storeAttribute(name, value string, blockMeta *meta) (set bool) {
	set = true
	if strings.HasSuffix(name, "!") {
		name, set = name[:len(name)-1], false
	} else if strings.HasPrefix(name, "!") {
		name, set = name[1:], false
	}
	switch name = sanitizeAttributeName(name); name {
	case "numbered":
		name = "sectnums"
	case "hardbreaks":
		name = "hardbreaks-option"
	case "showtitle":
		if set {
			d.storeAttribute("notitle!", "", blockMeta)
		} else {
			d.storeAttribute("notitle", "", blockMeta)
		}
	}
	stored := false
	if set {
		if name == "leveloffset" && (strings.HasPrefix(value, "+") || strings.HasPrefix(value, "-")) {
			offset := Int(value[1:])
			if value[0] == '-' {
				offset = -offset
			}
			value = strconv.Itoa(Int(d.Attributes["leveloffset"]) + offset)
		}
		stored = d.SetAttr(name, value)
	} else {
		stored = d.UnsetAttr(name)
	}
	if stored && blockMeta != nil {
		blockMeta.entries = append(blockMeta.entries, AttrEntry{Name: name, Value: d.Attributes[name], Negate: !set})
	}
	return set
}
