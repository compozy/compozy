package speccycle

import (
	"bytes"
	"strings"

	"github.com/yuin/goldmark/ast"
)

func overviewLineStart(data []byte, offset int) int {
	for offset > 0 && data[offset-1] != '\n' {
		offset--
	}
	return offset
}
func overviewLineEnd(data []byte, offset int) int {
	if next := bytes.IndexByte(data[offset:], '\n'); next >= 0 {
		return offset + next + 1
	}
	return len(data)
}

func overviewHeadingBounds(heading *ast.Heading, data []byte) (int, int) {
	first := heading.Lines().At(0)
	last := heading.Lines().At(heading.Lines().Len() - 1)
	start := overviewLineStart(data, first.Start)
	end := overviewLineEnd(data, last.Start)
	// Setext underline lines do not belong to Heading.Lines.
	if !bytes.HasPrefix(bytes.TrimSpace(data[start:end]), []byte("#")) && end < len(data) {
		end = overviewLineEnd(data, end)
	}
	return start, end
}

func overviewFenceBounds(fence *ast.FencedCodeBlock, data []byte) (int, int) {
	// A component always has an info string, even when its body is empty.
	start := overviewLineStart(data, fence.Info.Segment.Start)
	next := overviewLineEnd(data, start)
	opening := strings.TrimSpace(string(data[start:next]))
	marker := opening[0]
	width := 0
	for width < len(opening) && opening[width] == marker {
		width++
	}
	for next < len(data) {
		end := overviewLineEnd(data, next)
		line := strings.TrimSuffix(string(data[next:end]), "\n")
		trimmed := strings.TrimLeft(line, " ")
		if len(line)-len(trimmed) <= 3 {
			count := 0
			for count < len(trimmed) && trimmed[count] == marker {
				count++
			}
			if count >= width && strings.TrimSpace(trimmed[count:]) == "" {
				return start, end
			}
		}
		next = end
	}
	return start, len(data)
}
