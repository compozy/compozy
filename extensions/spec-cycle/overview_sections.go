package speccycle

import (
	"bytes"
	"strings"

	"github.com/compozy/compozy/extensions/spec-cycle/overview"
	"github.com/yuin/goldmark/ast"
)

type overviewParser struct {
	body                       []byte
	offset, cursor             int
	page                       *overview.Page
	docs                       map[string][]byte
	problems                   *OverviewValidationError
	sections                   map[string]bool
	blocks                     *[]overview.Block
	authored                   []overviewAuthoredBlock
	hasSection, waitingSection bool
}

func (p *overviewParser) line(position int) int {
	return p.offset + bytes.Count(p.body[:position], []byte("\n")) + 1
}
func (p *overviewParser) appendProse(end int) {
	if end <= p.cursor || len(bytes.TrimSpace(p.body[p.cursor:end])) == 0 {
		return
	}
	if p.waitingSection {
		position := p.cursor
		for position < end && (p.body[position] == '\n' || p.body[position] == ' ' || p.body[position] == '\t') {
			position++
		}
		p.problems.add(p.line(position), "Move this text into a section")
		return
	}
	*p.blocks = append(*p.blocks, overview.Block{Prose: string(p.body[p.cursor:end])})
}
func (p *overviewParser) heading(heading *ast.Heading) bool {
	if heading.Lines().Len() == 0 {
		start, end := overviewEmptyHeadingBounds(p.body, p.cursor)
		p.appendProse(start)
		p.cursor = end
		p.problems.add(p.line(start), "Add text to this heading")
		return true
	}
	if heading.Level > 2 {
		return false
	}
	start, end := overviewHeadingBounds(heading, p.body)
	p.appendProse(start)
	p.cursor = end
	title := overviewInlineText(heading, p.body)
	if heading.Level == 1 {
		p.page.Groups = append(p.page.Groups, overview.Group{Title: title})
		p.waitingSection = p.hasSection
		p.blocks = &p.page.Lead
		return true
	}
	p.section(heading, title, p.line(start))
	return true
}
func (p *overviewParser) section(heading *ast.Heading, title string, line int) {
	p.hasSection, p.waitingSection = true, false
	id, source := overviewAttribute(heading, "id"), overviewAttribute(heading, "source")
	if id == "" {
		p.problems.add(line, "Add a section ID")
	}
	if p.sections[id] {
		p.problems.add(line, "Duplicate section ID: "+id)
	}
	p.sections[id] = true
	if len(p.page.Groups) == 0 {
		p.problems.add(line, "Add an H1 before this section")
		p.page.Groups = append(p.page.Groups, overview.Group{})
	}
	group := &p.page.Groups[len(p.page.Groups)-1]
	group.Sections = append(group.Sections, overview.Section{ID: id, Title: title})
	section := &group.Sections[len(group.Sections)-1]
	p.blocks = &section.Blocks
	if source == "" {
		p.problems.add(line, "Add a source to this section")
	}
	for href := range strings.FieldsSeq(source) {
		if problem := overviewSourceProblem(href, p.docs); problem != "" {
			p.problems.add(line, problem)
		}
		section.Sources = append(section.Sources, overview.Source{Label: href, Href: href})
	}
}
func (p *overviewParser) component(fence *ast.FencedCodeBlock) {
	start, end := overviewFenceBounds(fence, p.body)
	p.appendProse(start)
	p.cursor = end
	line := p.line(start)
	kind := strings.TrimPrefix(string(fence.Language(p.body)), "spec:")
	if p.waitingSection {
		p.problems.add(line, "Move this text into a section")
	}
	var content bytes.Buffer
	for i := range fence.Lines().Len() {
		segment := fence.Lines().At(i)
		content.Write(segment.Value(p.body))
	}
	block := overview.Block{}
	target := overviewComponent(&block, kind)
	switch {
	case target == nil:
		p.problems.add(line, "Unknown component: "+kind)
	case strings.TrimSpace(content.String()) == "":
		p.problems.add(line, "Add a value to spec:"+kind)
	default:
		decodeOverviewYAML(content.String(), target, line+1, "spec:"+kind, p.problems)
		if kind == "decisions" && block.Decisions == nil {
			block.Decisions = []overview.Decision{}
		}
		if kind == overviewDelivery && block.Delivery == nil {
			block.Delivery = []overview.SliceLabel{}
		}
		validateOverviewValues(content.String(), line+1, p.problems)
		validateOverviewComponent(kind, content.String(), line+1, p.problems)
		p.authored = append(
			p.authored,
			overviewAuthoredBlock{kind: kind, content: content.String(), line: line + 1, block: block},
		)
		*p.blocks = append(*p.blocks, block)
	}
}
