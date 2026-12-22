package overview

import (
	"math"
	"strconv"
	"strings"

	"github.com/compozy/compozy/sdk/go/panel"
)

const (
	localeEnglish    = "en"
	localePortuguese = "pt-BR"
)

// locale is the interface language of one page with its catalog. It never changes the authored
// text. The catalog holds the spec_overview domain of the extension messages.
type locale struct {
	code     string
	messages *panel.Messages
}

// pageLocale selects the interface language from the BCP 47 tag of the authored text.
// Every Portuguese tag uses Brazilian Portuguese. Other tags use English.
func pageLocale(tag string, messages *panel.Messages) locale {
	primary, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(tag)), "-")
	if primary == "pt" {
		return locale{code: localePortuguese, messages: messages}
	}
	return locale{code: localeEnglish, messages: messages}
}

func (l locale) text(key string) string {
	return l.messages.Text(l.code, key)
}

// count selects the plural form of key for n and formats n into its {count} input.
// A key with a "_one" variant uses it for the singular category of the language.
func (l locale) count(key string, n int) string {
	return l.messages.Format(l.code, l.pluralKey(key, n), map[string]any{"count": l.integer(n)})
}

func (l locale) pluralKey(key string, n int) string {
	if l.singular(n) {
		return key + "_one"
	}
	return key
}

// singular follows the CLDR cardinal rule "one" for integers. Portuguese counts zero as one.
func (l locale) singular(n int) bool {
	if l.code == localePortuguese {
		return n == 0 || n == 1
	}
	return n == 1
}

func (l locale) format(key string, values map[string]any) string {
	return l.messages.Format(l.code, key, values)
}

// number formats a value with the separators of the language and at most two decimals.
func (l locale) number(value float64) string {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return strconv.FormatFloat(value, 'g', -1, 64)
	}
	raw := strconv.FormatFloat(math.Round(value*100)/100, 'f', -1, 64)
	whole, fraction, decimal := strings.Cut(raw, ".")
	parsed, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return raw
	}
	out := l.group(parsed)
	if whole == "-0" {
		out = "-0"
	}
	if decimal {
		separator := "."
		if l.code == localePortuguese {
			separator = ","
		}
		out += separator + fraction
	}
	return out
}

// integer formats a count with the separators of the language.
func (l locale) integer(n int) string {
	return l.group(int64(n))
}

// group writes n with a thousands separator: "12,063" in English and "12.063" in Portuguese.
func (l locale) group(n int64) string {
	separator := ","
	if l.code == localePortuguese {
		separator = "."
	}
	digits := strconv.FormatInt(n, 10)
	sign := ""
	if n < 0 {
		sign, digits = "-", digits[1:]
	}
	var out strings.Builder
	for i, digit := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			out.WriteString(separator)
		}
		out.WriteRune(digit)
	}
	return sign + out.String()
}

// layers lists the non-zero test counts by layer, such as "18 unit · 7 integration".
func (l locale) layers(c TestCount) string {
	var parts []string
	for _, layer := range []struct {
		key   string
		count int
	}{
		{"spec_overview_layer_unit", c.Unit},
		{"spec_overview_layer_integration", c.Integration},
		{"spec_overview_layer_e2e", c.EndToEnd},
	} {
		if layer.count > 0 {
			parts = append(parts, l.count(layer.key, layer.count))
		}
	}
	return strings.Join(parts, " · ")
}
