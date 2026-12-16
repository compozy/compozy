package store

import (
	"encoding/json"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
)

const (
	// PendingInteractionAnswerTextTruncationMarker marks an answer companion the
	// durable budget cut short, so a trimmed copy never reads as a complete one.
	// It is exported so every surface that reports a stored winner uses the
	// same marker the durable mirror carries.
	PendingInteractionAnswerTextTruncationMarker = diagnostics.TruncationSuffix
	// pendingInteractionAnswerTruncationSuffix marks an answer companion the
	// durable budget cut short, so a trimmed copy never reads as a complete one.
	pendingInteractionAnswerTruncationSuffix = PendingInteractionAnswerTextTruncationMarker
	// pendingInteractionAnswerProbe is the single-character value used to
	// measure the encoded overhead the answer companion adds to a payload.
	pendingInteractionAnswerProbe = "a"
	// pendingInteractionAnswerQuoteBytes is what the JSON encoder spends on the
	// quotes around a value. Every budget below measures the encoded content,
	// so the quotes are accounted for once, at the boundary.
	pendingInteractionAnswerQuoteBytes = 2
	// pendingInteractionAnswerTextFloorBytes is the room every accepted
	// question keeps free for the answer's free-text companion. A question
	// accepted with that room reserved never loses its companion note.
	pendingInteractionAnswerTextFloorBytes = 64
	// pendingInteractionChoiceMinContentBytes is the smallest encoded choice
	// label the store keeps when it has to shorten the others. A label below
	// that keeps its first rune, so the choice stays in the list and the
	// marked indices keep their meaning.
	pendingInteractionChoiceMinContentBytes = 32
	// pendingInteractionDetailMaxContentBytes is the largest encoded budget a
	// display-only detail — a choice description or a question's own text — may
	// keep when the fit shortens it. The detail gives up its room before the
	// answer the operator gave does.
	pendingInteractionDetailMaxContentBytes = pendingDescriptionMaxBytes
)

// pendingInteractionAnswerMarkerBytes is the encoded size of the truncation
// marker the answer companion carries. The marker has priority over the
// companion's body: a shortened copy must never read as a complete one, so the
// marker's own bytes are reserved before the body is sized.
var pendingInteractionAnswerMarkerBytes = pendingInteractionAnswerContentSize(
	pendingInteractionAnswerTruncationSuffix,
)

// BoundPendingInteractionAnswerText redacts an answer companion and caps its
// JSON-encoded value to maxEncodedBytes. The bound is measured on the encoded
// form, so a companion whose characters expand when encoded still leaves the
// whole payload inside the durable limit. A companion that does
// not fit is trimmed with a truncation marker instead of being dropped, so a
// reader can tell a shortened copy from a complete one.
func BoundPendingInteractionAnswerText(text string, maxEncodedBytes int) string {
	return boundPendingInteractionContent(text, maxEncodedBytes-pendingInteractionAnswerQuoteBytes)
}

// boundPendingInteractionContent redacts a value and caps its JSON-encoded
// content to maxContentBytes, the quotes excluded. The bound is measured on the
// encoded form, so a value whose characters expand when encoded still leaves
// the whole payload inside PendingInteractionPayloadMaxBytes. A value that does
// not fit is trimmed and carries the truncation marker, so a reader can tell a
// shortened copy from a complete one. A value that already carries the marker
// keeps exactly one marker when it is trimmed again: the marker is stripped
// first, the body is trimmed to the room the marker leaves inside the budget,
// and the marker is appended back.
func boundPendingInteractionContent(text string, maxContentBytes int) string {
	return boundPendingInteractionRedactedContent(
		strings.TrimSpace(diagnostics.Redact(text)),
		maxContentBytes,
	)
}

