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
	strongMark  = "**"
)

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
		text = withoutMarkdown(text)
	}
	return strings.TrimSpace(strings.Map(func(char rune) rune {
		if char == '\n' || char == '\r' || char == '\t' {
			return ' '
		}
		return char
	}, text))
}

// withoutMarkdown removes backticks and strong marks. It keeps a single * and _, which are frequent in code
// and in file names, and the ** of a path pattern.
func withoutMarkdown(text string) string {
	text = strings.ReplaceAll(text, "`", "")
	var clean strings.Builder
	at := 0
	for _, mark := range strongMarks(text) {
		clean.WriteString(text[at:mark])
		at = mark + len(strongMark)
	}
	clean.WriteString(text[at:])
	return clean.String()
}

// strongMarks returns the offset of each ** that is not a part of a path pattern, such as src/**/x. A **
// beside a slash is a strong mark only when its other mark is not beside a slash, as in **src/**.
func strongMarks(text string) []int {
	var marks []int
	open, openInPath := -1, false
	for at := 0; ; at += len(strongMark) {
		next := strings.Index(text[at:], strongMark)
		if next < 0 {
			break
		}
		at += next
		before, _ := utf8.DecodeLastRuneInString(text[:at])
		after, _ := utf8.DecodeRuneInString(text[at+len(strongMark):])
		if before == '/' && after == '/' {
			continue
		}
		inPath := before == '/' || after == '/'
		if !inPath {
			marks = append(marks, at)
		}
		closes := open >= 0 && !unicode.IsSpace(before)
		if openInPath && (inPath || unicode.IsLetter(after) || unicode.IsDigit(after)) {
			closes = false
		}
		if closes {
			if inPath {
				marks = append(marks, at)
			}
			if openInPath {
				marks = append(marks, open)
			}
			open = -1
			continue
		}
		if !unicode.IsSpace(after) {
			open, openInPath = at, inPath
		}
	}
	slices.Sort(marks)
	return marks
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
	return skinTone || continues(text[at:]) || strings.HasSuffix(text[:at], string(zeroWidthJoiner)) ||
		splitsFlag(text, at)
}

// splitsFlag reports that a cut at the offset separates the two regional indicators of one flag.
func splitsFlag(text string, at int) bool {
	if next, _ := utf8.DecodeRuneInString(text[at:]); !isRegionalIndicator(next) {
		return false
	}
	split := false
	for at > 0 {
		char, size := utf8.DecodeLastRuneInString(text[:at])
		if !isRegionalIndicator(char) {
			break
		}
		at -= size
		split = !split
	}
	return split
}

func isRegionalIndicator(char rune) bool {
	return char >= '\U0001F1E6' && char <= '\U0001F1FF'
}

func join(segments []Segment) string {
	var text strings.Builder
	for _, segment := range segments {
		text.WriteString(segment.Text)
	}
	return text.String()
}
