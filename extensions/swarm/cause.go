package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	causeRateLimited   = "rate_limited"
	causeSignIn        = "sign_in"
	causeCrashed       = "crashed"
	causeStoppedByYou  = "stopped_by_you"
	causeStoppedByLead = "stopped_by_lead"
	causeUnknown       = "unknown"
)

// Codes that the host reports for a failed turn or session.
const (
	providerRateLimited  = "provider_rate_limited"
	providerAuthRequired = "provider_auth_required"
	providerAuthFailure  = "provider_auth_failure"
	providerProcessExit  = "process_exit"
)

// stopCause tells why a member does not work. The provider text is not part of it.
type stopCause struct {
	Code  string     `json:"code"`
	Until *time.Time `json:"until,omitempty"`
}

// stoppedByCaller is true when a person or the lead stopped the member, which is a decision and not an error.
func (c *stopCause) stoppedByCaller() bool {
	return c != nil && (c.Code == causeStoppedByYou || c.Code == causeStoppedByLead)
}

type stopFacts struct {
	activity        string
	operatorStopped bool
	stoppedBy       string // The role of the swarm caller that stopped the member.
	providerError   string // The host code of the session failure.
	turnError       string // The host code of the error that ended the last turn.
	rateLimit       string
	turnEndedAt     string
}

// memberStopCause returns the cause and the raw report for the details. A member that works or
// that is ready for work has no cause.
func memberStopCause(f stopFacts) (*stopCause, string) {
	details := firstNonempty(f.rateLimit, firstNonempty(f.providerError, f.turnError))
	stopped := f.activity == activityStopped
	switch {
	case f.activity != activityStopped && f.activity != activityFailed && f.activity != activityStandingBy &&
		f.activity != activityIdle:
		return nil, ""
	case f.activity != activityFailed && f.operatorStopped, stopped && f.stoppedBy == roleOperator:
		return &stopCause{Code: causeStoppedByYou}, details
	case stopped && f.stoppedBy != "":
		return &stopCause{Code: causeStoppedByLead}, details
	case f.rateLimit != "" || f.turnError == providerRateLimited ||
		strings.HasPrefix(f.providerError, providerRateLimited):
		return &stopCause{Code: causeRateLimited, Until: rateLimitReset(f)}, details
	case f.turnError == providerAuthRequired || f.providerError == providerAuthRequired ||
		f.providerError == providerAuthFailure:
		return &stopCause{Code: causeSignIn}, details
	case f.providerError == providerProcessExit:
		return &stopCause{Code: causeCrashed}, details
	case stopped || f.activity == activityFailed:
		return &stopCause{Code: causeUnknown}, details
	default:
		return nil, ""
	}
}

// rateLimitReset adds the delay that the provider requested to the end of the limited turn.
func rateLimitReset(f stopFacts) *time.Time {
	ended := panelTime(f.turnEndedAt)
	parts := retryDelay.FindStringSubmatch(f.rateLimit)
	if ended.IsZero() || len(parts) != 2 {
		return nil
	}
	delay, err := time.ParseDuration(strings.TrimRight(parts[1], "."))
	if err != nil || delay <= 0 {
		return nil
	}
	return new(ended.Add(delay).UTC())
}

