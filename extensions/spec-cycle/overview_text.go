package speccycle

import (
	"bytes"
	"regexp"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/util"
)

var overviewCharacterReference = regexp.MustCompile(`&#?[0-9A-Za-z]+;`)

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
			output.Write(overviewDecodeReferences(source[start:i]))
			i++
			output.WriteByte(source[i])
			start = i + 1
		}
	}
	output.Write(overviewDecodeReferences(source[start:]))
	return output.String()
}

// overviewDecodeReferences decodes each reference once. It does not read the decoded output again.
func overviewDecodeReferences(source []byte) []byte {
	return overviewCharacterReference.ReplaceAllFunc(source, func(reference []byte) []byte {
		if reference[1] == '#' {
			return util.ResolveNumericReferences(reference)
		}
		return util.ResolveEntityNames(reference)
	})
}
