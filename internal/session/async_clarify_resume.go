package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	hookspkg "github.com/compozy/compozy/internal/hooks"
)

// activeTurnProbe observes a tentative owner and registers the answer before
// returning Accept. Registration fails if that exact sink has already left.
type activeTurnProbe interface {
	ActivePromptState() (turnID string, terminal bool)
	WatchAsyncResume(turnID, answerText string) bool
}

// watchAsyncResume returns true only after the probed sink has registered
// the answer. A terminal or replaced sink must go through admission again.
func watchAsyncResume(starter externalTurnStarter, answerText string) bool {
	probe, ok := starter.(activeTurnProbe)
	if !ok {
		return false
	}
	id, terminal := probe.ActivePromptState()
	id = strings.TrimSpace(id)
	return !terminal && id != "" && probe.WatchAsyncResume(id, answerText)
}

// errAsyncResumeLiveTurn signals that the accepted answer joins a turn that is
// already live (via turn/steer), so no external resume sink is attached.
var errAsyncResumeLiveTurn = errors.New("session: async clarify answer joins a live turn")

// prepareAsyncResumeAdmission resolves whether the answer needs a new external
// turn and claims the exclusive setup slot in one claim→wait→retry loop.
//
// Ordering each iteration: probe the ACP sink for a live steerable turn, then
// take the atomic exclusive claim. A live sink yields errAsyncResumeLiveTurn so
// the handler skips attachment and the answer steers into that turn. A busy
// claim (originating turn tearing down, or a queued prompt B in setup/running)
// waits for one slot-progress signal and re-evaluates; the wait re-probes the
// sink, so a B that publishes in the gap is caught instead of blocking on B's
// channel. Any non-busy claim error is returned. Caller cancellation bounds
// the loop; there is no fixed give-up deadline (#2220 review Majors).
func (m *Manager) prepareAsyncResumeAdmission(
	ctx context.Context,
	sess *Session,
	starter externalTurnStarter,
	answerText, predecessor string,
) (*promptTurnDispatchState, context.Context, context.CancelFunc, func(), error) {
	if predecessor != "" {
		// The pump can finish before its submitter releases setup. Never
		// wait for a competing prompt. The claim rechecks ownership.
		sess.mu.RLock()
		allowed := sess.canResumeAfterLocked(predecessor)
		count, done := sess.promptSetupCount, sess.promptSetupDone
		sess.mu.RUnlock()
		if !allowed {
			return nil, nil, nil, func() {}, ErrPromptInProgress
		}
		if count > 0 {
			select {
			case <-ctx.Done():
				return nil, nil, nil, func() {}, ctx.Err()
			case <-done:
			}
		}
		return m.prepareAsyncResumeTurn(sess, answerText, predecessor)
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, nil, nil, func() {}, err
		}
		if watchAsyncResume(starter, answerText) {
			return nil, nil, nil, func() {}, errAsyncResumeLiveTurn
		}
		turnState, lifeCtx, cancelExecution, finishSetup, prepErr := m.prepareAsyncResumeTurn(sess, answerText, "")
		if prepErr == nil {
			return turnState, lifeCtx, cancelExecution, finishSetup, nil
		}
		if !errors.Is(prepErr, ErrPromptInProgress) {
			return nil, nil, nil, func() {}, fmt.Errorf("session: prepare async resume turn: %w", prepErr)
		}
		if err := waitForAsyncResumeSlot(ctx, sess, m.asyncResumeWaitEntered, starter, answerText); err != nil {
			if errors.Is(err, errAsyncResumeLiveTurn) {
				return nil, nil, nil, func() {}, errAsyncResumeLiveTurn
			}
			return nil, nil, nil, func() {}, fmt.Errorf("session: wait for async resume slot: %w", err)
		}
	}
}

// externalTurnStarter is the ACP process capability needed to open the
// adapter-owned resume turn's event sink without sending a session/prompt.
// *acp.AgentProcess implements it via BeginExternalTurn; tests supply a fake.
type externalTurnStarter interface {
	BeginExternalTurn(
		ctx context.Context,
		turnID, runID string,
		generation int64,
	) (<-chan acp.AgentEvent, func(), error)
}

