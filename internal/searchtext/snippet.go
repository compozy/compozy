package searchtext

import "strings"

const ellipsis = "…"

// Matches reports that text has every term. No term gives no match.
func Matches(text string, terms []Term) bool {
	if len(terms) == 0 {
		return false
	}
	key := MatchKey(text)
	for _, term := range terms {
		if !strings.Contains(key, MatchKey(term.Text)) {
			return false
		}
	}
	return true
}

// Snippet puts text on one line, cuts it around its first match and marks each end that it removed.
// The joined segments equal the snippet.
func Snippet(text string, terms []Term, limit int) (string, []Segment) {
	text = strings.TrimSpace(strings.Map(func(char rune) rune {
		if char == '\n' || char == '\r' || char == '\t' {
			return ' '
		}
		return char
	}, text))
	segments := Segments(text, terms, limit)
	if len(segments) == 0 {
		return "", nil
	}
	cut := join(segments)
	if !strings.HasPrefix(text, cut) {
		if segments[0].Hit {
			segments = append([]Segment{{Text: ellipsis}}, segments...)
		} else {
			segments[0].Text = ellipsis + segments[0].Text
		}
	}
	if !strings.HasSuffix(text, cut) {
		if last := len(segments) - 1; segments[last].Hit {
			segments = append(segments, Segment{Text: ellipsis})
		} else {
			segments[last].Text += ellipsis
		}
	}
	return join(segments), segments
}

func join(segments []Segment) string {
	var text strings.Builder
	for _, segment := range segments {
		text.WriteString(segment.Text)
	}
	return text.String()
}
