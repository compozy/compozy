package speccycle

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

func overviewAnchors(data []byte) []string {
	document := goldmark.New(goldmark.WithParserOptions(parser.WithAttribute())).Parser().Parse(text.NewReader(data))
	var anchors []string
	used := make(map[string]bool)
	var visit func(ast.Node)
	visit = func(node ast.Node) {
		for child := node.FirstChild(); child != nil; child = child.NextSibling() {
			visit(child)
		}
		heading, ok := node.(*ast.Heading)
		if !ok {
			return
		}
		id := overviewAttribute(heading, "id")
		if id == "" {
			var slug strings.Builder
			for _, r := range strings.ToLower(overviewInlineText(heading, data)) {
				switch {
				case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-':
					slug.WriteRune(r)
				case unicode.IsSpace(r):
					slug.WriteByte('-')
				}
			}
			base := slug.String()
			id = base
			for suffix := 1; used[id]; suffix++ {
				id = fmt.Sprintf("%s-%d", base, suffix)
			}
		}
		used[id] = true
		anchors = append(anchors, id)
	}
	visit(document)
	return anchors
}

func overviewSourceProblem(href string, docs map[string][]byte) string {
	file, anchor, hasAnchor := strings.Cut(href, "#")
	data, ok := docs[file]
	if !ok {
		return "Source does not resolve: " + href
	}
	if !hasAnchor || anchor == "" {
		return ""
	}
	anchors := overviewAnchors(data)
	if slices.Contains(anchors, anchor) {
		return ""
	}
	label := "Valid anchors"
	if len(anchors) > 20 {
		slices.SortStableFunc(
			anchors,
			func(a, b string) int { return overviewAnchorDistance(anchor, a) - overviewAnchorDistance(anchor, b) },
		)
		anchors = anchors[:8]
		label = "Nearest valid anchors"
	}
	if len(anchors) == 0 {
		return "Source does not resolve: " + href + ". The file has no heading anchors"
	}
	return "Source does not resolve: " + href + ". " + label + ": #" + strings.Join(anchors, ", #")
}

func overviewAnchorDistance(a, b string) int {
	left, right := []rune(a), []rune(b)
	previous := make([]int, len(right)+1)
	for i := range previous {
		previous[i] = i
	}
	for i, x := range left {
		current := make([]int, len(right)+1)
		current[0] = i + 1
		for j, y := range right {
			cost := 0
			if x != y {
				cost = 1
			}
			current[j+1] = min(current[j]+1, previous[j+1]+1, previous[j]+cost)
		}
		previous = current
	}
	return previous[len(right)]
}
