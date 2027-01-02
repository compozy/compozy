package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// WithRestartInputTimeout bounds an unclaimed boot reservation and each recovery attempt.
func WithRestartInputTimeout(timeout time.Duration) Option {
	return func(m *Manager) { m.restartInputTimeout = timeout }
}

func (m *Manager) restartInputHoldLimit() time.Duration {
	if m.restartInputTimeout > 0 {
		return m.restartInputTimeout
	}
	return 5 * time.Minute
}

type restartInputHold struct {
	timer   *time.Timer
	claimed bool
	manual  *restartManualInputs
}

// Admission reserves a slot before it writes to the queue. A refusal closes
// admission for this batch until its writers return.
type restartManualInputs struct {
	mu        sync.Mutex
	entries   []string
	admitting int
	refused   bool
}

func beginRestartManualInput(reservation any, req *promptRequest, parked, instance bool) (*restartManualInputs, error) {
	hold, ok := reservation.(*restartInputHold)
	if !ok || parked || instance || req.appIngress || !isOperatorPromptMeta(req.meta) || req.meta.Origin.IsComponent() {
		return nil, nil
	}
	batch := hold.manual
	batch.mu.Lock()
	defer batch.mu.Unlock()
	if batch.refused {
		return nil, ErrPromptInProgress
	}
	batch.admitting++
	return batch, nil
}

func (batch *restartManualInputs) admitted(result *SendPromptResult) {
	if batch == nil {
		return
	}
	batch.mu.Lock()
	defer batch.mu.Unlock()
	batch.admitting--
	if !result.Replayed && result.Status == store.SessionPromptResultStatusQueued && result.QueueEntryID != "" {
		batch.entries = append(batch.entries, result.QueueEntryID)
	}
}

// Transfer the hold to individual entries before a manual resume can select them.
func (m *Manager) releaseRefusedBatch(id string, claim *restartInputHold) bool {
	batch := claim.manual
	batch.mu.Lock()
	defer batch.mu.Unlock()
	batch.refused = true
	if batch.admitting != 0 {
		return false
	}
	for _, entry := range batch.entries {
		m.refusedRestartInputs.Store(entry, true)
	}
	m.restartInputsHeld.CompareAndDelete(id, claim)
	return true
}

func (m *Manager) cancelRefusedInputs(id string, claim *restartInputHold) {
	ctx := m.resumeLifecycle.retryCtx
	batch := claim.manual
	cancel := func(entry string) bool {
		err := m.cancelUndeliverableInput(ctx, id, entry, nil)
		if err != nil && !errors.Is(err, store.ErrSessionInputQueueEntryNotQueued) &&
			!errors.Is(err, store.ErrSessionInputQueueEntryNotFound) && !errors.Is(err, store.ErrSessionNotFound) {
			return false
		}
		m.refusedRestartInputs.Delete(entry)
		return true
	}
	released := false
	settled := func() bool {
		if !released && !m.releaseRefusedBatch(id, claim) {
			return false
		}
		released = true
		batch.entries = slices.DeleteFunc(batch.entries, cancel)
		return len(batch.entries) == 0
	}
	if settled() {
		return
	}
	m.startTrackedPromptTask(func() {
		defer m.restartInputsHeld.CompareAndDelete(id, claim)
		delay := defaultSubagentRecoveryRetryDelay
		for waitForQueuedInputRetry(ctx, delay) {
			if settled() {
				return
			}
			delay = min(2*delay, subagentWakeMaxRetryDelay)
		}
	})
}

// bootProcessesCheckpoint is the common policy for boot reservation and recovery.
// An operator stop keeps the checkpoint available for manual recovery.
func (m *Manager) bootProcessesCheckpoint(meta *store.SessionMeta, checkpoint store.SessionRestartCheckpoint) bool {
	return !m.restartBoot.paused && !m.restartBoot.stopped(checkpoint.InterruptedAt) &&
		sessionMetaStopReason(meta) == store.StopShutdown && checkpoint.Reason != restartUserStopReason
}

