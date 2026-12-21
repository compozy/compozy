package session

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

// EndedEarlyAttentionCode is the stable payload attention code for a child session
// whose last turn ended without a delivery and without open work to wake it.
const EndedEarlyAttentionCode = "ended_early"

// endedEarlyWakeDetail explains the early-stop wake to the parent session.
const endedEarlyWakeDetail = "Turn ended with no monitor, " +
	"subagent, reply watch, or pending interaction left to resume it."

const (
	endedEarlyPullRequestTimeout = 5 * time.Second
	endedEarlyAnswerTimeout      = 5 * time.Second
	endedEarlyWriteTimeout       = 2 * time.Second
	endedEarlyRetryAttempts      = 3
	endedEarlyRetryDelay         = 50 * time.Millisecond
)

// Lookup causes that prove the session cannot have a hosted pull request, as opposed
// to a transient failure that leaves delivery unknown.
const (
	endedEarlyLookupUnsupportedRemote = "unsupported_remote"
	endedEarlyLookupProviderDisabled  = "provider_disabled"
)

// recordTurnEndedEarly marks a settled child turn that stopped on its own without
// delivering. The mark is part of the durable attention projection, so the badge
// survives idle runtime release and daemon restarts until the next prompt clears it.
// A settled turn that did not end early drops a mark a failed clear left behind.
func (m *Manager) recordTurnEndedEarly(ctx context.Context, target *Session, turnState *promptTurnDispatchState) {
	if m == nil || m.attentionStore == nil || target == nil || turnState == nil {
		return
	}
	turnID := strings.TrimSpace(turnState.turnID)
	m.clearEndedEarly(ctx, target)
	info, held := earlyStopSnapshot(target.Info())
	if turnID == "" || !endedEarlyCandidate(info) {
		return
	}
	exempt, err := m.earlyStopExempt(ctx, info)
	if exempt || !m.turnEndedEarly(ctx, target, info, turnState) {
		return
	}
	// Unknown ownership defers the decision. Supervision checks it again for this turn.
	if err != nil {
		m.sessionLogger(target).WarnContext(ctx, "session: early-stop ownership lookup failed",
			"turn_id", turnID, "error", err)
	}
	if held || err != nil {
		m.updateEarlyStopRetry(ctx, target, turnID)
		return
	}
	m.classifyEarlyStopQueue(ctx, target, turnID)
}

// clearEndedEarly drops the early-stop mark when the session receives its next prompt.
func (m *Manager) clearEndedEarly(ctx context.Context, target *Session) {
	if m == nil || m.attentionStore == nil || target == nil {
		return
	}
	m.updateEarlyStopRetry(ctx, target, "")
	target.mu.RLock()
	marked := target.EndedEarlyTurnID != ""
	target.mu.RUnlock()
	if marked {
		m.setEndedEarly(ctx, target, "")
	}
}

// setEndedEarly retries the durable write so a transient store failure neither hides
// an early stop nor keeps a stale mark that would alarm the parent on a later turn.
// Each attempt has its own deadline because the caller holds the supervision lock; a
// failed mark defers classification, and the next settle reconciles a failed clear.
func (m *Manager) setEndedEarly(ctx context.Context, target *Session, turnID string) bool {
	var err error
	for attempt := range endedEarlyRetryAttempts {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * endedEarlyRetryDelay)
		}
		writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), endedEarlyWriteTimeout)
		_, err = m.commitAttention(writeCtx, target.ID, func() (store.SessionAttentionCommit, error) {
			return m.attentionStore.MarkSessionEndedEarly(writeCtx, target.ID, turnID)
		})
		cancel()
		if err == nil {
			break
		}
	}
	if err != nil {
		m.sessionLogger(target).ErrorContext(ctx, "session: persist early-stop mark failed",
			"turn_id", turnID, "attempts", endedEarlyRetryAttempts, "error", err)
		return false
	}
	if turnID != "" {
		m.sessionLogger(target).InfoContext(ctx, "session.turn.ended_early", "turn_id", turnID)
	}
	return true
}

