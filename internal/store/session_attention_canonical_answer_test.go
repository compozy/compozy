package store

import (
	"encoding/json"
	"strings"
	"testing"
)

// The canonical answer is the operator's own words. It used to be stored
// without any bound, so it became the payload's irreducible floor: past the
// durable budget the fit had nothing left to shorten, and the loss record had
// no room either, so the mirror came back with neither the note nor the
// truncation marker. The canonical answer now gives up its room like every
// other text, and every shortened copy carries the marker: no text of the
// operator's disappears from the durable mirror without the reader being able
// to see it.
func TestPendingInteractionPayloadWithAnswerBoundsTheCanonicalAnswer(t *testing.T) {
	t.Parallel()

	t.Run("Should mark the canonical note the durable budget cut short", func(t *testing.T) {
		t.Parallel()
		// The canonical answer alone is larger than the whole durable budget,
		// so the fit has to shorten it for the payload to fit at all.
		payload := PendingInteractionPayload{
			Choices: []string{"Lint"},
			Answer:  &PendingClarifyAnswer{Text: strings.Repeat("n", PendingClarifyPayloadMaxBytes)},
		}
		updated := PendingInteractionPayloadWithAnswer(
			payload,
			[]int{0},
			"the operator's note",
			PendingClarifyPayloadMaxBytes,
		)
		assertCanonicalNoteIsMarked(t, updated)
		assertPayloadFitsLimit(t, updated, PendingClarifyPayloadMaxBytes)
	})

	t.Run("Should keep the whole canonical note when the budget holds it", func(t *testing.T) {
		t.Parallel()
		note := "the operator's note"
		payload := PendingInteractionPayload{
			Choices: []string{"Lint"},
			Answer:  &PendingClarifyAnswer{Text: note},
		}
		updated := PendingInteractionPayloadWithAnswer(
			payload,
			[]int{0},
			note,
			PendingClarifyPayloadMaxBytes,
		)
		if updated.Answer == nil || updated.Answer.Text != note {
			t.Fatalf("canonical note = %#v, want the operator's own words", updated.Answer)
		}
		if updated.AnswerTextTruncated {
			t.Fatal("the loss is recorded, want no loss for a note the durable budget held")
		}
	})

	t.Run("Should mark a questionnaire item note the durable budget cut short", func(t *testing.T) {
		t.Parallel()
		// The questionnaire's own notes are the operator's words too, and they
		// share the canonical answer's room.
		payload := PendingInteractionPayload{
			Questions: []PendingClarifyItem{{Question: "Which checks?", Choices: []string{"Lint"}}},
			Answer: &PendingClarifyAnswer{Answers: []PendingClarifyItemAnswer{
				{Text: strings.Repeat("n", PendingClarifyPayloadMaxBytes)},
			}},
		}
		updated := PendingInteractionPayloadWithAnswer(
			payload,
			nil,
			"",
			PendingClarifyPayloadMaxBytes,
		)
		if updated.Answer == nil || len(updated.Answer.Answers) != 1 {
			t.Fatalf("canonical answer = %#v, want the questionnaire's own answer", updated.Answer)
		}
		item := updated.Answer.Answers[0].Text
		if item == "" {
			t.Fatal("the questionnaire item's note is empty, want the truncation marker")
		}
		if !strings.HasSuffix(item, pendingInteractionAnswerTruncationSuffix) {
			t.Fatalf("questionnaire item's note = %d bytes, want the truncation marker", len(item))
		}
		assertPayloadFitsLimit(t, updated, PendingClarifyPayloadMaxBytes)
	})

	t.Run("Should keep the marked set while the canonical note is shortened", func(t *testing.T) {
		t.Parallel()
		// The canonical answer gives up its room, but the structured winner is
		// never touched: the marked indices keep their meaning.
		payload := PendingInteractionPayload{
			Choices: []string{"Lint", "Unit", "E2E"},
			Answer: &PendingClarifyAnswer{
				ChoiceIndices: []int{2, 0},
				Text:          strings.Repeat("n", PendingClarifyPayloadMaxBytes),
			},
		}
		updated := PendingInteractionPayloadWithAnswer(
			payload,
			[]int{2, 0},
			"the operator's note",
			PendingClarifyPayloadMaxBytes,
		)
		if len(updated.AnswerIndices) != 2 || updated.AnswerIndices[0] != 2 || updated.AnswerIndices[1] != 0 {
			t.Fatalf("marked set = %#v, want the winning set", updated.AnswerIndices)
		}
		if updated.Answer == nil || len(updated.Answer.ChoiceIndices) != 2 {
			t.Fatalf("the canonical answer lost its marked set: %#v", updated.Answer)
		}
		if updated.Answer.ChoiceIndices[0] != 2 || updated.Answer.ChoiceIndices[1] != 0 {
			t.Fatalf("the canonical marked set = %#v, want the winning set", updated.Answer.ChoiceIndices)
		}
		assertCanonicalNoteIsMarked(t, updated)
		assertPayloadFitsLimit(t, updated, PendingClarifyPayloadMaxBytes)
	})
}

