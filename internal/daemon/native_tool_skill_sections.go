package daemon

import (
	"fmt"
	"strings"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

const maxMarkdownHeadingLevel = 6

// skillHeading is one Markdown heading of a skill document. Bytes is the size of the heading with its
// text and its subsections, so a caller can compare a section with the complete document.
type skillHeading struct {
	Level   int    `json:"level"`
	Heading string `json:"heading"`
	Bytes   int    `json:"bytes"`

	start int
}

// skillViewDocument selects the part of a skill document that the caller asked for: the complete text
// (default), one section, or the outline without the text. It also returns the display summary.
func skillViewDocument(id toolspkg.ToolID, input skillViewInput, content string) (map[string]any, string, error) {
	heading := strings.TrimSpace(input.Section)
	switch {
	case input.Outline && heading != "":
		return nil, "", nativeCommandInvalidInputError(id, "use outline or section, not both")
	case input.Outline:
		return map[string]any{"outline": skillOutline(content)}, "Skill outline", nil
	case heading == "":
		return map[string]any{nativeToolsContentKey: content}, "Skill content", nil
	}
	section, ok := skillSection(content, heading)
	if !ok {
		return nil, "", nativeCommandInvalidInputError(
			id,
			fmt.Sprintf("skill section %q not found; call with outline true to list the headings", heading),
		)
	}
	return map[string]any{nativeToolsContentKey: section, "section": heading}, "Skill section", nil
}

// skillOutline lists the `#` headings of a Markdown document in document order. It ignores the lines
// of fenced code blocks, where `#` starts a comment.
func skillOutline(content string) []skillHeading {
	headings := []skillHeading{}
	fence := ""
	offset := 0
	for line := range strings.Lines(content) {
		start := offset
		offset += len(line)
		run, info := markdownFence(line)
		if fence != "" {
			// The closing fence repeats the opening character, is not shorter and has no other text.
			if strings.HasPrefix(run, fence) && strings.TrimSpace(info) == "" {
				fence = ""
			}
			continue
		}
		if run != "" {
			fence = run
			continue
		}
		title := strings.TrimLeft(line, "#")
		level := len(line) - len(title)
		if level == 0 || level > maxMarkdownHeadingLevel || !strings.HasPrefix(title, " ") {
			continue
		}
		if title = strings.TrimSpace(title); title != "" {
			headings = append(headings, skillHeading{Level: level, Heading: title, start: start})
		}
	}
	for i := range headings {
		end := len(content)
		for _, next := range headings[i+1:] {
			if next.Level <= headings[i].Level {
				end = next.start
				break
			}
		}
		headings[i].Bytes = end - headings[i].start
	}
	return headings
}

// markdownFence returns the characters that open or close a fenced code block and the text after them.
// The run is empty when the line is not a fence.
func markdownFence(line string) (run string, info string) {
	line = strings.TrimLeft(line, " \t")
	if !strings.HasPrefix(line, "```") && !strings.HasPrefix(line, "~~~") {
		return "", ""
	}
	info = strings.TrimLeft(line, line[:1])
	if line[0] == '`' && strings.Contains(info, "`") {
		return "", ""
	}
	return line[:len(line)-len(info)], info
}

// skillSection returns the text of the matching heading with its subsections. The match ignores case and
// leading `#` characters. When a document repeats a heading, the result has each of its sections.
func skillSection(content string, heading string) (string, bool) {
	want := strings.TrimSpace(strings.TrimLeft(heading, "#"))
	var section strings.Builder
	end := 0
	for _, candidate := range skillOutline(content) {
		if candidate.start < end || !strings.EqualFold(candidate.Heading, want) {
			continue
		}
		end = candidate.start + candidate.Bytes
		section.WriteString(content[candidate.start:end])
	}
	return section.String(), section.Len() > 0
}
