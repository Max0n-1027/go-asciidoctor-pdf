package asciidoc

import (
	"slices"
	"strings"
)

// 属性参照を展開したあとで行を取り除くための目印です。
const (
	emptyMark = "\u007f" // この目印だけが残った行を取り除く
	dropMark  = "\u0018" // この目印を含む行を取り除く
)

// SubAttributes は {name} 形式の属性参照を展開します。
func (d *Document) SubAttributes(text string) string {
	return d.subAttributesOpts(text, attrSubOpts{})
}

// attrSubOpts は属性参照の展開方法です。missing は未定義の属性の扱い (省略時は attribute-missing 属性の値)、
// quiet は行を取り除くときにログを出さないことを示します。
type attrSubOpts struct {
	missing string
	quiet   bool
}

func (d *Document) subAttributesOpts(text string, o attrSubOpts) string {
	if !strings.Contains(text, "{") {
		return text
	}
	text = attributeReferenceRx.Gsub(text, func(m *M) string {
		switch {
		case m.S(1) == `\` || m.S(4) == `\`:
			return "{" + m.S(2) + "}"
		case m.Has(3):
			return d.attributeDirective(m.S(2))
		}
		return d.resolveReference(m, o)
	})
	return dropMarkedLines(text)
}

// attributeDirective は {set:…} と {counter:…} と {counter2:…} を処理します。
func (d *Document) attributeDirective(spec string) string {
	args := strings.SplitN(spec, ":", 3)
	directive, name, rest := args[0], args[1], args[2:]
	switch directive {
	case "set":
		value := ""
		if len(rest) > 0 {
			value = rest[0]
		}
		if !d.storeAttribute(name, value, nil) && d.AttrOr("attribute-undefined", "drop-line") == "drop-line" {
			return dropMark
		}
		return emptyMark
	case "counter2":
		d.Counter(name, rest...)
		return emptyMark
	}
	return d.Counter(name, rest...)
}

func (d *Document) resolveReference(m *M, o attrSubOpts) string {
	key := Downcase(m.S(2))
	if v, ok := d.Attributes[key]; ok {
		return v
	}
	if v, ok := intrinsicAttributes[key]; ok {
		return v
	}
	missing := o.missing
	if missing == "" {
		missing = d.AttrOr("attribute-missing", "skip")
	}
	switch missing {
	case "drop":
		return emptyMark
	case "drop-line":
		if !o.quiet {
			d.Info("dropping line containing reference to missing attribute: " + key)
		}
		return dropMark
	case "warn":
		d.Warn("skipping reference to missing attribute: " + key)
	}
	return m.All()
}

// dropMarkedLines は目印の付いた行と、残った目印を取り除きます。
func dropMarkedLines(text string) string {
	if !strings.ContainsAny(text, emptyMark+dropMark) {
		return text
	}
	lines := slices.DeleteFunc(strings.Split(text, "\n"), func(line string) bool {
		return strings.Contains(line, dropMark) || line != "" && strings.Trim(line, emptyMark) == ""
	})
	return strings.ReplaceAll(strings.Join(lines, "\n"), emptyMark, "")
}
