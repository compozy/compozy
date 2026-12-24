package searchtext

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	ellipsis = "…"
	// snippetLead is the number of characters before the first match. A row shows only the start of a
	// snippet, so a longer lead hides the match.
	snippetLead = 18
)

// markdownMarks leaves out a single * and _, which are frequent in code and in file names.
var markdownMarks = strings.NewReplacer("`", "", "**", "")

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

// Snippet puts text on one line without Markdown marks, starts it near its first match, cuts it at limit
// characters and marks each end that it removed. The joined segments equal the snippet.
func Snippet(text string, terms []Term, limit int) (string, []Segment) {
	segments := Segments(snippetLine(text, terms), terms, 0)
	if len(segments) == 0 {
		return "", nil
	}
	startCut := false
	if len(segments) > 1 && !segments[0].Hit {
		// A long match uses the space of the text before it.
		room := max(0, limit-utf8.RuneCountInString(segments[1].Text))
		lead := cutLead(segments[0].Text, min(snippetLead, room))
		startCut = lead != segments[0].Text
		segments[0].Text = lead
	}
	segments, endCut := cutEnd(segments, limit)
	if startCut {
		segments[0].Text = ellipsis + segments[0].Text
	}
	if endCut {
		if last := len(segments) - 1; segments[last].Hit {
			segments = append(segments, Segment{Text: ellipsis})
		} else {
			segments[last].Text += ellipsis
		}
	}
	return join(segments), segments
}

func snippetLine(text string, terms []Term) string {
	// A term with an asterisk can match a part of a ** mark.
	searched := func(term Term) bool { return strings.ContainsAny(term.Text, "`*") }
	if !slices.ContainsFunc(terms, searched) {
		text = markdownMarks.Replace(text)
	}
	return strings.TrimSpace(strings.Map(func(char rune) rune {
		if char == '\n' || char == '\r' || char == '\t' {
			return ' '
		}
		return char
	}, text))
}

// cutLead keeps at most count characters at the end of lead, and starts them at a word when it can.
func cutLead(lead string, count int) string {
	start := stepBack(lead, len(lead), count)
	if start == 0 {
		return lead
	}
	if space := strings.IndexFunc(lead[start:], unicode.IsSpace); space >= 0 {
		return strings.TrimLeftFunc(lead[start+space:], unicode.IsSpace)
	}
	for start < len(lead) && splitsCharacter(lead, start) {
		start = stepForward(lead, start, 1)
	}
	return lead[start:]
}

// cutEnd keeps the first limit characters of segments, and reports that it removed text.
func cutEnd(segments []Segment, limit int) ([]Segment, bool) {
	for index := range segments {
		text := segments[index].Text
		size := utf8.RuneCountInString(text)
		if size <= limit {
			limit -= size
			continue
		}
		end := stepForward(text, 0, limit)
		for end > 0 && splitsCharacter(text, end) {
			end = stepBack(text, end, 1)
		}
		if end == 0 && index > 0 {
			return segments[:index], true
		}
		segments[index].Text = text[:end]
		return segments[:index+1], true
	}
	return segments, false
}

// splitsCharacter reports that a cut at the offset separates parts of one displayed character.
func splitsCharacter(text string, at int) bool {
	next, _ := utf8.DecodeRuneInString(text[at:])
	skinTone := next >= '\U0001F3FB' && next <= '\U0001F3FF'
	return skinTone || continues(text[at:]) || strings.HasSuffix(text[:at], string(zeroWidthJoiner))
}

func join(segments []Segment) string {
	var text strings.Builder
	for _, segment := range segments {
		text.WriteString(segment.Text)
	}
	return text.String()
}
