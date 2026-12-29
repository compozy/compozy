package transcript

import "strings"

// Match the line comparison limit in packages/client-core/src/timeline/line-diff.ts.
const cardDiffCellLimit = 250_000

func (c *ToolCard) readFile(tool string, input map[string]any) {
	if c.Outcome == cardFailure {
		return
	}
	path := strings.TrimSpace(firstNonEmpty(nestedString(input, "file_path"), nestedString(input, "filePath")))
	if path == "" {
		return
	}
	file := ToolCardFile{Path: path}
	if tool == writeToolName {
		file.Additions = cardLineCount(nestedString(input, "content"))
	} else {
		before, after := nestedString(input, "old_string"), nestedString(input, "new_string")
		file.Additions, file.Deletions = cardLineCount(after), cardLineCount(before)
		if file.Additions > 0 && file.Deletions > 0 && file.Additions <= cardDiffCellLimit/file.Deletions {
			common := commonCardLines(cardLines(before), cardLines(after))
			file.Additions -= common
			file.Deletions -= common
		}
	}
	c.Files = []ToolCardFile{file}
	c.Additions, c.Deletions = &file.Additions, &file.Deletions
}

func cardLineCount(value string) int {
	count := strings.Count(value, "\n")
	if value != "" && !strings.HasSuffix(value, "\n") {
		count++
	}
	return count
}

func cardLines(value string) []string {
	return strings.Split(strings.TrimSuffix(strings.ReplaceAll(value, "\r\n", "\n"), "\n"), "\n")
}

// Only the previous row is needed to count unchanged lines.
func commonCardLines(a, b []string) int {
	if len(a) < len(b) {
		a, b = b, a
	}
	row := make([]int, len(b)+1)
	for _, left := range a {
		diagonal := 0
		for j, right := range b {
			prior := row[j+1]
			if left == right {
				row[j+1] = diagonal + 1
			} else {
				row[j+1] = max(prior, row[j])
			}
			diagonal = prior
		}
	}
	return row[len(b)]
}
