package store

import (
	"encoding/json"
	"strings"
	"testing"
)

// The durable mirror carries the winning answer's free-text companion so a
// reader observes the answer the operator gave. The mirror used to drop that
// companion silently when the last bytes of the durable budget could not hold
// the truncation marker: the note read like a note the operator never gave,
// which is exactly what the marker exists to prevent. The companion never
// disappears from the mirror now: the marker fits by construction, or the loss
// is recorded explicitly.
func TestPendingInteractionPayloadWithAnswerNeverDropsTheCompanion(t *testing.T) {
	t.Parallel()

	t.Run("Should keep the marker when the budget leaves only its bytes", func(t *testing.T) {
		t.Parallel()
		// The companion's budget lands between zero and the marker's own size:
		// the note's body does not fit, and neither does the marker alone.
		// The payload gives up its display-only room until the marker fits, so
		// the mirror carries the marker instead of vanishing.
		payload := pendingInteractionQuestionnaireAtBudget(t, PendingClarifyPayloadMaxBytes)
		updated := PendingInteractionPayloadWithAnswer(
			payload,
			[]int{0},
			"the operator's note",
			PendingClarifyPayloadMaxBytes,
		)
		assertCompanionIsMarked(t, updated)
		assertPayloadFitsLimit(t, updated, PendingClarifyPayloadMaxBytes)
	})

	t.Run("Should record the loss when the marker does not fit either", func(t *testing.T) {
		t.Parallel()
		// A payload whose shape carries no shortenable label and no
		// display-only detail leaves no room for the note nor for its marker.
		// The loss is recorded explicitly, so the reader never mistakes it for
		// a note the operator never gave.
		payload := PendingInteractionPayload{
			Mode:        "blocking",
			Description: strings.Repeat("d", PendingClarifyPayloadMaxBytes-64),
		}
		updated := PendingInteractionPayloadWithAnswer(
			payload,
			nil,
			"the operator's note",
			PendingClarifyPayloadMaxBytes,
		)
		if updated.AnswerText != "" {
			t.Fatalf("answer companion = %q, want no body", updated.AnswerText)
		}
		if !updated.AnswerTextTruncated {
			t.Fatal("the companion's loss is not recorded, want the explicit loss flag")
		}
		assertPayloadFitsLimit(t, updated, PendingClarifyPayloadMaxBytes)
	})

	t.Run("Should keep the whole companion when the payload leaves the room", func(t *testing.T) {
		t.Parallel()
		// The payload's own size leaves the room the answer needs, so the
		// companion is stored whole: the note the operator gave is readable.
		payload := pendingInteractionQuestionnaireAtBudget(t, PendingClarifyPayloadMaxBytes/2)
		updated := PendingInteractionPayloadWithAnswer(
			payload,
			[]int{0},
			"the operator's note",
			PendingClarifyPayloadMaxBytes,
		)
		if updated.AnswerText == "" {
			t.Fatal("answer companion is empty, want the operator's note")
		}
		if !strings.Contains(updated.AnswerText, "note") {
			t.Fatalf("answer companion = %q, want the operator's note", updated.AnswerText)
		}
		assertPayloadFitsLimit(t, updated, PendingClarifyPayloadMaxBytes)
	})

	t.Run("Should keep exactly one marker in the companion", func(t *testing.T) {
		t.Parallel()
		payload := pendingInteractionQuestionnaireAtBudget(t, PendingClarifyPayloadMaxBytes)
		updated := PendingInteractionPayloadWithAnswer(
			payload,
			[]int{0},
			strings.Repeat("n", 4096),
			PendingClarifyPayloadMaxBytes,
		)
		if count := strings.Count(updated.AnswerText, pendingInteractionAnswerTruncationSuffix); count != 1 {
			t.Fatalf("answer companion carries %d markers, want exactly one", count)
		}
		assertPayloadFitsLimit(t, updated, PendingClarifyPayloadMaxBytes)
	})

	t.Run("Should not record a loss for a note the operator never gave", func(t *testing.T) {
		t.Parallel()
		// An operator who answered with a choice alone gave no note. The mirror
		// carries no companion, and it does not claim the budget dropped one.
		updated := PendingInteractionPayloadWithAnswer(
			PendingInteractionPayload{Choices: []string{"Lint"}},
			[]int{0},
			"",
			PendingInteractionPayloadMaxBytes,
		)
		if updated.AnswerText != "" {
			t.Fatalf("answer companion = %q, want no companion", updated.AnswerText)
		}
		if updated.AnswerTextTruncated {
			t.Fatal("the loss is recorded, want no loss for a note the operator never gave")
		}
	})
}

