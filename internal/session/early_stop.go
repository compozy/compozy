package session

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/toolmeta"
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

type pendingEarlyStop struct {
	child, creator string
}

func (m *Manager) prepareEarlyStopAlarm(
	ctx context.Context, creator string, info *Info, event *SpawnWakeEvent,
) bool {
	if err := m.checkEarlyStopQueue(ctx, info.ID); err != nil {
		m.releaseSpawnWakeEvent(event.WakeEventID)
		if errors.Is(err, errSpawnWakeLookup) {
			m.earlyStopPending.Store(event.WakeEventID, pendingEarlyStop{child: info.ID, creator: creator})
		}
		m.logSpawnWakeSuppressed(ctx, creator, *event, "early_stop_queue", err)
		return false
	}
	if m.spawnWakeCovered(creator, info, event.Badge) {
		m.logSpawnWakeSuppressed(ctx, creator, *event, "session_monitor_covers", nil)
		return false
	}
	// A shutdown-stopped provenance parent can resume independently. Retain
	// the alarm and revalidate it on supervision without starting that parent.
	if provenanceWakeCandidate(info) && m.earlyStopCreatorWaiting(ctx, creator) {
		m.releaseSpawnWakeEvent(event.WakeEventID)
		m.earlyStopPending.Store(event.WakeEventID, pendingEarlyStop{child: info.ID, creator: creator})
		return false
	}
	event.EndedEarly = true
	event.FinalAnswer = sanitizeSpawnWakeAnswer(m.endedEarlyAnswer(ctx, info))
	return true
}

func (m *Manager) earlyStopCreatorWaiting(ctx context.Context, creator string) bool {
	if parent, ok := m.Get(creator); ok {
		return parent.Info().State == StateStarting
	}
	parent, err := m.StoredStatus(ctx, creator)
	if err != nil {
		return !errors.Is(err, ErrSessionNotFound)
	}
	return parent.State == StateStopped && parent.StopReason == store.StopShutdown &&
		parent.ArchivedAt == nil && parent.ReplacedBySessionID == ""
}

// retryEarlyStopWakes revalidates the original occurrence on the supervision
// cadence. A newer turn or a confirmed input invalidates the old alarm.
func (m *Manager) retryEarlyStopWakes(ctx context.Context) {
	m.earlyStopPending.Range(func(key, value any) bool {
		eventID, ok := key.(string)
		item, valid := value.(pendingEarlyStop)
		if !ok || !valid || ctx.Err() != nil {
			return ctx.Err() == nil
		}
		info, err := m.StoredStatus(ctx, item.child)
		if err != nil && !errors.Is(err, ErrSessionNotFound) {
			return true
		}
		if err == nil {
			err = m.validateSpawnWake(ctx, item.creator, &acp.PromptSyntheticMeta{
				Kind: SpawnWakeKindEndedEarly, ChildSessionID: item.child,
				WakeEventID: eventID, Reason: string(SpawnWakeReasonNeedsAttention),
			})
		}
		if errors.Is(err, errSpawnWakeLookup) || !m.earlyStopPending.CompareAndDelete(key, item) {
			return true
		}
		if err == nil && spawnWakeEventID(info, SpawnWakeReasonNeedsAttention) == eventID {
			m.dispatchSpawnWake(ctx, info, BadgeNeedsAttention)
		}
		return true
	})
}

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
	if turnID != "" && m.turnEndedEarly(ctx, target, turnState) {
		m.classifyEarlyStopQueue(ctx, target, turnID)
	}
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

// The settlement and supervision paths hold supervisionInspectMu. Keep an unanswered
// turn eligible until the queue confirms input or the attention store records the mark.
func (m *Manager) classifyEarlyStopQueue(ctx context.Context, target *Session, turnID string) bool {
	err := m.checkEarlyStopQueue(ctx, target.ID)
	if errors.Is(err, errSpawnWakeLookup) || (err == nil && !m.setEndedEarly(ctx, target, turnID)) {
		m.updateEarlyStopRetry(ctx, target, turnID)
		return false
	}
	m.updateEarlyStopRetry(ctx, target, "")
	return err == nil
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
	if retry == target.earlyStopRetry && !target.earlyStopRetryDirty {
		target.mu.Unlock()
		return
	}
	target.earlyStopRetry = retry
	target.earlyStopRetryDirty = true
	target.mu.Unlock()
	m.persistEarlyStopRetry(ctx, target, turnID)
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
	dirty := target.earlyStopRetryDirty
	busy := target.currentTurnID != ""
	target.mu.RUnlock()
	// Retry a failed write even when no decision remains or supervision cannot classify it yet.
	if dirty {
		m.persistEarlyStopRetry(ctx, target, pending.TurnID)
	}
	if pending.TurnID == "" || busy {
		return false
	}
	info := target.Info()
	if info.Supervision == nil || supervisionSourceUnknown(info.Supervision) {
		return false
	}
	// The completion monitor may have fired since settlement. Match its exact occurrence.
	if !earlyStopRetryMatches(info, pending) || !m.earlyStopEligible(ctx, info, pending.TurnID) ||
		m.spawnWakeCovered(pending.CreatorID, info, BadgeDone) {
		m.updateEarlyStopRetry(ctx, target, "")
		return false
	}
	return m.classifyEarlyStopQueue(ctx, target, pending.TurnID)
}

func earlyStopRetryMatches(info *Info, retry store.SessionEarlyStopRetry) bool {
	return retry.TurnID != "" && retry.CreatorID != "" && retry.CreatorID == restartResumeParent(info) &&
		retry.TranscriptEpoch == info.TranscriptEpoch && info.EndedEarlyTurnID == ""
}

// turnEndedEarly applies the early-stop trigger: a child or orchestrated session ended
// a turn with end_turn, holds no open work signal or pending interaction, has no linked
// pull request, and its creator has no answer, reply watch, or completion monitor.
func (m *Manager) turnEndedEarly(ctx context.Context, target *Session, turnState *promptTurnDispatchState) bool {
	if turnState.stopReason != acp.PromptStopReasonEndTurn || promptTurnWasCanceled(target, turnState) {
		return false
	}
	info := target.Info()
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
		Types: []string{acp.EventTypeUserMessage, acp.EventTypeAgentMessage, acp.EventTypeToolResult}}
	target.mu.RLock()
	inputs := make(map[string]int64, len(target.creatorSteerInputs))
	var latestInput, latestAnswer, completedAssignment int64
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
			if event.Type == acp.EventTypeToolResult {
				if completedSwarmAssignment(decoded) {
					completedAssignment = event.Sequence
				}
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
			return completedAssignment > latestInput || consumed && latestAnswer > latestInput, nil
		}
		query.AfterSequence = page[len(page)-1].Sequence
	}
}

func completedSwarmAssignment(event acp.AgentEvent) bool {
	name := cmp.Or(strings.TrimSpace(event.ProviderToolName()), strings.TrimSpace(event.ToolName()))
	name = strings.TrimPrefix(name, "MCP Tool ")
	return toolmeta.NormalizeHostedToolName(name) == "ext__swarm__done" &&
		!event.ToolError() && event.ToolStatus() == "completed"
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
