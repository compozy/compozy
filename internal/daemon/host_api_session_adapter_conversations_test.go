package daemon

import (
	"context"
	"testing"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/testutil"
)

// fakeConversationsDaySessionManager answers the daily digest so the adapter
// has a source to forward to.
type fakeConversationsDaySessionManager struct {
	*fakeSessionManager
	called bool
}

func (f *fakeConversationsDaySessionManager) ConversationsDay(
	_ context.Context,
	_ session.ConversationsDayParams,
) (session.ConversationsDayResult, error) {
	f.called = true
	return session.ConversationsDayResult{Total: 1}, nil
}

// UT-160: the daemon adapter must forward the daily digest.
//
// The embedded core.SessionManager does not carry ConversationsDay, so the
// extension Host API type assertion failed and every daily digest answered
// "conversations day reader is not configured".
func TestHostAPISessionManagerAdapterForwardsConversationsDay(t *testing.T) {
	t.Parallel()

	t.Run("Should forward the digest when the source supports it", func(t *testing.T) {
		t.Parallel()

		source := &fakeConversationsDaySessionManager{fakeSessionManager: &fakeSessionManager{}}
		adapter := newHostAPISessionManagerAdapter(source)
		manager, ok := adapter.(core.SessionConversationsDayManager)
		if !ok {
			t.Fatalf("newHostAPISessionManagerAdapter() = %T, want conversations day support", adapter)
		}

		result, err := manager.ConversationsDay(testutil.Context(t), session.ConversationsDayParams{})
		if err != nil {
			t.Fatalf("ConversationsDay() error = %v", err)
		}
		if result.Total != 1 {
			t.Fatalf("ConversationsDay() total = %d, want 1", result.Total)
		}
		if !source.called {
			t.Fatal("ConversationsDay() did not reach the source manager")
		}
	})

	t.Run("Should refuse the digest when the source does not support it", func(t *testing.T) {
		t.Parallel()

		adapter := newHostAPISessionManagerAdapter(&fakeSessionManager{})
		manager, ok := adapter.(core.SessionConversationsDayManager)
		if !ok {
			t.Fatalf("newHostAPISessionManagerAdapter() = %T, want conversations day support", adapter)
		}
		if _, err := manager.ConversationsDay(testutil.Context(t), session.ConversationsDayParams{}); err == nil {
			t.Fatal("ConversationsDay() error = nil, want a refusal when the source lacks the digest")
		}
	})
}
