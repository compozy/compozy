package session

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store"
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
func (f *resumeFakeHostedMCP) CancelLaunch(context.Context, string)   {}
func (f *resumeFakeHostedMCP) ReleaseSession(context.Context, string) {}

var _ HostedMCPLauncher = (*resumeFakeHostedMCP)(nil)

// resumeFakeStarter records the external-turn sink request and returns an
// open event channel that the resume pump consumes until session shutdown.
type resumeFakeStarter struct {
	mu              sync.Mutex
	begun           []resumeBeginCall
	err             error
	events          chan acp.AgentEvent
	closeOnce       sync.Once
	onFinish        func()
	finishCnt       int
	activeTurnID    string
	activeAdmission bool
	// emptyFirstProbes makes the first N ActivePromptState calls report no live
	// sink, then report activeTurnID. It simulates B publishing in the gap
	// between the admission top probe and the slot snapshot.
	emptyFirstProbes int
	probeCalls       int
	watchedAnswer    string
	beforeWatch      func()
}

// ActivePromptState implements activeTurnProbe so a test can simulate a live
// ACP sink that will receive the answer via turn/steer.
func (f *resumeFakeStarter) ActivePromptState() (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.probeCalls < f.emptyFirstProbes {
		f.probeCalls++
		return "", false
	}
	f.probeCalls++
	return f.activeTurnID, f.activeAdmission
}

func (f *resumeFakeStarter) WatchAsyncResume(turnID, answer string) bool {
	if f.beforeWatch != nil {
		f.beforeWatch()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.activeAdmission || f.activeTurnID != turnID {
		return false
	}
	f.watchedAnswer = answer
	return true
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
		// Buffered so a test's terminal-event sender does not block on the
		// pump and leak a goroutine if the test ends before it is read.
		f.events = make(chan acp.AgentEvent, 16)
	}
	return f.events, func() {
		f.mu.Lock()
		f.finishCnt++
		hook := f.onFinish
		f.mu.Unlock()
		if hook != nil {
			hook()
		}
	}, nil
}

func (f *resumeFakeStarter) beginCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.begun)
}

