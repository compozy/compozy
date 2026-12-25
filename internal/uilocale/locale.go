// Package uilocale selects presentation text for server-rendered pages.
package uilocale

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/text/language"
	"golang.org/x/text/message"

	"github.com/compozy/compozy/packages/i18n"
)

// Locale is a request-local choice. Its zero value selects the base language.
type Locale string

const (
	English    Locale = "en"
	Portuguese Locale = "pt-BR"
)

type catalog struct {
	locales  []Locale
	matcher  language.Matcher
	messages map[Locale]map[string]string
}

// The assets are immutable. Keep decoding off the startup path for non-HTTP commands.
var messages = sync.OnceValue(func() *catalog {
	c, err := readCatalog(i18n.Native)
	if err != nil {
		panic(fmt.Errorf("load embedded UI messages: %w", err))
	}
	return c
})

func readCatalog(files fs.FS) (*catalog, error) {
	var registry struct {
		Base  Locale
		Names map[Locale]string
	}
	data, err := fs.ReadFile(files, "src/locale-registry.json")
	if err != nil {
		return nil, fmt.Errorf("read locale registry: %w", err)
	}
	if err := json.Unmarshal(data, &registry); err != nil {
		return nil, fmt.Errorf("decode locale registry: %w", err)
	}
	if registry.Names[registry.Base] == "" {
		return nil, fmt.Errorf("missing base locale %q", registry.Base)
	}
	delete(registry.Names, registry.Base)
	locales := append([]Locale{registry.Base}, slices.Sorted(maps.Keys(registry.Names))...)
	tags := make([]language.Tag, len(locales))
	labels := make(map[Locale]map[string]string, len(locales))
	for index, locale := range locales {
		tag, err := language.Parse(string(locale))
		if err != nil {
			return nil, fmt.Errorf("parse locale %q: %w", locale, err)
		}
		tags[index] = tag
		labels[locale] = make(map[string]string)
	}
	paths, err := fs.Glob(files, "messages/native_*/*.json")
	if err != nil {
		return nil, fmt.Errorf("list native messages: %w", err)
	}
	for _, file := range paths {
		locale := Locale(strings.TrimSuffix(path.Base(file), ".json"))
		if labels[locale] == nil {
			return nil, fmt.Errorf("unknown locale for %s", file)
		}
		raw, err := fs.ReadFile(files, file)
		if err != nil {
			return nil, fmt.Errorf("read native messages %s: %w", file, err)
		}
		entries := labels[locale]
		if err := json.Unmarshal(raw, &entries); err != nil {
			return nil, fmt.Errorf("decode native messages %s: %w", file, err)
		}
	}
	return &catalog{locales: locales, matcher: language.NewMatcher(tags), messages: labels}, nil
}

// FromRequest selects the best supported language without changing the process locale.
func FromRequest(r *http.Request) Locale {
	c := messages()
	_, index := language.MatchStrings(c.matcher, r.Header.Get("Accept-Language"))
	return c.locales[index]
}

// Tag returns the supported language tag for HTML and Content-Language.
func (l Locale) Tag() string {
	c := messages()
	if _, ok := c.messages[l]; ok {
		return string(l)
	}
	return string(c.locales[0])
}

// Text selects a label by semantic key. Unknown locales use the base language.
func (l Locale) Text(key string) string {
	return l.TextOr(key, key)
}

// TextOr preserves an unrecognized message from a versioned service.
func (l Locale) TextOr(key, fallback string) string {
	c := messages()
	if value, ok := c.messages[l][key]; ok {
		return value
	}
	if value, ok := c.messages[c.locales[0]][key]; ok {
		return value
	}
	return fallback
}

// Format inserts named values in a single pass. Values can contain braces.
func (l Locale) Format(key string, values map[string]string) string {
	pairs := make([]string, 0, 2*len(values))
	for name, value := range values {
		pairs = append(pairs, "{"+name+"}", value)
	}
	return strings.NewReplacer(pairs...).Replace(l.Text(key))
}

// Number formats a display count. Identifiers and form values keep their original spelling.
func (l Locale) Number(value int64) string {
	if l == Portuguese {
		return message.NewPrinter(language.BrazilianPortuguese).Sprintf("%d", value)
	}
	return strconv.FormatInt(value, 10)
}