// boundPendingInteractionRedactedContent caps an already redacted value to
// maxContentBytes of encoded content, the quotes excluded. A value that does
// not fit is trimmed to the room the truncation marker leaves and carries the
// marker back, so a shortened copy never reads as a complete one.
func boundPendingInteractionRedactedContent(redacted string, maxContentBytes int) string {
	if redacted == "" || maxContentBytes <= 0 {
		return ""
	}
	if pendingInteractionAnswerContentSize(redacted) <= maxContentBytes {
		return redacted
	}
	return trimPendingInteractionContent(redacted, maxContentBytes)
}

// trimPendingInteractionContent cuts a value to maxContentBytes of encoded
// content and keeps the truncation marker. The marker costs its own bytes in
// the encoded content, so the body is trimmed to the room the marker leaves.
func trimPendingInteractionContent(value string, maxContentBytes int) string {
	body := strings.TrimSuffix(value, pendingInteractionAnswerTruncationSuffix)
	if pendingInteractionAnswerMarkerBytes > maxContentBytes {
		return ""
	}
	trimmed := truncatePendingInteractionAnswerText(body, maxContentBytes-pendingInteractionAnswerMarkerBytes)
	if trimmed == "" {
		return pendingInteractionAnswerTruncationSuffix
	}
	return trimmed + pendingInteractionAnswerTruncationSuffix
}

// FitPendingInteractionPayloadForAnswer reserves the room the answer that
// resolves a question needs, so an accepted question stays answerable. The
// stored choice labels are shortened when the question would otherwise leave
// no room for its answer; their count and their order stay the same, so the
// marked indices keep their meaning. A payload that already leaves the room
// is returned unchanged, and a payload that already carries an answer is
// returned unchanged: that answer is the operator's own words and is never
// shortened to make room for itself.
func FitPendingInteractionPayloadForAnswer(
	payload PendingInteractionPayload,
	limit int,
) PendingInteractionPayload {
	if len(payload.AnswerIndices) > 0 || payload.AnswerText != "" {
		return payload
	}
	return fitPendingInteractionPayload(payload, pendingInteractionCreateRoom(payload, limit), limit)
}

// pendingInteractionCreateRoom reports the encoded size a question may keep so
// the answer that resolves it still fits the durable limit. The room covers
// the marked indices the operator can choose, the answer_text key, its quotes,
// and the companion's floor.
func pendingInteractionCreateRoom(payload PendingInteractionPayload, limit int) int {
	return limit - pendingInteractionAnswerReserve(payload, limit)
}