// handleAsyncClarifyResume attaches a host-owned turn to the adapter-started
// Codex turn that follows an async clarify answer (compozy/compozy#2170).
//
// For a Codex request_user_input_async card, codex-acp returns the answer to
// the elicitation response and then steers a new Codex turn inside its
// app-server on the same ACP session. That resumed turn is not a Compozy
// prompt: without this attachment the ACP event sink has no active prompt and
// drops the resumed session/update events (so they never reach the transcript),
// and the hosted MCP bind record has no run identity (so terminal tools fail
// with hosted_mcp_run_required).
//
// This method registers a synthetic resume run, opens an ACP external-turn
// sink (which sends no session/prompt), and feeds its events through the
// normal prompt pump so persistence and terminal cleanup are reused. It is
// invoked from the ACP elicitation hook before the accept response is returned;
// a failure is reported to the hook's logger but must not block the answer.
func (m *Manager) handleAsyncClarifyResume(
	ctx context.Context,
	sessionID string,
	starter externalTurnStarter,
	answerText string,
) error {
	if m == nil {
		return errors.New("session: manager is required")
	}
	target := strings.TrimSpace(sessionID)
	if target == "" {
		return errors.New("session: session id is required")
	}
	if ctx == nil {
		return errors.New("session: context is required")
	}
	if starter == nil {
		return errors.New("session: external turn starter is not bound")
	}

	sess, err := m.lookupPromptSession(ctx, target)
	if err != nil {
		return fmt.Errorf("session: lookup async clarify session: %w", err)
	}

	return m.attachAsyncResume(ctx, sess, starter, answerText, "")
}

func (m *Manager) attachAsyncResume(
	ctx context.Context,
	sess *Session,
	starter externalTurnStarter,
	answerText, predecessor string,
) error {
	turnState, lifeCtx, cancelExecution, finishSetup, err := m.prepareAsyncResumeAdmission(
		ctx, sess, starter, answerText, predecessor,
	)
	if errors.Is(err, errAsyncResumeLiveTurn) {
		return nil
	}
	if err != nil {
		return err
	}

	var released bool
	rollback := func(releaseBound bool) {
		released = m.rollbackAsyncResume(sess, turnState, cancelExecution, releaseBound)
	}
	// Balance the setup critical-section counter. The turn itself stays owned
	// via currentTurnID until the pump finalizer calls clearPromptState. Always
	// kick the input queue after releasing setup: the pump finalizer can reach
	// its own kick before this deferred release on an early source close and see
	// IsPrompting busy; the extra kick while a turn is in flight is a no-op. On
	// a rollback no pump finalizer runs, so this is the only wake for a row
	// that raced the synthetic setup (#2220 Major).
	defer func() {
		finishSetup()
		if released {
			m.publishSessionCatalogEvent(sessionCatalogEventFromInfo(CatalogEventUpserted, sess.Info()))
		}
		m.startNextQueuedInputPrompt(sess.ID)
	}()

	// Fence the sink to the process that currently owns the session. The
	// elicitation callback's process can have been released or replaced while
	// the answer was accepted; opening the sink on a stale process would leave
	// the synthetic turn bound to a sink with no producer (#2220). Test fakes
	// are not concrete *acp.AgentProcess and skip this identity check.
	if owner, ok := starter.(*acp.AgentProcess); ok {
		if current := sess.nativeACPProcess(); current == nil || current != owner {
			rollback(false)
			return errors.New("session: async clarify resume process no longer owns the session")
		}
	}

	boundRun, err := m.bindAndPublishAsyncResume(ctx, sess, turnState, rollback)
	if err != nil {
		return fmt.Errorf("session: bind async resume run: %w", err)
	}

	// Open the external sink before dispatching turn.start so a failed sink open
	// can never leave extensions with a start and no matching end. The sink
	// preserves admitted events for the pump drain (#2220 review).
	open := starter.BeginExternalTurn
	if proc, ok := starter.(*acp.AgentProcess); ok && predecessor != "" {
		open = proc.ResumeExternalTurn(predecessor)
	}
	source, finishSink, err := open(lifeCtx, turnState.turnID, turnState.runID, turnState.generation)
	if err != nil {
		rollback(boundRun)
		return fmt.Errorf("session: open external turn sink: %w", err)
	}

	// Pair turn.start with the turn.end the pump dispatches at finalization, so
	// extensions see a complete start/end pair for the resume turn id. Unlike a
	// synchronous prompt, the async answer is already accepted and the provider
	// steers the resumed turn regardless of this hook's outcome: the elicitation
	// hook logs attachment errors but still returns Accept. A failing start hook
	// must therefore be warned about, not tear down the run/sink, or the resumed
	// turn would lose its events and hosted-run identity (#2220 P1). The matching
	// turn.end dispatch is best-effort too.
	if err := m.dispatchTurnStart(ctx, turnState); err != nil {
		m.warnHookDispatch(ctx, sess, hookspkg.HookTurnStart, err)
	}
	// The sink existed before the hook for start/end pairing, but the adapter
	// is only signaled by the Accept written after this handler returns. Start
	// the unarmed startup deadline now so a slow turn.start hook does not
	// consume the budget or close the sink prematurely (#2220 review).
	if proc, ok := starter.(*acp.AgentProcess); ok {
		proc.StartExternalTurnStartupClock(turnState.turnID)
	}

	// Capture cancellation before starting the pump: pump finalization can
	// itself cancel lifeCtx when the source closes early, so reading the error
	// after start could misreport a normal early drain as an operator stop
	// (#2220 round-9 review).
	attachmentCanceled := lifeCtx.Err()
	m.startAsyncResumePump(lifeCtx, sess, turnState, source, finishSink, cancelExecution)
	// A stop that canceled execution while the blocking turn.start hook was in
	// flight is reported after the pump is armed; the pump still drains and
	// pairs cleanup, and the elicitation hook only logs this error while the
	// Accept is still returned fail-open.
	if attachmentCanceled != nil {
		return fmt.Errorf("session: async resume attachment canceled before accept: %w", attachmentCanceled)
	}
	return nil
}