func loadStopFacts(ctx context.Context, q feedQuery, id string) (facts map[string]stopFacts, err error) {
	rows, err := q.QueryContext(ctx, `SELECT m.name, COALESCE(m.stopped_by, ''), COALESCE(t.provider_error, ''),
		COALESCE(t.rate_limit, ''), COALESCE(t.ended_at, '')
		FROM members m LEFT JOIN turn_spans t ON t.swarm_id = m.swarm_id AND t.member_name = m.name
			AND t.turn_id = m.latest_turn_id
		WHERE m.swarm_id = ? AND m.state = 'live'`, id)
	if err != nil {
		return nil, fmt.Errorf("swarm %s: read stop causes: %w", id, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	facts = make(map[string]stopFacts)
	for rows.Next() {
		var name string
		var f stopFacts
		if err := rows.Scan(&name, &f.stoppedBy, &f.turnError, &f.rateLimit, &f.turnEndedAt); err != nil {
			return nil, err
		}
		facts[name] = f
	}
	return facts, rows.Err()
}

// applyStopCauses runs after the session activity is known, because the catalog can be newer than the store.
func (r *statusResult) applyStopCauses() {
	for i := range r.Members {
		m := &r.Members[i]
		m.Cause, m.causeDetail = nil, ""
		if m.State != stateLive || r.State == stateFinished {
			continue
		}
		facts := r.stops[m.Name]
		facts.activity, facts.operatorStopped = m.Activity, m.OperatorStopped
		facts.providerError = m.ProviderError
		facts.rateLimit = firstNonempty(facts.rateLimit, m.RateLimit)
		m.Cause, m.causeDetail = memberStopCause(facts)
	}
}

// Persist the request before contacting the host. Only a later host stop can confirm it.
// A missing catalog or a journal failure must not prevent an emergency stop.
func requestAttributedStop(
	ctx context.Context, c call, a actor, m lifecycleMember, row contracts.AnnotatedSessionSummary, r stopMemberResult,
) (stopMemberResult, error) {
	if c.db.readOnly || row.Archived || row.State == activityStopped {
		return requestMemberStop(ctx, c, m, r)
	}
	before, after, journalErr := journalStop(ctx, c.db, a, m, row)
	if journalErr != nil {
		journalErr = fmt.Errorf("swarm %s: journal stop of %s: %w", a.swarmID, m.name, journalErr)
	}
	result, err := requestMemberStop(ctx, c, m, r)
	// A transport interruption leaves the outcome unknown. Keep the request for reconciliation.
	code, _ := hostError(err)
	if journalErr == nil && before != after && !result.Stopped &&
		(err == nil || code != "" || errors.Is(err, sdk.ErrCanceledBeforeDispatch)) {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.db.limits().stopTimeout)
		defer cancel()
		// Do not restore a request that reconciliation has already consumed.
		_, restoreErr := c.db.ExecContext(
			cleanup,
			`UPDATE members SET pending_stop_role = NULLIF(?, ''), pending_stop_after = ?
			WHERE swarm_id = ? AND name = ? AND session_id = ? AND pending_stop_after = ?
			AND pending_stop_role IS NULLIF(?, '')`,
			before.role,
			before.seq,
			a.swarmID,
			m.name,
			m.sessionID,
			after.seq,
			after.role,
		)
		if restoreErr != nil {
			return result, errors.Join(
				err,
				fmt.Errorf("swarm %s: restore stop request for %s: %w", a.swarmID, m.name, restoreErr),
			)
		}
	}
	return result, errors.Join(journalErr, err)
}

// A sequence without a role means that the host can report a stop but cannot identify its caller.
type stopIntent struct {
	role string
	seq  sql.NullInt64
}

func journalStop(
	ctx context.Context, db *swarmStore, a actor, m lifecycleMember, row contracts.AnnotatedSessionSummary,
) (before, after stopIntent, err error) {
	err = db.write(ctx, func(tx *sql.Tx) error {
		var seen int64
		err := tx.QueryRowContext(ctx, `SELECT COALESCE(pending_stop_role, ''), pending_stop_after, last_stop_seq
			FROM members WHERE swarm_id = ? AND name = ? AND session_id = ? AND state = 'live'`,
			a.swarmID, m.name, m.sessionID).Scan(&before.role, &before.seq, &seen)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		after.seq = sql.NullInt64{Int64: max(row.StopSeq, seen), Valid: true}
		after.role = a.role
		// Two requests can share one host stop. An idle release does not settle the first request.
		unknown := row.ID == "" || row.StopSeq < seen
		if before.seq.Valid && (unknown || row.StopSeq <= before.seq.Int64 || row.StoppedBy == callerDaemon) {
			after = before
			if before.role != a.role {
				after.role = ""
			}
		} else if unknown || row.State == stateStopping {
			// A retry cannot identify who started a stop already in progress.
			after.role = ""
		}
		if before == after {
			return nil
		}
		_, err = tx.ExecContext(ctx, `UPDATE members SET pending_stop_role = NULLIF(?, ''), pending_stop_after = ?
			WHERE swarm_id = ? AND name = ? AND session_id = ?`, after.role, after.seq, a.swarmID, m.name, m.sessionID)
		return err
	})
	return before, after, err
}

func refreshStoppedMembers(ctx context.Context, c call, id string, stopped ...lifecycleMember) error {
	if len(stopped) == 0 {
		return nil
	}
	catalog, err := annotatedSessions(ctx, c, id)
	if err != nil {
		return fmt.Errorf("swarm %s: read completed stops: %w", id, err)
	}
	var result error
	for _, m := range stopped {
		row, ok := catalog[m.sessionID]
		if !ok || row.Archived || row.State != activityStopped || row.StopSeq <= m.stopSeq {
			continue
		}
		if err := saveMemberSnapshot(ctx, c.db, id, m.name, row); err != nil {
			result = errors.Join(result, fmt.Errorf("swarm %s: record stop of %s: %w", id, m.name, err))
		}
	}
	return result
}
