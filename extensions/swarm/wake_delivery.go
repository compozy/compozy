package swarm

import (
	"context"
	"database/sql"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	maxWakeAttempts = 3
	wakeHostTimeout = 5 * time.Second
)

const (
	wakeRefusalStopped    = "stopped"
	hostResourceSession   = "session"
	extensionWakeOrigin   = "extension"
	invocationWakeOrigin  = "invocation"
	wakeInvocationExpired = "invocation_expired"
	wakeIdentityConflict  = "session_prompt_idempotency_conflict"
	sessionInLater        = "session_in_later"
)

func resumeWakeOrigin(c call) string {
	if c.caller.Kind == callerHuman {
		return extensionWakeOrigin
	}
	return invocationWakeOrigin
}

func deliverWake(ctx context.Context, c call, id int64, from string) error {
	w, err := loadWake(ctx, c.db, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil || w.state != from {
		return err
	}
	// Swarm writes the notice. Persist the resumer's sender policy with the claim.
	if from == wakeHeld {
		w.resumed = true
		w.origin = resumeWakeOrigin(c)
	}
	for {
		claimed, err := claimWake(ctx, c.db, &w)
		if err != nil || !claimed {
			return err
		}
		retry, err := sendClaimedWake(ctx, c, w)
		if err != nil || !retry {
			return err
		}
		w.state = promptPending
	}
}

func sendClaimedWake(ctx context.Context, c call, w wake) (bool, error) {
	result, lookupErr := sendWake(ctx, c, w)
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), wakeHostTimeout)
	defer cancel()
	updated, err := settleWake(settleCtx, c.db, w, result)
	if err != nil {
		return false, errors.Join(err, lookupErr)
	}
	if result.unsent {
		w.attempt--
	}
	var handled bool
	if updated && (result.state == promptPending || result.state == promptAdmitted) {
		w.state = result.state
		handled, err = withdrawReadWake(settleCtx, c, w, result.queueID)
	}
	retry := updated && !handled && result.state == promptPending && result.reason == "" && ctx.Err() == nil
	return retry, errors.Join(err, lookupErr)
}

func sendWake(ctx context.Context, c call, w wake) (wakeSettlement, error) {
	if w.refuseHumanStop && w.operatorStopped {
		return wakeSettlement{state: wakeRefused, reason: wakeRefusalStopped}, nil
	}
	message, err := wakePointer(ctx, c.db, w)
	if err != nil {
		return wakeSettlement{state: promptPending, reason: wakePointerUnread, unsent: true}, err
	}
	params := contracts.SessionsPromptParams{
		WorkspaceID: c.workspace, SessionID: w.sessionID, MessageID: w.key, IdempotencyKey: w.key,
		InvocationID: c.invocation, Wait: waitForAdmission, WhenBusy: whenBusyQueue,
		ExtensionNotice:          (w.resumed || w.origin == extensionWakeOrigin) && c.invocation != "",
		RequireSenderReservation: c.invocation == "" && w.origin != extensionWakeOrigin,
		Message:                  message,
	}
	if w.refuseHumanStop {
		params.RefuseIfStoppedBy = []string{stopActorHuman, callerSession}
	}
	requestCtx, cancel := context.WithTimeout(ctx, wakeHostTimeout)
	result, err := submitPrompt(requestCtx, c, params, unreadPointer(w)+readPointer)
	cancel()
	if err == nil {
		return wakeSettlement{
			state: promptAdmitted, background: c.invocation == "", disposition: string(result.Disposition),
			turnID: admittedTurnID(result), queueID: result.QueueEntryID,
		}, nil
	}
	code, _ := hostError(err)
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		code = wakeUncertain
	}
	// A retry can race the receipt of an earlier attempt. Only a durable
	// receipt for this exact outbox key can resolve that ambiguity.
	if code == wakeIdentityConflict && (w.attempt > 1 || params.RequireSenderReservation) {
		return recoverWakeAttempt(ctx, c, w, code)
	}
	if result, terminal := rejectedWake(err, code); terminal {
		return result, nil
	}
	if daemonUnavailable(code) && w.attempt == 1 {
		return deferredWake(code, true), nil
	}
	settled, lookupErr := recoverWakeAttempt(ctx, c, w, code)
	if settled.state == wakeLost {
		slog.WarnContext(ctx, "Swarm lost a wake", "wake_id", w.id, "attempt", w.attempt, "error", err)
	}
	return settled, lookupErr
}

