package speccycle

import (
	"bytes"

	"github.com/yuin/goldmark/ast"
)

// overviewInlineText collects text through emphasis, links, and code spans.
func overviewInlineText(node ast.Node, source []byte) string {
	var output bytes.Buffer
	var visit func(ast.Node)
	visit = func(current ast.Node) {
		switch value := current.(type) {
		case *ast.Text:
			output.Write(value.Value(source))
			if value.SoftLineBreak() {
				output.WriteByte('\n')
			}
		case *ast.String:
			output.Write(value.Value)
		case *ast.AutoLink:
			output.Write(value.Label(source))
		case *ast.RawHTML:
			for i := range value.Segments.Len() {
				segment := value.Segments.At(i)
				output.Write(segment.Value(source))
			}
		default:
			for child := current.FirstChild(); child != nil; child = child.NextSibling() {
				visit(child)
			}
		}
	}
	visit(node)
	return output.String()
}