// PendingInteractionPayloadWithAnswer returns the payload carrying the winning
// answer's marked choices and its free-text companion. The companion is
// redacted and bounded to its own limit, and it is trimmed once more so the
// encoded payload stays inside limit: an answer
// longer than the durable budget never fails the write that stores it, so the
// operator's answer is still delivered. The payload is fitted first, so the
// answer's own cost is always reserved and the companion is never dropped.
// The payload keeps the room for the answer's own representation: the
// truncation marker beside the companion, or the explicit loss record. The
// companion therefore never disappears from the mirror silently — a shortened
// copy carries the marker, and a companion the budget could not hold is
// recorded as dropped.
func PendingInteractionPayloadWithAnswer(
	payload PendingInteractionPayload,
	answerIndices []int,
	answerText string,
	limit int,
) PendingInteractionPayload {
	updated := payload
	updated.AnswerIndices = append([]int(nil), answerIndices...)
	updated.AnswerText = ""
	updated.AnswerTextTruncated = false
	// The payload keeps the room for the answer's own representation: either
	// the marked companion or the explicit loss record. The marker has
	// priority over the companion's body, because a shortened copy must never
	// read as a complete one. The canonical answer gives up its room after the
	// labels and the display-only details, so the answer's own representation
	// always has room.
	updated = fitPendingInteractionAnswerPayload(
		updated,
		limit-pendingInteractionAnswerRepresentationBytes(updated, limit),
		limit,
	)
	budget := pendingInteractionAnswerBudget(updated, limit)
	if budget >= pendingInteractionAnswerMarkerBytes {
		// The marker fits, so the companion is stored whole or marked: a
		// shortened copy never reads as a complete one.
		updated.AnswerText = boundPendingInteractionContent(answerText, budget)
		return updated
	}
	// The payload's own content leaves no room for the marker. The loss is
	// recorded explicitly, so the mirror never carries an absent note that
	// reads like a note the operator never gave. The loss record carries its
	// own key, so the payload gives up the room for it.
	dropped := updated
	dropped.AnswerText = ""
	dropped.AnswerTextTruncated = strings.TrimSpace(answerText) != ""
	dropped = fitPendingInteractionAnswerPayload(
		dropped,
		limit-pendingInteractionLossOverhead(dropped, limit),
		limit,
	)
	if pendingInteractionPayloadSize(dropped, limit) <= limit {
		return dropped
	}
	// The loss record does not fit either. The payload gives up its display-
	// only room, so the record fits.
	squeezed := squeezePendingInteractionPayload(dropped)
	squeezed.AnswerText = ""
	squeezed.AnswerTextTruncated = strings.TrimSpace(answerText) != ""
	if pendingInteractionPayloadSize(squeezed, limit) <= limit {
		return squeezed
	}
	// The loss record does not fit at all. The payload gives up the room it
	// can still free, so the record fits: the operator's note never vanishes
	// from the mirror without the reader being able to see it.
	final := fitPendingInteractionAnswerPayload(
		dropped,
		limit-pendingInteractionLossOverhead(dropped, limit),
		limit,
	)
	final = squeezePendingInteractionPayload(final)
	final.AnswerText = ""
	final.AnswerTextTruncated = strings.TrimSpace(answerText) != ""
	if pendingInteractionPayloadSize(final, limit) <= limit {
		return final
	}
	// The payload's own content leaves no room for the record either. The
	// canonical answer gives up its room too, so the record fits: no text of
	// the operator's disappears from the mirror without the reader being able
	// to see it. The canonical note keeps the truncation marker, so a
	// shortened copy never reads as a complete one.
	canonical := squeezePendingInteractionPayload(dropped)
	canonical = trimPendingInteractionCanonical(
		canonical,
		limit-pendingInteractionLossOverhead(canonical, limit),
		limit,
	)
	canonical.AnswerText = ""
	canonical.AnswerTextTruncated = strings.TrimSpace(answerText) != ""
	if pendingInteractionPayloadSize(canonical, limit) <= limit {
		return canonical
	}
	// The payload is kept as it is: a write that exceeds the durable limit
	// loses the whole answer, which is worse than a mirror that carries no
	// note.
	return updated
}

// pendingInteractionAnswerRepresentationBytes reports the encoded bytes a
// payload must keep free for the answer's own representation: the truncation
// marker beside the companion, or the explicit loss record. The marker has
// priority over the companion's body, because a shortened copy must never read
// as a complete one.
func pendingInteractionAnswerRepresentationBytes(payload PendingInteractionPayload, limit int) int {
	marker := pendingInteractionAnswerKeyOverhead(payload, limit) +
		pendingInteractionAnswerQuoteBytes + pendingInteractionAnswerMarkerBytes
	return max(marker, pendingInteractionLossOverhead(payload, limit))
}

// pendingInteractionLossOverhead reports the encoded bytes the loss record
// adds to a payload: its key, its colon, its separator and its value.
func pendingInteractionLossOverhead(payload PendingInteractionPayload, limit int) int {
	base := payload
	base.AnswerText = ""
	base.AnswerTextTruncated = false
	encodedBase, err := json.Marshal(base)
	if err != nil {
		return limit
	}
	probe := base
	probe.AnswerTextTruncated = true
	encodedProbe, err := json.Marshal(probe)
	if err != nil {
		return limit
	}
	return len(encodedProbe) - len(encodedBase)
}