// The canonical answer's own size, not the payload's shape, is what reaches
// the durable budget. Every canonical size across the budget must leave the
// mirror readable: the note survives whole, survives with the marker, or the
// loss is recorded. No canonical size may drop the note silently.
func TestPendingInteractionPayloadWithAnswerBoundsTheCanonicalAnswerAcrossTheBudget(t *testing.T) {
	t.Parallel()

	for _, size := range []int{
		PendingClarifyPayloadMaxBytes / 2,
		PendingClarifyPayloadMaxBytes - 1024,
		PendingClarifyPayloadMaxBytes,
		PendingClarifyPayloadMaxBytes + 1024,
		PendingClarifyPayloadMaxBytes * 2,
	} {
		t.Run("Should keep the canonical note readable at the budget's edge", func(t *testing.T) {
			t.Parallel()
			note := strings.Repeat("n", size)
			payload := PendingInteractionPayload{
				Choices: []string{"Lint"},
				Answer:  &PendingClarifyAnswer{Text: note},
			}
			updated := PendingInteractionPayloadWithAnswer(
				payload,
				[]int{0},
				"the operator's note",
				PendingClarifyPayloadMaxBytes,
			)
			if updated.Answer == nil || updated.Answer.Text == "" {
				t.Fatal("the canonical note is empty, want the note or its marker")
			}
			// The note survives whole, or it survives with the marker: a
			// shortened copy never reads as a complete one, and a dropped note
			// never reads as a note the operator never gave.
			if updated.Answer.Text != note &&
				!strings.HasSuffix(updated.Answer.Text, pendingInteractionAnswerTruncationSuffix) {
				t.Fatalf("canonical note = %d bytes, want the whole note or the marker", len(updated.Answer.Text))
			}
			// The companion is never silently absent: it is either stored, or
			// its loss is recorded.
			if updated.AnswerText == "" && !updated.AnswerTextTruncated {
				t.Fatalf(
					"answer companion = %q with no loss recorded, want the marker or the loss flag",
					updated.AnswerText,
				)
			}
			assertPayloadFitsLimit(t, updated, PendingClarifyPayloadMaxBytes)
		})
	}
}

// Every canonical size must reach the durable mirror the way the store writes
// it: the payload's encoded form is what a reader sees, so the mirror never
// comes back with neither the note nor the marker.
func TestPendingInteractionPayloadWithAnswerKeepsTheCanonicalMarkedInTheStoredJSON(t *testing.T) {
	t.Parallel()

	for _, size := range []int{
		PendingClarifyPayloadMaxBytes,
		PendingClarifyPayloadMaxBytes * 2,
	} {
		t.Run("Should keep the canonical marker in the stored payload", func(t *testing.T) {
			t.Parallel()
			payload := PendingInteractionPayload{
				Choices: []string{"Lint"},
				Answer:  &PendingClarifyAnswer{Text: strings.Repeat("n", size)},
			}
			updated := PendingInteractionPayloadWithAnswer(
				payload,
				[]int{0},
				"the operator's note",
				PendingClarifyPayloadMaxBytes,
			)
			encoded, err := json.Marshal(updated)
			if err != nil {
				t.Fatalf("json.Marshal() error = %v", err)
			}
			if !strings.Contains(string(encoded), pendingInteractionAnswerTruncationSuffix) {
				t.Fatalf("stored payload = %d bytes, want the truncation marker", len(encoded))
			}
			if len(encoded) > PendingClarifyPayloadMaxBytes {
				t.Fatalf("stored payload = %d bytes, want at most %d", len(encoded), PendingClarifyPayloadMaxBytes)
			}
		})
	}
}

// assertCanonicalNoteIsMarked proves the mirror carries the truncation marker
// on the canonical answer, so a shortened copy never reads as a complete one.
func assertCanonicalNoteIsMarked(t *testing.T, payload PendingInteractionPayload) {
	t.Helper()
	if payload.Answer == nil {
		t.Fatal("the canonical answer is gone, want the operator's own words")
	}
	if payload.Answer.Text == "" {
		t.Fatal("the canonical note is empty, want the truncation marker")
	}
	if !strings.HasSuffix(payload.Answer.Text, pendingInteractionAnswerTruncationSuffix) {
		t.Fatalf("canonical note = %d bytes, want the truncation marker", len(payload.Answer.Text))
	}
	if count := strings.Count(payload.Answer.Text, pendingInteractionAnswerTruncationSuffix); count != 1 {
		t.Fatalf("canonical note carries %d markers, want exactly one", count)
	}
}
