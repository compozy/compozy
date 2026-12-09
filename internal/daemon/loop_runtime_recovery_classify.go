package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

func terminalRecoveryDisposition(
	evidence executionSessionRecoveryEvidence,
) execution.TerminalRecoveryDisposition {
	if evidence.live || evidence.stopRequired {
		return execution.TerminalRecoveryResumeStop
	}
	switch strings.TrimSpace(evidence.state) {
	case taskRecoverySessionMissing, string(session.StateStopped):
		return execution.TerminalRecoveryStopObserved
	default:
		return execution.TerminalRecoveryAmbiguous
	}
}

func planExecutionRecovery(
	ctx context.Context,
	sessions SessionManager,
	exec *execution.Execution,
) (*execution.BootRecoveryRequest, error) {
	if sessions == nil {
		return nil, errors.New("daemon: execution recovery requires a session manager")
	}
	evidence, err := inspectExecutionSessionRecovery(ctx, sessions, strings.TrimSpace(exec.SessionID))
	if err != nil {
		return nil, err
	}
	return planSessionExecutionRecovery(
		exec.Key(),
		exec.Kind.Normalize(),
		exec.Status.Normalize(),
		evidence,
	), nil
}

func planSessionExecutionRecovery(
	key execution.Key,
	kind execution.Kind,
	status execution.Status,
	evidence executionSessionRecoveryEvidence,
) *execution.BootRecoveryRequest {
	switch status {
	case execution.StatusClaimed:
		if evidence.live {
			return executionBootRecoveryRequest(key, execution.BootRecoveryMarkRunning, evidence)
		}
		return executionBootRecoveryRequest(key, execution.BootRecoveryRequeue, evidence)
	case execution.StatusStarting:
		if evidence.live {
			return executionBootRecoveryRequest(key, execution.BootRecoveryMarkRunning, evidence)
		}
		if kind == execution.KindGoalSegment {
			return executionBootRecoveryRequest(key, execution.BootRecoveryRequeue, evidence)
		}
		return executionBootRecoveryRequest(key, execution.BootRecoveryFail, evidence)
	case execution.StatusRunning:
		if evidence.live {
			return nil
		}
		if kind == execution.KindGoalSegment {
			return executionBootRecoveryRequest(key, execution.BootRecoveryRequeue, evidence)
		}
		return executionBootRecoveryRequest(key, execution.BootRecoveryFail, evidence)
	default:
		return nil
	}
}

func executionBootRecoveryRequest(
	key execution.Key,
	action execution.BootRecoveryAction,
	evidence executionSessionRecoveryEvidence,
) *execution.BootRecoveryRequest {
	return &execution.BootRecoveryRequest{
		Key:            key,
		Action:         action,
		Reason:         executionRecoveryReasonBoot,
		SessionState:   evidence.state,
		Classification: evidence.classification,
		Detail:         evidence.detail,
		StopRequired:   action == execution.BootRecoveryFail && evidence.stopRequired,
	}
}

func isExecutionSessionStateLive(state session.State) bool {
	switch state {
	case session.StateStarting, session.StateActive, session.StateStopping:
		return true
	default:
		return false
	}
}

func inspectExecutionSessionRecovery(
	ctx context.Context,
	sessions SessionManager,
	sessionID string,
) (executionSessionRecoveryEvidence, error) {
	trimmedID := strings.TrimSpace(sessionID)
	if trimmedID == "" {
		return executionSessionRecoveryEvidence{
			state:          taskRecoverySessionMissing,
			classification: executionRecoveryClassificationMissing,
			detail:         "execution has no bound session",
		}, nil
	}
	info, err := sessions.Status(ctx, trimmedID)
	if err != nil {
		if errors.Is(err, session.ErrSessionNotFound) {
			return executionSessionRecoveryEvidence{
				state:          taskRecoverySessionMissing,
				classification: executionRecoveryClassificationMissing,
				detail:         "bound session metadata is missing",
			}, nil
		}
		return executionSessionRecoveryEvidence{}, err
	}
	if info == nil {
		return executionSessionRecoveryEvidence{
			state:          taskRecoverySessionMissing,
			classification: executionRecoveryClassificationMissing,
			detail:         "bound session metadata is missing",
		}, nil
	}
	evidence := executionSessionRecoveryEvidence{
		live:  isExecutionSessionStateLive(info.State),
		state: string(info.State),
	}
	if evidence.state == "" {
		evidence.state = taskRecoverySessionMissing
	}
	if evidence.live {
		evidence.classification = executionRecoveryClassificationLive
		return evidence, nil
	}
	evidence.classification, evidence.detail = classifyRecoveredExecutionSession(info, time.Now().UTC())
	evidence.stopRequired = executionSessionMatchesRecordedSubprocess(info.Liveness)
	return evidence, nil
}

func classifyRecoveredExecutionSession(info *session.Info, now time.Time) (string, string) {
	if info == nil {
		return executionRecoveryClassificationMissing, "session metadata is unavailable"
	}
	if liveness := info.Liveness; liveness != nil {
		if strings.TrimSpace(liveness.StallState) == store.SessionStallStateDetected {
			return executionRecoveryClassificationStalled, firstRecoveryDetail(
				liveness.StallReason,
				info.StopDetail,
				"session liveness monitor marked the process stalled",
			)
		}
		if lastActivityAt := executionSessionLastActivityAt(liveness); lastActivityAt != nil &&
			!lastActivityAt.IsZero() &&
			now.Sub(lastActivityAt.UTC()) >= session.DefaultLivenessStallAfter &&
			executionSessionMatchesRecordedSubprocess(liveness) {
			return executionRecoveryClassificationStalled, firstRecoveryDetail(
				liveness.StallReason,
				store.SessionStallReasonActivityTimeout,
				info.StopDetail,
			)
		}
		if executionSessionMatchesRecordedSubprocess(liveness) {
			return executionRecoveryClassificationOrphaned, fmt.Sprintf(
				"subprocess pid %d is still alive without a live daemon owner",
				liveness.SubprocessPID,
			)
		}
	}
	return executionRecoveryClassificationCrashed, firstRecoveryDetail(
		info.StopDetail,
		"bound session is not live",
	)
}

func executionSessionLastActivityAt(liveness *store.SessionLivenessMeta) *time.Time {
	if liveness == nil {
		return nil
	}
	if liveness.Activity != nil &&
		liveness.Activity.LastActivityAt != nil &&
		!liveness.Activity.LastActivityAt.IsZero() {
		return liveness.Activity.LastActivityAt
	}
	return liveness.LastUpdateAt
}

func executionSessionMatchesRecordedSubprocess(liveness *store.SessionLivenessMeta) bool {
	if liveness == nil || liveness.SubprocessPID <= 0 {
		return false
	}
	if liveness.SubprocessStartedAt == nil || liveness.SubprocessStartedAt.IsZero() {
		return false
	}
	return procutil.MatchesStartTime(liveness.SubprocessPID, *liveness.SubprocessStartedAt)
}

func firstRecoveryDetail(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