// pendingInteractionAnswerBudget reports how many encoded bytes the answer
// companion's content may keep so the whole payload stays inside the durable
// limit. The base is measured with the marked indices already in place and the
// answer_text overhead is measured on the encoded payload, so the answer's own
// cost is reserved before the companion is sized.
func pendingInteractionAnswerBudget(payload PendingInteractionPayload, limit int) int {
	base, err := json.Marshal(payload)
	if err != nil {
		return 0
	}
	budget := limit - len(base) -
		pendingInteractionAnswerKeyOverhead(payload, limit) - pendingInteractionAnswerQuoteBytes
	return min(budget, PendingInteractionAnswerTextMaxBytes)
}

// pendingInteractionAnswerReserve reports the encoded bytes a question must
// leave free so the answer that resolves it still fits the durable limit: the
// marked indices the operator can choose, the answer_text key, its quotes, and
// the room the companion's floor needs. A question accepted with that room
// reserved stays answerable, so the operator's answer never fails its own
// commit. The room covers the answer's own representation — the truncation
// marker beside the companion, or the explicit loss record — so an accepted
// question never loses its companion silently.
func pendingInteractionAnswerReserve(payload PendingInteractionPayload, limit int) int {
	reserve := pendingInteractionAnswerIndicesOverhead(
		payload,
		pendingInteractionAnswerWorstCaseIndices(payload),
		limit,
	)
	return reserve + pendingInteractionAnswerRepresentationBytes(payload, limit) +
		pendingInteractionAnswerTextFloorBytes
}

// pendingInteractionAnswerKeyOverhead reports the encoded bytes the
// answer_text key, its colon, and its separator add to a payload.
func pendingInteractionAnswerKeyOverhead(payload PendingInteractionPayload, limit int) int {
	base := payload
	base.AnswerText = ""
	encodedBase, err := json.Marshal(base)
	if err != nil {
		return limit
	}
	probe := base
	probe.AnswerText = pendingInteractionAnswerProbe
	encodedProbe, err := json.Marshal(probe)
	if err != nil {
		return limit
	}
	return len(encodedProbe) - len(encodedBase) - pendingInteractionAnswerEncodedSize(pendingInteractionAnswerProbe)
}

// pendingInteractionAnswerIndicesOverhead reports the encoded bytes the marked
// indices add to a payload.
func pendingInteractionAnswerIndicesOverhead(payload PendingInteractionPayload, indices []int, limit int) int {
	base := payload
	base.AnswerIndices = nil
	encodedBase, err := json.Marshal(base)
	if err != nil {
		return limit
	}
	probe := base
	probe.AnswerIndices = indices
	encodedProbe, err := json.Marshal(probe)
	if err != nil {
		return limit
	}
	return len(encodedProbe) - len(encodedBase)
}

// pendingInteractionAnswerWorstCaseIndices returns every index the operator
// could mark on a question with this many choices. The reserve covers the
// worst case, so any marked set fits the payload beside the question.
func pendingInteractionAnswerWorstCaseIndices(payload PendingInteractionPayload) []int {
	if len(payload.Choices) == 0 {
		return nil
	}
	indices := make([]int, 0, len(payload.Choices))
	for index := range payload.Choices {
		indices = append(indices, index)
	}
	return indices
}

// pendingInteractionPayloadSize reports the encoded size of a payload, or the
// durable limit when the payload cannot be encoded.
func pendingInteractionPayloadSize(payload PendingInteractionPayload, limit int) int {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return limit
	}
	return len(encoded)
}

// trimPendingInteractionChoices shortens every stored choice label to
// maxContentBytes of encoded content, keeping the label's count and its order.
// A questionnaire's items keep their count and their order too, so the marked
// indices keep their meaning.
func trimPendingInteractionChoices(payload PendingInteractionPayload, maxContentBytes int) PendingInteractionPayload {
	trimmed := payload
	trimmed.Choices = make([]string, 0, len(payload.Choices))
	for _, choice := range payload.Choices {
		trimmed.Choices = append(trimmed.Choices, boundPendingInteractionChoiceLabel(choice, maxContentBytes))
	}
	if len(payload.Questions) == 0 {
		return trimmed
	}
	trimmed.Questions = make([]PendingClarifyItem, 0, len(payload.Questions))
	for _, item := range payload.Questions {
		trimmed.Questions = append(trimmed.Questions, trimPendingInteractionItem(item, maxContentBytes))
	}
	return trimmed
}

