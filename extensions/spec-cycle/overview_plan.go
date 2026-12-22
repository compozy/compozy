package speccycle

import "strings"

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
			if ticks == 0 {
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