// The companion's budget band is the tail of the durable limit. Every budget in
// that band must leave the companion readable: the marker fits, or the loss is
// recorded. No budget may drop the companion silently.
func TestPendingInteractionPayloadWithAnswerKeepsTheCompanionAcrossTheBudgetBand(t *testing.T) {
	t.Parallel()

	for offset := range pendingInteractionAnswerMarkerBytes + 8 {
		t.Run("Should keep the companion readable at the budget's edge", func(t *testing.T) {
			t.Parallel()
			// The payload's own size lands inside the last bytes of the durable
			// limit, so the companion's budget is between zero and the marker's
			// own size.
			payload := pendingInteractionQuestionnaireAtBudget(
				t,
				PendingClarifyPayloadMaxBytes-offset,
			)
			updated := PendingInteractionPayloadWithAnswer(
				payload,
				[]int{0},
				"the operator's note",
				PendingClarifyPayloadMaxBytes,
			)
			if updated.AnswerText == "" && !updated.AnswerTextTruncated {
				t.Fatalf(
					"answer companion = %q with no loss recorded, want the marker or the loss flag",
					updated.AnswerText,
				)
			}
			if updated.AnswerText != "" && updated.AnswerTextTruncated {
				t.Fatal("the companion carries a body and the loss flag, want exactly one of them")
			}
			assertPayloadFitsLimit(t, updated, PendingClarifyPayloadMaxBytes)
		})
	}
}

// A questionnaire's labels live inside its items, so the create path could not
// shorten them: a question accepted that way had no room for its answer. The
// fit shortens a questionnaire's labels too, and the item count and the item
// order stay the same, so the marked indices keep their meaning.
func TestFitPendingInteractionPayloadShortensAQuestionnaire(t *testing.T) {
	t.Parallel()

	t.Run("Should reserve the room the answer needs", func(t *testing.T) {
		t.Parallel()
		labels := make([]string, 8)
		for index := range labels {
			labels[index] = strings.Repeat("x", 20000)
		}
		payload := PendingInteractionPayload{
			Questions: []PendingClarifyItem{{
				Question: "Which checks?", Choices: labels, Multiple: true,
			}},
		}
		room := pendingInteractionCreateRoom(payload, PendingClarifyPayloadMaxBytes)
		fitted := fitPendingInteractionPayload(payload, room, PendingClarifyPayloadMaxBytes)
		encoded, err := json.Marshal(fitted)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		if len(encoded) > room {
			t.Fatalf("encoded payload = %d bytes, want at most %d", len(encoded), room)
		}
		if len(fitted.Questions) != 1 {
			t.Fatalf("questionnaire items = %d, want the item the operator sees", len(fitted.Questions))
		}
		if len(fitted.Questions[0].Choices) != len(labels) {
			t.Fatalf(
				"questionnaire choices = %d, want the %d the operator sees",
				len(fitted.Questions[0].Choices),
				len(labels),
			)
		}
	})

	t.Run("Should keep the companion of a fitted questionnaire", func(t *testing.T) {
		t.Parallel()
		labels := make([]string, 8)
		for index := range labels {
			labels[index] = strings.Repeat("x", 20000)
		}
		payload := PendingInteractionPayload{
			Questions: []PendingClarifyItem{{
				Question: "Which checks?", Choices: labels, Multiple: true,
			}},
		}
		fitted := fitPendingInteractionPayload(
			payload,
			pendingInteractionCreateRoom(payload, PendingClarifyPayloadMaxBytes),
			PendingClarifyPayloadMaxBytes,
		)
		updated := PendingInteractionPayloadWithAnswer(
			fitted,
			[]int{0},
			"the operator's note",
			PendingClarifyPayloadMaxBytes,
		)
		if updated.AnswerText == "" && !updated.AnswerTextTruncated {
			t.Fatalf(
				"answer companion = %q with no loss recorded, want the marker or the loss flag",
				updated.AnswerText,
			)
		}
		assertPayloadFitsLimit(t, updated, PendingClarifyPayloadMaxBytes)
	})
}

