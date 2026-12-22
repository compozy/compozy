package speccycle

import (
	"bytes"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/util"
)

// overviewInlineText collects text through emphasis, links, and code spans.
func overviewInlineText(node ast.Node, source []byte) string {
	var output bytes.Buffer
	var visit func(ast.Node)
	visit = func(current ast.Node) {
		switch value := current.(type) {
		case *ast.Text:
			if _, code := value.Parent().(*ast.CodeSpan); code {
				output.Write(value.Value(source))
			} else {
				output.WriteString(overviewNormalText(value.Value(source)))
			}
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

func overviewNormalText(source []byte) string {
	var output bytes.Buffer
	start := 0
	for i := 0; i+1 < len(source); i++ {
		if source[i] == '\\' && util.IsPunct(source[i+1]) {
			output.WriteString(string(util.ResolveEntityNames(util.ResolveNumericReferences(source[start:i]))))
			i++
			output.WriteByte(source[i])
			start = i + 1
		}
	}
	output.WriteString(string(util.ResolveEntityNames(util.ResolveNumericReferences(source[start:]))))
	return output.String()
}
