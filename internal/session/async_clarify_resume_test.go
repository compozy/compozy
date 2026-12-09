package session

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

// resumeFakeHostedMCP records run binding calls for the async-clarify resume
// attachment tests.
type resumeFakeHostedMCP struct {
	mu       sync.Mutex
	binds    []resumeBindCall
	releases []resumeBindCall
	bindErr  error
}

type resumeBindCall struct {
	sessionID  string
	runID      string
	generation int64
}

func (f *resumeFakeHostedMCP) Launch(context.Context, HostedMCPLaunchRequest) (compozyconfig.MCPServer, error) {
	return compozyconfig.MCPServer{}, nil
}
func (f *resumeFakeHostedMCP) ArmLaunch(context.Context, string) error { return nil }
func (f *resumeFakeHostedMCP) WaitForBind(context.Context, string) error {
	return nil
}
func (f *resumeFakeHostedMCP) BindRun(_ context.Context, sessionID, runID string, generation int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.bindErr != nil {
		return f.bindErr
	}
	f.binds = append(f.binds, resumeBindCall{sessionID: sessionID, runID: runID, generation: generation})
	return nil
}
func (f *resumeFakeHostedMCP) ReleaseRun(sessionID, runID string, generation int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.releases = append(f.releases, resumeBindCall{sessionID: sessionID, runID: runID, generation: generation})
}
func (f *resumeFakeHostedMCP) CancelLaunch(string)   {}
func (f *resumeFakeHostedMCP) ReleaseSession(string) {}

var _ HostedMCPLauncher = (*resumeFakeHostedMCP)(nil)

// resumeFakeStarter records the external-turn sink request and returns an
// open event channel that the resume pump consumes until session shutdown.
type resumeFakeStarter struct {
	mu     sync.Mutex
	begun  []resumeBeginCall
	err    error
	events chan acp.AgentEvent
}

type resumeBeginCall struct {
	turnID     string
	runID      string
	generation int64
}

func (f *resumeFakeStarter) BeginExternalTurn(
	_ context.Context,
	turnID, runID string,
	generation int64,
) (<-chan acp.AgentEvent, func(), error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.begun = append(f.begun, resumeBeginCall{turnID: turnID, runID: runID, generation: generation})
	if f.err != nil {
		return nil, nil, f.err
	}
	if f.events == nil {
		f.events = make(chan acp.AgentEvent)
	}
	return f.events, func() {}, nil
}

func (f *resumeFakeStarter) beginCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.begun)
}

func resumeTestSession(t *testing.T, h *harness) *Session {
	t.Helper()
	spec, err := h.manager.prepareCreateStart(t.Context(), &CreateOpts{
		AgentName: "coder",
		Workspace: h.workspaceID,
	})
	if err != nil {
		t.Fatalf("prepareCreateStart() error = %v", err)
	}
	started, err := h.manager.startSession(t.Context(), &spec)
	if err != nil {
		t.Fatalf("startSession() error = %v", err)
	}
	t.Cleanup(func() { reportSessionStop(t, h, started.ID) })
	return started
}

func TestHandleAsyncClarifyResumeBindsRunAndOccupiesTurn(t *testing.T) {
	t.Parallel()

	hosted := &resumeFakeHostedMCP{}
	starter := &resumeFakeStarter{}
	h := newHarness(t, WithHostedMCPLauncher(hosted))
	sess := resumeTestSession(t, h)

	if err := h.manager.handleAsyncClarifyResume(t.Context(), sess.ID, starter); err != nil {
		t.Fatalf("handleAsyncClarifyResume() error = %v", err)
	}

	hosted.mu.Lock()
	if len(hosted.binds) != 1 {
		hosted.mu.Unlock()
		t.Fatalf("BindRun calls = %d, want exactly 1", len(hosted.binds))
	}
	bind := hosted.binds[0]
	hosted.mu.Unlock()
	if bind.sessionID != sess.ID || bind.runID == "" || bind.generation <= 0 {
		t.Fatalf("BindRun record = %+v, want session %q with non-empty run id and positive generation", bind, sess.ID)
	}

	if starter.beginCount() != 1 {
		t.Fatalf("BeginExternalTurn calls = %d, want 1", starter.beginCount())
	}
	starter.mu.Lock()
	begin := starter.begun[0]
	starter.mu.Unlock()
	if begin.runID != bind.runID || begin.generation != bind.generation || begin.turnID == "" {
		t.Fatalf("external turn identity = %+v, want same run/generation as BindRun %+v", begin, bind)
	}
	if got := sess.CurrentTurnID(); got != begin.turnID {
		t.Fatalf("session currentTurnID = %q, want resume turn %q", got, begin.turnID)
	}
}

