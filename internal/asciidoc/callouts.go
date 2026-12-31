package asciidoc

import (
	"fmt"
	"strings"
)

// callouts は文書内のコールアウトの一覧です。
type callouts struct {
	lists     [][]calloutEntry
	listIndex int
	coIndex   int
}

type calloutEntry struct {
	ordinal int
	id      string
}

func newCallouts() *callouts {
	c := &callouts{}
	c.nextList()
	return c
}

func (c *callouts) current() *[]calloutEntry { return &c.lists[c.listIndex-1] }

func (c *callouts) register(ordinal int) string {
	id := fmt.Sprintf("CO%d-%d", c.listIndex, c.coIndex)
	list := c.current()
	*list = append(*list, calloutEntry{ordinal, id})
	c.coIndex++
	return id
}

func (c *callouts) readNextID() string {
	id := ""
	list := *c.current()
	if c.coIndex <= len(list) {
		id = list[c.coIndex-1].id
	}
	c.coIndex++
	return id
}

func (c *callouts) calloutIDs(ordinal int) string {
	var ids []string
	for _, e := range *c.current() {
		if e.ordinal == ordinal {
			ids = append(ids, e.id)
		}
	}
	return strings.Join(ids, " ")
}

func (c *callouts) nextList() {
	c.listIndex++
	if len(c.lists) < c.listIndex {
		c.lists = append(c.lists, nil)
	}
	c.coIndex = 1
}

func (c *callouts) rewind() {
	c.listIndex = 1
	c.coIndex = 1
}