// closeEvents closes the fake source exactly once, mirroring the real starter
// whose source closes when the external-turn gate drains.
func (f *resumeFakeStarter) closeEvents() {
	f.mu.Lock()
	events := f.events
	f.mu.Unlock()
	if events == nil {
		return
	}
	f.closeOnce.Do(func() { close(events) })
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
	t.Run("Should bind the run and occupy the turn with the resumed identity", func(t *testing.T) {
		t.Parallel()

		hosted := &resumeFakeHostedMCP{}
		starter := &resumeFakeStarter{}
		h := newHarness(t, WithHostedMCPLauncher(hosted))
		sess := resumeTestSession(t, h)

		if err := h.manager.handleAsyncClarifyResume(t.Context(), sess.ID, starter, "Sync now"); err != nil {
			t.Fatalf("handleAsyncClarifyResume() error = %v", err)
		}
		// The fake source stays open until closed; release the parked pump and join
		// its tracked task so an assertion failure below cannot leave a goroutine
		// racing the session-stop cleanup.
		t.Cleanup(func() {
			starter.closeEvents()
			drainCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if err := h.manager.WaitForPromptDrains(drainCtx); err != nil {
				t.Errorf("async resume pump did not drain after source close: %v", err)
			}
		})

		// The accepted answer must be carried into recovery so a transport failure
		// restates it instead of sending an empty prompt (#2220 Major).
		sess.mu.Lock()
		recoveryMessage := ""
		if sess.currentPromptRecovery != nil {
			recoveryMessage = sess.currentPromptRecovery.originalMessage
		}
		sess.mu.Unlock()
		if recoveryMessage != "Sync now" {
			t.Fatalf("recovery originalMessage = %q, want the accepted answer %q", recoveryMessage, "Sync now")
		}
		if _, message := recoveredPromptPayload(
			sess.currentPromptRecovery,
			store.SessionRuntimeRecoveryRuntimeExit,
		); message != "Sync now" {
			t.Fatalf("recoveredPromptPayload message = %q, want the accepted answer", message)
		}
		hosted.mu.Lock()
		if len(hosted.binds) != 1 {
			hosted.mu.Unlock()
			t.Fatalf("BindRun calls = %d, want exactly 1", len(hosted.binds))
		}
		bind := hosted.binds[0]
		hosted.mu.Unlock()
		if bind.sessionID != sess.ID || bind.runID == "" || bind.generation <= 0 {
			t.Fatalf(
				"BindRun record = %+v, want session %q with non-empty run id and positive generation",
				bind,
				sess.ID,
			)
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
	})
}

func TestHandleAsyncClarifyResumeBusySlotCanceledAborts(t *testing.T) {
	t.Parallel()
	t.Run("Should abort without binding when the busy slot wait is canceled", func(t *testing.T) {
		t.Parallel()

		hosted := &resumeFakeHostedMCP{}
		starter := &resumeFakeStarter{}
		h := newHarness(t, WithHostedMCPLauncher(hosted))
		sess := resumeTestSession(t, h)

		// Simulate the originating prompt turn teardown still owning the slot:
		// the setup critical section is balanced, but currentTurnID remains set and
		// its completion channel is open.
		if _, err := sess.beginExclusivePromptSetupForRequest(promptRequest{
			target:     sess.ID,
			turnID:     "occupy-turn",
			turnSource: TurnSourceUser,
		}, func() {}); err != nil {
			t.Fatalf("occupy beginExclusivePromptSetupForRequest() error = %v", err)
		}
		sess.finishPromptSetup()
		t.Cleanup(func() { clearPromptState(sess, "occupy-turn") })

		// The wait is event-driven on teardown, so a caller cancellation is what
		// aborts it; a short wall-clock deadline must no longer give up.
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		err := h.manager.handleAsyncClarifyResume(ctx, sess.ID, starter, "")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("handleAsyncClarifyResume() with canceled ctx error = %v, want context.Canceled", err)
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
	})
}

// TestHandleAsyncClarifyResumeSkipsLiveTurnSteer locks the codex-acp async
// answer contract: when the session is still running, an accepted answer joins
// the current turn through turn/steer and the existing sink routes its events.
// Attachment must return immediately (so Accept is not withheld) and must not
// bind or open a competing external sink (#2220 review Major).
func TestHandleAsyncClarifyResumeSkipsLiveTurnSteer(t *testing.T) {
	t.Parallel()
	t.Run("Should steer a live turn instead of binding a competing sink", func(t *testing.T) {
		t.Parallel()

		hosted := &resumeFakeHostedMCP{}
		starter := &resumeFakeStarter{activeTurnID: "live-steer-turn"}
		h := newHarness(t, WithHostedMCPLauncher(hosted))
		sess := resumeTestSession(t, h)
		t.Cleanup(func() {
			starter.closeEvents()
			drainCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if err := h.manager.WaitForPromptDrains(drainCtx); err != nil {
				t.Errorf("async resume pump did not drain after source close: %v", err)
			}
		})

		if err := h.manager.handleAsyncClarifyResume(t.Context(), sess.ID, starter, "answer"); err != nil {
			t.Fatalf("handleAsyncClarifyResume() with a live turn error = %v, want nil", err)
		}
		if starter.watchedAnswer != "answer" {
			t.Fatal("live turn did not register the answer before Accept")
		}
		if starter.beginCount() != 0 {
			t.Fatalf("BeginExternalTurn calls = %d, want 0 for a live turn", starter.beginCount())
		}
		hosted.mu.Lock()
		bindCount := len(hosted.binds)
		hosted.mu.Unlock()
		if bindCount != 0 {
			t.Fatalf("BindRun calls = %d, want 0 for a live turn", bindCount)
		}
	})
}

// TestHandleAsyncClarifyResumeClosedProbeStillAttaches locks the snapshot race
// mitigation: a published sink whose terminal admission is already closed is
// ending, not a valid steer target, so attachment must proceed rather than skip.
func TestHandleAsyncClarifyResumeClosedProbeStillAttaches(t *testing.T) {
	t.Parallel()
	t.Run("Should still attach when the probed sink is already closing", func(t *testing.T) {
		t.Parallel()

		starter := &resumeFakeStarter{activeTurnID: "ending-turn", activeAdmission: true}
		h := newHarness(t)
		sess := resumeTestSession(t, h)
		t.Cleanup(func() {
			starter.closeEvents()
			drainCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if err := h.manager.WaitForPromptDrains(drainCtx); err != nil {
				t.Errorf("async resume pump did not drain after closed-probe source close: %v", err)
			}
		})

		if err := h.manager.handleAsyncClarifyResume(t.Context(), sess.ID, starter, "answer"); err != nil {
			t.Fatalf("handleAsyncClarifyResume() error = %v, want attachment for a closing sink", err)
		}
		if starter.beginCount() != 1 {
			t.Fatalf("BeginExternalTurn calls = %d, want 1 when the probed sink is closing", starter.beginCount())
		}
	})
}

// asyncResumeLegacyDeadline is the fixed one-second give-up bound the slot
// wait used before it became event-driven. The slow-teardown test dwells past
// it so reintroducing that timeout fails the test.
const asyncResumeLegacyDeadline = time.Second

// TestHandleAsyncClarifyResumeWaitsForSlowSlotTeardown locks the Major review
// finding: a synchronous turn.end hook can hold CurrentTurnID past the old
// one-second wait. Attachment must wait for clearPromptState (which closes
// currentPromptDone after hooks) instead of permanently skipping while the
// elicitation still returns Accept and the adapter steers an untracked turn.
func TestHandleAsyncClarifyResumeWaitsForSlowSlotTeardown(t *testing.T) {
	t.Parallel()
	t.Run("Should wait for slow slot teardown past the old deadline before attaching", func(t *testing.T) {
		t.Parallel()

		hosted := &resumeFakeHostedMCP{}
		starter := &resumeFakeStarter{}
		h := newHarness(t, WithHostedMCPLauncher(hosted))
		sess := resumeTestSession(t, h)

		if _, err := sess.beginExclusivePromptSetupForRequest(promptRequest{
			target:     sess.ID,
			turnID:     "occupy-turn",
			turnSource: TurnSourceUser,
		}, func() {}); err != nil {
			t.Fatalf("occupy beginExclusivePromptSetupForRequest() error = %v", err)
		}
		sess.finishPromptSetup()
		t.Cleanup(func() { clearPromptState(sess, "occupy-turn") })

		// Release the parked pump after the fake slot teardown completes. This runs
		// AFTER the worker-join cleanup below (cleanups are LIFO).
		t.Cleanup(func() {
			starter.closeEvents()
			drainCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if err := h.manager.WaitForPromptDrains(drainCtx); err != nil {
				t.Errorf("async resume pump did not drain after source close: %v", err)
			}
		})

		attachCtx, cancelAttach := context.WithCancel(t.Context())
		workerDone := make(chan struct{})
		waitEntered := make(chan struct{})
		var enterOnce sync.Once
		h.manager.asyncResumeWaitEntered = func() {
			enterOnce.Do(func() { close(waitEntered) })
		}
		// Join the attachment worker on every exit path (including a t.Fatal while
		// waiting on errCh) before closing the source and draining the pump.
		t.Cleanup(func() {
			cancelAttach()
			select {
			case <-workerDone:
			case <-time.After(2 * time.Second):
				t.Error("attachment worker did not exit after cancellation")
			}
		})

		errCh := make(chan error, 1)
		go func() {
			defer close(workerDone)
			errCh <- h.manager.handleAsyncClarifyResume(attachCtx, sess.ID, starter, "Sync now")
		}()

		// Synchronize on the worker actually entering the teardown wait instead of
		// a fixed sleep, then assert it stays blocked until teardown releases.
		select {
		case <-waitEntered:
		case <-time.After(2 * time.Second):
			t.Fatal("attachment worker did not enter the slot wait")
		}
		select {
		case err := <-errCh:
			t.Fatalf("attachment returned before teardown released the slot: %v", err)
		default:
		}

		// Hold the slot past the wait's former one-second give-up deadline. The
		// current wait is event-driven with no clock-based deadline, but this dwell
		// kills the mutation that reintroduces a fixed short timeout: such a
		// timeout would fire during the hold and surface on the next check. The
		// entered signal above remains the synchronization; this sleep is only a
		// mutation-killing window, not a readiness wait.
		time.Sleep(asyncResumeLegacyDeadline + 100*time.Millisecond)
		select {
		case err := <-errCh:
			t.Fatalf("attachment returned while the slot was still held past the old deadline: %v", err)
		default:
		}

		// Finish the originating turn's teardown: clearPromptState closes the
		// completion channel the handler is waiting on.
		clearPromptState(sess, "occupy-turn")

		select {
		case err := <-errCh:
			if err != nil {
				t.Fatalf("handleAsyncClarifyResume() after teardown error = %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("attachment did not proceed after slot teardown")
		}
		if starter.beginCount() != 1 {
			t.Fatalf("BeginExternalTurn calls = %d, want 1 after teardown", starter.beginCount())
		}
	})
}

// TestWaitForAsyncResumeSlotDoesNotWaitForReplacementTurn locks the CR Major
// snapshot race: the turn id and completion channel must be captured as one
// pair. If A clears and queued B claims the slot while the waiter arms, the
// waiter must return on A's closed channel and leave B's channel untouched;
// reading id and channel through separate locks could instead bind the wait to
// B and withhold Accept until B ends (#2220 review).
func TestWaitForAsyncResumeSlotDoesNotWaitForReplacementTurn(t *testing.T) {
	t.Parallel()
	t.Run("Should return on the released turn A channel and not wait for replacement turn B", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		sess := resumeTestSession(t, h)
		sess.setCurrentTurnID("turn-A")

		attachCtx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()

		var waited bool
		err := waitForAsyncResumeSlot(attachCtx, sess, func() {
			waited = true
			// Interleave the A->B reclaim exactly while the wait is arming.
			clearPromptState(sess, "turn-A")
			sess.setCurrentTurnID("turn-B")
		}, nil, "answer")
		if err != nil {
			t.Fatalf("waitForAsyncResumeSlot() error = %v, want nil after A released", err)
		}
		if !waited {
			t.Fatal("onWait signal was not invoked for the occupied slot")
		}
		if got := sess.CurrentTurnID(); got != "turn-B" {
			t.Fatalf("current turn = %q, want still turn-B (waiter must not wait on B)", got)
		}
	})
}

// TestWaitForAsyncResumeSlotYieldsToLiveReplacement pins the round-9 Major:
// when queued turn B has already claimed the slot and published a live sink
// before the snapshot, the wait must yield errAsyncResumeLiveTurn immediately
// instead of blocking on B's still-open completion channel.
func TestWaitForAsyncResumeSlotYieldsToLiveReplacement(t *testing.T) {
	t.Parallel()
	t.Run("Should yield immediately when the replacement turn has a live sink", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		sess := resumeTestSession(t, h)
		// B owns the slot with an open completion channel and a live ACP sink.
		sess.setCurrentTurnID("turn-B")
		starter := &resumeFakeStarter{activeTurnID: "turn-B"}

		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		start := time.Now()
		err := waitForAsyncResumeSlot(ctx, sess, nil, starter, "answer")
		if !errors.Is(err, errAsyncResumeLiveTurn) {
			t.Fatalf("waitForAsyncResumeSlot() error = %v, want errAsyncResumeLiveTurn", err)
		}
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Fatalf("wait blocked on live B for %v; want immediate yield", elapsed)
		}
	})
}

