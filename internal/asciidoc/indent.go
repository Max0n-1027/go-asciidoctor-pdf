package asciidoc

import "strings"

// adjustIndentation はブロックのインデントを調整します (indent 属性)。
func adjustIndentation(lines []string, indentSize, tabSize int) []string {
	if len(lines) == 0 {
		return lines
	}
	out := make([]string, len(lines))
	copy(out, lines)
	if tabSize > 0 {
		for i, line := range out {
			if !strings.Contains(line, "\t") {
				continue
			}
			var b strings.Builder
			col := 0
			for _, ch := range line {
				if ch == '\t' {
					n := tabSize - col%tabSize
					b.WriteString(strings.Repeat(" ", n))
					col += n
				} else {
					b.WriteRune(ch)
					col++
				}
			}
			out[i] = b.String()
		}
	}
	if indentSize < 0 {
		return out
	}
	blockIndent := -1
	for _, line := range out {
		if line == "" {
			continue
		}
		n := len(line) - len(strings.TrimLeft(line, " \t"))
		if n == 0 {
			blockIndent = 0
			break
		}
		if blockIndent < 0 || n < blockIndent {
			blockIndent = n
		}
	}
	if blockIndent < 0 {
		blockIndent = 0
	}
	pad := strings.Repeat(" ", indentSize)
	for i, line := range out {
		if line == "" {
			continue
		}
		if blockIndent > 0 && len(line) >= blockIndent {
			line = line[blockIndent:]
		}
		out[i] = pad + line
	}
	return out
}

// tabSize は tabsize 属性の値を返します。
func (d *Document) tabSize() int { return Int(d.Attributes["tabsize"]) }