// The settlement and supervision paths hold supervisionInspectMu. Keep a deferred
// decision through publication so a restart cannot lose the alarm after the mark commits.
func (m *Manager) classifyEarlyStopQueue(ctx context.Context, target *Session, turnID string) bool {
	// A queued input can still be canceled. Only a new turn supersedes this
	// settlement. Supervision rechecks it after the queue drains.
	if m.checkEarlyStopQueue(ctx, target.ID) != nil || !m.setEndedEarly(ctx, target, turnID) {
		m.updateEarlyStopRetry(ctx, target, turnID)
		return false
	}
	// Save the alarm before dispatch. The notifier can race a daemon shutdown.
	info := target.Info()
	lineage := store.NormalizeSessionLineage(info.ID, info.Lineage)
	if info.EndedEarlyTurnID != turnID || m.spawnWakeNotifier == nil ||
		info.Type == SessionTypeTriage || lineage.Kind == store.LineageKindSide {
		m.updateEarlyStopRetry(ctx, target, "")
		return true
	}
	m.setEarlyStopAlarmPending(info, lineage.ParentSessionID, true)
	m.flushEarlyStopRetry(ctx, target)
	return true
}

// An async answer can start a new turn under the preceding prompt's binding.
// Keep the settlement identity separate so a retry never changes the dispatch checkpoint.
func (m *Manager) updateEarlyStopRetry(ctx context.Context, target *Session, turnID string) {
	target.mu.Lock()
	var retry store.SessionEarlyStopRetry
	if turnID != "" {
		retry = store.SessionEarlyStopRetry{
			TurnID: turnID, CreatorID: store.NormalizeSessionLineage(target.ID, target.Lineage).ParentSessionID,
			TranscriptEpoch: target.TranscriptEpoch,
		}
	}
	changed := target.setEarlyStopRetryLocked(retry)
	target.mu.Unlock()
	if changed {
		m.persistEarlyStopRetry(ctx, target, turnID)
	}
}

func (s *Session) setEarlyStopRetryLocked(retry store.SessionEarlyStopRetry) bool {
	// Retain the original binding across repeated lookups and the transition to delivery.
	if retry.TurnID != "" {
		if retry.TurnID == s.earlyStopRetry.TurnID {
			retry.Boundary = s.earlyStopRetry.Boundary
		} else {
			retry.Boundary = store.CloneSessionRestartCheckpoint(s.restartBoundary)
		}
	}
	if retry == s.earlyStopRetry && !s.earlyStopRetryDirty {
		return false
	}
	s.earlyStopRetry = retry
	s.earlyStopRetryDirty = true
	return true
}

// Lifecycle publication can hold persistMu. Flush notifier results only after
// publication, while settlement or supervision still owns supervisionInspectMu.
func (m *Manager) flushEarlyStopRetry(ctx context.Context, target *Session) {
	target.mu.RLock()
	dirty, turnID := target.earlyStopRetryDirty, target.earlyStopRetry.TurnID
	target.mu.RUnlock()
	if dirty {
		m.persistEarlyStopRetry(ctx, target, turnID)
	}
}

func (m *Manager) persistEarlyStopRetry(ctx context.Context, target *Session, turnID string) {
	if err := m.persistSessionMetadataOnly(target); err != nil {
		m.sessionLogger(target).ErrorContext(ctx, "session: persist early-stop retry failed",
			"turn_id", turnID, "error", err)
	}
}

