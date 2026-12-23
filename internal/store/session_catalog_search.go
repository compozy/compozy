package store

import (
	"strings"

	"github.com/compozy/compozy/internal/searchtext"
)

// SessionCatalogSearchTerm is one word or phrase that a session must match in any searched field.
type SessionCatalogSearchTerm struct {
	// Key is the searchtext.MatchKey form of the term.
	Key string `json:"key"`
	// Number holds the digits that can match a pull request number, typed with or without "#".
	Number string `json:"number"`
}

// ParseSessionCatalogSearch splits a catalog search into the terms that stored and live rows share.
func ParseSessionCatalogSearch(search string) []SessionCatalogSearchTerm {
	words := searchtext.Words(search)
	if len(words) == 0 {
		return nil
	}
	terms := make([]SessionCatalogSearchTerm, 0, len(words))
	for _, word := range words {
		term := SessionCatalogSearchTerm{Key: searchtext.MatchKey(word.Text)}
		if digits := strings.TrimPrefix(term.Key, "#"); strings.Trim(digits, "0123456789") == "" {
			term.Number = digits
		}
		terms = append(terms, term)
	}
	return terms
}
