package searchtext

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const zeroWidthJoiner = '\u200d'

// Segment is one part of a text. Hit marks a part that matches a term.
type Segment struct {
	Text string
	Hit  bool
}

type span struct{ start, end int }

// Segments splits text at its matches. The joined segments equal text, or a cut of at most limit
// characters around the first match when limit is positive and text is longer.
func Segments(text string, terms []Term, limit int) []Segment {
	hits := textSpans(text, keySpans(MatchKey(text), terms))
	start, end := window(text, hits, limit)
	var segments []Segment
	at := start
	for _, hit := range hits {
		if hit.end <= start {
			continue
		}
		if hit.start >= end {
			break
		}
		from, to := max(hit.start, start), min(hit.end, end)
		segments = appendSegment(segments, text[at:from], false)
		segments = appendSegment(segments, text[from:to], true)
		at = to
	}
	return appendSegment(segments, text[at:end], false)
}

func appendSegment(segments []Segment, text string, hit bool) []Segment {
	if text == "" {
		return segments
	}
	return append(segments, Segment{Text: text, Hit: hit})
}

// keySpans returns the matches in key, sorted and without overlap.
func keySpans(key string, terms []Term) []span {
	var found []span
	for _, term := range terms {
		needle := MatchKey(term.Text)
		if needle == "" {
			continue
		}
		for at := 0; ; {
			next := strings.Index(key[at:], needle)
			if next < 0 {
				break
			}
			start := at + next
			at = start + len(needle)
			found = append(found, span{start: start, end: at})
		}
	}
	slices.SortFunc(found, func(a, b span) int { return cmp.Compare(a.start, b.start) })
	merged := found[:0]
	for _, next := range found {
		if last := len(merged) - 1; last >= 0 && next.start <= merged[last].end {
			merged[last].end = max(merged[last].end, next.end)
			continue
		}
		merged = append(merged, next)
	}
	return merged
}

// textSpans maps spans of the match key to text. A folded character can have another byte length,
// so it walks both forms together and marks each character that a key span touches.
func textSpans(text string, keys []span) []span {
	var spans []span
	keyAt, hit := 0, false
	for at := 0; at < len(text) && (len(keys) > 0 || hit); {
		size, keySize := cluster(text[at:])
		keyEnd := keyAt + keySize
		for len(keys) > 0 && keys[0].end <= keyAt {
			keys = keys[1:]
		}
		touched := keySize > 0 && len(keys) > 0 && keys[0].start < keyEnd
		hit = touched || hit && continues(text[at:])
		if hit {
			if last := len(spans) - 1; last >= 0 && spans[last].end == at {
				spans[last].end = at + size
			} else {
				spans = append(spans, span{start: at, end: at + size})
			}
		}
		at += size
		keyAt = keyEnd
	}
	return spans
}

// cluster measures the first character of text with its combining marks, and its match key.
func cluster(text string) (size, keySize int) {
	if text[0] < utf8.RuneSelf && (len(text) == 1 || text[1] < utf8.RuneSelf) {
		return 1, 1
	}
	size = norm.NFD.NextBoundaryInString(text, true)
	return size, len(MatchKey(text[:size]))
}

// continues reports that text starts with a mark or joiner that belongs to the character before it.
func continues(text string) bool {
	char, _ := utf8.DecodeRuneInString(text)
	return char == zeroWidthJoiner || unicode.Is(unicode.M, char)
}

func window(text string, hits []span, limit int) (start, end int) {
	if limit <= 0 || utf8.RuneCountInString(text) <= limit {
		return 0, len(text)
	}
	if len(hits) > 0 {
		hit := hits[0]
		spare := max(0, limit-utf8.RuneCountInString(text[hit.start:hit.end]))
		start = stepBack(text, hit.start, spare/2)
	}
	end = stepForward(text, start, limit)
	start = stepBack(text, start, limit-utf8.RuneCountInString(text[start:end]))
	for start < end && splitsCharacter(text, start) {
		start = stepForward(text, start, 1)
	}
	for start < end && end < len(text) && splitsCharacter(text, end) {
		end = stepBack(text, end, 1)
	}
	return start, end
}

func stepBack(text string, at, count int) int {
	for ; count > 0 && at > 0; count-- {
		_, size := utf8.DecodeLastRuneInString(text[:at])
		at -= size
	}
	return at
}

func stepForward(text string, at, count int) int {
	for ; count > 0 && at < len(text); count-- {
		_, size := utf8.DecodeRuneInString(text[at:])
		at += size
	}
	return at
}