func (m *Manager) retryEarlyStopClassification(ctx context.Context, target *Session) bool {
	target.mu.RLock()
	pending := target.earlyStopRetry
	marked := target.EndedEarlyTurnID != ""
	busy := target.currentTurnID != ""
	target.mu.RUnlock()
	if busy || (pending.TurnID == "" && !marked) {
		return false
	}
	info, held := earlyStopSnapshot(target.Info())
	exempt, err := m.earlyStopExempt(ctx, info)
	if err != nil {
		m.sessionLogger(target).WarnContext(ctx, "session: early-stop ownership lookup failed", "error", err)
		return false
	}
	// A session can join a group, or keep a mark from an older daemon, after it settles.
	if exempt {
		m.clearEndedEarly(ctx, target)
		return marked
	}
	if pending.TurnID == "" {
		return false
	}
	if info.Supervision == nil || supervisionSourceUnknown(info.Supervision) {
		return false
	}
	// The completion monitor may have fired since settlement. Match its exact occurrence.
	if !earlyStopRetryMatches(info, pending) || !m.earlyStopEligible(ctx, info, pending.TurnID) ||
		m.spawnWakeCovered(pending.CreatorID, info, BadgeDone) {
		m.updateEarlyStopRetry(ctx, target, "")
		return false
	}
	if held {
		return false
	}
	// The mark can commit before the delivery phase reaches the metadata file.
	// Retry the original occurrence directly. Its badge need not change again.
	if info.EndedEarlyTurnID == pending.TurnID {
		if EndedEarlyAttention(info, BadgeForInfo(info)) {
			m.dispatchSpawnWake(ctx, info, BadgeNeedsAttention)
		}
		return false
	}
	return m.classifyEarlyStopQueue(ctx, target, pending.TurnID)
}

func earlyStopRetryMatches(info *Info, retry store.SessionEarlyStopRetry) bool {
	return retry.TurnID != "" && retry.CreatorID != "" && retry.CreatorID == restartResumeParent(info) &&
		retry.TranscriptEpoch == info.TranscriptEpoch &&
		(info.EndedEarlyTurnID == retry.TurnID || (!retry.AlarmPending && info.EndedEarlyTurnID == ""))
}

// turnEndedEarly applies the early-stop trigger: a child or orchestrated session ended
// a turn with end_turn, holds no open work signal or pending interaction, has no linked
// pull request, and its creator has no answer, reply watch, or completion monitor.
func (m *Manager) turnEndedEarly(
	ctx context.Context, target *Session, info *Info, turnState *promptTurnDispatchState,
) bool {
	if turnState.stopReason != acp.PromptStopReasonEndTurn || promptTurnWasCanceled(target, turnState) {
		return false
	}
	if !m.earlyStopEligible(ctx, info, turnState.turnID) {
		return false
	}
	parentID := store.NormalizeSessionLineage(info.ID, info.Lineage).ParentSessionID
	// Before settlement only an active monitor can cover the upcoming completion.
	if m.spawnWakeCovered(parentID, &Info{ID: info.ID}, BadgeDone) {
		return false
	}
	answered, err := m.turnAnsweredCreator(ctx, target, parentID, turnState.turnID)
	if err != nil {
		m.sessionLogger(target).WarnContext(ctx, "session: creator answer lookup failed",
			"turn_id", turnState.turnID, "error", err)
		return false
	}
	if answered {
		return false
	}
	delivered, known := m.sessionHasPullRequest(ctx, info)
	return known && !delivered
}

func (m *Manager) earlyStopEligible(ctx context.Context, info *Info, turnID string) bool {
	if !endedEarlyCandidate(info) || !m.workSignals.hasExternalSources() {
		return false
	}
	if !supervisionProvesNoOpenWork(info.Supervision) || HasBlockingInteraction(info.PendingInteractions) ||
		info.PendingPermissionCount > 0 || info.PendingClarifyCount > 0 {
		return false
	}
	parentID := store.NormalizeSessionLineage(info.ID, info.Lineage).ParentSessionID
	return !m.creatorReplyCoversTurn(ctx, parentID, info.ID, turnID)
}

