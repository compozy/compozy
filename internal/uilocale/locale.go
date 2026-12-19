// Package uilocale selects presentation text for server-rendered pages and panels.
package uilocale

import (
	"net/http"

	"golang.org/x/text/language"
)

// Locale is a request-local choice. Its zero value selects English.
type Locale string

const (
	English    Locale = "en"
	Portuguese Locale = "pt-BR"
)

var supported = language.NewMatcher([]language.Tag{language.English, language.BrazilianPortuguese})

// FromRequest selects the best supported browser language, with English as the fallback.
func FromRequest(r *http.Request) Locale {
	_, index := language.MatchStrings(supported, r.Header.Get("Accept-Language"))
	if index == 1 {
		return Portuguese
	}
	return English
}

// Text selects one of two authored strings. It does not inspect dynamic values.
func (l Locale) Text(english, portuguese string) string {
	if l == Portuguese {
		return portuguese
	}
	return english
}
