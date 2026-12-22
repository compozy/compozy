package speccycle

import (
	"strings"

	"github.com/compozy/compozy/extensions/spec-cycle/overview"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

func readOverviewADR(name, content string) overview.ADR {
	adr := overview.ADR{Href: name}
	data := []byte(content)
	document := overviewMarkdown().Parser().Parse(text.NewReader(data))
	statusNext := false
	for node := document.FirstChild(); node != nil; node = node.NextSibling() {
		if heading, ok := node.(*ast.Heading); ok {
			title := strings.TrimSpace(overviewInlineText(heading, data))
			if heading.Level == 1 && adr.Title == "" {
				adr.Title = title
			}
			statusNext = strings.EqualFold(title, "Status")
			continue
		}
		if paragraph, ok := node.(*ast.Paragraph); ok {
			value := strings.TrimSpace(overviewInlineText(paragraph, data))
			if statusNext {
				adr.Status = value
				statusNext = false
				continue
			}
			if prefix, status, ok := strings.Cut(
				value,
				":",
			); ok &&
				strings.EqualFold(strings.TrimSpace(prefix), "Status") {
				adr.Status = strings.TrimSpace(status)
			}
		}
	}
	adr.ID = overviewID.FindString(strings.ToUpper(name))
	if adr.ID == "" {
		adr.ID = overviewID.FindString(adr.Title)
	}
	if adr.ID != "" && strings.HasPrefix(adr.Title, adr.ID) {
		adr.Title = strings.TrimLeft(strings.TrimPrefix(adr.Title, adr.ID), ": –—-")
	}
	return adr
}