// turnAnsweredCreator requires output after the latest creator input consumed by this turn.
func (m *Manager) turnAnsweredCreator(ctx context.Context, target *Session, creatorID, turnID string) (bool, error) {
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), endedEarlyAnswerTimeout)
	defer cancel()
	query := store.EventQuery{TurnID: turnID, Limit: 200, Forward: true, TopLevelOnly: true,
		Types: []string{acp.EventTypeUserMessage, acp.EventTypeAgentMessage}}
	target.mu.RLock()
	inputs := make(map[string]int64, len(target.creatorSteerInputs))
	var latestInput, latestAnswer int64
	if target.creatorSteerTurnID == turnID {
		for _, input := range target.creatorSteerInputs {
			inputs[input.messageID] = input.afterSequence
			latestInput = max(latestInput, input.afterSequence)
		}
	}
	target.mu.RUnlock()
	consumed := len(inputs) > 0
	for {
		page, err := m.Events(readCtx, target.ID, query)
		if err != nil {
			return false, err
		}
		for _, event := range page {
			decoded, err := transcript.UnmarshalAgentEvent(event.Content)
			if err != nil {
				return false, err
			}
			if decoded.ParentToolCallID() != "" {
				continue
			}
			if event.Type == acp.EventTypeUserMessage {
				origin := decoded.PromptOrigin()
				if origin != nil && origin.Kind == "session" && origin.SessionID == creatorID {
					consumed = true
					sequence := event.Sequence
					if fence, ok := inputs[decoded.MessageIDValue()]; ok {
						sequence = fence
					}
					latestInput = max(latestInput, sequence)
				}
			} else if strings.TrimSpace(decoded.Text) != "" {
				latestAnswer = max(latestAnswer, event.Sequence)
			}
		}
		if len(page) < query.Limit {
			return consumed && latestAnswer > latestInput, nil
		}
		query.AfterSequence = page[len(page)-1].Sequence
	}
}

type creatorSteerInput struct {
	messageID     string
	afterSequence int64
}

// trackCreatorSteerInput fences output before provider handoff because its receipt may persist later.
func (m *Manager) trackCreatorSteerInput(
	ctx context.Context, target *Session, entry *store.SessionInputQueueEntry, origin *acp.PromptOriginMeta,
) error {
	if origin == nil || origin.Kind != "session" ||
		store.NormalizeSessionLineage(target.ID, target.Info().Lineage).ParentSessionID != origin.SessionID {
		return nil
	}
	recorder := target.recorderHandle()
	if recorder == nil {
		return errors.New("session: creator steering requires an event recorder")
	}
	sequence, err := recorder.MaxEventSequence(ctx)
	if err != nil {
		return err
	}
	target.mu.Lock()
	defer target.mu.Unlock()
	if target.currentTurnID != entry.TargetTurnID {
		return acp.ErrSteerTurnMismatch
	}
	if target.creatorSteerTurnID != entry.TargetTurnID {
		target.creatorSteerTurnID = entry.TargetTurnID
		target.creatorSteerInputs = make(map[string]creatorSteerInput)
	}
	target.creatorSteerInputs[entry.ID] = creatorSteerInput{messageID: entry.MessageID, afterSequence: sequence}
	return nil
}

func (s *Session) forgetCreatorSteerInput(entryID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.creatorSteerInputs, entryID)
}

// earlyStopExempt reports sessions that owe their parent no delivery at the end of a turn.
// A continued, forked, or side session answers the operator. An extension group reports
// through its own channel, and its members stand by between messages from any member.
func (m *Manager) earlyStopExempt(ctx context.Context, info *Info) (bool, error) {
	if info == nil {
		return false, nil
	}
	if info.Lineage != nil && info.Lineage.Kind.Derivation() {
		return true, nil
	}
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), endedEarlyAnswerTimeout)
	defer cancel()
	snapshot := *info
	if err := m.overlaySessionAnnotations(readCtx, []*Info{&snapshot}); err != nil {
		return false, err
	}
	return snapshot.Annotation.Subordinate(), nil
}