// prepareAsyncResumeTurn allocates the synthetic turn identity and owns the
// exclusive setup critical section. The returned finishSetup balances that
// section; the lifecycle context outlives the elicitation request context and
// is canceled by the pump finalizer or the rollback path.
func (m *Manager) prepareAsyncResumeTurn(
	sess *Session,
	answerText, predecessor string,
) (*promptTurnDispatchState, context.Context, context.CancelFunc, func(), error) {
	turnID, err := m.newPromptTurnID()
	if err != nil {
		return nil, nil, nil, func() {}, err
	}
	runID, err := m.newPromptRunID()
	if err != nil {
		return nil, nil, nil, func() {}, err
	}
	generation := sess.Info().RuntimeGeneration
	if generation <= 0 {
		generation = 1
	}

	lifeCtx, cancelExecution := context.WithCancel(m.fallbackLifecycleContext())
	resumeMessage := asyncResumeRecoveryMessage(answerText)
	req := promptRequest{
		target:     sess.ID,
		turnID:     turnID,
		runID:      runID,
		turnSource: TurnSourceSynthetic,
		delivery:   PromptDeliveryNormal,
	}
	if _, err := sess.beginPromptSetupAfter(req, cancelExecution, predecessor); err != nil {
		cancelExecution()
		return nil, nil, nil, func() {}, err
	}

	// recovery carries the run identity that releaseHostedPromptRun matches
	// against the hosted bind record during pump finalization, plus the
	// execution context and ready channel the recovery path expects.
	recovery := &promptRecoveryState{
		authReady:       make(chan struct{}, 1),
		executionCtx:    lifeCtx,
		originalMessage: resumeMessage,
		request:         acp.PromptRequest{TurnID: turnID, RunID: runID, Generation: generation},
	}
	turnState := &promptTurnDispatchState{
		session:          sess,
		turnID:           turnID,
		runID:            runID,
		generation:       generation,
		turnSource:       TurnSourceSynthetic,
		inputClass:       inputClassForTurnSource(TurnSourceSynthetic),
		userMessage:      resumeMessage,
		reportMessageIDs: []string{},
		recovery:         recovery,
	}
	sess.mu.Lock()
	sess.currentPromptRecovery = recovery
	sess.mu.Unlock()

	return turnState, lifeCtx, cancelExecution, sess.finishPromptSetup, nil
}

// bindAndPublishAsyncResume binds the hosted MCP run and publishes the
// authoritative Manager-level run identity the native terminal actor rechecks.
// Any failure invokes rollback (releasing the bind when it was acquired) and
// returns the error. The bool reports whether the hosted bind was acquired.
func (m *Manager) bindAndPublishAsyncResume(
	ctx context.Context,
	sess *Session,
	turnState *promptTurnDispatchState,
	rollback func(releaseBound bool),
) (bool, error) {
	boundRun := false
	if m.hostedMCP != nil {
		if err := m.hostedMCP.BindRun(ctx, sess.ID, turnState.runID, turnState.generation); err != nil {
			// A missing launch means hosted MCP is inactive for this session
			// (e.g. a Codex provider with session_mcp=false never launches one),
			// not a lost required bind. The async clarification hook is attached
			// to every Codex session, so the resumed turn must still open its
			// external sink; rolling back here would leave the accepted answer
			// with no producer and drop the output. Mirror the ordinary prompt
			// path and continue without a hosted identity. Any other bind failure
			// is a real fault and still rolls back (#2220 P1).
			if !errors.Is(err, ErrHostedRunLaunchMissing) {
				rollback(false)
				return false, err
			}
		} else {
			boundRun = true
		}
	}
	// Atomic generation fence + publication: a runtime transition cannot land
	// between the recheck and the map insert (#2220).
	if err := m.publishAsyncResumeRunIfCurrent(sess, turnState); err != nil {
		rollback(boundRun)
		return boundRun, err
	}
	return boundRun, nil
}

