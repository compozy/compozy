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
	plain := asciiRun(text)
	if plain == len(text) {
		return strings.ToLower(text)
	}
	var key strings.Builder
	key.Grow(len(text))
	for text != "" {
		key.WriteString(strings.ToLower(text[:plain]))
		text = text[plain:]
		other := strings.IndexFunc(text, func(char rune) bool { return char < utf8.RuneSelf })
		if other < 0 {
			other = len(text)
		}
		key.WriteString(strings.Map(foldRune, norm.NFD.String(text[:other])))
		text = text[other:]
		plain = asciiRun(text)
	}
	return key.String()
}

func asciiRun(text string) int {
	for index := range len(text) {
		if text[index] >= utf8.RuneSelf {
			return index
		}
	}
	return len(text)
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
