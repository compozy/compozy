package speccycle

import (
	"regexp"
	"strings"
)

var overviewUnknownTests = regexp.MustCompile(
	`(?i)\b(?:TBD|TBA|pending|unknown)\b|(?:^|[^[:alnum:]_])\?(?:$|[^[:alnum:]_])`,
)

// Table separators inside code spans remain part of the cell.
func splitPlanFields(line string) []string {
	var fields []string
	start, ticks := 0, 0
	for i := 0; i < len(line); i++ {
		if line[i] == '\\' {
			i++
			continue
		}
		if line[i] == '`' {
			end := i
			for end < len(line) && line[end] == '`' {
				end++
			}
			width := end - i
			if ticks == 0 && hasClosingPlanTicks(line[end:], width) {
				ticks = width
			} else if ticks == width {
				ticks = 0
			}
			i = end - 1
			continue
		}
		if line[i] == '|' && ticks == 0 {
			fields = append(fields, strings.TrimSpace(line[start:i]))
			start = i + 1
		}
	}
	return append(fields, strings.TrimSpace(line[start:]))
}

func hasClosingPlanTicks(text string, width int) bool {
	for i := 0; i < len(text); i++ {
		if text[i] != '`' {
			continue
		}
		end := i
		for end < len(text) && text[end] == '`' {
			end++
		}
		if end-i == width {
			return true
		}
		i = end - 1
	}
	return false
}

func addPlanTests(part *partPlan, value string) {
	if !part.TestsPresent {
		part.Tests = ""
		part.TestsKnown = false
	}
	part.TestsPresent = true
	part.Tests += " " + value
	count := overviewTestCount(overviewIDs(value))
	text := strings.ToLower(strings.TrimSpace(value))
	known := count.Unit+count.Integration+count.EndToEnd > 0 || text == "none" || text == "n/a" || text == "-" ||
		text == "—"
	if (text != "" && !known) || overviewUnknownTests.MatchString(value) {
		part.TestsUnknown = true
	}
	part.TestsKnown = (part.TestsKnown || known) && !part.TestsUnknown
}

func readPlanTestColumns(part *partPlan, header, fields []string) {
	for j, name := range header {
		if strings.Contains(strings.ToLower(name), "test") && j < len(fields) {
			addPlanTests(part, fields[j])
		}
	}
}
func mergePlanTestColumns(plan []partPlan, id string, header, fields []string) {
	for i := range plan {
		if plan[i].ID == id {
			readPlanTestColumns(&plan[i], header, fields)
		}
	}
}