func (m *Manager) reserveRestartInput(id string) {
	hold := m.newRestartInputHold(id)
	if _, loaded := m.restartInputsHeld.LoadOrStore(id, hold); loaded {
		hold.stop()
	}
}

func (hold *restartInputHold) stop() {
	if hold.timer != nil {
		hold.timer.Stop()
	}
}

// A capture reservation expires if no pool takes ownership. Once enrolled, the
// job owns its hold across parent waits, backoff and deferred refusal writes.
func (m *Manager) retainRestartInputs(ctx context.Context, jobs restartJobs) {
	for _, job := range jobs {
		id := job.info.ID
		value, held := m.restartInputsHeld.Load(id)
		if !held && job.checkChildInput && m.childRestartNeedsInputHold(ctx, id) {
			m.holdRestartJob(id, nil, &job.attempt)
			continue
		}
		if hold, ok := value.(*restartInputHold); ok && hold.timer != nil {
			m.holdRestartJob(id, hold, &job.attempt)
			hold.stop()
		}
	}
}

// Delegated children have no capture reservation. Check their interruption before the
// parent can delay the first attempt. A transient read failure must not let input overtake it.
func (m *Manager) childRestartNeedsInputHold(ctx context.Context, id string) bool {
	if restartFilter(ctx).restartSettled(id) {
		return false
	}
	meta, err := m.readMetaWithContext(ctx, id)
	if err != nil {
		return !errors.Is(err, ErrSessionNotFound)
	}
	if State(meta.State) != StateStopped || sessionMetaStopReason(&meta) != store.StopShutdown {
		return false
	}
	_, pending, err := m.pendingRestartCheckpoint(ctx, &meta)
	return pending || err != nil
}

func (m *Manager) holdRestartJob(id string, previous *restartInputHold, attempt *restartAttempt) {
	hold := &restartInputHold{manual: &restartManualInputs{}}
	if previous == nil {
		if _, loaded := m.restartInputsHeld.LoadOrStore(id, hold); loaded {
			return
		}
	} else {
		hold.manual = previous.manual
		if !m.restartInputsHeld.CompareAndSwap(id, previous, hold) {
			return
		}
	}
	attempt.releaseInput = func() { m.restartInputsHeld.CompareAndDelete(id, hold) }
}

func (m *Manager) newRestartInputHold(id string) *restartInputHold {
	hold := &restartInputHold{manual: &restartManualInputs{}}
	hold.timer = time.AfterFunc(m.restartInputHoldLimit(), func() {
		m.restartInputsHeld.CompareAndDelete(id, hold)
	})
	return hold
}

func (m *Manager) needsPromptAdmission(req *promptRequest) bool {
	if req.hasPromptAdmissionIdentity() {
		return true
	}
	if _, held := m.restartInputsHeld.Load(req.target); !held {
		return false
	}
	req.messageID, req.idempotencyKey = req.turnID, req.turnID
	return true
}

// A queued input cannot retain an expected-turn fence or a command's idle-only contract.
func (req *promptRequest) validateRestartHold(held bool) error {
	if !held {
		return nil
	}
	if req.rejectIfBusy {
		return ErrPromptInProgress
	}
	if req.expectedTurnID != "" {
		return ErrPromptNotInProgress
	}
	return nil
}

func (m *Manager) claimRestartInput(id string) *restartInputHold {
	claim := &restartInputHold{claimed: true, manual: &restartManualInputs{}}
	value, loaded := m.restartInputsHeld.LoadOrStore(id, claim)
	if !loaded {
		return claim
	}
	hold, reserved := value.(*restartInputHold)
	if !reserved || hold.claimed {
		return nil
	}
	claim.manual = hold.manual
	if !m.restartInputsHeld.CompareAndSwap(id, hold, claim) {
		return nil
	}
	hold.stop()
	return claim
}

