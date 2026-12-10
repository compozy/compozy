package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	hookspkg "github.com/compozy/compozy/internal/hooks"
)

// asyncResumeSlotPoll is the fallback polling interval used only when a
// session owns the slot without a completion channel.
const asyncResumeSlotPoll = 20 * time.Millisecond

// asyncResumeAdmissionRetry is the short yield used when no setup counter is
// held but the slot is briefly busy; asyncResumeAdmissionSafety bounds a single
// event wait so state is re-evaluated periodically without giving up.
const (
	asyncResumeAdmissionRetry  = 20 * time.Millisecond
	asyncResumeAdmissionSafety = time.Second
)

// activeTurnProbe is implemented by the concrete ACP process to report its
// current sink and whether it is already terminal (admission closed or the
// prompt RPC response received while trailing events drain). Test fakes may
// implement it to simulate a live turn.
type activeTurnProbe interface {
	ActivePromptState() (turnID string, terminal bool)
}

// asyncLiveTurnID returns the starter's live, still-steerable prompt turn id,
// or "" when there is no probe, no sink, or the published sink is terminal
// (admission closed, or finishing after the prompt RPC response), in which
// case an answer must go through the idle/new-turn attachment path (#2220).
func asyncLiveTurnID(starter externalTurnStarter) string {
	probe, ok := starter.(activeTurnProbe)
	if !ok {
		return ""
	}
	id, terminal := probe.ActivePromptState()
	if terminal {
		return ""
	}
	return strings.TrimSpace(id)
}

// errAsyncResumeLiveTurn signals that the accepted answer joins a turn that is
// already live (via turn/steer), so no external resume sink is attached.
var errAsyncResumeLiveTurn = errors.New("session: async clarify answer joins a live turn")

// prepareAsyncResumeAdmission resolves whether the answer needs a new external
// turn and claims the exclusive setup slot. It returns errAsyncResumeLiveTurn
// when a live sink already owns the answer's delivery. Otherwise it waits for
// the idle turn's teardown and retries the claim if a queued prompt wins the
// slot first (#2220 review Majors).
func (m *Manager) prepareAsyncResumeAdmission(
	ctx context.Context,
	sess *Session,
	starter externalTurnStarter,
	answerText string,
) (*promptTurnDispatchState, context.Context, context.CancelFunc, func(), error) {
	if asyncLiveTurnID(starter) != "" {
		return nil, nil, nil, func() {}, errAsyncResumeLiveTurn
	}
	if err := waitForAsyncResumeSlot(ctx, sess, m.asyncResumeWaitEntered); err != nil {
		return nil, nil, nil, func() {}, fmt.Errorf("session: wait for async resume slot: %w", err)
	}
	for {
		if asyncLiveTurnID(starter) != "" {
			return nil, nil, nil, func() {}, errAsyncResumeLiveTurn
		}
		turnState, lifeCtx, cancelExecution, finishSetup, prepErr := m.prepareAsyncResumeTurn(sess, answerText)
		if prepErr == nil {
			return turnState, lifeCtx, cancelExecution, finishSetup, nil
		}
		if !errors.Is(prepErr, ErrPromptInProgress) {
			return nil, nil, nil, func() {}, fmt.Errorf("session: prepare async resume turn: %w", prepErr)
		}
		// Another admission (usually a queued prompt B) owns setup or the turn.
		// Wait for its setup counter to drain instead of giving up after a fixed
		// window; once it publishes a sink the top-of-loop probe reuses it, and
		// if it rolls back the next claim succeeds. Caller cancellation bounds
		// the wait (#2220 review Major).
		if err := waitForCompetingAdmission(ctx, sess); err != nil {
			return nil, nil, nil, func() {}, err
		}
	}
}

