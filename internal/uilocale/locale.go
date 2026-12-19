// Package uilocale selects presentation text for server-rendered pages and panels.
package uilocale

import (
	"fmt"
	"net/http"
	"sync"

	"golang.org/x/text/language"
	"golang.org/x/text/message"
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

var portuguesePrinter = sync.OnceValue(func() *message.Printer {
	return message.NewPrinter(language.BrazilianPortuguese)
})

// Sprintf formats display numbers without changing IDs, raw values or protocol fields.
func (l Locale) Sprintf(pattern string, values ...any) string {
	if l == Portuguese {
		return portuguesePrinter().Sprintf(pattern, values...)
	}
	return fmt.Sprintf(pattern, values...)
}