// A boot attempt holds input through the retry decision. Direct recovery has no retry budget.
func (m *Manager) resumeInterruptedAttempt(
	ctx context.Context,
	id, expectedTurn string,
	attempt *restartAttempt,
) (bool, error) {
	if m.restartBoot.paused {
		return false, nil
	}
	ctx, releaseMove, err := m.guardMove(ctx, id, moveRestart)
	if MoveErrorCode(err) != "" {
		return false, nil
	}
	if err != nil {
		if attempt != nil {
			return false, errors.Join(errRestartDeferred, err)
		}
		return false, err
	}
	defer releaseMove()
	bootCtx := ctx
	ctx, cancel := context.WithTimeout(ctx, m.restartInputHoldLimit())
	defer cancel()
	unlock := m.lockPromptKey("continue:" + id)
	defer unlock()
	// Leave manual input available for idle sessions and known refusals.
	if _, reserved := m.restartInputsHeld.Load(id); !reserved && expectedTurn == "" {
		var eligible bool
		eligible, err = m.qualifyRestartContinuation(ctx, id, false)
		if !eligible && (attempt == nil || !restartCanRetry(err, 0)) {
			return false, err
		}
	}
	claim := m.claimRestartInput(id)
	if claim == nil {
		return false, fmt.Errorf("%w: restart recovery already running", ErrPromptInProgress)
	}
	resumed, err := m.runClaimedRestart(ctx, bootCtx, id, expectedTurn, attempt, err)
	if attempt != nil && !resumed && restartCanRetry(err, attempt.number) {
		m.holdRestartJob(id, claim, attempt)
	} else {
		m.finishRestartInput(ctx, id, claim, resumed, errors.Is(err, ErrRestartContinuationSkipped))
	}
	return resumed, err
}

func (m *Manager) runClaimedRestart(
	ctx, bootCtx context.Context, id, expectedTurn string, attempt *restartAttempt, err error,
) (bool, error) {
	if attempt != nil && attempt.releaseInput != nil {
		// A human admission closes the interrupted turn in the queue transaction.
		// Open the session for that input only. Never retry the replaced continuation.
		if replaced, err := m.resumeRestartReplacement(ctx, id); replaced || err != nil {
			return replaced && err == nil, err
		}
	}
	if attempt != nil && attempt.failure != nil {
		return false, m.reconcileRestartFailure(bootCtx, id, attempt)
	}
	var resumed bool
	if err == nil {
		resumed, err = m.resumeClaimedInterruption(ctx, id, expectedTurn)
	}
	if attempt == nil || resumed || !restartCanRetry(err, 0) || bootCtx.Err() != nil || m.daemonShuttingDown() {
		return resumed, err
	}
	attempt.failure = newRestartFailure(err, false)
	return false, m.reconcileRestartFailure(bootCtx, id, attempt)
}

func (m *Manager) resumeRestartReplacement(ctx context.Context, id string) (bool, error) {
	repo := m.interruptions()
	if repo == nil || m.inputQueue == nil {
		return false, nil
	}
	turn, err := repo.SupersededTurn(ctx, id)
	if err != nil || turn == "" {
		return false, err
	}
	meta, err := m.readMetaWithContext(ctx, id)
	if err != nil || meta.RestartBoundary == nil || meta.RestartBoundary.TurnID != turn ||
		State(meta.State) != StateStopped || sessionMetaStopReason(&meta) != store.StopShutdown {
		return false, err
	}
	_, ready, err := m.inputQueue.PeekNext(ctx, id)
	if err != nil || !ready {
		return false, err
	}
	_, err = m.resume(ctx, id, resumeWithoutDispatch)
	return true, err
}