func TestHandleAsyncClarifyResumeBusySlotSkips(t *testing.T) {
	t.Parallel()

	hosted := &resumeFakeHostedMCP{}
	starter := &resumeFakeStarter{}
	h := newHarness(t, WithHostedMCPLauncher(hosted))
	sess := resumeTestSession(t, h)

	// Simulate the originating prompt turn teardown still owning the slot:
	// the setup critical section is balanced, but currentTurnID remains set.
	if _, err := sess.beginExclusivePromptSetupForRequest(promptRequest{
		target:     sess.ID,
		turnID:     "occupy-turn",
		turnSource: TurnSourceUser,
	}, func() {}); err != nil {
		t.Fatalf("occupy beginExclusivePromptSetupForRequest() error = %v", err)
	}
	sess.finishPromptSetup()
	t.Cleanup(func() { clearPromptState(sess, "occupy-turn") })

	err := h.manager.handleAsyncClarifyResume(t.Context(), sess.ID, starter)
	if err == nil {
		t.Fatal("handleAsyncClarifyResume() on a busy slot error = nil, want skip")
	}
	hosted.mu.Lock()
	bindCount := len(hosted.binds)
	hosted.mu.Unlock()
	if bindCount != 0 {
		t.Fatalf("BindRun calls while slot busy = %d, want 0", bindCount)
	}
	if starter.beginCount() != 0 {
		t.Fatalf("BeginExternalTurn calls while slot busy = %d, want 0", starter.beginCount())
	}
}

func TestHandleAsyncClarifyResumeBindFailureRollsBack(t *testing.T) {
	t.Parallel()

	hosted := &resumeFakeHostedMCP{bindErr: errors.New("bind denied")}
	starter := &resumeFakeStarter{}
	h := newHarness(t, WithHostedMCPLauncher(hosted))
	sess := resumeTestSession(t, h)

	if err := h.manager.handleAsyncClarifyResume(t.Context(), sess.ID, starter); err == nil {
		t.Fatal("handleAsyncClarifyResume() with BindRun failure error = nil, want error")
	}
	if got := sess.CurrentTurnID(); got != "" {
		t.Fatalf("currentTurnID = %q after bind failure, want cleared", got)
	}
	if starter.beginCount() != 0 {
		t.Fatalf("BeginExternalTurn after bind failure = %d calls, want 0", starter.beginCount())
	}
}

func TestHandleAsyncClarifyResumeSinkFailureReleasesRun(t *testing.T) {
	t.Parallel()

	hosted := &resumeFakeHostedMCP{}
	starter := &resumeFakeStarter{err: errors.New("sink busy")}
	h := newHarness(t, WithHostedMCPLauncher(hosted))
	sess := resumeTestSession(t, h)

	if err := h.manager.handleAsyncClarifyResume(t.Context(), sess.ID, starter); err == nil {
		t.Fatal("handleAsyncClarifyResume() with sink failure error = nil, want error")
	}
	hosted.mu.Lock()
	releaseCount := len(hosted.releases)
	hosted.mu.Unlock()
	if releaseCount != 1 {
		t.Fatalf("ReleaseRun calls after sink failure = %d, want 1", releaseCount)
	}
	if got := sess.CurrentTurnID(); got != "" {
		t.Fatalf("currentTurnID = %q after sink failure, want cleared", got)
	}
}

func TestHandleAsyncClarifyResumeUnknownSession(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	starter := &resumeFakeStarter{}
	if err := h.manager.handleAsyncClarifyResume(t.Context(), "sess-does-not-exist", starter); err == nil {
		t.Fatal("handleAsyncClarifyResume() for unknown session error = nil, want lookup error")
	}
	if starter.beginCount() != 0 {
		t.Fatal("BeginExternalTurn must not be called for an unknown session")
	}
}

// TestHandleAsyncClarifyResumeSyntheticDoneReleasesRun proves the terminal
// event the ACP boundary synthesizes drives the normal pump finalization: the
// hosted run bind is released and the session turn slot is cleared, which is
// what lets the next prompt attach instead of leaking the run.
func TestHandleAsyncClarifyResumeSyntheticDoneReleasesRun(t *testing.T) {
	t.Parallel()

	hosted := &resumeFakeHostedMCP{}
	starter := &resumeFakeStarter{}
	h := newHarness(t, WithHostedMCPLauncher(hosted))
	sess := resumeTestSession(t, h)

	if err := h.manager.handleAsyncClarifyResume(t.Context(), sess.ID, starter); err != nil {
		t.Fatalf("handleAsyncClarifyResume() error = %v", err)
	}

	starter.mu.Lock()
	if len(starter.begun) != 1 {
		starter.mu.Unlock()
		t.Fatalf("BeginExternalTurn calls = %d, want 1", len(starter.begun))
	}
	turnID := starter.begun[0].turnID
	events := starter.events
	starter.mu.Unlock()

	// The boundary (real AgentProcess in production) injects a terminal Done;
	// the fake starter stands in for the channel it returns.
	go func() {
		select {
		case events <- acp.AgentEvent{
			Type:             acp.EventTypeDone,
			SessionID:        sess.ID,
			TurnID:           turnID,
			Timestamp:        time.Now().UTC(),
			StopReason:       string(acp.PromptStopReasonEndTurn),
			PromptStopReason: acp.PromptStopReasonEndTurn,
		}:
		case <-t.Context().Done():
		}
	}()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		hosted.mu.Lock()
		releases := len(hosted.releases)
		hosted.mu.Unlock()
		if releases >= 1 && sess.CurrentTurnID() == "" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}

	hosted.mu.Lock()
	releaseCount := len(hosted.releases)
	hosted.mu.Unlock()
	if releaseCount != 1 {
		t.Fatalf("ReleaseRun calls after synthetic Done = %d, want 1", releaseCount)
	}
	if got := sess.CurrentTurnID(); got != "" {
		t.Fatalf("currentTurnID after synthetic Done = %q, want cleared", got)
	}
}