// TestHandleAsyncClarifyResumeBFlipsLiveBetweenProbeAndSnapshot proves the
// full gap: the top admission probe sees no live sink, but B publishes before
// the slot snapshot; the handler must skip attachment (zero Begin calls) and
// return nil so the answer steers into B.
func TestHandleAsyncClarifyResumeBFlipsLiveBetweenProbeAndSnapshot(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should skip attachment when the replacement turn becomes live between probe and snapshot",
		func(t *testing.T) {
			t.Parallel()

			starter := &resumeFakeStarter{
				activeTurnID:     "turn-B",
				emptyFirstProbes: 1,
			}
			h := newHarness(t)
			sess := resumeTestSession(t, h)
			// B has claimed the slot through the real exclusive setup path (source and
			// turn id set; setup counter balanced) but its sink only becomes live on
			// the second probe, modeling publication in the probe→claim gap.
			if _, err := sess.beginExclusivePromptSetupForRequest(promptRequest{
				target:     sess.ID,
				turnID:     "turn-B",
				turnSource: TurnSourceUser,
			}, func() {}); err != nil {
				t.Fatalf("occupy beginExclusivePromptSetupForRequest() error = %v", err)
			}
			sess.finishPromptSetup()
			t.Cleanup(func() { clearPromptState(sess, "turn-B") })

			if err := h.manager.handleAsyncClarifyResume(t.Context(), sess.ID, starter, "answer"); err != nil {
				t.Fatalf("handleAsyncClarifyResume() error = %v, want nil (steer into live B)", err)
			}
			if starter.watchedAnswer != "answer" {
				t.Fatal("re-probe did not register the answer before Accept")
			}
			if starter.beginCount() != 0 {
				t.Fatalf("BeginExternalTurn calls = %d, want 0 when B is live at snapshot", starter.beginCount())
			}
		},
	)
}

// TestHandleAsyncClarifyResumeYieldsAfterSetupPublication covers the residual
// round-10 race: B claims the session slot (setup count held) before the
// snapshot, but its ACP sink is published only after the snapshot probe
// returns empty. The single-shot wait wakes on setup completion and the
// admission loop's next probe yields the live sink, so the handler returns nil
// and opens no competing sink instead of blocking on B's completion channel.
func TestHandleAsyncClarifyResumeYieldsAfterSetupPublication(t *testing.T) {
	t.Parallel()
	t.Run("Should re-probe and yield when the replacement sink publishes after setup", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		sess := resumeTestSession(t, h)
		sess.setCurrentTurnID("turn-B")
		t.Cleanup(func() { clearPromptState(sess, "turn-B") })
		// B is mid-setup: exclusive counter held with an open completion signal.
		setupDone := make(chan struct{})
		sess.mu.Lock()
		sess.promptSetupCount = 1
		sess.promptSetupDone = setupDone
		sess.mu.Unlock()

		// The first two probes (loop top + wait snapshot) see no sink; the entered
		// callback publishes B's sink and completes setup before the next probe.
		starter := &resumeFakeStarter{emptyFirstProbes: 2}
		h.manager.asyncResumeWaitEntered = func() {
			starter.mu.Lock()
			starter.activeTurnID = "turn-B"
			starter.mu.Unlock()
			sess.finishPromptSetup()
		}

		start := time.Now()
		if err := h.manager.handleAsyncClarifyResume(t.Context(), sess.ID, starter, "answer"); err != nil {
			t.Fatalf("handleAsyncClarifyResume() error = %v, want nil (steer into published B)", err)
		}
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Fatalf("attachment blocked past B setup publication for %v; want prompt re-probe", elapsed)
		}
		if starter.beginCount() != 0 {
			t.Fatalf("BeginExternalTurn calls = %d, want 0 when B publishes during setup", starter.beginCount())
		}
	})
}

func TestHandleAsyncClarifyResumeBindFailureRollsBack(t *testing.T) {
	t.Parallel()
	t.Run("Should roll back and release the bind when BindRun fails", func(t *testing.T) {
		t.Parallel()

		hosted := &resumeFakeHostedMCP{bindErr: errors.New("bind denied")}
		starter := &resumeFakeStarter{}
		h := newHarness(t, WithHostedMCPLauncher(hosted))
		sess := resumeTestSession(t, h)

		if err := h.manager.handleAsyncClarifyResume(t.Context(), sess.ID, starter, ""); err == nil {
			t.Fatal("handleAsyncClarifyResume() with BindRun failure error = nil, want error")
		} else if !strings.Contains(err.Error(), "bind denied") {
			t.Fatalf("bind-failure error = %q, want the injected BindRun cause", err.Error())
		}
		if got := sess.CurrentTurnID(); got != "" {
			t.Fatalf("currentTurnID = %q after bind failure, want cleared", got)
		}
		if starter.beginCount() != 0 {
			t.Fatalf("BeginExternalTurn after bind failure = %d calls, want 0", starter.beginCount())
		}
	})
}

