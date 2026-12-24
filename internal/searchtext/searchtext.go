// Package searchtext owns the word rules of session search: how a query splits into terms,
// how text folds before a comparison, and which parts of a text match.
package searchtext

import (
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ErrInvalidText reports a query that is not valid UTF-8.
var ErrInvalidText = errors.New("searchtext: query is not valid UTF-8")

var filterKeys = []string{"from", "project", "agent", "before", "after", "is", "file", "cmd"}

// Term is one word or one quoted phrase. Text is folded.
type Term struct {
	Text   string
	Phrase bool
}

// Filter is one key:value pair. Key is lower case and Value is the text as typed, empty when absent.
type Filter struct {
	Key   string
	Value string
}

// Query is a parsed search in the order that the user typed it.
type Query struct {
	Terms   []Term
	Filters []Filter
}

// Parse splits raw into terms and filters. A quote without its pair and an unknown key are normal text.
func Parse(raw string) (Query, error) {
	if !utf8.ValidString(raw) {
		return Query{}, ErrInvalidText
	}
	return parse(raw, true), nil
}

// Words splits raw into terms and reads filters as normal text.
func Words(raw string) []Term {
	return parse(raw, false).Terms
}

func parse(raw string, filters bool) Query {
	var query Query
	for {
		raw = strings.TrimLeftFunc(raw, unicode.IsSpace)
		if raw == "" {
			return query
		}
		if filters {
			if key, value, ok := cutFilterKey(raw); ok {
				value, _, raw = nextToken(value)
				if value == `""` {
					value = ""
				}
				query.Filters = append(query.Filters, Filter{Key: key, Value: value})
				continue
			}
		}
		token, phrase, rest := nextToken(raw)
		raw = rest
		if text := Fold(token); text != "" {
			query.Terms = append(query.Terms, Term{Text: text, Phrase: phrase})
		}
	}
}

func cutFilterKey(text string) (key, rest string, ok bool) {
	key, rest, ok = strings.Cut(text, ":")
	key = strings.ToLower(key)
	return key, rest, ok && slices.Contains(filterKeys, key)
}

// nextToken opens a phrase only at the start of a token, so that a quote inside a word stays literal.
func nextToken(text string) (token string, phrase bool, rest string) {
	if quoted, ok := strings.CutPrefix(text, `"`); ok {
		inner, tail, paired := strings.Cut(quoted, `"`)
		if paired && strings.TrimSpace(inner) != "" {
			return inner, true, tail
		}
	}
	end := strings.IndexFunc(text, unicode.IsSpace)
	if end < 0 {
		end = len(text)
	}
	return text[:end], false, text[end:]
}
