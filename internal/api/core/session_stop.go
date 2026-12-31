package core

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

// SessionStopManager owns shared asynchronous stop requests and their outcomes.
type SessionStopManager interface {
	RequestStop(context.Context, string, session.StopCause) error
	AwaitStopped(context.Context, string) (session.StopOutcome, error)
}

// SessionDescendantStopper starts an independent stop for each live descendant.
type SessionDescendantStopper interface {
	RequestStopDescendants(context.Context, string, string)
}

var _ SessionDescendantStopper = (*session.Manager)(nil)

func (h *BaseHandlers) stopSessionWithResult(
	c *gin.Context,
	info *session.Info,
	req contract.StopSessionRequest,
) {
	policy := req.Processes
	var children SessionDescendantStopper
	if req.IncludeChildren {
		var ok bool
		children, ok = h.Sessions.(SessionDescendantStopper)
		if !ok {
			h.respondError(c, http.StatusServiceUnavailable, errors.New("api: session tree stop is unavailable"))
			return
		}
	}
	pending := false
	if settlements, ok := h.Sessions.(interface{ HasPendingStopSettlement(string) bool }); ok {
		pending = settlements.HasPendingStopSettlement(info.ID)
	}
	if info.State == session.StateStopped && !pending {
		if h.handleAlreadyStoppedSession(c, info, policy, children) {
			return
		}
	}
	manager, ok := h.Sessions.(SessionStopManager)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("api: session stop manager is required"))
		return
	}
	ctx := c.Request.Context()
	if err := manager.RequestStop(ctx, info.ID, session.CauseUserRequested); err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	if children != nil {
		children.RequestStopDescendants(ctx, info.WorkspaceID, info.ID)
	}
	if !*req.Wait {
		if policy == contract.SessionProcessesTerminate {
			h.SessionProcesses.AfterStop(
				info.ID,
				func(ctx context.Context) error { _, err := manager.AwaitStopped(ctx, info.ID); return err },
			)
		}
		c.JSON(http.StatusAccepted, contract.SessionStopPayload{
			SessionID: info.ID, Status: "stopping", State: session.StateStopping,
			StopCause: session.CauseUserRequested.String(), Escalated: info.StopEscalated,
		})
		return
	}
	// Once stop is accepted, an explicit cleanup choice outlives the client.
	if policy == contract.SessionProcessesTerminate {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer cancel()
	}
	outcome, err := manager.AwaitStopped(ctx, info.ID)
	if err != nil && !errors.Is(err, session.ErrStopVerificationFailed) {
		h.continueProcessCleanup(info.ID, policy, err)
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	if outcome.Verified && !h.finishProcessPolicy(c, info, policy) {
		return
	}
	c.JSON(http.StatusOK, SessionStopOutcomePayload(info.ID, outcome))
}

// handleAlreadyStoppedSession cancels waiting quota rows for a stopped session. If a quota reopen
// or another resume is already active (or the session became live), it returns false so the caller
// stops the session through the normal stop path with the request's actor.
func (h *BaseHandlers) handleAlreadyStoppedSession(
	c *gin.Context,
	info *session.Info,
	policy contract.SessionProcessPolicy,
	children SessionDescendantStopper,
) bool {
	if canceler, ok := h.Sessions.(interface {
		CancelStoppedSessionQuotaWaits(context.Context, string) error
	}); ok {
		if err := canceler.CancelStoppedSessionQuotaWaits(c.Request.Context(), info.ID); err != nil {
			h.respondError(c, StatusForSessionError(err), err)
			return true
		}
	}
	if checker, ok := h.Sessions.(interface{ HasActiveResumeOrLive(string) bool }); ok &&
		checker.HasActiveResumeOrLive(info.ID) {
		return false
	}
	if children != nil {
		children.RequestStopDescendants(c.Request.Context(), info.WorkspaceID, info.ID)
	}
	if !h.finishProcessPolicy(c, info, policy) {
		return true
	}
	c.JSON(http.StatusOK, contract.SessionStopPayload{
		SessionID: info.ID, Status: "already-stopped", State: info.State,
		Verified: true, Escalated: info.StopEscalated, StopCause: sessionStopCause(info),
	})
	return true
}

// SessionStopOutcomePayload projects the shared stop result without fabricating termination.
func SessionStopOutcomePayload(id string, outcome session.StopOutcome) contract.SessionStopPayload {
	payload := contract.SessionStopPayload{
		SessionID: id, Status: string(outcome.FinalState), State: outcome.FinalState,
		Verified: outcome.Verified, Escalated: outcome.Escalated,
		StopCause: outcome.Cause.String(), Phase: outcome.Phase, StoppedAfter: outcome.Elapsed.String(),
	}
	if !outcome.Verified {
		payload.State, payload.Status = session.StateStopping, "stopping"
		payload.Attention = session.StopVerificationFailedCode
	}
	return payload
}

// sessionAttention names the cause of a needs-attention session that the payload
// carries durably: an unverified stop first, then a turn that failed or ended early
// unless a supervision source that needs attention is the live cause.
func sessionAttention(info *session.Info) string {
	if info != nil && info.StopVerificationFailed && info.State != session.StateStopped {
		return session.StopVerificationFailedCode
	}
	if info == nil || info.State != session.StateActive {
		return ""
	}
	badge := session.BadgeForInfo(info)
	if session.TurnFailedAttention(info, badge) {
		return session.TurnFailedAttentionCode
	}
	if session.EndedEarlyAttention(info, badge) {
		return session.EndedEarlyAttentionCode
	}
	return ""
}

// sessionStopCause exposes the live cause or derives the public token from the
// existing durable classification when reading a stopped session after restart.
func sessionStopCause(info *session.Info) string {
	if info == nil {
		return ""
	}
	if info.StopCause != session.CauseNone {
		return info.StopCause.String()
	}
	switch info.StopReason {
	case store.StopCompleted:
		switch info.StopDetail {
		case "conversation cleared":
			return session.CauseClearConversation.String()
		case "conversation rewound":
			return session.CauseConversationRewind.String()
		default:
			return session.CauseCompleted.String()
		}
	case store.StopUserCanceled, store.StopMaxIterations, store.StopLoopDetected, store.StopBudgetExceeded:
		return session.CauseUserRequested.String()
	case store.StopOwnerReleased:
		return session.CauseOwnerReleased.String()
	case store.StopTimeout:
		if info.StopDetail == "inactivity" {
			return session.CauseInactivity.String()
		}
		return session.CauseTimeout.String()
	case store.StopAgentCrashed:
		return session.CauseProcessExited.String()
	case store.StopHookStopped:
		return session.CauseHookDenied.String()
	case store.StopShutdown:
		return session.CauseShutdown.String()
	case store.StopError:
		if info.StopDetail == "process exited unexpectedly" {
			return session.CauseProcessExited.String()
		}
		if info.StopDetail == "quota wait turn stop failed" {
			return session.CauseQuotaWait.String()
		}
		return session.CauseFailed.String()
	default:
		return ""
	}
}
