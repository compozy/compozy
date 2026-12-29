package session

import (
	"context"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

// TurnFailedAttentionCode is the stable payload attention code for a session whose last turn failed.
const TurnFailedAttentionCode = "turn_failed"

const turnFailedWakeDetail = "Turn failed"

// settledTurn names the turn behind a lifecycle edge and how it ended. The zero value is an edge without a turn.
type settledTurn struct {
	id string
	// outcome is a store.ReplyOutcome value, so each observer of one turn reads the same result.
	outcome string
	// stopping marks a failure that also stops the session. That stop reports the failure to the creator.
	stopping bool
}

func (t settledTurn) canceled() bool { return t.outcome == store.ReplyOutcomeCanceled }

func (t settledTurn) failed() bool { return t.outcome == store.ReplyOutcomeFailed }

// settledPromptTurn classifies a finished turn by the rules of a reply watch: a provider error is a
// failure, and an error that only confirms a cancellation is not.
func (m *Manager) settledPromptTurn(
	ctx context.Context, target *Session, turnState *promptTurnDispatchState, fatal *store.SessionFailure,
) settledTurn {
	turn := settledTurn{id: promptTurnID(turnState), outcome: store.ReplyOutcomeCompleted, stopping: fatal != nil}
	switch {
	case promptTurnWasCanceled(target, turnState), fatal != nil && fatal.Kind == store.FailureCanceled,
		turnState != nil && turnState.stopReason == acp.PromptStopReasonCancelled:
		turn.outcome = store.ReplyOutcomeCanceled
	case fatal != nil:
		turn.outcome = store.ReplyOutcomeFailed
	case target != nil && turnState != nil && turnState.failed:
		turn.outcome = store.ReplyOutcomeFailed
		if result, err := m.settledTurnResult(ctx, target.ID, turn.id); err == nil &&
			result.Outcome == store.ReplyOutcomeCanceled {
			turn.outcome = store.ReplyOutcomeCanceled
		}
	}
	return turn
}

func (m *Manager) settledTurnResult(ctx context.Context, sessionID, turnID string) (TurnResult, error) {
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), endedEarlyAnswerTimeout)
	defer cancel()
	return m.TurnResult(readCtx, sessionID, turnID)
}

// recordTurnFailed marks a failed turn in the durable attention projection, so the badge asks for the
// operator instead of showing a finished result. The next prompt, or a look at the session, clears it.
func (m *Manager) recordTurnFailed(ctx context.Context, target *Session, turn settledTurn) {
	if m.attentionStore == nil || target == nil || !turn.failed() || turn.id == "" {
		return
	}
	info := target.Info()
	lineage := store.NormalizeSessionLineage(info.ID, info.Lineage)
	if lineage.SpawnRole == store.SubagentSpawnRole {
		if info.State == StateActive && !turn.stopping {
			m.raiseDelegationFailure(ctx, info)
		}
		return
	}
	// Daemon-owned sessions report through their result. A stopped session keeps its stop reason.
	if info.State != StateActive || info.VerdictOnly || IsInternalSpawnRole(lineage.SpawnRole) {
		return
	}
	switch normalizeSessionType(info.Type) {
	case SessionTypeSystem, SessionTypeTriage:
		return
	}
	m.presenceMu.Lock()
	watched := m.hasLivePresenceLocked(target.ID, m.now().UTC())
	m.presenceMu.Unlock()
	if !watched {
		m.setEndedEarly(ctx, target, store.FailedTurnMark(turn.id))
	}
}

func (m *Manager) raiseDelegationFailure(ctx context.Context, info *Info) {
	commit, err := m.commitAttention(ctx, info.ID, func() (store.SessionAttentionCommit, error) {
		return m.attentionStore.RaiseDelegationFailure(ctx, info.ID)
	})
	if err != nil {
		m.logSubagentError("raise_delegation_failure", info.ID, nil, err)
		return
	}
	if commit.Outcome == "delegation-failed" {
		m.publishSubagentChildFields(ctx, info)
	}
}

// TurnFailedAttention reports whether a needs-attention badge is the failed-turn case.
func TurnFailedAttention(info *Info, badge Badge) bool {
	return turnMarkAttention(info, badge) && info.State == StateActive && hasFailedTurnMark(info)
}

func hasFailedTurnMark(info *Info) bool {
	_, failed := store.FailedTurnID(info.EndedEarlyTurnID)
	return failed
}

// turnMarkAttention reports whether the mark of the last turn causes the badge. An unverified stop or a
// supervision source that needs attention names the cause first.
func turnMarkAttention(info *Info, badge Badge) bool {
	return info != nil && badge == BadgeNeedsAttention && strings.TrimSpace(info.EndedEarlyTurnID) != "" &&
		!info.StopVerificationFailed && !supervisionNeedsAttention(info.Supervision)
}

// settledTurnBadge reports the badges of a session whose last turn left nothing to wait for.
func settledTurnBadge(info *Info, badge Badge) bool {
	return badge == BadgeIdle || badge == BadgeDone || TurnFailedAttention(info, badge)
}

// failedTurnForWake returns the failed turn that a badge edge must report to the creator. The mark covers an
// edge that comes later than the turn. The turn covers a session without a mark, because the operator
// watched it.
func failedTurnForWake(info *Info, badge Badge, turn settledTurn) string {
	if TurnFailedAttention(info, badge) {
		turnID, _ := store.FailedTurnID(info.EndedEarlyTurnID)
		return turnID
	}
	if turn.failed() && settledTurnBadge(info, badge) {
		return turn.id
	}
	return ""
}

// reportFailedTurn turns a child wake into the report of one failed turn. The turn is the identity of the
// report, so later edges of the same turn do not repeat it.
func (m *Manager) reportFailedTurn(ctx context.Context, info *Info, event *SpawnWakeEvent, turnID string) {
	event.settledTurnID = turnID
	event.Detail = turnFailedWakeDetail + "."
	if !event.Automatic {
		event.WakeEventID = fmt.Sprintf("session-wake:%s:%d:turn-failed:%s", info.ID, info.TranscriptEpoch, turnID)
	}
	result, err := m.settledTurnResult(ctx, info.ID, turnID)
	if err != nil {
		m.logger.DebugContext(ctx, "session: read failed turn", "session_id", info.ID, "turn_id", turnID, "error", err)
		return
	}
	if result.Error != "" {
		event.Detail = SanitizeSpawnWakeText(turnFailedWakeDetail + ": " + result.Error)
	}
}
