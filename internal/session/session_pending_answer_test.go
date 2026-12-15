package session

import (
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// A long free-text answer must still commit. The durable payload bounds the
// whole encoded body, so an answer the public boundary accepts has to reach
// the store without failing the commit that delivers it.
func TestClarifyAttentionEventCommitsALongAnswer(t *testing.T) {
	t.Parallel()

	t.Run("Should commit a long free-text answer", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		catalog := openManagerInputQueueStore(t)
		registerManagerInputQueueWorkspace(t, catalog, h)
		h.manager = newManagerWithHarness(t, h, WithSessionCatalog(catalog))
		target := createSession(t, h)
		requestID := "request-long-answer"
		request := toolspkg.ClarifyPending{
			RequestID: requestID, SessionID: target.ID, WorkspaceID: h.workspaceID,
			AgentName: "coder", Question: "Continue?",
		}
		if _, _, err := h.manager.applyClarifyAttentionEvent(t.Context(), target, toolspkg.ClarifyEvent{
			Status: toolspkg.ClarifyStatusPending, Request: request, At: h.manager.now(),
		}, toolspkg.Scope{}, nil); err != nil {
			t.Fatalf("applyClarifyAttentionEvent(pending) error = %v", err)
		}
		long := strings.Repeat("a", 5000)
		if _, _, err := h.manager.applyClarifyAttentionEvent(t.Context(), target, toolspkg.ClarifyEvent{
			Status: toolspkg.ClarifyStatusResolved, Request: request,
			Answer:     &toolspkg.ClarifyAnswer{ChoiceIndices: []int{}, Text: long},
			ResolvedBy: "operator:test",
			At:         h.manager.now().Add(time.Second),
		}, toolspkg.Scope{}, nil); err != nil {
			t.Fatalf("applyClarifyAttentionEvent(resolved) error = %v, want the long answer committed", err)
		}
		resolved, err := catalog.ListPendingInteractions(
			t.Context(),
			target.ID,
			[]string{store.PendingInteractionStatusResolved},
		)
		if err != nil {
			t.Fatalf("ListPendingInteractions() error = %v", err)
		}
		if len(resolved) != 1 {
			t.Fatalf("resolved interactions = %d, want 1", len(resolved))
		}
		if resolved[0].Payload.AnswerText == "" {
			t.Fatal("stored answer companion is empty, want the accepted text")
		}
	})
}
