package swarm

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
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

// A successful request can join a concurrent operator stop. Reconcile the completed stop before
// attributing it to a Swarm caller. The request itself neither proves the actor nor advances the sequence.
func recordStopCaller(ctx context.Context, c call, a actor, stopped ...lifecycleMember) error {
	if len(stopped) == 0 {
		return nil
	}
	catalog, err := annotatedSessions(ctx, c, a.swarmID)
	if err != nil {
		return fmt.Errorf("swarm %s: read completed stops: %w", a.swarmID, err)
	}
	var result error
	for _, m := range stopped {
		row, ok := catalog[m.sessionID]
		if !ok || row.Archived || row.State != activityStopped || row.StopSeq <= m.stopSeq {
			continue
		}
		var caller string
		if row.StoppedBy == "extension:"+Name {
			caller = a.role
		}
		if err := reconcileMemberStop(ctx, c.db, a.swarmID, m.name, row, caller); err != nil {
			result = errors.Join(result, fmt.Errorf("swarm %s: record stop of %s: %w", a.swarmID, m.name, err))
		}
	}
	return result
}
