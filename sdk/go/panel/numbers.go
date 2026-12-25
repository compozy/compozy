package panel

import (
	"strconv"
	"strings"
)

// FormatCount formats an integer for a panel label. Keep numeric fields unchanged.
func FormatCount(locale string, count int64) string {
	return formatNumber(locale, strconv.FormatInt(count, 10))
}

// FormatCost formats a cost with two decimals, without changing its currency.
func FormatCost(locale string, value float64) string {
	return formatNumber(locale, strconv.FormatFloat(value, 'f', 2, 64))
}

func formatNumber(locale, raw string) string {
	if locale != "pt-BR" {
		return raw
	}
	whole, fraction, decimal := strings.Cut(raw, ".")
	digits, negative := strings.CutPrefix(whole, "-")
	var out strings.Builder
	if negative {
		out.WriteByte('-')
	}
	for i := 0; i < len(digits); i++ {
		if i > 0 && (len(digits)-i)%3 == 0 {
			out.WriteByte('.')
		}
		out.WriteByte(digits[i])
	}
	if decimal {
		out.WriteByte(',')
		out.WriteString(fraction)
	}
	return out.String()
}
