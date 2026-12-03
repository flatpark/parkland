package appinfo

import (
	"bytes"
	"encoding/xml"
	"io"
	"strings"
)

// node is an element of a small XML tree: the metainfo of one app, or one
// component cut out of a catalogue. Inline markup inside a paragraph
// (<em>, <code>) only adds its text.
type node struct {
	name     string
	lang     string // xml:lang
	attr     map[string]string
	children []*node
	text     strings.Builder // character data, including that of inline children
}

func (n *node) child(name string) *node {
	for _, c := range n.children {
		if c.name == name {
			return c
		}
	}
	return nil
}

func (n *node) all(name string) []*node {
	var out []*node
	for _, c := range n.children {
		if c.name == name {
			out = append(out, c)
		}
	}
	return out
}

// Text is the element's text with runs of white space collapsed.
func (n *node) Text() string { return collapse(n.text.String()) }

func collapse(s string) string { return strings.Join(strings.Fields(s), " ") }

// inline elements whose text belongs to the enclosing paragraph.
var inline = map[string]bool{"em": true, "code": true, "b": true, "i": true}

// parseTree reads a document into a tree. Entities other than XML's own
// are not expanded (AppStream files do not use DTDs).
func parseTree(r io.Reader) (*node, error) {
	dec := xml.NewDecoder(r)
	dec.Strict = false
	dec.AutoClose = xml.HTMLAutoClose
	dec.Entity = xml.HTMLEntity
	root := &node{name: "#root"}
	stack := []*node{root}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		top := stack[len(stack)-1]
		switch t := tok.(type) {
		case xml.StartElement:
			n := &node{name: t.Name.Local}
			for _, a := range t.Attr {
				if a.Name.Local == "lang" && (a.Name.Space == "xml" || a.Name.Space == "http://www.w3.org/XML/1998/namespace") {
					n.lang = a.Value
					continue
				}
				if n.attr == nil {
					n.attr = map[string]string{}
				}
				n.attr[a.Name.Local] = a.Value
			}
			if inline[n.name] {
				// Its text goes to the paragraph; keep it on the stack so
				// the end tag pops it, but do not add it as a child.
				stack = append(stack, &node{name: n.name, attr: map[string]string{"inline": "1"}})
				continue
			}
			top.children = append(top.children, n)
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			// Inline elements write into the nearest real element.
			for i := len(stack) - 1; i >= 0; i-- {
				if stack[i].attr["inline"] != "1" {
					stack[i].text.Write(t)
					break
				}
			}
		}
	}
	return root, nil
}

func parseBytes(b []byte) (*node, error) { return parseTree(bytes.NewReader(b)) }
