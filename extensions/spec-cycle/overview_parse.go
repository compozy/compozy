package speccycle

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/compozy/compozy/extensions/spec-cycle/overview"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"gopkg.in/yaml.v3"
)

type OverviewProblem struct {
	Line    int    `json:"line"`
	Message string `json:"message"`
}
type OverviewValidationError struct {
	Problems []OverviewProblem `json:"problems"`
}

func (e *OverviewValidationError) Error() string {
	var lines []string
	for _, p := range e.Problems {
		lines = append(lines, fmt.Sprintf("line %d: %s", p.Line, p.Message))
	}
	return strings.Join(lines, "\n")
}
func (e *OverviewValidationError) add(line int, message string) {
	e.Problems = append(e.Problems, OverviewProblem{Line: line, Message: message})
}

func overviewMarkdown() goldmark.Markdown {
	return goldmark.New(goldmark.WithParserOptions(parser.WithAttribute(), parser.WithAutoHeadingID()))
}

func parseOverview(
	data []byte,
	docs map[string][]byte,
	facts overview.Facts,
	ids map[string]bool,
) (*overview.Page, error) {
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	page := &overview.Page{Facts: facts}
	problems := &OverviewValidationError{}
	lines := strings.Split(string(data), "\n")
	offset := 0
	var front struct {
		Title   string `yaml:"title"`
		Summary string `yaml:"summary"`
		Lang    string `yaml:"lang"`
	}
	if len(lines) > 0 && lines[0] == "---" {
		end := 1
		for end < len(lines) && lines[end] != "---" {
			end++
		}
		if end == len(lines) {
			problems.add(1, "Close the frontmatter with ---")
		} else {
			decodeOverviewYAML(strings.Join(lines[1:end], "\n"), &front, 2, "frontmatter", problems)
			offset = end + 1
		}
	} else {
		problems.add(1, "Add YAML frontmatter")
	}
	page.Title, page.Summary, page.Lang = front.Title, front.Summary, front.Lang
	for _, field := range []struct{ name, value string }{{"title", front.Title}, {"summary", front.Summary}, {"lang", front.Lang}} {
		if strings.TrimSpace(field.value) == "" {
			problems.add(1, "Missing frontmatter key: "+field.name)
		}
	}
	body := []byte(strings.Join(lines[offset:], "\n"))
	parseContext := parser.NewContext()
	root := goldmark.New(goldmark.WithParserOptions(parser.WithAttribute())).
		Parser().
		Parse(text.NewReader(body), parser.WithContext(parseContext))
	if len(parseContext.References()) > 0 {
		for i, text := range strings.Split(string(body), "\n") {
			if overviewReferenceDefinition.MatchString(text) {
				problems.add(offset+i+1, "Use inline links instead of link reference definitions")
			}
		}
	}
	sectionIDs := make(map[string]bool)
	var section *overview.Section
	blocks := &page.Lead
	cursor := 0
	var authored []overviewAuthoredBlock
	hasSection, waitingSection := false, false
	appendProse := func(end int) {
		if end > cursor && len(bytes.TrimSpace(body[cursor:end])) > 0 {
			if waitingSection {
				position := cursor
				for position < end && (body[position] == '\n' || body[position] == ' ' || body[position] == '\t') {
					position++
				}
				problems.add(offset+bytes.Count(body[:position], []byte("\n"))+1, "Move this text into a section")
				return
			}
			*blocks = append(*blocks, overview.Block{Prose: string(body[cursor:end])})
		}
	}
	for node := root.FirstChild(); node != nil; node = node.NextSibling() {
		if heading, ok := node.(*ast.Heading); ok && heading.Lines().Len() == 0 {
			start, end := overviewEmptyHeadingBounds(body, cursor)
			appendProse(start)
			cursor = end
			problems.add(offset+bytes.Count(body[:start], []byte("\n"))+1, "Add text to this heading")
			continue
		}
		if heading, ok := node.(*ast.Heading); ok && heading.Level <= 2 {
			start, end := overviewHeadingBounds(heading, body)
			appendProse(start)
			cursor = end
			line := offset + bytes.Count(body[:start], []byte("\n")) + 1
			title := string(heading.Text(body))
			if heading.Level == 1 {
				page.Groups = append(page.Groups, overview.Group{Title: title})
				section = nil
				waitingSection = hasSection
				blocks = &page.Lead
				continue
			}
			hasSection, waitingSection = true, false
			id := overviewAttribute(heading, "id")
			source := overviewAttribute(heading, "source")
			if id == "" {
				problems.add(line, "Add a section ID")
			}
			if sectionIDs[id] {
				problems.add(line, "Duplicate section ID: "+id)
			}
			sectionIDs[id] = true
			if len(page.Groups) == 0 {
				problems.add(line, "Add an H1 before this section")
				page.Groups = append(page.Groups, overview.Group{})
			}
			group := &page.Groups[len(page.Groups)-1]
			group.Sections = append(group.Sections, overview.Section{ID: id, Title: title})
			section = &group.Sections[len(group.Sections)-1]
			blocks = &section.Blocks
			if source == "" {
				problems.add(line, "Add a source to this section")
			}
			for _, href := range strings.Fields(source) {
				if problem := overviewSourceProblem(href, docs); problem != "" {
					problems.add(line, problem)
				}
				section.Sources = append(section.Sources, overview.Source{Label: href, Href: href})
			}
			continue
		}
		if fence, ok := node.(*ast.FencedCodeBlock); ok && strings.HasPrefix(string(fence.Language(body)), "spec:") {
			start, end := overviewFenceBounds(fence, body)
			appendProse(start)
			cursor = end
			line := offset + bytes.Count(body[:start], []byte("\n")) + 1
			kind := strings.TrimPrefix(string(fence.Language(body)), "spec:")
			if waitingSection {
				problems.add(line, "Move this text into a section")
			}
			var content strings.Builder
			for i := 0; i < fence.Lines().Len(); i++ {
				segment := fence.Lines().At(i)
				content.Write(segment.Value(body))
			}
			block := overview.Block{}
			target := overviewComponent(&block, kind)
			if target == nil {
				problems.add(line, "Unknown component: "+kind)
			} else if strings.TrimSpace(content.String()) == "" {
				problems.add(line, "Add a value to spec:"+kind)
			} else {
				decodeOverviewYAML(content.String(), target, line+1, "spec:"+kind, problems)
				if kind == "delivery" && block.Delivery == nil {
					block.Delivery = []overview.SliceLabel{}
				}
				validateOverviewValues(content.String(), line+1, problems)
				validateOverviewComponent(kind, content.String(), line+1, problems)
				authored = append(
					authored,
					overviewAuthoredBlock{kind: kind, content: content.String(), line: line + 1, block: block},
				)
				*blocks = append(*blocks, block)
			}
			continue
		}
	}
	appendProse(len(body))
	for _, id := range []string{"problem", "change", "scope", "delivery", "confirm"} {
		if !sectionIDs[id] {
			problems.add(1, "Missing required section: "+id)
		}
	}
	for i, line := range lines {
		for _, id := range overviewID.FindAllString(line, -1) {
			if !ids[id] {
				problems.add(i+1, "Unknown spec ID: "+id)
			}
		}
	}
	validateOverviewReferences(page, sectionIDs, authored, problems)
	if len(problems.Problems) > 0 {
		return nil, problems
	}
	return page, nil
}

