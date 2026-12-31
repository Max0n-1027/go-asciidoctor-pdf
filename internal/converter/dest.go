package converter

import (
	"fmt"
	"math"
	"strings"

	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/asciidoc"
	"github.com/Max0n-1027/go-asciidoctor-pdf/internal/pdf"
)

// ID がなければ "__anchor-" + def を返します (def も空なら空文字列)。
func (c *Converter) deriveAnchorFromID(value, def string) string {
	if value == "" {
		if def == "" {
			return ""
		}
		return "__anchor-" + def
	}
	// PDF の名前付き移動先は ASCII に限定する
	ascii := true
	for i := 0; i < len(value); i++ {
		if value[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return value
	}
	var b strings.Builder
	b.WriteString("0x")
	for i := 0; i < len(value); i++ {
		fmt.Fprintf(&b, "%02x", value[i])
	}
	return b.String()
}

func (c *Converter) addDest(name string, dest pdf.Dest) {
	if c.scratch == 0 && name != "" {
		c.pdf.SetDest(name, dest)
	}
}

// blockDest は現在の位置から始まるブロックへの移動先を返します。
func (c *Converter) blockDest(pageTop bool) pdf.Dest {
	dest := pdf.Dest{Page: c.page, X: math.Trunc(c.left*1e4) / 1e4, Y: c.pageH}
	if dest.X <= c.margin[3] {
		dest.X = 0
	}
	if !pageTop {
		dest.Y = min(c.pageH, c.y-c.theme.Float("block_anchor_top", 0))
	}
	return dest
}

// addDestForBlock は ID を持つブロックの移動先を登録します。
func (c *Converter) addDestForBlock(node *Block) {
	if node.ID != "" {
		c.addDest(c.deriveAnchorFromID(node.ID, ""), c.blockDest(false))
	}
}

func (c *Converter) addInlineDest(f *frag, x, top float64) {
	if c.scratch > 0 || f.name == "" {
		return
	}
	if f.destType == "indexterm" && c.index != nil {
		c.index.linkDestToPage(f.name, c.pageNumber())
	}
	c.pdf.SetDest(f.name, pdf.Dest{Page: c.page, X: x, Y: top})
}

// addDestForTop は本文の最初のページの先頭を指す移動先を登録します。
func (c *Converter) addDestForTop(doc *asciidoc.Document) {
	if top := c.sectInfo[doc.Block]; top.pageStart <= c.pageCount() {
		c.goToPage(top.pageStart - 1)
		c.pdf.SetDest(top.anchor, pdf.Dest{Page: c.page, Y: c.pageH})
	}
}