// waitForCompetingAdmission blocks until the session's exclusive setup counter
// reaches zero (the competing claim finished setup and either published its sink
// or rolled back). When no setup is held it yields briefly so the competing
// claim can publish; a safety tick re-evaluates state without giving up.
func waitForCompetingAdmission(ctx context.Context, sess *Session) error {
	sess.mu.RLock()
	count := sess.promptSetupCount
	done := sess.promptSetupDone
	sess.mu.RUnlock()
	if count == 0 || done == nil {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(asyncResumeAdmissionRetry):
			return nil
		}
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(asyncResumeAdmissionSafety):
		return nil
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

	turnState, lifeCtx, cancelExecution, finishSetup, err := m.prepareAsyncResumeAdmission(
		ctx, sess, starter, answerText,
	)
	if errors.Is(err, errAsyncResumeLiveTurn) {
		return nil
	}
	if err != nil {
		return err
	}

	rollbackRun := m.asyncResumeRollback(sess, turnState, cancelExecution)
	rollback := func(releaseBound bool) {
		rollbackRun(releaseBound)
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
	source, finishSink, err := starter.BeginExternalTurn(
		lifeCtx, turnState.turnID, turnState.runID, turnState.generation,
	)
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

	m.startAsyncResumePump(lifeCtx, sess, turnState, source, finishSink, cancelExecution)
	return nil
}

// prepareAsyncResumeTurn allocates the synthetic turn identity and owns the
// exclusive setup critical section. The returned finishSetup balances that
// section; the lifecycle context outlives the elicitation request context and
// is canceled by the pump finalizer or the rollback path.
func (m *Manager) prepareAsyncResumeTurn(
	sess *Session,
	answerText string,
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
	if _, err := sess.beginExclusivePromptSetupForRequest(req, cancelExecution); err != nil {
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
			rollback(false)
			return false, err
		}
		boundRun = true
	}
	// Atomic generation fence + publication: a runtime transition cannot land
	// between the recheck and the map insert (#2220).
	if err := m.publishAsyncResumeRunIfCurrent(sess, turnState); err != nil {
		rollback(boundRun)
		return boundRun, err
	}
	return boundRun, nil
}

// asyncResumeRollback undoes the identity/binding/turn claims made before the
// pump owns finalization. clearActivePromptRun only removes the published run
// when its identity matches, so a concurrent newer run is untouched.
func (m *Manager) asyncResumeRollback(
	sess *Session,
	turnState *promptTurnDispatchState,
	cancelExecution context.CancelFunc,
) func(releaseBound bool) {
	return func(releaseBound bool) {
		if releaseBound && m.hostedMCP != nil {
			m.hostedMCP.ReleaseRun(sess.ID, turnState.runID, turnState.generation)
		}
		m.clearActivePromptRunForState(sess, turnState)
		clearPromptState(sess, turnState.turnID)
		cancelExecution()
	}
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

// waitForAsyncResumeSlot waits for the originating prompt turn to release the
// session turn ownership. The ACP process slot is checked implicitly by
// BeginExternalTurn, which rejects a second active sink; the session ownership
// is the authoritative admission gate for beginExclusivePromptSetupForRequest.
//
// The wait is event-driven on currentPromptDone, which clearPromptState closes
// only after the terminal turn.end hooks have run and CurrentTurnID is cleared.
// A fixed short deadline here could give up while a legitimate synchronous
// turn.end hook is still finalizing; the elicitation handler would still send
// Accept, so the adapter's steered turn would then have no sink and its events
// would be dropped (#2220 review). Caller cancellation is the escape hatch.
func waitForAsyncResumeSlot(ctx context.Context, sess *Session, onWait func()) error {
	if sess == nil {
		return errors.New("session: session is required")
	}
	if ctx == nil {
		return errors.New("session: context is required")
	}
	if sess.CurrentTurnID() == "" {
		return nil
	}
	done := sess.currentPromptCompletion()
	if done != nil {
		if onWait != nil {
			onWait()
		}
		select {
		case <-done:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	// Defensive fallback for an ownership record without a completion channel.
	ticker := time.NewTicker(asyncResumeSlotPoll)
	defer ticker.Stop()
	if onWait != nil {
		onWait()
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if sess.CurrentTurnID() == "" {
				return nil
			}
		}
	}
}
