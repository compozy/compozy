package store

import (
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
)

// fitPendingInteractionPayload shortens the stored choice labels until the
// payload fits target bytes of encoded value. The count and the order of the
// choices stay the same, so the marked indices keep their meaning. A payload
// without choices keeps the labels it has. A questionnaire's items carry their
// labels, so they are shortened too: the item count and the item order stay
// the same, so the marked indices keep their meaning. The display-only
// details — the choice descriptions and the question's own text — are
// shortened last: they enrich the choice the operator sees, while the answer
// the operator gave comes first.
func fitPendingInteractionPayload(payload PendingInteractionPayload, target int, limit int) PendingInteractionPayload {
	if pendingInteractionPayloadSize(payload, limit) <= target {
		return payload
	}
	if len(payload.Choices) == 0 && len(payload.Questions) == 0 {
		return payload
	}
	low, high := pendingInteractionChoiceMinContentBytes, PendingInteractionChoiceMaxBytes
	best := payload
	if len(payload.Choices) > 0 || len(payload.Questions) > 0 {
		best = trimPendingInteractionChoices(payload, pendingInteractionChoiceMinContentBytes)
		for low <= high {
			mid := (low + high + 1) / 2
			candidate := trimPendingInteractionChoices(payload, mid)
			if pendingInteractionPayloadSize(candidate, limit) <= target {
				best = candidate
				low = mid + 1
			} else {
				high = mid - 1
			}
		}
		if pendingInteractionPayloadSize(best, limit) <= target {
			return best
		}
	}
	shortened := trimPendingInteractionDetails(best, target, limit)
	if pendingInteractionPayloadSize(shortened, limit) <= target {
		return shortened
	}
	return shortened
}

// trimPendingInteractionCanonical shortens the canonical answer's own texts
// until the payload fits target bytes of encoded value. The canonical answer
// is the payload's irreducible floor — the winning note and every
// questionnaire item's note are the operator's own words — so it gives up its
// room last, and every shortened text carries the truncation marker: a
// shortened canonical never reads as a complete one. The structured winner —
// the choice and the marked indices — is never touched, so the marked indices
// keep their meaning.
func trimPendingInteractionCanonical(
	payload PendingInteractionPayload,
	target int,
	limit int,
) PendingInteractionPayload {
	if payload.Answer == nil {
		return payload
	}
	if pendingInteractionPayloadSize(payload, limit) <= target {
		return payload
	}
	// The marker alone is the smallest a shortened note can be: it still tells
	// the reader the note was cut short.
	low := pendingInteractionAnswerMarkerBytes
	// The cap never grows a text past its own size, so the search never
	// measures a payload larger than the one it received.
	high := max(pendingInteractionCanonicalContentSize(payload), low)
	best := boundPendingInteractionCanonicalTexts(payload, low)
	if pendingInteractionPayloadSize(best, limit) > target {
		// Even the marker does not fit: the note gives up its content, and the
		// marker still says the note was cut short.
		return best
	}
	for low <= high {
		mid := (low + high + 1) / 2
		candidate := boundPendingInteractionCanonicalTexts(payload, mid)
		if pendingInteractionPayloadSize(candidate, limit) <= target {
			best = candidate
			low = mid + 1
		} else {
			high = mid - 1
		}
	}
	return best
}

// pendingInteractionCanonicalContentSize reports the largest encoded content
// the canonical answer's own texts carry, the quotes excluded.
func pendingInteractionCanonicalContentSize(payload PendingInteractionPayload) int {
	if payload.Answer == nil {
		return 0
	}
	size := pendingInteractionAnswerContentSize(payload.Answer.Text)
	for _, item := range payload.Answer.Answers {
		size = max(size, pendingInteractionAnswerContentSize(item.Text))
	}
	return size
}

// boundPendingInteractionCanonicalTexts caps every text of the canonical
// answer — the winning note and every questionnaire item's note — to
// maxContentBytes of encoded content, the quotes excluded. A text that does
// not fit is trimmed and carries the truncation marker, so a shortened
// canonical never reads as a complete one. The choice and the marked indices
// are the structured winner and are never touched.
func boundPendingInteractionCanonicalTexts(
	payload PendingInteractionPayload,
	maxContentBytes int,
) PendingInteractionPayload {
	if payload.Answer == nil {
		return payload
	}
	answer := *payload.Answer
	answer.Text = boundPendingInteractionContent(answer.Text, maxContentBytes)
	if len(answer.Answers) > 0 {
		items := make([]PendingClarifyItemAnswer, len(answer.Answers))
		for index, item := range answer.Answers {
			item.Text = boundPendingInteractionContent(item.Text, maxContentBytes)
			items[index] = item
		}
		answer.Answers = items
	}
	trimmed := payload
	trimmed.Answer = &answer
	return trimmed
}