// No payload shape may drop the companion silently while the payload still
// fits the durable limit. Every shape the payload carries is swept: the
// companion either survives whole, survives with the marker, or the loss is
// recorded.
func TestPendingInteractionPayloadWithAnswerNeverDropsTheCompanionInAnyShape(t *testing.T) {
	t.Parallel()

	shapes := []struct {
		name  string
		build func(string) PendingInteractionPayload
	}{
		{name: "Should keep the companion beside the decisions", build: func(text string) PendingInteractionPayload {
			return PendingInteractionPayload{Decisions: []string{text}}
		}},
		{name: "Should keep the companion beside the action", build: func(text string) PendingInteractionPayload {
			return PendingInteractionPayload{Action: text}
		}},
		{name: "Should keep the companion beside the resource", build: func(text string) PendingInteractionPayload {
			return PendingInteractionPayload{Resource: text}
		}},
		{name: "Should keep the companion beside the tool id", build: func(text string) PendingInteractionPayload {
			return PendingInteractionPayload{ToolID: text}
		}},
		{name: "Should keep the companion beside the tool kind", build: func(text string) PendingInteractionPayload {
			return PendingInteractionPayload{ToolKind: text}
		}},
		{
			name: "Should keep the companion beside the choice descriptions",
			build: func(text string) PendingInteractionPayload {
				return PendingInteractionPayload{ChoiceDescriptions: []string{text}}
			},
		},
		{name: "Should keep the companion beside the description", build: func(text string) PendingInteractionPayload {
			return PendingInteractionPayload{Description: text}
		}},
		{name: "Should keep the companion beside the mode", build: func(text string) PendingInteractionPayload {
			return PendingInteractionPayload{Mode: text}
		}},
		{
			name: "Should keep the companion beside the question text",
			build: func(text string) PendingInteractionPayload {
				return PendingInteractionPayload{Questions: []PendingClarifyItem{{Question: text}}}
			},
		},
		{
			name: "Should keep the companion beside the question description",
			build: func(text string) PendingInteractionPayload {
				return PendingInteractionPayload{Questions: []PendingClarifyItem{{
					Question: "Which checks?", Description: text,
				}}}
			},
		},
		{
			name: "Should keep the companion beside the item's choice descriptions",
			build: func(text string) PendingInteractionPayload {
				return PendingInteractionPayload{Questions: []PendingClarifyItem{{
					Question: "Which checks?", ChoiceDescriptions: []string{text},
				}}}
			},
		},
		{name: "Should keep the companion beside the choices", build: func(text string) PendingInteractionPayload {
			return PendingInteractionPayload{Choices: []string{text}}
		}},
	}
	for _, shape := range shapes {
		t.Run(shape.name, func(t *testing.T) {
			t.Parallel()
			for size := 1; size < PendingInteractionPayloadMaxBytes; size++ {
				payload := shape.build(strings.Repeat("x", size))
				updated := PendingInteractionPayloadWithAnswer(
					payload,
					[]int{0},
					"the operator's note",
					PendingInteractionPayloadMaxBytes,
				)
				if updated.AnswerText == "" && !updated.AnswerTextTruncated {
					t.Fatalf(
						"answer companion = %q with no loss recorded at %d bytes, want the marker or the loss flag",
						updated.AnswerText,
						size,
					)
				}
				assertPayloadFitsLimit(t, updated, PendingInteractionPayloadMaxBytes)
			}
		})
	}
}

// pendingInteractionQuestionnaireAtBudget returns a questionnaire payload whose
// encoded size lands exactly on budget. The questionnaire shape carries its
// labels inside its items, which is the shape the create path cannot shorten.
func pendingInteractionQuestionnaireAtBudget(t *testing.T, budget int) PendingInteractionPayload {
	t.Helper()
	label := strings.Repeat("l", PendingInteractionChoiceMaxBytes)
	payload := PendingInteractionPayload{
		Questions: []PendingClarifyItem{{
			Question: "Which checks?", Choices: []string{label}, Multiple: true,
		}},
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	// The description's own key and its quotes are part of the payload, so the
	// filler leaves room for them.
	filler := budget - len(encoded) - len(`,"description":""`)
	if filler < 0 {
		t.Fatalf("the questionnaire payload is %d bytes, want at most %d", len(encoded), budget)
	}
	payload.Questions[0].Description = strings.Repeat("d", filler)
	encoded, err = json.Marshal(payload)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	if len(encoded) != budget {
		t.Fatalf("questionnaire payload = %d bytes, want exactly %d", len(encoded), budget)
	}
	return payload
}

// assertCompanionIsMarked proves the mirror carries the truncation marker, so a
// shortened copy never reads as a complete one.
func assertCompanionIsMarked(t *testing.T, payload PendingInteractionPayload) {
	t.Helper()
	if payload.AnswerText == "" {
		t.Fatal("answer companion is empty, want the truncation marker")
	}
	if !strings.HasSuffix(payload.AnswerText, pendingInteractionAnswerTruncationSuffix) {
		t.Fatalf("answer companion = %q, want the truncation marker", payload.AnswerText)
	}
	if count := strings.Count(payload.AnswerText, pendingInteractionAnswerTruncationSuffix); count != 1 {
		t.Fatalf("answer companion carries %d markers, want exactly one", count)
	}
}

// assertPayloadFitsLimit proves the payload stays inside the durable limit, so
// the write that stores it never fails.
func assertPayloadFitsLimit(t *testing.T, payload PendingInteractionPayload, limit int) {
	t.Helper()
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	if len(encoded) > limit {
		t.Fatalf("encoded payload = %d bytes, want at most %d", len(encoded), limit)
	}
}