// endedEarlyCandidate limits the trigger to live sessions with a parent session.
// Subagents and daemon-internal children report through their own result paths.
func endedEarlyCandidate(info *Info) bool {
	if info == nil || info.State != StateActive || info.VerdictOnly ||
		normalizeSessionType(info.Type) == SessionTypeSystem {
		return false
	}
	lineage := store.NormalizeSessionLineage(info.ID, info.Lineage)
	if lineage.ParentSessionID == "" || lineage.ParentSessionID == strings.TrimSpace(info.ID) {
		return false
	}
	return lineage.SpawnRole != store.SubagentSpawnRole && !IsInternalSpawnRole(lineage.SpawnRole)
}

// supervisionProvesNoOpenWork requires a complete inspection with no work that can
// resume the session; agent progress only records the turn that just ended.
func supervisionProvesNoOpenWork(state *SupervisionState) bool {
	if state == nil || supervisionSourceUnknown(state) || supervisionNeedsAttention(state) {
		return false
	}
	for _, signal := range state.WorkSignals {
		if signal.Kind != WorkSignalAgentProgress {
			return false
		}
	}
	return true
}

// sessionHasPullRequest records the branch the turn left checked out, reads the cached
// pull request, and refreshes the branch once, so a pull request opened during the turn
// counts as delivery. known is false when a transient failure leaves delivery unproven.
func (m *Manager) sessionHasPullRequest(ctx context.Context, info *Info) (delivered bool, known bool) {
	lookupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), endedEarlyPullRequestTimeout)
	defer cancel()
	if err := m.saveSessionBranch(lookupCtx, info); err != nil {
		m.logger.WarnContext(ctx, "session: early-stop branch snapshot failed",
			"session_id", info.ID, "error", err)
		return false, false
	}
	views, err := m.SessionPullRequests(lookupCtx, []*Info{info})
	if err == nil && views[info.ID].PullRequest != nil {
		return true, true
	}
	if err == nil && views[info.ID].Branch == "" {
		return false, true
	}
	refreshed, refreshErr := m.RefreshSessionPullRequest(lookupCtx, info)
	if refreshErr != nil {
		known = pullRequestLookupConclusive(refreshErr, refreshed.Lookup.Cause)
		m.logger.WarnContext(ctx, "session: early-stop pull request lookup failed",
			"session_id", info.ID, "cause", refreshed.Lookup.Cause, "conclusive", known, "error", refreshErr)
		return false, known
	}
	return refreshed.PullRequest != nil, true
}

// pullRequestLookupConclusive accepts a failure that proves no hosted pull request can
// exist (no supported remote, no forge provider); timeouts and forge errors stay unknown.
func pullRequestLookupConclusive(err error, cause string) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return false
	}
	switch strings.TrimSpace(cause) {
	case endedEarlyLookupUnsupportedRemote, endedEarlyLookupProviderDisabled:
		return true
	default:
		return false
	}
}

// EndedEarlyAttention reports whether a needs-attention badge is the early-stop case:
// an unverified stop or a supervision source that needs attention names the cause first.
func EndedEarlyAttention(info *Info, badge Badge) bool {
	return info != nil && badge == BadgeNeedsAttention && strings.TrimSpace(info.EndedEarlyTurnID) != "" &&
		!info.StopVerificationFailed && !supervisionNeedsAttention(info.Supervision)
}

// endedEarlyAnswer reads the final answer of the early-stopped turn for the parent wake,
// retrying within one bound because the wake for this episode is sent only once.
func (m *Manager) endedEarlyAnswer(ctx context.Context, info *Info) string {
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), endedEarlyAnswerTimeout)
	defer cancel()
	var err error
	for attempt := range endedEarlyRetryAttempts {
		if attempt > 0 {
			select {
			case <-readCtx.Done():
			case <-time.After(time.Duration(attempt) * endedEarlyRetryDelay):
			}
		}
		if readCtx.Err() != nil {
			break
		}
		var result TurnResult
		if result, err = m.TurnResult(readCtx, info.ID, info.EndedEarlyTurnID); err == nil {
			return result.Text
		}
	}
	m.logger.WarnContext(ctx, "session: read early-stop answer failed",
		"session_id", info.ID, "turn_id", info.EndedEarlyTurnID, "error", cmp.Or(err, readCtx.Err()))
	return ""
}
