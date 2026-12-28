package core_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/session"
)

// pendingStopSettlementStub reports a settlement that still owes its cleanup, so a retry
// of the stop must not report the session as already stopped.
type pendingStopSettlementStub struct {
	testutil.StubSessionManager
	pending  bool
	requests int
}

func (s *pendingStopSettlementStub) RequestStop(_ context.Context, _ string, _ session.StopCause) error {
	s.requests++
	return nil
}

func (s *pendingStopSettlementStub) AwaitStopped(_ context.Context, _ string) (session.StopOutcome, error) {
	return session.StopOutcome{FinalState: session.StateStopped, Verified: true}, nil
}

func (s *pendingStopSettlementStub) HasPendingStopSettlement(string) bool { return s.pending }

func TestStopSessionKeepsPendingSettlementOpen(t *testing.T) {
	// Invariant: a stopped session whose settlement is still pending does not answer
	// "already-stopped": the retry must reach the cleanup that the recovered stop owed.
	// Owner: session stop contract; canonical suite: api core session stop.
	t.Parallel()

	for _, testCase := range []struct {
		name        string
		state       session.State
		pending     bool
		wantStatus  int
		wantState   session.State
		wantStopAsk bool
	}{
		{
			name:  "Should retry a stopped session whose settlement is pending",
			state: session.StateStopped, pending: true,
			wantStatus: http.StatusAccepted, wantState: session.StateStopping, wantStopAsk: true,
		},
		{
			name:  "Should answer a settled stopped session without a new stop",
			state: session.StateStopped, pending: false,
			wantStatus: http.StatusOK, wantState: session.StateStopped,
		},
		{
			name:  "Should answer an orphaned row with its own terminal state",
			state: session.StateOrphaned, pending: false,
			wantStatus: http.StatusOK, wantState: session.StateOrphaned,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			base := &testutil.StubSessionManager{
				StatusFn: func(_ context.Context, id string) (*session.Info, error) {
					info := testutil.NewSessionInfo(id)
					info.State = testCase.state
					return info, nil
				},
			}
			fixture := newHandlerFixture(
				t,
				base,
				testutil.StubObserver{},
				testutil.StubWorkspaceService{},
			)
			stub := &pendingStopSettlementStub{StubSessionManager: *base, pending: testCase.pending}
			fixture.Handlers.Sessions = stub
			response := performRequest(t, fixture.Engine, http.MethodPost,
				"/workspaces/ws-workspace/sessions/sess-a/stop", []byte(`{"wait":false}`))
			if response.Code != testCase.wantStatus {
				t.Fatalf("status = %d, body=%s", response.Code, response.Body.String())
			}
			var payload contract.SessionStopPayload
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			if payload.State != testCase.wantState {
				t.Fatalf("stop payload = %#v, want state %q", payload, testCase.wantState)
			}
			if (stub.requests > 0) != testCase.wantStopAsk {
				t.Fatalf("stop requests = %d, want a new stop = %v", stub.requests, testCase.wantStopAsk)
			}
		})
	}
}
