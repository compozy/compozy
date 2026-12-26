package searchtext

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// accents leaves out marks that spell a different letter, such as Japanese voicing and Indic vowels.
var accents = &unicode.RangeTable{R16: []unicode.Range16{
	{Lo: 0x0300, Hi: 0x036F, Stride: 1},
	{Lo: 0x1AB0, Hi: 0x1AFF, Stride: 1},
	{Lo: 0x1DC0, Hi: 0x1DFF, Stride: 1},
}}

// Fold returns text in lower case, without accents and in NFC form.
func Fold(text string) string {
	return norm.NFC.String(MatchKey(text))
}

// MatchKey returns the form that comparisons use. It is Fold without the final composition, so that
// a part of a text always has a key inside the key of that text.
//
// An ASCII character has no accent and never joins the text before it, so each ASCII run folds alone.
// A search folds thousands of messages, and most of their text is ASCII.
func MatchKey(text string) string {
	var key strings.Builder
	start := 0
	for pos := 0; pos < len(text); {
		c := text[pos]
		if c < utf8.RuneSelf && (c < 'A' || c > 'Z') {
			pos++
			continue
		}
		if key.Cap() == 0 {
			key.Grow(len(text))
		}
		key.WriteString(text[start:pos])
		if c < utf8.RuneSelf {
			key.WriteByte(c + ('a' - 'A'))
			pos++
		} else {
			end := pos + 1
			for end < len(text) && text[end] >= utf8.RuneSelf {
				end++
			}
			key.WriteString(strings.Map(foldRune, norm.NFD.String(text[pos:end])))
			pos = end
		}
		start = pos
	}
	if key.Cap() == 0 {
		return text
	}
	key.WriteString(text[start:])
	return key.String()
}

func foldRune(char rune) rune {
	if unicode.Is(accents, char) {
		return -1
	}
	char = unicode.ToLower(char)
	// A sigma at the end of a word has its own lower-case form.
	if char == 'ς' {
		return 'σ'
	}
	return char
}