func TestHandleAsyncClarifyResumeToleratesMissingHostedLaunch(t *testing.T) {
	t.Parallel()
	t.Run("Should attach the resume sink when hosted MCP is disabled", func(t *testing.T) {
		t.Parallel()

		// A Codex provider with session_mcp=false never mints a hosted launch, yet
		// the async clarification callback is still registered for every Codex
		// session. The missing-launch sentinel means hosted MCP is inactive by
		// configuration, not a lost required bind: the resumed turn must keep its
		// external sink so the accepted answer's output reaches the transcript
		// (greptile P1 on #2220). Non-sentinel bind failures still roll back.
		hosted := &resumeFakeHostedMCP{bindErr: ErrHostedRunLaunchMissing}
		starter := &resumeFakeStarter{}
		h := newHarness(t, WithHostedMCPLauncher(hosted))
		sess := resumeTestSession(t, h)

		if err := h.manager.handleAsyncClarifyResume(t.Context(), sess.ID, starter, "answer"); err != nil {
			t.Fatalf("handleAsyncClarifyResume() error = %v, want nil for a session without hosted MCP", err)
		}
		t.Cleanup(func() {
			starter.closeEvents()
			drainCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if err := h.manager.WaitForPromptDrains(drainCtx); err != nil {
				t.Errorf("async resume pump did not drain after source close: %v", err)
			}
		})

		if starter.beginCount() != 1 {
			t.Fatalf("BeginExternalTurn calls = %d, want 1 so the resumed output is attached", starter.beginCount())
		}
		if got := sess.CurrentTurnID(); got == "" {
			t.Fatal("currentTurnID empty after tolerated missing launch; resume turn was rolled back")
		}
	})
}

func TestHandleAsyncClarifyResumeSinkFailureReleasesRun(t *testing.T) {
	t.Parallel()
	t.Run("Should release the acquired run and clear the turn when the sink fails", func(t *testing.T) {
		t.Parallel()

		hosted := &resumeFakeHostedMCP{}
		starter := &resumeFakeStarter{err: errors.New("sink busy")}
		h := newHarness(t, WithHostedMCPLauncher(hosted))
		sess := resumeTestSession(t, h)

		if err := h.manager.handleAsyncClarifyResume(t.Context(), sess.ID, starter, ""); err == nil {
			t.Fatal("handleAsyncClarifyResume() with sink failure error = nil, want error")
		} else if !strings.Contains(err.Error(), "sink busy") {
			t.Fatalf("sink-failure error = %q, want the injected BeginExternalTurn cause", err.Error())
		}
		hosted.mu.Lock()
		releaseCount := len(hosted.releases)
		releases := append([]resumeBindCall(nil), hosted.releases...)
		binds := append([]resumeBindCall(nil), hosted.binds...)
		hosted.mu.Unlock()
		if releaseCount != 1 {
			t.Fatalf("ReleaseRun calls after sink failure = %d, want 1", releaseCount)
		}
		if len(binds) != 1 || releases[0] != binds[0] {
			t.Fatalf("rollback release %+v does not match acquired bind %+v", releases, binds)
		}
		if got := sess.CurrentTurnID(); got != "" {
			t.Fatalf("currentTurnID = %q after sink failure, want cleared", got)
		}
	})
}

// TestHandleAsyncClarifyResumeRollbackKicksQueuedInput guards the Major review
// finding: when a prompt was enqueued while the synthetic resume setup owned the
// slot, the enqueue kick saw IsPrompting and skipped scheduling. A rollback
// (here the sink fails) clears the turn and releases the setup counter but no
// pump finalizer runs, so handle must kick the queue itself after release.
func TestHandleAsyncClarifyResumeRollbackKicksQueuedInput(t *testing.T) {
	t.Parallel()
	t.Run("Should kick queued input after a rollback releases the slot", func(t *testing.T) {
		t.Parallel()

		database := openManagerInputQueueStore(t)
		starter := &resumeFakeStarter{err: errors.New("sink busy")}
		h := newHarness(t, WithSessionInputQueueStore(database))
		registerManagerInputQueueWorkspace(t, database, h)
		sess := resumeTestSession(t, h)
		registerManagerInputQueueSession(t, database, h, sess)

		if _, _, err := database.EnqueueSessionInput(t.Context(), store.SessionInputQueueInsert{
			ID: "queued-after-rollback", SessionID: sess.ID, Text: "next queued prompt", QueueCap: 2,
			Now: time.Now().UTC(),
		}); err != nil {
			t.Fatalf("EnqueueSessionInput() error = %v", err)
		}

		if err := h.manager.handleAsyncClarifyResume(t.Context(), sess.ID, starter, "answer"); err == nil {
			t.Fatal("handleAsyncClarifyResume() with sink failure error = nil, want rollback")
		}

		waitForCondition(t, "queued input kicked after resume rollback", func() bool {
			return len(managerPromptCalls(h)) >= 1
		})
	})
}

func TestIsCodexResolvedProvider(t *testing.T) {
	t.Parallel()
	t.Run("Should resolve codex providers and executable-backed custom names", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name     string
			resolved compozyconfig.ResolvedAgent
			want     bool
		}{
			{
				name:     "Should match codex provider",
				resolved: compozyconfig.ResolvedAgent{Provider: "codex"},
				want:     true,
			},
			{
				name:     "Should match codex runtime provider",
				resolved: compozyconfig.ResolvedAgent{RuntimeProvider: "codex"},
				want:     true,
			},
			{
				name:     "Should match case-insensitively with whitespace",
				resolved: compozyconfig.ResolvedAgent{Provider: "  Codex "},
				want:     true,
			},
			{
				name:     "Should reject claude provider",
				resolved: compozyconfig.ResolvedAgent{Provider: "claude", RuntimeProvider: "anthropic"},
				want:     false,
			},
			{
				name:     "Should reject empty provider",
				resolved: compozyconfig.ResolvedAgent{},
				want:     false,
			},
			{
				name: "Should match a custom-named provider launching the codex-acp executable",
				resolved: compozyconfig.ResolvedAgent{
					Provider: "my-codex", Command: "codex-acp",
				},
				want: true,
			},
			{
				name: "Should match a custom-named provider launching codex-acp by path",
				resolved: compozyconfig.ResolvedAgent{
					RuntimeProvider: "my-codex", Command: "/usr/local/bin/codex-acp",
				},
				want: true,
			},
			{
				name: "Should not match a custom provider launching another bridge",
				resolved: compozyconfig.ResolvedAgent{
					Provider: "my-agent", Command: "claude-agent-acp",
				},
				want: false,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				if got := isCodexResolvedProvider(tc.resolved); got != tc.want {
					t.Fatalf("isCodexResolvedProvider() = %v, want %v", got, tc.want)
				}
			})
		}
	})
}