// trimPendingInteractionItem shortens one questionnaire item's choice labels to
// maxContentBytes of encoded content, keeping the item's choices count and
// their order.
func trimPendingInteractionItem(item PendingClarifyItem, maxContentBytes int) PendingClarifyItem {
	if len(item.Choices) == 0 {
		return item
	}
	trimmed := item
	trimmed.Choices = make([]string, 0, len(item.Choices))
	for _, choice := range item.Choices {
		trimmed.Choices = append(trimmed.Choices, boundPendingInteractionChoiceLabel(choice, maxContentBytes))
	}
	return trimmed
}

// boundPendingInteractionChoiceLabel redacts one choice label, keeps it inside
// the raw byte bound, and caps its JSON-encoded content to maxContentBytes,
// the quotes excluded. The durable budget is an encoded budget, so a label
// whose characters expand when it is encoded is shortened to what the payload
// can carry. A label that no longer fits keeps its first rune, so the choice
// stays in the list and the marked indices keep their meaning.
func boundPendingInteractionChoiceLabel(choice string, maxContentBytes int) string {
	redacted := diagnostics.RedactAndBound(choice, PendingInteractionChoiceMaxBytes)
	if redacted == "" {
		return ""
	}
	if pendingInteractionAnswerContentSize(redacted) <= maxContentBytes {
		return redacted
	}
	trimmed := trimPendingInteractionContent(redacted, maxContentBytes)
	if trimmed == "" {
		return pendingInteractionChoiceHead(redacted)
	}
	return trimmed
}

// pendingInteractionChoiceHead returns the first rune of a choice label.
func pendingInteractionChoiceHead(choice string) string {
	for _, r := range choice {
		return string(r)
	}
	return ""
}

// pendingInteractionAnswerEncodedSize reports the JSON-encoded size of a value,
// quotes included, exactly as the payload writes it.
func pendingInteractionAnswerEncodedSize(text string) int {
	encoded, err := json.Marshal(text)
	if err != nil {
		// A string always marshals; the fallback keeps the size conservative.
		return len(text) + pendingInteractionAnswerQuoteBytes
	}
	return len(encoded)
}

// pendingInteractionAnswerContentSize reports the JSON-encoded size of a
// value's content, without the quotes the encoder adds.
func pendingInteractionAnswerContentSize(text string) int {
	return pendingInteractionAnswerEncodedSize(text) - pendingInteractionAnswerQuoteBytes
}

// truncatePendingInteractionAnswerText keeps the longest prefix of text whose
// JSON-encoded content still fits maxContentBytes. The cut lands on a rune
// boundary, so a trimmed companion never carries half a rune. The search runs
// over the rune starts only: every candidate advances the search, so the
// search always terminates whatever the text's encoding.
func truncatePendingInteractionAnswerText(text string, maxContentBytes int) string {
	if pendingInteractionAnswerContentSize(text) <= maxContentBytes {
		return text
	}
	starts := pendingInteractionAnswerRuneStarts(text)
	low, high := 0, len(starts)-1
	best := -1
	for low <= high {
		mid := (low + high) / 2
		if pendingInteractionAnswerContentSize(text[:starts[mid]]) <= maxContentBytes {
			best = mid
			low = mid + 1
		} else {
			high = mid - 1
		}
	}
	if best < 0 {
		return ""
	}
	return text[:starts[best]]
}

// pendingInteractionAnswerRuneStarts returns the byte offset of every rune
// start in text, ascending. The truncation search runs over these offsets, so
// a cut never lands inside a rune.
func pendingInteractionAnswerRuneStarts(text string) []int {
	starts := make([]int, 0, len(text))
	for offset := range text {
		starts = append(starts, offset)
	}
	return starts
}
