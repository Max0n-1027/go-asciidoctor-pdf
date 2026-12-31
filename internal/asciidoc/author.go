package asciidoc

import (
	"slices"
	"strconv"
	"strings"
)

// authorKeys は、著者 1 人についての属性の名前です。
var authorKeys = []string{"author", "authorinitials", "firstname", "middlename", "lastname", "email"}

// implicitAuthorKeys は、著者行から決まる属性の名前を、本家が設定する順に返します。
func implicitAuthorKeys(count int) []string {
	names := []string{"firstname", "authorinitials", "middlename", "lastname", "author", "email"}
	keys := append(slices.Clone(names), "authors")
	for i := 2; i <= count; i++ {
		for _, name := range names {
			keys = append(keys, name+"_"+strconv.Itoa(i))
		}
		if i == 2 {
			for _, name := range authorKeys {
				keys = append(keys, name+"_1")
			}
		}
	}
	return keys
}

// processAuthors は著者の並びを属性にします。multiple なら「;」で区切られた複数の著者を認めます。
// namesOnly は、メールアドレスを含まない名前だけの書式かどうかです。
func processAuthors(line string, namesOnly, multiple bool) map[string]string {
	var entries []string
	if multiple && strings.Contains(line, ";") {
		for m := authorDelimiterRx.Match(line); m != nil; m = authorDelimiterRx.Match(line) {
			entries = append(entries, m.Pre())
			line = m.Post()
		}
	}
	return authorAttributes(append(entries, line), namesOnly)
}

// explicitAuthors は、author_1 などの属性に著者の行と違う値があれば、それを反映した著者の属性を返します。
func explicitAuthors(attrs, implicit map[string]string) map[string]string {
	var entries []string
	explicit := false
	for i := 1; ; i++ {
		suffix := "_" + strconv.Itoa(i)
		author, ok := attrs["author"+suffix]
		if !ok {
			break
		}
		if author == implicit["author"+suffix] {
			var parts []string
			for _, name := range []string{"firstname", "middlename", "lastname"} {
				if part, ok := implicit[name+suffix]; ok {
					parts = append(parts, strings.ReplaceAll(part, " ", "_"))
				}
			}
			author = strings.Join(parts, " ")
		} else {
			explicit = true
		}
		entries = append(entries, author)
	}
	if !explicit {
		return nil
	}
	return authorAttributes(entries, true)
}

// authorAttributes は、著者ごとの文字列を文書の属性にします。
// 2 人目からは名前に番号が付き、2 人以上いれば 1 人目にも番号付きの属性ができます。
func authorAttributes(entries []string, namesOnly bool) map[string]string {
	attrs := map[string]string{}
	entries = slices.DeleteFunc(entries, func(entry string) bool { return entry == "" })
	var names []string
	for i, entry := range entries {
		author := parseAuthor(entry, namesOnly)
		names = append(names, author["author"])
		for name, value := range author {
			if i == 0 {
				attrs[name] = value
			}
			if len(entries) > 1 {
				attrs[name+"_"+strconv.Itoa(i+1)] = value
			}
		}
	}
	if len(names) > 0 {
		attrs["authors"] = strings.Join(names, ", ")
	}
	attrs["authorcount"] = strconv.Itoa(len(entries))
	return attrs
}

// parseAuthor は著者 1 人を、名前の各部分とイニシャル、メールアドレスに分けます。
func parseAuthor(entry string, namesOnly bool) map[string]string {
	author := map[string]string{}
	parts := authorParts(entry, namesOnly, author)
	if parts == nil {
		name := strip(squeezeSpaces(entry))
		author["author"], author["firstname"], author["authorinitials"] = name, name, firstChar(name)
		return author
	}
	for i, part := range parts[:3] {
		parts[i] = strings.ReplaceAll(part, "_", " ")
	}
	first, middle, last := parts[0], parts[1], parts[2]
	if last == "" {
		middle, last = "", middle
	}
	name, initials := first, firstChar(first)
	author["firstname"] = first
	if middle != "" {
		author["middlename"] = middle
		name, initials = name+" "+middle, initials+firstChar(middle)
	}
	if last != "" {
		author["lastname"] = last
		name, initials = name+" "+last, initials+firstChar(last)
	}
	setDefault(author, "author", name)
	author["authorinitials"] = initials
	if !namesOnly && parts[3] != "" {
		author["email"] = parts[3]
	}
	return author
}

// authorParts は、名、ミドルネーム、姓、メールアドレスを返します。書式に合わなければ nil を返します。
func authorParts(entry string, namesOnly bool, author map[string]string) []string {
	if !namesOnly {
		if m := authorInfoLineRx.Match(entry); m != nil {
			return []string{m.S(1), m.S(2), m.S(3), m.S(4)}
		}
		return nil
	}
	if strings.Contains(entry, "<") {
		// 書式付きの名前は、そのまま表示に使う
		author["author"] = strings.ReplaceAll(entry, "_", " ")
		entry = xmlSanitizeRx.Gsub(entry, func(*M) string { return "" })
	}
	parts := fields(entry)
	switch {
	case len(parts) == 0:
		return nil
	case len(parts) > 3:
		parts = []string{parts[0], parts[1], strings.Join(parts[2:], " ")}
	}
	return append(parts, make([]string, 4-len(parts))...)
}

func firstChar(s string) string {
	for _, r := range s {
		return string(r)
	}
	return ""
}

func squeezeSpaces(s string) string {
	for strings.Contains(s, "  ") {
		s = strings.ReplaceAll(s, "  ", " ")
	}
	return s
}