// admittedTurnID returns the turn that the prompt itself started. For a queued or Later
// admission the host reports the turn that the prompt waits behind, so no turn is recorded.
func admittedTurnID(result contracts.SessionPromptResult) string {
	switch result.Disposition {
	case contracts.DispositionQueued, contracts.DispositionLater:
		return ""
	default:
		return result.TurnID
	}
}

func rejectedWake(err error, code string) (wakeSettlement, bool) {
	switch code {
	case wakeRefusalHopLimit, "message_rate_limited", "session_not_active",
		"session_archive_requires_stopped", wakeIdentityConflict:
		return wakeSettlement{state: wakeRefused, reason: code}, true
	case sessionInLater, codeChildBudget:
		return wakeSettlement{state: wakeHeld, reason: code}, true
	case "session_stopped":
		return wakeSettlement{state: wakeRefused, reason: wakeRefusalStopped}, true
	}
	if isMissingWakeSession(err) {
		return wakeSettlement{state: wakeCanceled, reason: stateRetired}, true
	}
	return wakeSettlement{}, false
}

func isMissingWakeSession(err error) bool {
	if code, _ := hostError(err); code == "session_archived" {
		return true
	}
	return isSessionNotFound(err)
}

func isSessionNotFound(err error) bool {
	rpc, ok := errors.AsType[*sdk.RPCError](err)
	if !ok || rpc.Code != sdk.HostAPINotFoundCode {
		return false
	}
	var info struct {
		Resource string `json:"resource"`
	}
	return jsonv2.Unmarshal(rpc.Data, &info) == nil && info.Resource == hostResourceSession
}

// Only the original request can reclaim a reservation. The host still verifies
// the fingerprint and refuses a second dispatch under the same key.
func canRetryWake(status contracts.SessionPromptStatusResult) bool {
	return status.State == promptStateUnknown && (status.ReceiptMissing || status.ReservationRetryable)
}

func recoverWakeAttempt(ctx context.Context, c call, w wake, code string) (wakeSettlement, error) {
	checkCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), wakeHostTimeout)
	defer cancel()
	status, err := promptStatus(checkCtx, c, w)
	if isMissingWakeSession(err) {
		return wakeSettlement{state: wakeCanceled, reason: stateRetired}, nil
	}
	if err != nil {
		return wakeSettlement{state: promptSending, reason: wakeUncertain}, err
	}
	if terminalWakeStatus(status.State) {
		return terminalStatusSettlement(w, status), nil
	}
	if status.State != promptStateUnknown {
		return admissionSettlement(status), nil
	}
	return settleUnknownAttempt(ctx, c.invocation, w, code, status), nil
}

func settleUnknownAttempt(
	ctx context.Context, invocation string, w wake, code string, status contracts.SessionPromptStatusResult,
) wakeSettlement {
	if (code == wakeUncertain || code == wakeIdentityConflict) && !canRetryWake(status) {
		// A timeout ends the host call, but the daemon may still be committing
		// the admission. The next status refresh resolves the same reservation.
		return wakeSettlement{state: promptSending, reason: wakeUncertain}
	}
	if daemonUnavailable(code) {
		return deferredWake(code, status.ReceiptMissing)
	}
	expired := code == "invocation_not_found"
	canReuseSender := invocation != "" && !expired && ctx.Err() == nil
	if status.ReceiptMissing && w.origin != extensionWakeOrigin && !canReuseSender {
		return wakeSettlement{state: wakeLost, reason: wakeLost}
	}
	if code == wakeIdentityConflict {
		return wakeSettlement{state: wakeRefused, reason: code}
	}
	if expired {
		return wakeSettlement{state: promptPending, reason: wakeInvocationExpired}
	}
	if ctx.Err() != nil && !canRetryWake(status) {
		return wakeSettlement{state: wakeLost, reason: wakeLost}
	}
	return retryUnsentWake(w)
}

func retryUnsentWake(w wake) wakeSettlement {
	if w.attempt >= maxWakeAttempts {
		return wakeSettlement{state: wakeLost, reason: wakeLost}
	}
	return wakeSettlement{state: promptPending}
}

func promptStatus(ctx context.Context, c call, w wake) (contracts.SessionPromptStatusResult, error) {
	status, err := c.host.SessionPromptStatus(ctx, contracts.SessionPromptStatusParams{
		WorkspaceID: c.workspace, SessionID: w.sessionID, IdempotencyKey: w.key,
	})
	if err != nil {
		return status, err
	}
	switch status.State {
	case promptStateUnknown,
		promptStateQueued,
		turnStateRunning,
		promptStateCompleted,
		promptStateFailed,
		promptStateCanceled:
		return status, nil
	default:
		return status, fmt.Errorf("unexpected swarm prompt status %q", status.State)
	}
}

