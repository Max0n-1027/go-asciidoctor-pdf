package converter

func siblingsOf(b *Block) []*Block {
	p := b.Parent
	if p == nil {
		return nil
	}
	if p.Context == "dlist" {
		var out []*Block
		for _, item := range p.Blocks {
			out = append(out, item.Terms...)
			if item.Desc != nil {
				out = append(out, item.Desc)
			}
		}
		return out
	}
	return p.Blocks
}

func indexOf(list []*Block, b *Block) int {
	for i, x := range list {
		if x == b {
			return i
		}
	}
	return -1
}

func prevSibling(b *Block) *Block {
	if b.Parent == nil {
		return nil
	}
	if i := indexOf(b.Parent.Blocks, b); i > 0 {
		return b.Parent.Blocks[i-1]
	}
	return nil
}

func nextSibling(b *Block) *Block {
	if b.Parent == nil {
		return nil
	}
	if i := indexOf(b.Parent.Blocks, b); i >= 0 && i+1 < len(b.Parent.Blocks) {
		return b.Parent.Blocks[i+1]
	}
	return nil
}

// nextEnclosedBlock は同じ囲みの中で次に来るブロックを返します (余白を入れるかどうかの判定に使います)。
func nextEnclosedBlock(b *Block, descend bool) *Block {
	if b == nil || b.Context == "document" || b.Parent == nil {
		return nil
	}
	parent := b.Parent
	listItem := b.Context == "list_item"
	if listItem && descend && len(b.Blocks) > 0 {
		return b.Blocks[0]
	}
	siblings := siblingsOf(b)
	if len(siblings) == 0 || b != siblings[len(siblings)-1] {
		if b.Context == "open" && b.Style == "table-container" {
			return nextEnclosedBlock(parent, false)
		}
		if i := indexOf(siblings, b); i >= 0 && i+1 < len(siblings) {
			return siblings[i+1]
		}
		return nil
	}
	switch {
	case parent.Context == "list_item" || (parent.Context == "open" && parent.Style != "abstract") || parent.Context == "section":
		return nextEnclosedBlock(parent, false)
	case listItem && parent.Parent != nil && parent.Parent.Context == "list_item":
		return nextEnclosedBlock(parent.Parent, false)
	}
	return nil
}
