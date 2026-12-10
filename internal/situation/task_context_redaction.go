package situation

import (
	"strings"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/actor"
)

func safeExecutionContextText(value string, limit int) string {
	return truncateUTF8Bytes(actor.RedactClaimTokens(singleLine(value)), limit)
}

func truncateUTF8Bytes(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if len(value) <= limit {
		return value
	}
	if limit <= len("...") {
		return strings.Repeat(".", limit)
	}
	cut := limit - len("...")
	for cut > 0 && !utf8.ValidString(value[:cut]) {
		cut--
	}
	return strings.TrimSpace(value[:cut]) + "..."
}