func admissionSettlement(status contracts.SessionPromptStatusResult) wakeSettlement {
	disposition := "started"
	if status.State == promptStateQueued || status.QueueEntryID != "" {
		disposition = promptStateQueued
	}
	return wakeSettlement{state: promptAdmitted, disposition: disposition,
		turnID: status.TurnID, queueID: status.QueueEntryID}
}

func terminalStatusSettlement(w wake, status contracts.SessionPromptStatusResult) wakeSettlement {
	result := admissionSettlement(status)
	result.state = wakeConsumed
	result.hopRecovered = status.State == promptStateCompleted
	if !result.hopRecovered {
		result.reason = string(status.State)
	}
	if status.State == promptStateCompleted || status.State == promptStateFailed ||
		status.State == promptStateCanceled && w.lastError == readCancelPending {
		result.replayAfter = w.firstUnread
	}
	return result
}

// refreshWakeStatuses also serves session-change handling once the provider subscribes to those notices.
func refreshWakeStatuses(ctx context.Context, c call, swarmID, sessionID string) error {
	if c.db.readOnly || c.host == nil {
		return nil
	}
	rows, err := wakesToCheck(ctx, c.db, swarmID, sessionID)
	if err != nil {
		return err
	}
	var result error
	for _, w := range rows {
		result = errors.Join(result, refreshWakeStatus(ctx, c, w))
	}
	return result
}

func refreshWakeStatus(ctx context.Context, c call, w wake) error {
	checkCtx, cancel := context.WithTimeout(ctx, wakeHostTimeout)
	status, err := promptStatus(checkCtx, c, w)
	cancel()
	var result wakeSettlement
	switch {
	case isMissingWakeSession(err):
		result = wakeSettlement{state: wakeCanceled, reason: stateRetired}
	case err != nil:
		return err
	case terminalWakeStatus(status.State):
		if status.State == promptStateCanceled && w.lastError == pauseCancelPending {
			// Pause owns this cancellation and may still need to return the wake to held.
			return nil
		}
		result = terminalStatusSettlement(w, status)
	case status.State == promptStateUnknown:
		return refreshUnknownWake(ctx, c, w, status)
	case w.state == promptSending:
		result = admissionSettlement(status)
	case status.State == promptStateQueued || status.State == turnStateRunning:
		queueID := status.QueueEntryID
		if status.State == turnStateRunning {
			queueID = ""
			if err := recordWakeTurn(ctx, c.db, w, status.TurnID); err != nil {
				return err
			}
		}
		_, err := withdrawReadWake(ctx, c, w, queueID)
		return err
	default:
		return nil
	}
	updated, err := settleWake(ctx, c.db, w, result)
	if err != nil || !updated || result.state != promptAdmitted {
		return err
	}
	w.state = result.state
	_, err = withdrawReadWake(ctx, c, w, result.queueID)
	return err
}

func refreshUnknownWake(ctx context.Context, c call, w wake, status contracts.SessionPromptStatusResult) error {
	if w.state != promptSending || w.lastError != wakeUncertain {
		return nil
	}
	// A read alone cannot release a reservation. The host can still
	// return a queued receipt that the reader no longer needs.
	if !canRetryWake(status) {
		return reportUnconfirmedWake(ctx, c.db, w)
	}
	if read, err := withdrawReadWake(ctx, c, w, ""); read || err != nil {
		return err
	}
	// Without a receipt the host cannot recover a session's hop or rate budget.
	if status.ReceiptMissing && w.origin != extensionWakeOrigin {
		_, err := settleWake(ctx, c.db, w, wakeSettlement{state: wakeLost, reason: wakeLost})
		return err
	}
	result := retryUnsentWake(w)
	updated, err := settleWake(ctx, c.db, w, result)
	if err != nil || !updated || result.state != promptPending {
		return err
	}
	// A read may have committed between the initial check and the retry.
	w.state = result.state
	_, err = withdrawReadWake(ctx, c, w, "")
	return err
}

func terminalWakeStatus(state contracts.PromptAdmissionState) bool {
	switch state {
	case promptStateCompleted, promptStateFailed, promptStateCanceled:
		return true
	default:
		return false
	}
}
