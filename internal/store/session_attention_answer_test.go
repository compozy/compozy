package store

import (
	"encoding/json"
	"strings"
	"testing"
)

// The winning answer's companion is the structured winner's text, not display
// text: it travels with the marked choice set, so a reader must observe the
// answer the operator gave. The durable payload bounds it with its own limit,
// and the write must never fail because the companion is long.
func TestBoundPendingInteractionAnswerText(t *testing.T) {
	t.Parallel()

	t.Run("Should keep a short companion whole", func(t *testing.T) {
		t.Parallel()
		if got := BoundPendingInteractionAnswerText(
			"and the docs",
			PendingInteractionAnswerTextMaxBytes,
		); got != "and the docs" {
			t.Fatalf("bound companion = %q, want the accepted text", got)
		}
	})

	t.Run("Should redact a secret before it can reach persistence", func(t *testing.T) {
		t.Parallel()
		got := BoundPendingInteractionAnswerText("token=super-secret-value", PendingInteractionAnswerTextMaxBytes)
		if strings.Contains(got, "super-secret-value") {
			t.Fatalf("bound companion = %q, want the secret redacted", got)
		}
	})

	t.Run("Should trim a companion above the budget with a marker", func(t *testing.T) {
		t.Parallel()
		long := strings.Repeat("a", PendingInteractionAnswerTextMaxBytes*2)
		got := BoundPendingInteractionAnswerText(long, PendingInteractionAnswerTextMaxBytes)
		if len(got) > PendingInteractionAnswerTextMaxBytes {
			t.Fatalf("bound companion = %d bytes, want at most %d", len(got), PendingInteractionAnswerTextMaxBytes)
		}
		if !strings.HasSuffix(got, pendingInteractionAnswerTruncationSuffix) {
			t.Fatalf("bound companion = %q, want the truncation marker", got)
		}
	})

	t.Run("Should keep the encoded companion inside the budget", func(t *testing.T) {
		t.Parallel()
		long := strings.Repeat("a", PendingInteractionAnswerTextMaxBytes*2)
		got := BoundPendingInteractionAnswerText(long, PendingInteractionAnswerTextMaxBytes)
		encoded, err := json.Marshal(got)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		if len(encoded) > PendingInteractionAnswerTextMaxBytes {
			t.Fatalf(
				"encoded companion = %d bytes, want at most %d",
				len(encoded),
				PendingInteractionAnswerTextMaxBytes,
			)
		}
	})
}

// A payload carrying a long answer must still fit the durable limit: the
// answer's commit fails when the encoded payload exceeds it, so the write path
// has to bound the companion before it marshals.
func TestPendingInteractionPayloadWithAnswerFitsThePayloadLimit(t *testing.T) {
	t.Parallel()

	t.Run("Should keep a long companion inside the payload limit", func(t *testing.T) {
		t.Parallel()
		payload := PendingInteractionPayload{
			Choices:  []string{"Lint", "Unit", "E2E"},
			Multiple: true,
		}
		updated := PendingInteractionPayloadWithAnswer(
			payload,
			[]int{2, 0},
			strings.Repeat("a", 5000),
		)
		encoded, err := json.Marshal(updated)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		if len(encoded) > PendingInteractionPayloadMaxBytes {
			t.Fatalf(
				"encoded payload = %d bytes, want at most %d",
				len(encoded),
				PendingInteractionPayloadMaxBytes,
			)
		}
		if updated.AnswerText == "" {
			t.Fatal("answer companion is empty, want the accepted text")
		}
	})

	t.Run("Should keep the marked choices with the companion", func(t *testing.T) {
		t.Parallel()
		updated := PendingInteractionPayloadWithAnswer(
			PendingInteractionPayload{Choices: []string{"Lint"}, Multiple: true},
			[]int{0},
			"note",
		)
		if len(updated.AnswerIndices) != 1 || updated.AnswerIndices[0] != 0 {
			t.Fatalf("answer indices = %#v, want the marked choice", updated.AnswerIndices)
		}
		if updated.AnswerText != "note" {
			t.Fatalf("answer companion = %q, want the accepted text", updated.AnswerText)
		}
	})
}

// The read surface must not apply the display limit to the structured winner:
// a companion longer than the display limit keeps its own limit, so a stored
// winner never reads back shortened.
func TestNormalizePendingInteractionPayloadKeepsTheStructuredWinner(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("b", PendingInteractionResolutionMaxBytes+120)
	normalized := normalizePendingInteractionPayload(PendingInteractionPayload{
		AnswerText: long,
	})
	if len(normalized.AnswerText) != len(long) {
		t.Fatalf("answer companion = %d bytes, want the accepted %d bytes", len(normalized.AnswerText), len(long))
	}
}

// The transition normalizes the winning companion the same way the read
// surface does, so a secret typed into an answer never reaches persistence.
func TestPendingInteractionTransitionNormalizesTheAnswerText(t *testing.T) {
	t.Parallel()

	transition := PendingInteractionTransition{
		InteractionID: "int-1",
		Status:        PendingInteractionStatusResolved,
		Resolution:    "Lint",
		ResolvedBy:    "operator:test",
		AnswerText:    "token=super-secret-value",
	}.Normalize()
	if strings.Contains(transition.AnswerText, "super-secret-value") {
		t.Fatalf("normalized answer companion = %q, want the secret redacted", transition.AnswerText)
	}
}