func overviewAttribute(n ast.Node, name string) string {
	value, ok := n.AttributeString(name)
	if !ok {
		return ""
	}
	switch v := value.(type) {
	case []byte:
		return string(v)
	case string:
		return v
	}
	return ""
}
func decodeOverviewYAML(content string, target any, line int, location string, problems *OverviewValidationError) {
	decoder := yaml.NewDecoder(strings.NewReader(content))
	decoder.KnownFields(true)
	if err := decoder.Decode(target); err != nil {
		if typed, ok := err.(*yaml.TypeError); ok {
			for _, message := range typed.Errors {
				position := overviewYAMLLine.FindStringSubmatch(message)
				actual := line
				if len(position) == 2 {
					value, _ := strconv.Atoi(position[1])
					actual += value - 1
				}
				message = strings.TrimSpace(overviewYAMLLine.ReplaceAllString(message, ""))
				if unknown := overviewYAMLUnknown.FindStringSubmatch(message); len(unknown) == 2 {
					message = fmt.Sprintf(
						"Unknown key %q in %s. Quote values that contain commas.",
						unknown[1],
						location,
					)
				}
				problems.add(actual, message)
			}
		} else {
			message := err.Error()
			if position := overviewYAMLLine.FindStringSubmatch(message); len(position) == 2 {
				value, _ := strconv.Atoi(position[1])
				line += value - 1
				message = strings.TrimSpace(overviewYAMLLine.ReplaceAllString(message, ""))
			}
			problems.add(line, strings.ReplaceAll(message, "yaml:  ", "yaml: "))
		}
		return
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		problems.add(line, "Use one YAML document per block")
	}
}

var overviewYAMLLine = regexp.MustCompile(`line ([0-9]+):`)

var overviewYAMLUnknown = regexp.MustCompile(`field (.+) not found in type .+`)

var overviewReferenceDefinition = regexp.MustCompile(`^ {0,3}\[[^\]]+\]:`)
