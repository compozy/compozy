package terminal

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

const defaultExecOutputBytes = 16 * 1024

func shapeOutput(content []byte, shape OutputShape) (string, bool, error) {
	if shape.Grep != "" {
		matched, err := grepOutput(string(content), shape.Grep)
		if err != nil {
			return "", false, err
		}
		content = []byte(matched)
	}
	maximum := shape.MaxBytes
	if maximum <= 0 {
		maximum = defaultExecOutputBytes
	}
	if len(content) <= maximum {
		return string(content), false, nil
	}
	strategy := strings.TrimSpace(shape.Strategy)
	if strategy == "" {
		strategy = "head_tail"
	}
	switch strategy {
	case terminalViewTail:
		return elidedTail(content, maximum), true, nil
	case "head_tail":
		return elidedHeadTail(content, maximum), true, nil
	default:
		return "", false, fmt.Errorf("terminal output strategy must be tail or head_tail: %w", ErrUnsupported)
	}
}

func grepOutput(content string, pattern string) (string, error) {
	expression, err := regexp.Compile(pattern)
	if err != nil {
		return "", fmt.Errorf("terminal grep pattern is invalid: %w", errors.Join(ErrUnsupported, err))
	}
	var matches []string
	var lines int
	for line := range strings.SplitSeq(content, "\n") {
		lines++
		if expression.MatchString(line) {
			matches = append(matches, line)
		}
	}
	switch len(matches) {
	case 0:
		return fmt.Sprintf("0 matches of %d lines", lines), nil
	case 1:
		// The result may outlive the entire retained terminal buffer.
		return strings.Clone(matches[0]), nil
	}
	return strings.Join(matches, "\n"), nil
}

func elidedTail(content []byte, maximum int) string {
	for retained := maximum; retained >= 0; retained-- {
		tail := trimPartialLeadingRune(content[len(content)-retained:])
		omitted := len(content) - len(tail)
		marker := fmt.Sprintf("⟨%d bytes elided⟩\n", omitted)
		if len(marker)+len(tail) <= maximum {
			return marker + string(tail)
		}
	}
	return ""
}

func elidedHeadTail(content []byte, maximum int) string {
	for retained := maximum; retained >= 0; retained-- {
		headBytes := retained / 2
		tailBytes := retained - headBytes
		head := trimPartialTrailingRune(content[:headBytes])
		tail := trimPartialLeadingRune(content[len(content)-tailBytes:])
		omitted := len(content) - len(head) - len(tail)
		marker := fmt.Sprintf("\n⟨%d bytes elided⟩\n", omitted)
		if len(marker)+len(head)+len(tail) > maximum {
			continue
		}
		return string(head) + marker + string(tail)
	}
	return ""
}

func trimPartialTrailingRune(content []byte) []byte {
	if utf8.Valid(content) {
		return content
	}
	// Stop at the first malformed byte instead of validating a shrinking prefix repeatedly.
	for start := 0; start < len(content); {
		r, width := utf8.DecodeRune(content[start:])
		if r == utf8.RuneError && width == 1 {
			return content[:start]
		}
		start += width
	}
	return content
}