func TestHandleAsyncClarifyResumeUnknownSession(t *testing.T) {
	t.Parallel()
	t.Run("Should reject an unknown session without starting an external turn", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		starter := &resumeFakeStarter{}
		if err := h.manager.handleAsyncClarifyResume(t.Context(), "sess-does-not-exist", starter, ""); err == nil {
			t.Fatal("handleAsyncClarifyResume() for unknown session error = nil, want lookup error")
		} else if !errors.Is(err, ErrSessionNotFound) {
			t.Fatalf("unknown-session error = %v, want ErrSessionNotFound", err)
		}
		if starter.beginCount() != 0 {
			t.Fatal("BeginExternalTurn must not be called for an unknown session")
		}
	})
}

// TestHandleAsyncClarifyResumeSyntheticDoneReleasesRun proves the terminal
// event the ACP boundary synthesizes drives the normal pump finalization: the
// hosted run bind is released and the session turn slot is cleared, which is
// what lets the next prompt attach instead of leaking the run.
func TestHandleAsyncClarifyResumeSyntheticDoneReleasesRun(t *testing.T) {
	t.Parallel()
	t.Run("Should release the run and clear the turn after the synthetic Done event", func(t *testing.T) {
		t.Parallel()

		hosted := &resumeFakeHostedMCP{}
		starter := &resumeFakeStarter{}
		h := newHarness(t, WithHostedMCPLauncher(hosted))
		sess := resumeTestSession(t, h)

		if err := h.manager.handleAsyncClarifyResume(t.Context(), sess.ID, starter, ""); err != nil {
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
		// the fake starter stands in for the channel it returns. The fake channel
		// is buffered, so the synchronous send cannot block and needs no sender
		// goroutine to join.
		events <- acp.AgentEvent{
			Type:             acp.EventTypeDone,
			SessionID:        sess.ID,
			TurnID:           turnID,
			Timestamp:        time.Now().UTC(),
			StopReason:       string(acp.PromptStopReasonEndTurn),
			PromptStopReason: acp.PromptStopReasonEndTurn,
		}

		deadline := time.Now().Add(5 * time.Second)
		settled := false
		for time.Now().Before(deadline) {
			hosted.mu.Lock()
			releases := len(hosted.releases)
			hosted.mu.Unlock()
			if releases > 1 {
				t.Fatalf("ReleaseRun calls = %d after synthetic Done, want exactly 1", releases)
			}
			if releases == 1 && sess.CurrentTurnID() == "" {
				settled = true
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if !settled {
			hosted.mu.Lock()
			releaseCount := len(hosted.releases)
			hosted.mu.Unlock()
			t.Fatalf("timed out waiting for exactly one release and a clear turn; releases=%d turnID=%q",
				releaseCount, sess.CurrentTurnID())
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
	})
}

// TestHandleAsyncClarifyResumeDispatchesTurnStartAndEndPair locks the hook
// contract for the synthetic resume turn: the pump emits turn.end for the new
// turn ID, so turn.start must be dispatched first for the same ID. Extensions
// that track work from turn.start otherwise observe an end without a start.
func TestHandleAsyncClarifyResumeDispatchesTurnStartAndEndPair(t *testing.T) {
	t.Parallel()
	t.Run("Should dispatch turn.start before turn.end with the answer and synthetic class", func(t *testing.T) {
		t.Parallel()

		var (
			hookMu sync.Mutex
			starts []hookspkg.TurnStartPayload
			ends   []hookspkg.TurnEndPayload
			order  []string
		)
		dispatcher := &spyHookDispatcher{}
		dispatcher.dispatchTurnStartFn = func(_ context.Context, payload hookspkg.TurnStartPayload) (hookspkg.TurnStartPayload, error) {
			hookMu.Lock()
			defer hookMu.Unlock()
			starts = append(starts, payload)
			order = append(order, "start:"+payload.TurnID)
			return payload, nil
		}
		dispatcher.dispatchTurnEndFn = func(_ context.Context, payload hookspkg.TurnEndPayload) (hookspkg.TurnEndPayload, error) {
			hookMu.Lock()
			defer hookMu.Unlock()
			ends = append(ends, payload)
			order = append(order, "end:"+payload.TurnID)
			return payload, nil
		}

		starter := &resumeFakeStarter{}
		h := newHarness(t, WithHookSet(fullHookSet(dispatcher)))
		sess := resumeTestSession(t, h)

		const answer = "Use the tests I just wrote"
		if err := h.manager.handleAsyncClarifyResume(t.Context(), sess.ID, starter, answer); err != nil {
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

		events <- acp.AgentEvent{
			Type:             acp.EventTypeDone,
			SessionID:        sess.ID,
			TurnID:           turnID,
			Timestamp:        time.Now().UTC(),
			StopReason:       string(acp.PromptStopReasonEndTurn),
			PromptStopReason: acp.PromptStopReasonEndTurn,
		}

		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			hookMu.Lock()
			endCount := 0
			for _, p := range ends {
				if p.TurnID == turnID {
					endCount++
				}
			}
			hookMu.Unlock()
			if endCount == 1 {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}

		hookMu.Lock()
		defer hookMu.Unlock()
		var startCount, endCount int
		var startMsg, endMsg string
		var startClass, endClass string
		for _, p := range starts {
			if p.TurnID == turnID {
				startCount++
				startMsg = p.UserMessage
				startClass = p.InputClass
			}
		}
		for _, p := range ends {
			if p.TurnID == turnID {
				endCount++
				endMsg = p.UserMessage
				endClass = p.InputClass
			}
		}
		if startCount != 1 {
			t.Fatalf("turn.start events for resume turn = %d, want 1 (starts=%d)", startCount, len(starts))
		}
		if endCount != 1 {
			t.Fatalf("turn.end events for resume turn = %d, want 1 (ends=%d)", endCount, len(ends))
		}
		if startMsg != answer {
			t.Fatalf("turn.start user message = %q, want the answer %q", startMsg, answer)
		}
		if endMsg != answer {
			t.Fatalf("turn.end user message = %q, want the answer %q", endMsg, answer)
		}
		if startClass != hookInputClassSynthetic || endClass != hookInputClassSynthetic {
			t.Fatalf("input class start=%q end=%q, want %q", startClass, endClass, hookInputClassSynthetic)
		}
		startPos, endPos := -1, -1
		for i, ev := range order {
			if ev == "start:"+turnID && startPos < 0 {
				startPos = i
			}
			if ev == "end:"+turnID && endPos < 0 {
				endPos = i
			}
		}
		if startPos < 0 || endPos < 0 || startPos > endPos {
			t.Fatalf("start/end ordering invalid: order=%v startPos=%d endPos=%d", order, startPos, endPos)
		}
	})
}

// TestHandleAsyncClarifyResumeTurnStartFailureKeepsTurnAttached locks the P1
// contract: an async answer is already accepted and the provider steers the
// resumed turn regardless of the turn.start hook outcome, so a failing start
// hook must be warned about but must NOT detach the run/sink. The turn stays
// attached, opens its external stream, and still completes and releases via the
// normal finalization path.
func TestHandleAsyncClarifyResumeTurnStartFailureKeepsTurnAttached(t *testing.T) {
	t.Parallel()
	t.Run("Should keep the turn attached and finalize after a failing turn.start hook", func(t *testing.T) {
		t.Parallel()

		hosted := &resumeFakeHostedMCP{}
		starter := &resumeFakeStarter{}
		var startCalls int
		dispatcher := &spyHookDispatcher{}
		dispatcher.dispatchTurnStartFn = func(_ context.Context, payload hookspkg.TurnStartPayload) (hookspkg.TurnStartPayload, error) {
			startCalls++
			return payload, errors.New("start hook blocked")
		}
		h := newHarness(t, WithHostedMCPLauncher(hosted), WithHookSet(fullHookSet(dispatcher)))
		sess := resumeTestSession(t, h)

		if err := h.manager.handleAsyncClarifyResume(t.Context(), sess.ID, starter, "answer"); err != nil {
			t.Fatalf(
				"handleAsyncClarifyResume() with a failing turn.start hook error = %v, want nil (attachment must survive)",
				err,
			)
		}
		if startCalls != 1 {
			t.Fatalf("turn.start hook calls = %d, want 1", startCalls)
		}
		if starter.beginCount() != 1 {
			t.Fatalf(
				"BeginExternalTurn after turn.start failure = %d calls, want 1 (turn must stay attached)",
				starter.beginCount(),
			)
		}

		starter.mu.Lock()
		turnID := starter.begun[0].turnID
		events := starter.events
		starter.mu.Unlock()
		events <- acp.AgentEvent{
			Type:             acp.EventTypeDone,
			SessionID:        sess.ID,
			TurnID:           turnID,
			Timestamp:        time.Now().UTC(),
			StopReason:       string(acp.PromptStopReasonEndTurn),
			PromptStopReason: acp.PromptStopReasonEndTurn,
		}

		deadline := time.Now().Add(5 * time.Second)
		settled := false
		for time.Now().Before(deadline) {
			hosted.mu.Lock()
			releases := len(hosted.releases)
			hosted.mu.Unlock()
			if releases == 1 && sess.CurrentTurnID() == "" {
				settled = true
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if !settled {
			hosted.mu.Lock()
			releaseCount := len(hosted.releases)
			hosted.mu.Unlock()
			t.Fatalf("resume turn did not complete after a start-hook failure: releases=%d turnID=%q",
				releaseCount, sess.CurrentTurnID())
		}
	})
}

// TestHandleAsyncClarifyResumeDetachesSinkBeforeSlotCleared locks the H-C
// ordering: the external ACP sink finish must run inside pump finalization
// before clearPromptState exposes the session slot. If it only ran after
// pumpPrompt returned, a concurrent async answer could pass the slot wait and
// be rejected by the still-active ACP sink (#2220 Major).
func TestHandleAsyncClarifyResumeDetachesSinkBeforeSlotCleared(t *testing.T) {
	t.Parallel()
	t.Run("Should finish the sink before clearing the session slot", func(t *testing.T) {
		t.Parallel()

		hosted := &resumeFakeHostedMCP{}
		starter := &resumeFakeStarter{}
		h := newHarness(t, WithHostedMCPLauncher(hosted))
		sess := resumeTestSession(t, h)

		var finishMu sync.Mutex
		turnAtFirstFinish := "<unset>"
		var recordOnce sync.Once
		starter.onFinish = func() {
			finishMu.Lock()
			defer finishMu.Unlock()
			recordOnce.Do(func() { turnAtFirstFinish = sess.CurrentTurnID() })
		}

		if err := h.manager.handleAsyncClarifyResume(t.Context(), sess.ID, starter, ""); err != nil {
			t.Fatalf("handleAsyncClarifyResume() error = %v", err)
		}

		starter.mu.Lock()
		turnID := starter.begun[0].turnID
		events := starter.events
		starter.mu.Unlock()

		// Buffered fake channel: synchronous send completes without a goroutine.
		events <- acp.AgentEvent{
			Type:             acp.EventTypeDone,
			SessionID:        sess.ID,
			TurnID:           turnID,
			Timestamp:        time.Now().UTC(),
			StopReason:       string(acp.PromptStopReasonEndTurn),
			PromptStopReason: acp.PromptStopReasonEndTurn,
		}

		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) && sess.CurrentTurnID() != "" {
			time.Sleep(20 * time.Millisecond)
		}
		if got := sess.CurrentTurnID(); got != "" {
			t.Fatalf("currentTurnID = %q after Done, want cleared", got)
		}

		finishMu.Lock()
		atFinish := turnAtFirstFinish
		finishMu.Unlock()
		if atFinish != turnID {
			t.Fatalf(
				"sink finished while CurrentTurnID = %q, want %q (detach must precede slot clear)",
				atFinish,
				turnID,
			)
		}
	})
}

// TestHandleAsyncClarifyResumeRejectsStaleProcess locks the M8 quick win:
// when the elicitation callback's concrete ACP process is no longer the one
// the session owns, the resume attachment must reject and roll the setup back
// instead of opening a sink with no producer (#2220).
func TestHandleAsyncClarifyResumeRejectsStaleProcess(t *testing.T) {
	t.Parallel()
	t.Run("Should reject and roll back when the ACP process is stale", func(t *testing.T) {
		t.Parallel()

		hosted := &resumeFakeHostedMCP{}
		h := newHarness(t, WithHostedMCPLauncher(hosted))
		sess := resumeTestSession(t, h)

		// A concrete *acp.AgentProcess that is not the session's current native
		// process. It implements externalTurnStarter, but the fence must stop
		// before BeginExternalTurn is called.
		stale := &acp.AgentProcess{}

		err := h.manager.handleAsyncClarifyResume(t.Context(), sess.ID, stale, "answer")
		if err == nil {
			t.Fatal("handleAsyncClarifyResume() with a stale process error = nil, want rejection")
		}
		if !strings.Contains(err.Error(), "no longer owns the session") {
			t.Fatalf("stale-process error = %q, want the ownership rejection", err.Error())
		}
		if got := sess.CurrentTurnID(); got != "" {
			t.Fatalf("currentTurnID = %q after stale-process rejection, want cleared", got)
		}
		hosted.mu.Lock()
		binds := len(hosted.binds)
		hosted.mu.Unlock()
		if binds != 0 {
			t.Fatalf("BindRun calls after stale-process rejection = %d, want 0", binds)
		}
	})
}

// TestBindAndPublishAsyncResumeRejectsGenerationBump proves a runtime generation
// change that lands after the owner check but before publication is rejected and
// rolls the acquired hosted binding back, rather than publishing a stale run
// identity (#2220 Major).
func TestBindAndPublishAsyncResumeRejectsGenerationBump(t *testing.T) {
	t.Parallel()
	t.Run("Should reject a generation bump at publication and roll back the bind", func(t *testing.T) {
		t.Parallel()

		hosted := &resumeFakeHostedMCP{}
		h := newHarness(t, WithHostedMCPLauncher(hosted))
		sess := resumeTestSession(t, h)

		turnState := &promptTurnDispatchState{
			session:    sess,
			turnID:     "turn-gen-stale",
			runID:      "run-gen-stale",
			generation: 1,
		}
		// A runtime transition committed a newer generation before publication.
		sess.mu.Lock()
		sess.RuntimeGeneration = 42
		sess.mu.Unlock()

		rollback := func(release bool) {
			h.manager.rollbackAsyncResume(sess, turnState, func() {}, release)
		}
		_, err := h.manager.bindAndPublishAsyncResume(t.Context(), sess, turnState, rollback)
		if err == nil || !strings.Contains(err.Error(), "generation changed") {
			t.Fatalf("bindAndPublishAsyncResume() error = %v, want generation-changed rejection", err)
		}
		hosted.mu.Lock()
		binds := append([]resumeBindCall(nil), hosted.binds...)
		releases := append([]resumeBindCall(nil), hosted.releases...)
		hosted.mu.Unlock()
		if len(binds) != 1 {
			t.Fatalf("BindRun calls = %d, want 1 before the publication fence", len(binds))
		}
		if len(releases) != 1 || releases[0] != binds[0] {
			t.Fatalf("releases %+v do not roll back the acquired bind %+v", releases, binds)
		}
	})
}

// TestPublishAsyncResumeRunIfCurrentFencesGeneration verifies the atomic
// check-and-publish: a matching generation inserts the run, while a generation
// that advanced under the commit lock rejects without replacing the published
// run. The check and map insert hold session.mu RLock together, so a runtime
// transition cannot interleave (#2220).
func TestPublishAsyncResumeRunIfCurrentFencesGeneration(t *testing.T) {
	t.Parallel()
	t.Run("Should publish only the current generation and fence stale identities", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		sess := resumeTestSession(t, h)

		const generation int64 = 3
		sess.mu.Lock()
		sess.RuntimeGeneration = generation
		sess.mu.Unlock()

		state := &promptTurnDispatchState{
			session:    sess,
			turnID:     "turn-atomic",
			runID:      "run-atomic",
			generation: generation,
		}
		if err := h.manager.publishAsyncResumeRunIfCurrent(sess, state); err != nil {
			t.Fatalf("publishAsyncResumeRunIfCurrent() error = %v, want nil for current generation", err)
		}
		h.manager.mu.RLock()
		_, published := h.manager.activePromptRuns[sess.ID]
		h.manager.mu.RUnlock()
		if !published {
			t.Fatal("current-generation run was not published")
		}

		// A runtime transition advances the generation; the stale resume identity
		// must be rejected and must not overwrite the existing run.
		sess.mu.Lock()
		sess.RuntimeGeneration++
		sess.mu.Unlock()
		stale := &promptTurnDispatchState{
			session:    sess,
			turnID:     "turn-stale",
			runID:      "run-stale",
			generation: generation,
		}
		if err := h.manager.publishAsyncResumeRunIfCurrent(
			sess,
			stale,
		); !errors.Is(
			err,
			ErrAsyncResumeGenerationChanged,
		) {
			t.Fatalf("stale publish error = %v, want ErrAsyncResumeGenerationChanged", err)
		}
		h.manager.mu.RLock()
		identity := h.manager.activePromptRuns[sess.ID]
		h.manager.mu.RUnlock()
		if identity.RunID != "run-atomic" {
			t.Fatalf("published run = %q after stale rejection, want run-atomic", identity.RunID)
		}
	})
}

// TestPublishAsyncResumeTransitionCannotInterleave deterministically proves a
// runtime transition cannot commit between the generation check and the run
// insertion: the publication holds session.mu RLock across both, and the test
// barrier parks it inside that window. A writer TryLock must fail while parked.
func TestPublishAsyncResumeTransitionCannotInterleave(t *testing.T) {
	t.Parallel()
	t.Run("Should hold the session lock across the generation check and run insertion", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		sess := resumeTestSession(t, h)
		const generation int64 = 7
		sess.mu.Lock()
		sess.RuntimeGeneration = generation
		sess.mu.Unlock()
		state := &promptTurnDispatchState{
			session:    sess,
			turnID:     "turn-interleave",
			runID:      "run-interleave",
			generation: generation,
		}

		count, changed := h.manager.PromptActivity()
		if count != 0 || changed == nil {
			t.Fatalf("initial prompt activity = %d, want an idle subscription", count)
		}
		inside := make(chan struct{})
		release := make(chan struct{})
		workerDone := make(chan struct{})
		var releaseOnce sync.Once
		releaseBarrier := func() { releaseOnce.Do(func() { close(release) }) }
		// Join the worker on every exit path (including a t.Fatal while parked), so
		// it cannot outlive the test and race session teardown.
		t.Cleanup(func() {
			releaseBarrier()
			select {
			case <-workerDone:
			case <-time.After(2 * time.Second):
				t.Error("publication worker did not exit after barrier release")
			}
		})
		h.manager.asyncResumePublishBarrier = func() {
			close(inside)
			<-release
		}

		errCh := make(chan error, 1)
		go func() {
			defer close(workerDone)
			errCh <- h.manager.publishAsyncResumeRunIfCurrent(sess, state)
		}()

		select {
		case <-inside:
		case <-time.After(2 * time.Second):
			t.Fatal("publication barrier was not reached")
		}

		// The publication is parked between check and insert while holding the
		// session read lock; an exclusive runtime-transition commit cannot enter.
		if h.manager.mu.TryRLock() {
			h.manager.mu.RUnlock()
			t.Fatal("prompt activity could read a partially published run")
		}
		select {
		case <-changed:
			t.Fatal("prompt activity signaled before publication")
		default:
		}
		if sess.mu.TryLock() {
			sess.mu.Unlock()
			t.Fatal("runtime-transition writer acquired session lock during the publication window")
		}
		sess.mu.RLock()
		current := sess.RuntimeGeneration
		sess.mu.RUnlock()
		if current != generation {
			t.Fatalf("generation changed inside the publication window: got %d want %d", current, generation)
		}

		releaseBarrier()
		select {
		case err := <-errCh:
			if err != nil {
				t.Fatalf("publish after barrier release error = %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("publication did not finish after barrier release")
		}
		select {
		case <-changed:
			if active, next := h.manager.PromptActivity(); active != 1 || next != changed {
				t.Fatalf("prompt count after resume = %d, want 1 on the original subscription", active)
			}
		default:
			t.Fatal("the resume did not signal prompt activity")
		}
		h.manager.clearActivePromptRunForState(sess, state)
		select {
		case <-changed:
			if active, _ := h.manager.PromptActivity(); active != 0 {
				t.Fatalf("prompt count after resume cleanup = %d, want 0", active)
			}
		default:
			t.Fatal("resume cleanup did not signal prompt activity")
		}
	})
}

// Both admission probes must revalidate the same owner before Accept. The
// exclusive setup and hosted binding must have exactly one new identity.
func TestHandleAsyncClarifyResumeProbeTeardown(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		empty int
	}{
		{"Should attach after the initial probe loses the live sink", 0},
		{"Should attach after the busy slot probe loses the live sink", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			hosted := &resumeFakeHostedMCP{}
			h := newHarness(t, WithHostedMCPLauncher(hosted))
			sess := resumeTestSession(t, h)
			if _, err := sess.beginExclusivePromptSetupForRequest(promptRequest{
				target: sess.ID, turnID: "origin", turnSource: TurnSourceUser,
			}, func() {}); err != nil {
				t.Fatal(err)
			}
			sess.finishPromptSetup()
			starter := &resumeFakeStarter{activeTurnID: "origin", emptyFirstProbes: tc.empty}
			watched := false
			starter.beforeWatch = func() {
				if watched || starter.probeCalls != tc.empty+1 {
					t.Fatalf("unexpected watcher on probe %d", starter.probeCalls)
				}
				watched = true
				starter.mu.Lock()
				starter.activeTurnID = ""
				starter.mu.Unlock()
				clearPromptState(sess, "origin")
			}
			t.Cleanup(func() {
				starter.closeEvents()
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				if err := h.manager.WaitForPromptDrains(ctx); err != nil {
					t.Error(err)
				}
			})
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			if err := h.manager.handleAsyncClarifyResume(ctx, sess.ID, starter, "continue"); err != nil {
				t.Fatal(err)
			}
			if !watched || starter.beginCount() != 1 || sess.CurrentTurnID() == "origin" {
				t.Fatal("expected a new external sink")
			}
			hosted.mu.Lock()
			defer hosted.mu.Unlock()
			if len(hosted.binds) != 1 || hosted.binds[0].runID != starter.begun[0].runID ||
				starter.begun[0].turnID != sess.CurrentTurnID() || hosted.binds[0].generation != starter.begun[0].generation {
				t.Fatalf("mismatched run and sink: %+v %+v", hosted.binds, starter.begun)
			}
		})
	}
}

// A second submission can observe the old turn's completion synchronously.
// It must never observe an idle slot while the adapter already has output.
func TestHandleAsyncClarifyResumeBufferedAdmission(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		stale     bool
		failOpen  bool
		late      bool
		competing bool
	}{
		{name: "Should transfer the completed turn directly to the buffered resume"},
		{name: "Should claim a released slot when late output wins", late: true},
		{name: "Should keep a user prompt that wins while a late resume prepares", late: true, competing: true},
		{name: "Should refuse late output after a different prompt has finished", late: true, stale: true},
		{name: "Should preserve the current user turn when settlement is stale", stale: true},
		{name: "Should release the reservation if the resumed sink fails", failOpen: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			sess := resumeTestSession(t, h)
			starter := &resumeFakeStarter{}
			t.Cleanup(func() {
				starter.closeEvents()
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				if err := h.manager.WaitForPromptDrains(ctx); err != nil {
					t.Error(err)
				}
			})
			claim := func(turn string) error {
				_, err := sess.beginExclusivePromptSetupForRequest(promptRequest{
					target: sess.ID, turnID: turn, turnSource: TurnSourceUser,
				}, func() {})
				if err == nil {
					sess.finishPromptSetup()
				}
				return err
			}
			if err := claim("original"); err != nil {
				t.Fatal(err)
			}
			defer clearPromptState(sess, "original")
			done, _, _ := sess.asyncSlotSnapshot()
			if tc.late {
				if !clearPromptState(sess, "original") {
					t.Fatal("missing original owner")
				}
				if tc.stale {
					if err := claim("user"); err != nil {
						t.Fatal(err)
					}
					if !clearPromptState(sess, "user") {
						t.Fatal("missing competing owner")
					}
				}
			}
			// Stop also allocates a turn ID while holding the session lock.
			// Limit the competing admission to this resume attempt.
			newTurnID := h.manager.newTurnID
			defer func() { h.manager.newTurnID = newTurnID }()
			defer clearPromptState(sess, "user")
			var compete sync.Once
			h.manager.newTurnID = func() (string, error) {
				if tc.competing {
					if err := claim("user"); err != nil {
						t.Fatal(err)
					}
				}
				if tc.late {
					return newTurnID()
				}
				compete.Do(func() {
					if err := claim("competitor"); !errors.Is(err, ErrPromptInProgress) {
						t.Errorf("competing admission during setup returned %v", err)
					}
				})
				return newTurnID()
			}
			predecessor := "original"
			if tc.stale && !tc.late {
				predecessor = "older"
			}
			events, unsubscribe, err := h.manager.SubscribeSessionCatalogEvents(t.Context(), CatalogScope{
				ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer unsubscribe()
			if tc.failOpen {
				starter.err = errors.New("cannot open test sink")
			}
			err = h.manager.attachAsyncResume(t.Context(), sess, starter, "Continue", predecessor)
			if tc.stale || tc.competing {
				want := "original"
				if tc.late {
					want = ""
				}
				if tc.competing {
					want = "user"
				}
				if !errors.Is(err, ErrPromptInProgress) || sess.CurrentTurnID() != want || starter.beginCount() != 0 {
					t.Fatalf("stale handoff changed the current turn: %v", err)
				}
				return
			}
			select {
			case <-done:
			default:
				t.Fatal("the completed turn retained its waiters")
			}
			if tc.failOpen {
				if !errors.Is(err, starter.err) || sess.IsPrompting() {
					t.Fatalf("sink error = %v, busy = %t", err, sess.IsPrompting())
				}
				select {
				case event := <-events:
					if event.Kind != CatalogEventUpserted || event.SessionID != sess.ID {
						t.Fatalf("release event = %+v", event)
					}
				default:
					t.Fatal("the failed resume left the catalog without a release event")
				}
				return
			}
			if err != nil || starter.beginCount() != 1 || sess.CurrentTurnID() != starter.begun[0].turnID {
				t.Fatalf("buffered admission returned %v on turn %q", err, sess.CurrentTurnID())
			}
			if clearPromptState(sess, "original") || !errors.Is(claim("competitor"), ErrPromptInProgress) {
				t.Fatal("late cleanup exposed the slot to a competing submission")
			}
		})
	}
}
