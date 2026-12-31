package svg

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"strings"
)

const svgNamespace = "http://www.w3.org/2000/svg"

// maxDepth は要素の入れ子の上限です。
const maxDepth = 200

type attr struct{ name, value string }

// node は XML の要素または文字データです (文字データは name が空)。
type node struct {
	name, prefix string
	attrs        []attr
	children     []*node
	parent       *node
	text         string
}

func (n *node) attr(name string) (string, bool) {
	for _, a := range n.attrs {
		if a.name == name {
			return a.value, true
		}
	}
	return "", false
}

// isSVG は SVG の名前空間に属する要素かどうかを返します。
func (n *node) isSVG() bool {
	decl := "xmlns"
	if n.prefix != "" {
		decl += ":" + n.prefix
	}
	for e := n; e != nil; e = e.parent {
		if v, ok := e.attr(decl); ok {
			return v == svgNamespace || v == ""
		}
	}
	return n.prefix == ""
}

// inside は n が ancestor 自身か、その子孫かどうかを返します。
func (n *node) inside(ancestor *node) bool {
	for ; n != nil; n = n.parent {
		if n == ancestor {
			return true
		}
	}
	return false
}

func (n *node) elements() []*node {
	var out []*node
	for _, c := range n.children {
		if c.name != "" {
			out = append(out, c)
		}
	}
	return out
}

func (n *node) svgElements() []*node {
	var out []*node
	for _, c := range n.elements() {
		if c.isSVG() {
			out = append(out, c)
		}
	}
	return out
}

// walk は自身と子孫の要素を文書順に訪れます。fn が false を返したら終了します。
func (n *node) walk(fn func(*node) bool) bool {
	if !fn(n) {
		return false
	}
	for _, c := range n.elements() {
		if !c.walk(fn) {
			return false
		}
	}
	return true
}

func (n *node) find(id string) *node {
	var found *node
	n.walk(func(e *node) bool {
		if v, ok := e.attr("id"); ok && strings.TrimSpace(v) == id {
			found = e
		}
		return found == nil
	})
	return found
}

var entityRx = regexp.MustCompile(`<!ENTITY\s+([\w.:-]+)\s+(?:"([^"]*)"|'([^']*)')\s*>`)

const invalidData = "The data supplied is not a valid SVG document."

// parseXML は XML 文書を解析してルート要素を返します。
func parseXML(data []byte) (*node, error) {
	fail := func(msg string) error {
		if msg == "" {
			return errors.New(invalidData)
		}
		return errors.New(invalidData + "\n" + msg)
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	dec.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	qualified := func(n xml.Name) string {
		if n.Space != "" {
			return n.Space + ":" + n.Local
		}
		return n.Local
	}
	var root, cur *node
	depth := 0
	for {
		tok, err := dec.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fail(err.Error())
		}
		switch t := tok.(type) {
		case xml.Directive:
			for _, m := range entityRx.FindAllSubmatch(t, -1) {
				if dec.Entity == nil {
					dec.Entity = map[string]string{}
				}
				dec.Entity[string(m[1])] = string(m[2]) + string(m[3])
			}
		case xml.StartElement:
			if depth++; depth > maxDepth {
				return nil, fail("elements are nested too deeply")
			}
			n := &node{name: t.Name.Local, prefix: t.Name.Space, parent: cur}
			for _, a := range t.Attr {
				n.attrs = append(n.attrs, attr{qualified(a.Name), a.Value})
			}
			if cur != nil {
				cur.children = append(cur.children, n)
			} else if root == nil {
				root = n
			} else {
				return nil, fail("Malformed XML: Extra tag at the end of the document (got '<" + qualified(t.Name) + "')")
			}
			cur = n
		case xml.EndElement:
			if cur == nil {
				return nil, fail("Unexpected top-level end tag (got '" + qualified(t.Name) + "')")
			}
			open := qualified(xml.Name{Space: cur.prefix, Local: cur.name})
			if open != qualified(t.Name) {
				return nil, fail("Missing end tag for '" + open + "' (got '" + qualified(t.Name) + "')")
			}
			cur = cur.parent
			depth--
		case xml.CharData:
			if cur != nil {
				cur.children = append(cur.children, &node{text: string(t), parent: cur})
			}
		}
	}
	if cur != nil {
		return nil, fail("Missing end tag for '" + qualified(xml.Name{Space: cur.prefix, Local: cur.name}) + "'")
	}
	if root == nil {
		return nil, fail("")
	}
	return root, nil
}

func (n *node) attrOr(name, def string) string {
	if v, ok := n.attr(name); ok {
		return v
	}
	return def
}