// rollbackAsyncResume undoes the identity/binding/turn claims made before the
// pump owns finalization. clearActivePromptRun only removes the published run
// when its identity matches, so a concurrent newer run is untouched.
func (m *Manager) rollbackAsyncResume(
	sess *Session,
	turnState *promptTurnDispatchState,
	cancelExecution context.CancelFunc,
	releaseBound bool,
) bool {
	if releaseBound && m.hostedMCP != nil {
		m.hostedMCP.ReleaseRun(sess.ID, turnState.runID, turnState.generation)
	}
	m.clearActivePromptRunForState(sess, turnState)
	released := clearPromptState(sess, turnState.turnID)
	cancelExecution()
	return released
}

// startAsyncResumePump feeds the external-turn events through the normal prompt
// pump so persistence and terminal cleanup are reused. The pump runs with a
// manager-owned lifecycle context independent of execution cancellation, so a
// cancel drains buffered output; when the pump finalizes it releases the hosted
// run and detaches the sink BEFORE clearing prompt state (the post-pump
// finishSink is an idempotent backstop). Execution cancellation closes the
// ingest producer via the boundary so the drained source can close.
func (m *Manager) startAsyncResumePump(
	lifeCtx context.Context,
	sess *Session,
	turnState *promptTurnDispatchState,
	source <-chan acp.AgentEvent,
	finishSink func(),
	cancelExecution context.CancelFunc,
) {
	activity := newPromptActivitySupervisor(lifeCtx, m, sess, turnState, m.supervision)
	activity.start()
	// Release the ACP sink inside finalization, before clearPromptState exposes
	// the slot to the next async answer; the post-pump finishSink below stays as
	// an idempotent backstop for paths that bypass the finalizer hook.
	turnState.detachExternalSink = finishSink
	// Persistence must not be aborted by turn-execution cancellation: mirror the
	// ordinary prompt path, which pumps with a manager-owned lifecycle context
	// independent of cancelPromptExecution. lifeCtx/cancelExecution still bound
	// the external sink and boundary; the source closes through ingest EOF so the
	// detached pump drains buffered output and then finishes (#2220 Major).
	persistCtx := m.fallbackLifecycleContext()
	m.startTrackedPromptTask(func() {
		m.pumpPrompt(
			persistCtx,
			nil,
			sess,
			turnState,
			source,
			activity.eventsChannel(),
			nil,
			activity,
			cancelExecution,
		)
		finishSink()
	})
}

// asyncResumeEmptyAnswerMessage is the defensive recovery text when an
// accepted async clarify answer rendered to no plain text. A valid answer
// always renders non-empty; this only keeps a transport recovery from sending
// a prompt with no content (which Validate rejects) when a replay block is
// absent.
const asyncResumeEmptyAnswerMessage = "Continue the task with the clarification answer I just submitted."

// asyncResumeRecoveryMessage stores what a transport-failure recovery should
// restate as the user request for the steered resume turn.
func asyncResumeRecoveryMessage(answerText string) string {
	if trimmed := strings.TrimSpace(answerText); trimmed != "" {
		return trimmed
	}
	return asyncResumeEmptyAnswerMessage
}

// asyncElicitationResolved builds the launch-policy hook that attaches the
// adapter-started resume turn when an async clarify answer is accepted.
func (m *Manager) asyncElicitationResolved(
	sessionID string,
) func(context.Context, *acp.AgentProcess, string) error {
	return func(ctx context.Context, proc *acp.AgentProcess, answerText string) error {
		return m.handleAsyncClarifyResume(ctx, sessionID, proc, answerText)
	}
}

// nativeACPProcess returns the concrete ACP process behind the session's
// process handle, or nil when the handle is absent or not an ACP process.
func (s *Session) nativeACPProcess() *acp.AgentProcess {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.process == nil {
		return nil
	}
	native, ok := s.process.native.(*acp.AgentProcess)
	if !ok {
		return nil
	}
	return native
}
