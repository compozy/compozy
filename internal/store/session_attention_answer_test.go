package store

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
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

	t.Run("Should keep one marker when an already marked companion is trimmed again", func(t *testing.T) {
		t.Parallel()
		marked := BoundPendingInteractionAnswerText(
			strings.Repeat("a", PendingInteractionAnswerTextMaxBytes*2),
			PendingInteractionAnswerTextMaxBytes,
		)
		if !strings.HasSuffix(marked, pendingInteractionAnswerTruncationSuffix) {
			t.Fatalf("marked companion = %q, want the truncation marker", marked)
		}
		trimmed := BoundPendingInteractionAnswerText(marked, 400)
		if !strings.HasSuffix(trimmed, pendingInteractionAnswerTruncationSuffix) {
			t.Fatalf("trimmed companion = %q, want the truncation marker kept", trimmed)
		}
		if count := strings.Count(trimmed, pendingInteractionAnswerTruncationSuffix); count != 1 {
			t.Fatalf("trimmed companion carries %d markers, want exactly one", count)
		}
		encoded, err := json.Marshal(trimmed)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		if len(encoded) > 400 {
			t.Fatalf("encoded companion = %d bytes, want at most 400", len(encoded))
		}
	})
}

// The truncation search runs under the session's interaction lock and inside
// the durable transaction, so a search that never terminates wedges the whole
// session. The search used to advance no bound when the cut landed inside a
// rune, so a multibyte companion looped forever. The test bounds the call so
// a regression fails instead of hanging the suite.
func TestBoundPendingInteractionAnswerTextTerminatesOnMultibyteText(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		text string
	}{
		{name: "Should terminate on a two-byte companion", text: strings.Repeat("é", 1024)},
		{name: "Should terminate on a longer two-byte companion", text: strings.Repeat("é", 1200)},
		{name: "Should terminate on a three-byte companion", text: strings.Repeat("中", 1000)},
		{name: "Should terminate on a four-byte companion", text: strings.Repeat("😀", 800)},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			done := make(chan string, 1)
			go func() {
				done <- BoundPendingInteractionAnswerText(
					testCase.text,
					PendingInteractionAnswerTextMaxBytes,
				)
			}()
			select {
			case got := <-done:
				if !strings.HasSuffix(got, pendingInteractionAnswerTruncationSuffix) {
					t.Fatalf("bound companion = %q, want the truncation marker", got)
				}
				if !strings.HasPrefix(got, testCase.text[:min(len(testCase.text), 8)]) {
					t.Fatalf("bound companion = %q, want the accepted prefix", got)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("the truncation search did not terminate on a multibyte companion")
			}
		})
	}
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
			PendingInteractionPayloadMaxBytes,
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
			PendingInteractionPayloadMaxBytes,
		)
		if len(updated.AnswerIndices) != 1 || updated.AnswerIndices[0] != 0 {
			t.Fatalf("answer indices = %#v, want the marked choice", updated.AnswerIndices)
		}
		if updated.AnswerText != "note" {
			t.Fatalf("answer companion = %q, want the accepted text", updated.AnswerText)
		}
	})

	t.Run("Should keep the answer's own cost inside the payload limit", func(t *testing.T) {
		t.Parallel()
		// A question whose payload already fills the durable limit used to lose
		// its answer: the answer's own overhead was never reserved, so the write
		// rejected the payload and the operator's answer was dropped.
		payload := PendingInteractionPayload{
			Choices:  []string{strings.Repeat("c", 505), strings.Repeat("c", 505)},
			Multiple: true,
		}
		updated := PendingInteractionPayloadWithAnswer(
			payload,
			[]int{0, 1},
			strings.Repeat("a", 5000),
			PendingInteractionPayloadMaxBytes,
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
		if len(updated.AnswerIndices) != 2 {
			t.Fatalf("answer indices = %#v, want the marked set", updated.AnswerIndices)
		}
	})

	t.Run("Should keep the companion when the question fills the payload limit", func(t *testing.T) {
		t.Parallel()
		choices := make([]string, 0, 8)
		for range 8 {
			choices = append(choices, strings.Repeat("c", 505))
		}
		payload := PendingInteractionPayload{Choices: choices, Multiple: true}
		updated := PendingInteractionPayloadWithAnswer(
			payload,
			[]int{0, 1, 2, 3, 4, 5, 6, 7},
			"the note",
			PendingInteractionPayloadMaxBytes,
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
			t.Fatal("answer companion is empty, want the operator's note")
		}
	})

	t.Run("Should never drop the companion of an accepted question", func(t *testing.T) {
		t.Parallel()
		// A question accepted by the create path keeps the room its answer
		// needs, so the companion is never silently discarded at commit.
		choices := make([]string, 0, 6)
		for range 6 {
			choices = append(choices, strings.Repeat("c", 505))
		}
		payload := PendingInteractionPayload{Choices: choices, Multiple: true}
		accepted := PendingInteractionCreate{
			InteractionID: "int-1", SessionID: "sess-1",
			Kind: PendingInteractionKindClarify, ProviderRequestID: "req-1",
			Payload: payload, CreatedAt: time.Now(),
		}.Normalize().Payload
		updated := PendingInteractionPayloadWithAnswer(
			accepted,
			[]int{0, 1, 2, 3, 4, 5},
			"note",
			PendingInteractionPayloadMaxBytes,
		)
		if updated.AnswerText == "" {
			t.Fatal("answer companion is empty, want the operator's note")
		}
		if !strings.Contains(updated.AnswerText, "note") {
			t.Fatalf("answer companion = %q, want the operator's note", updated.AnswerText)
		}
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
	})
}

