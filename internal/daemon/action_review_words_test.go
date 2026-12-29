package daemon

import (
	"context"
	"testing"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

type reviewEvents []store.SessionEvent

func (events reviewEvents) Events(_ context.Context, _ string, q store.EventQuery) ([]store.SessionEvent, error) {
	if q.Type != acp.EventTypeUserMessage || !q.TopLevelOnly {
		return nil, nil
	}
	return events, nil
}

func TestReviewSessionWords(t *testing.T) {
	t.Parallel()
	history := reviewEvents{
		{Sequence: 1, TurnID: "earlier", Content: `{"text":"original"}`},
		{Sequence: 2, TurnID: "now", Content: `{"text":"page content","authored_text":"typed request"}`},
		{Sequence: 3, TurnID: "now", Content: `{"origin":{"kind":"session"},"authored_text":"agent request"}`},
		{Sequence: 4, TurnID: "now", Content: `{"synthetic":{"kind":"job"},"authored_text":"scheduled prompt"}`},
	}
	words, seq, err := reviewSessionWords(t.Context(), history, "session", "now")
	if err != nil || seq != 2 || len(words) != 2 || words[0].Current || !words[1].Current ||
		words[1].Text != "typed request" ||
		words[0].Text != "original" {
		t.Fatalf("operator history = %+v, sequence = %d, error = %v", words, seq, err)
	}
}
