package store

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/diagnostics"
)

// pendingInteractionAnswerTruncationSuffix marks an answer companion the
// durable budget cut short, so a trimmed copy never reads as a complete one.
const pendingInteractionAnswerTruncationSuffix = diagnostics.TruncationSuffix

// pendingInteractionAnswerProbe is the single-character value used to measure
// the encoded overhead the answer companion adds to a payload.
const pendingInteractionAnswerProbe = "a"

// BoundPendingInteractionAnswerText redacts an answer companion and caps its
// JSON-encoded value to maxEncodedBytes. The bound is measured on the encoded
// form, so a companion whose characters expand when encoded still leaves the
// whole payload inside PendingInteractionPayloadMaxBytes. A companion that does
// not fit is trimmed with a truncation marker instead of being dropped, so a
// reader can tell a shortened copy from a complete one.
func BoundPendingInteractionAnswerText(text string, maxEncodedBytes int) string {
	redacted := strings.TrimSpace(diagnostics.Redact(text))
	if redacted == "" || maxEncodedBytes <= 0 {
		return ""
	}
	if pendingInteractionAnswerEncodedSize(redacted) <= maxEncodedBytes {
		return redacted
	}
	// An already-trimmed companion keeps its marker: a second bound must not
	// stack a second marker on the same value.
	marked := strings.HasSuffix(redacted, pendingInteractionAnswerTruncationSuffix)
	budget := maxEncodedBytes
	if !marked {
		budget -= len(pendingInteractionAnswerTruncationSuffix)
	}
	if budget <= 0 {
		return ""
	}
	trimmed := truncatePendingInteractionAnswerText(redacted, budget)
	if marked {
		return trimmed
	}
	if trimmed == "" {
		return ""
	}
	return trimmed + pendingInteractionAnswerTruncationSuffix
}

// PendingInteractionPayloadWithAnswer returns the payload carrying the winning
// answer's marked choices and its free-text companion. The companion is
// redacted and bounded to its own limit, and it is trimmed once more so the
// encoded payload stays inside PendingInteractionPayloadMaxBytes: an answer
// longer than the durable budget never fails the write that stores it, so the
// operator's answer is still delivered.
func PendingInteractionPayloadWithAnswer(
	payload PendingInteractionPayload,
	answerIndices []int,
	answerText string,
) PendingInteractionPayload {
	updated := payload
	updated.AnswerIndices = append([]int(nil), answerIndices...)
	updated.AnswerText = ""
	budget := pendingInteractionAnswerBudget(updated)
	if budget <= 0 {
		return updated
	}
	updated.AnswerText = BoundPendingInteractionAnswerText(answerText, budget)
	return updated
}

// pendingInteractionAnswerBudget reports how many encoded bytes the answer
// companion's value may keep so the whole payload stays inside the durable
// limit. The overhead is measured on the encoded payload, so it accounts for
// the key and the separator the encoder adds.
func pendingInteractionAnswerBudget(payload PendingInteractionPayload) int {
	base, err := json.Marshal(payload)
	if err != nil {
		return 0
	}
	probe := payload
	probe.AnswerText = pendingInteractionAnswerProbe
	probed, err := json.Marshal(probe)
	if err != nil {
		return 0
	}
	overhead := len(probed) - len(base) - pendingInteractionAnswerEncodedSize(pendingInteractionAnswerProbe)
	budget := PendingInteractionPayloadMaxBytes - len(base) - overhead
	if budget > PendingInteractionAnswerTextMaxBytes {
		budget = PendingInteractionAnswerTextMaxBytes
	}
	return budget
}

// pendingInteractionAnswerEncodedSize reports the JSON-encoded size of an
// answer companion value, quotes included, exactly as the payload writes it.
func pendingInteractionAnswerEncodedSize(text string) int {
	encoded, err := json.Marshal(text)
	if err != nil {
		// A string always marshals; the fallback keeps the size conservative.
		return len(text) + 2
	}
	return len(encoded)
}

// truncatePendingInteractionAnswerText keeps the longest prefix of text whose
// JSON-encoded form still fits maxEncodedBytes. The cut lands on a rune
// boundary, so a trimmed companion never carries half a rune.
func truncatePendingInteractionAnswerText(text string, maxEncodedBytes int) string {
	if pendingInteractionAnswerEncodedSize(text) <= maxEncodedBytes {
		return text
	}
	low, high := 0, len(text)
	for low < high {
		mid := (low + high + 1) / 2
		cut := pendingInteractionAnswerRuneBoundary(text, mid)
		if pendingInteractionAnswerEncodedSize(text[:cut]) <= maxEncodedBytes {
			low = cut
		} else {
			high = cut - 1
		}
	}
	return text[:low]
}

// pendingInteractionAnswerRuneBoundary returns the largest index at or below
// limit that starts a UTF-8 rune.
func pendingInteractionAnswerRuneBoundary(text string, limit int) int {
	if limit >= len(text) {
		return len(text)
	}
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return limit
}