func (m *Manager) finishRestartInput(ctx context.Context, id string, claim *restartInputHold, resumed, refused bool) {
	_, live := m.Get(id)
	if refused && !live && !m.daemonShuttingDown() {
		m.cancelRefusedInputs(id, claim)
		return
	}
	m.restartInputsHeld.CompareAndDelete(id, claim)
	if m.daemonShuttingDown() {
		return
	}
	if resumed {
		m.dispatchResumedInputs(ctx, id)
	} else if live {
		m.startNextQueuedInputPrompt(id)
	}
}

// Only an accepted normal prompt acknowledges a notice. A later failed turn
// or command cannot change the durable acknowledgement.
func (m *Manager) prepareRestartNotice(
	ctx context.Context,
	session *Session,
	input *preparedPromptInput,
) (string, error) {
	// Check once per live session. A concurrent supersession invalidates the
	// result even if it arrives during the query.
	if session.restartNoticeRead.Swap(true) {
		return "", nil
	}
	source, err := m.pendingRestartNotice(ctx, session)
	if err != nil || source != "" {
		session.restartNoticeRead.Store(false)
	}
	if err != nil || source == "" {
		return "", err
	}
	input.message = "The daemon restart interrupted an earlier turn. A newer turn started before recovery. " +
		"Check the previous work before you repeat any action.\n\n" + input.message
	return source, nil
}

func (m *Manager) pendingRestartNotice(ctx context.Context, session *Session) (string, error) {
	session.mu.RLock()
	var consumed string
	if session.restartBoundary != nil {
		consumed = session.restartBoundary.NoticeDeliveredFor
	}
	session.mu.RUnlock()
	if repo := m.interruptions(); repo != nil {
		turn, err := repo.SupersededTurn(ctx, session.ID)
		if err != nil {
			return "", err
		}
		if turn != "" && turn != consumed {
			return turn, nil
		}
	}
	query := store.EventQuery{Type: restartSkippedEvent, Limit: 16, Archive: store.EventArchiveUnarchived}
	for {
		rows, err := m.Events(ctx, session.ID, query)
		if err != nil {
			return "", err
		}
		for _, row := range slices.Backward(rows) {
			if row.TurnID == consumed {
				return "", nil
			}
			checkpoint, err := decodeRestartCheckpoint(row)
			if err != nil {
				return "", err
			}
			if checkpoint.Reason == restartSupersededReason {
				return checkpoint.TurnID, nil
			}
		}
		if len(rows) < query.Limit {
			return "", nil
		}
		query.BeforeSequence = rows[0].Sequence
	}
}

func (m *Manager) consumeRestartNotice(session *Session, turnID, source string) {
	if source == "" {
		return
	}
	session.mu.Lock()
	if session.restartBoundary == nil || session.restartBoundary.TurnID != turnID {
		session.mu.Unlock()
		return
	}
	session.restartBoundary.NoticeDeliveredFor = source
	session.mu.Unlock()
	if err := m.persistSessionMetadataOnly(session); err != nil {
		m.sessionLogger(session).Error("session: cannot save restart notice delivery", "error", err)
	}
}

func (m *Manager) releaseBootReservation(id string) {
	value, _ := m.restartInputsHeld.Load(id)
	if hold, ok := value.(*restartInputHold); ok && !hold.claimed && m.restartInputsHeld.CompareAndDelete(id, hold) {
		hold.stop()
	}
}

func (m *Manager) releaseBootReservations() {
	m.releaseSettledBootReservations(nil)
}

func (m *Manager) releaseSettledBootReservations(pending restartJobs) {
	held := make(map[string]bool, len(pending))
	for _, job := range pending {
		held[job.info.ID] = true
	}
	m.restartInputsHeld.Range(func(key, value any) bool {
		if id, ok := key.(string); ok && held[id] {
			return true
		}
		if hold, ok := value.(*restartInputHold); ok && !hold.claimed &&
			m.restartInputsHeld.CompareAndDelete(key, hold) {
			hold.stop()
		}
		return true
	})
}