// fitPendingInteractionAnswerPayload fits the payload for the answer path.
// The canonical answer gives up its room after the labels and the display-only
// details, so the answer's own representation always has room: the truncation
// marker beside the companion, or the explicit loss record. No text of the
// operator's disappears from the durable mirror without the reader being able
// to see it.
func fitPendingInteractionAnswerPayload(
	payload PendingInteractionPayload,
	target int,
	limit int,
) PendingInteractionPayload {
	fitted := fitPendingInteractionPayload(payload, target, limit)
	if pendingInteractionPayloadSize(fitted, limit) <= target {
		return fitted
	}
	return trimPendingInteractionCanonical(fitted, target, limit)
}

// squeezePendingInteractionPayload gives up the payload's remaining room: the
// display-only details go away, the decision list goes away, and every choice
// label keeps its first rune only. The question stays in the list and the
// marked indices keep their meaning, so the answer the operator gave still
// reaches the durable mirror.
func squeezePendingInteractionPayload(payload PendingInteractionPayload) PendingInteractionPayload {
	trimmed := trimPendingInteractionChoices(payload, 0)
	trimmed = trimPendingInteractionDetailBudget(trimmed, 0)
	trimmed.Decisions = nil
	// The permission's own fields describe the request the operator is
	// approving. A clarification carries none of them, so they go away with
	// the rest of the room.
	trimmed.Action = ""
	trimmed.Resource = ""
	trimmed.ToolID = ""
	trimmed.ToolKind = ""
	return trimmed
}

// trimPendingInteractionDetails shortens the payload's display-only details:
// the choice descriptions, the question's own text and the payload's
// description. Those details enrich the choice the operator sees, so they give
// up their room before the answer the operator gave does. The details are
// shortened to the longest prefix that still fits target bytes of encoded
// value, so the question the operator sees keeps as much of its own text as
// the room allows.
func trimPendingInteractionDetails(
	payload PendingInteractionPayload,
	target int,
	limit int,
) PendingInteractionPayload {
	low, high := 0, pendingInteractionDetailMaxContentBytes
	best := trimPendingInteractionDetailBudget(payload, 0)
	for low <= high {
		mid := (low + high + 1) / 2
		candidate := trimPendingInteractionDetailBudget(payload, mid)
		if pendingInteractionPayloadSize(candidate, limit) <= target {
			best = candidate
			low = mid + 1
		} else {
			high = mid - 1
		}
	}
	return best
}

// trimPendingInteractionDetailBudget shortens every display-only detail to
// maxContentBytes of encoded content, the quotes excluded.
func trimPendingInteractionDetailBudget(
	payload PendingInteractionPayload,
	maxContentBytes int,
) PendingInteractionPayload {
	trimmed := payload
	trimmed.Mode = truncatePendingInteractionDetail(payload.Mode, maxContentBytes)
	trimmed.Description = truncatePendingInteractionDetail(payload.Description, maxContentBytes)
	trimmed.ChoiceDescriptions = make([]string, 0, len(payload.ChoiceDescriptions))
	for _, detail := range payload.ChoiceDescriptions {
		trimmed.ChoiceDescriptions = append(
			trimmed.ChoiceDescriptions,
			truncatePendingInteractionDetail(detail, maxContentBytes),
		)
	}
	if len(payload.Questions) == 0 {
		return trimmed
	}
	trimmed.Questions = make([]PendingClarifyItem, 0, len(payload.Questions))
	for _, item := range payload.Questions {
		shortened := item
		shortened.Question = truncatePendingInteractionDetail(item.Question, maxContentBytes)
		shortened.Description = truncatePendingInteractionDetail(item.Description, maxContentBytes)
		shortened.ChoiceDescriptions = make([]string, 0, len(item.ChoiceDescriptions))
		for _, detail := range item.ChoiceDescriptions {
			shortened.ChoiceDescriptions = append(
				shortened.ChoiceDescriptions,
				truncatePendingInteractionDetail(detail, maxContentBytes),
			)
		}
		trimmed.Questions = append(trimmed.Questions, shortened)
	}
	return trimmed
}

// truncatePendingInteractionDetail caps a display-only detail to
// maxContentBytes of encoded content, the quotes excluded. A detail that no
// longer fits keeps its longest prefix that fits, so the question stays
// readable.
func truncatePendingInteractionDetail(detail string, maxContentBytes int) string {
	redacted := strings.TrimSpace(diagnostics.Redact(detail))
	if redacted == "" || maxContentBytes <= 0 {
		return ""
	}
	if pendingInteractionAnswerContentSize(redacted) <= maxContentBytes {
		return redacted
	}
	return truncatePendingInteractionAnswerText(redacted, maxContentBytes)
}