// The read surface must not apply the display limit to the structured winner:
// a companion longer than the display limit keeps its own limit, so a stored
// winner never reads back shortened.
func TestNormalizePendingInteractionPayloadKeepsTheStructuredWinner(t *testing.T) {
	t.Parallel()

	t.Run("Should keep a companion longer than the display limit", func(t *testing.T) {
		t.Parallel()
		long := strings.Repeat("b", PendingInteractionResolutionMaxBytes+120)
		normalized := normalizePendingInteractionPayload(PendingInteractionPayload{
			AnswerText: long,
		})
		if len(normalized.AnswerText) != len(long) {
			t.Fatalf(
				"answer companion = %d bytes, want the accepted %d bytes",
				len(normalized.AnswerText),
				len(long),
			)
		}
	})
}

// The transition normalizes the winning companion the same way the read
// surface does, so a secret typed into an answer never reaches persistence.
func TestPendingInteractionTransitionNormalizesTheAnswerText(t *testing.T) {
	t.Parallel()

	t.Run("Should redact the companion before it can reach persistence", func(t *testing.T) {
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
	})
}

// The durable payload budget is an encoded budget. A choice label whose
// characters expand when the encoder escapes them used to be measured in raw
// bytes, so a question with six or more escapable labels was rejected at
// create time and never reached the operator.
func TestPendingInteractionChoiceLabelsAreBoundedByTheirEncodedSize(t *testing.T) {
	t.Parallel()

	t.Run("Should accept eight escapable choice labels", func(t *testing.T) {
		t.Parallel()
		choices := make([]string, 0, 8)
		for range 8 {
			choices = append(choices, strings.Repeat("<", PendingInteractionChoiceMaxBytes))
		}
		normalized := normalizePendingInteractionPayload(PendingInteractionPayload{
			Choices:  choices,
			Multiple: true,
		})
		if len(normalized.Choices) != len(choices) {
			t.Fatalf("stored choices = %d, want the %d the operator sees", len(normalized.Choices), len(choices))
		}
		encoded, err := json.Marshal(normalized)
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
	})

	t.Run("Should keep every choice label inside its encoded bound", func(t *testing.T) {
		t.Parallel()
		choices := make([]string, 0, 8)
		for range 8 {
			choices = append(choices, strings.Repeat("<", PendingInteractionChoiceMaxBytes))
		}
		normalized := normalizePendingInteractionPayload(PendingInteractionPayload{
			Choices:  choices,
			Multiple: true,
		})
		for index, choice := range normalized.Choices {
			encoded, err := json.Marshal(choice)
			if err != nil {
				t.Fatalf("json.Marshal() error = %v", err)
			}
			if len(encoded) > PendingInteractionChoiceMaxBytes+pendingInteractionAnswerQuoteBytes {
				t.Fatalf(
					"encoded choice[%d] = %d bytes, want at most %d",
					index,
					len(encoded),
					PendingInteractionChoiceMaxBytes+pendingInteractionAnswerQuoteBytes,
				)
			}
		}
	})
}
