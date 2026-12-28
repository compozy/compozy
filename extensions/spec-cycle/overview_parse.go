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

const summaryKey = "summary"

type overviewFrontmatter struct {
	Title   string `yaml:"title"`
	Summary string `yaml:"summary"`
	Lang    string `yaml:"lang"`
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
	offset := parseOverviewFrontmatter(lines, page, problems)
	body := []byte(strings.Join(lines[offset:], "\n"))
	parseContext := parser.NewContext()
	root := goldmark.New(goldmark.WithParserOptions(parser.WithAttribute())).
		Parser().
		Parse(text.NewReader(body), parser.WithContext(parseContext))
	validateOverviewLinkDefinitions(body, offset, parseContext, problems)
	state := overviewParser{
		body:     body,
		offset:   offset,
		page:     page,
		docs:     docs,
		problems: problems,
		sections: make(map[string]bool),
		blocks:   &page.Lead,
	}
	for node := root.FirstChild(); node != nil; node = node.NextSibling() {
		if heading, ok := node.(*ast.Heading); ok && state.heading(heading) {
			continue
		}
		if fence, ok := node.(*ast.FencedCodeBlock); ok && strings.HasPrefix(string(fence.Language(body)), "spec:") {
			state.component(fence)
		}
	}
	state.appendProse(len(body))
	validateOverviewIDs(lines, ids, state.sections, problems)
	validateOverviewReferences(page, state.sections, state.authored, problems)
	if len(problems.Problems) > 0 {
		return nil, problems
	}
	return page, nil
}

func parseOverviewFrontmatter(lines []string, page *overview.Page, problems *OverviewValidationError) int {
	offset := 0
	var front overviewFrontmatter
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
	for _, field := range []struct{ name, value string }{
		{"title", front.Title}, {summaryKey, front.Summary}, {"lang", front.Lang},
	} {
		if strings.TrimSpace(field.value) == "" {
			problems.add(1, "Missing frontmatter key: "+field.name)
		}
	}
	return offset
}

func validateOverviewLinkDefinitions(
	body []byte,
	offset int,
	context parser.Context,
	problems *OverviewValidationError,
) {
	if len(context.References()) == 0 {
		return
	}
	for i, line := range strings.Split(string(body), "\n") {
		if overviewReferenceDefinition.MatchString(line) {
			problems.add(offset+i+1, "Use inline links instead of link reference definitions")
		}
	}
}
func validateOverviewIDs(lines []string, ids, sections map[string]bool, problems *OverviewValidationError) {
	for _, id := range []string{"problem", "change", "scope", overviewDelivery, "confirm"} {
		if !sections[id] {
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
					if value, err := strconv.Atoi(position[1]); err == nil {
						actual += value - 1
					}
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
				if value, err := strconv.Atoi(position[1]); err == nil {
					line += value - 1
				}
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

const overviewDelivery = "delivery"
