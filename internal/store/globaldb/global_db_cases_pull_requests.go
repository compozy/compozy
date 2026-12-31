package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/worktree"
)

func casePullRequestState(facts *worktree.ForgeStatus) (state string, strength int64) {
	state = goalContextStateUnknown
	if facts.PRState != nil {
		state = *facts.PRState
	}
	if facts.Draft != nil && *facts.Draft {
		state = "draft"
	}
	if facts.Merged != nil && *facts.Merged {
		state = "merged"
	}
	if state == "open" || state == "merged" {
		strength = 2
	}
	return state, strength
}

func casePullRequestRef(facts *worktree.ForgeStatus) string {
	if facts.PRNumber != nil {
		return fmt.Sprintf("#%d", *facts.PRNumber)
	}
	parsed, err := url.Parse(facts.PRURL)
	if err != nil {
		return ""
	}
	number, err := strconv.Atoi(path.Base(parsed.Path))
	if err != nil || number <= 0 {
		return ""
	}
	return fmt.Sprintf("#%d", number)
}

// The branch slot has no time cutoff. Both slots use the same indexed upper bound.
const caseBranchThroughTime = "\uffff"

// A session can contribute thousands of attempts to the same case.
type casePullRequestTarget struct {
	caseID, sessionID string
	attemptID         string
	cutoff            *int64
}

func (target casePullRequestTarget) member(
	ctx context.Context, q *sqlcgen.Queries, through string,
) (sqlcgen.GetCasePullRequestMemberRow, error) {
	if target.cutoff == nil {
		return q.GetCasePullRequestMember(ctx, sqlcgen.GetCasePullRequestMemberParams{
			CaseID: target.caseID, SessionID: target.sessionID, ThroughTime: through,
		})
	}
	// Only the selected attempt and the last sequence at the cutoff require a writer-side lookup.
	member, err := q.GetPendingCasePullRequestMember(ctx, sqlcgen.GetPendingCasePullRequestMemberParams{
		CaseID: target.caseID, SessionID: target.sessionID, ThroughTime: through,
		AttemptID: target.attemptID, ThroughSeq: *target.cutoff,
	})
	return sqlcgen.GetCasePullRequestMemberRow(member), err
}

func casePullRequestTargets(
	ctx context.Context,
	q *sqlcgen.Queries,
	key worktree.PullRequestKey,
) ([]casePullRequestTarget, error) {
	sessions, err := q.ListCasePullRequestSessions(ctx, sqlcgen.ListCasePullRequestSessionsParams{
		WorkspaceID: key.WorkspaceID, RepoKey: key.RepoKey, Branch: key.Branch,
	})
	if err != nil {
		return nil, err
	}
	var targets []casePullRequestTarget
	for _, sessionID := range sessions {
		ids, err := q.ListCasePullRequestMemberships(ctx, sessionID)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			targets = append(targets, casePullRequestTarget{caseID: id, sessionID: sessionID})
		}
	}
	return targets, nil
}

func (target casePullRequestTarget) session(
	ctx context.Context, q *sqlcgen.Queries, key worktree.PullRequestKey,
) (sqlcgen.GetCasePullRequestSessionRow, error) {
	return q.GetCasePullRequestSession(ctx, sqlcgen.GetCasePullRequestSessionParams{
		WorkspaceID: key.WorkspaceID, RepoKey: key.RepoKey, Branch: key.Branch, SessionID: target.sessionID,
	})
}

func casePullRequestSourceID(key worktree.PullRequestKey) string {
	return key.WorkspaceID + "\n" + key.RepoKey + "\n" + key.Branch
}

func (target casePullRequestTarget) record(
	ctx context.Context,
	exec globalSQLExecutor,
	entry worktree.PullRequestEntry,
	now time.Time,
) (caseWriteKey, bool) {
	q := sqlcgen.New(exec)
	facts := entry.Facts
	if facts == nil || facts.PRURL == "" {
		return caseWriteKey{}, false
	}
	// A link can move between discovery and admission to the writer.
	session, err := target.session(ctx, q, entry.Key)
	if err != nil {
		return casePullRequestLookupFailure(ctx, err)
	}
	if entry.Key.OriginOnly != (session.LinkedNumber != 0) {
		return caseWriteKey{}, false
	}
	at := now
	if facts.FetchedAt != nil {
		at = *facts.FetchedAt
	}
	through := caseBranchThroughTime
	if entry.Key.OriginOnly {
		if facts.FetchedAt == nil || !matchesLinkedOrigin(entry, session.LinkedNumber) {
			return caseWriteKey{}, false
		}
		through = store.FormatTimestamp(at)
	}
	member, err := target.member(ctx, q, through)
	if err != nil {
		return casePullRequestLookupFailure(ctx, err)
	}
	if entry.Key.OriginOnly && member.StartedAt == "" {
		return caseWriteKey{}, false
	}
	key := caseWriteKey{
		caseID:     target.caseID,
		transition: caseKindPullRequest,
		sourceID:   casePullRequestSourceID(entry.Key),
		attemptID:  member.ID,
		prURL:      facts.PRURL,
		originOnly: entry.Key.OriginOnly,
	}
	link := sqlcgen.InsertCasePullRequestLinkParams{
		CaseID: target.caseID, SessionID: target.sessionID, Url: facts.PRURL, AttemptID: member.ID,
		Evidence: session.Evidence, ThroughSeq: member.ThroughSeq, OriginOnly: boolInt64(entry.Key.OriginOnly),
	}
	return key, key.savepoint(ctx, exec, &target.caseID, at, func() error {
		if target.cutoff != nil {
			through, err := saveCasePullRequestSource(ctx, q, key, store.FormatTimestamp(at), *target.cutoff)
			if err != nil || link.ThroughSeq > through {
				return err
			}
		}
		return writeCasePullRequest(ctx, q, link, facts, at)
	})
}

func casePullRequestLookupFailure(ctx context.Context, err error) (caseWriteKey, bool) {
	if !errors.Is(err, sql.ErrNoRows) {
		warnCaseRead(ctx, "case pull request lookup failed", "error", err)
	}
	return caseWriteKey{}, false
}

// Both slots can name different repositories. Decode each slot independently so a corrupt slot cannot hide the other.
func casePullRequestSlot(
	ctx context.Context,
	row sqlcgen.ForgePullRequest,
	origin bool,
) (worktree.PullRequestEntry, bool) {
	if origin && row.OriginObservation.Valid {
		entry, err := storedOriginEntry(row)
		if err != nil {
			warnCaseRead(ctx, "case origin observation unavailable", "error", err)
		}
		return entry, err == nil
	}
	branch, err := pullRequestEntry(row)
	if err != nil {
		warnCaseRead(ctx, "case branch observation unavailable", "error", err)
		return branch, false
	}
	if origin && !matchesLinkedOrigin(branch, row.PrNumber.Int64) {
		return branch, false
	}
	branch.Key.OriginOnly = origin
	return branch, true
}

func (r *caseRepair) replayCasePullRequests(
	ctx context.Context,
	row *sqlcgen.ForgePullRequest,
	target casePullRequestTarget,
) []caseWriteKey {
	var recorded []caseWriteKey
	for _, origin := range []bool{false, true} {
		entry, ok := casePullRequestSlot(ctx, *row, origin)
		if !ok {
			continue
		}
		slot := target
		entry, now, err := slot.repairEntry(ctx, r.q, row, entry, r.now)
		if err != nil {
			casePullRequestLookupFailure(ctx, err)
			continue
		}
		if key, ok := slot.record(ctx, r.exec, entry, now); ok {
			recorded = append(recorded, key)
		}
	}
	return recorded
}

type casePullRequestDetail struct {
	Artifact *cases.Artifact `json:"artifact"`
	Evidence string          `json:"evidence"`
	Rule     string          `json:"rule"`
	Grouped  bool            `json:"grouped,omitzero"`
	// Earlier grouped facts stored one cutoff for all sources.
	MembershipCutoff *int64 `json:"membership_cutoff,omitzero"`
	PrecedesHistory  bool   `json:"precedes_history,omitzero"`
}

type recordedCasePullRequest struct {
	id             string
	cutoff         *int64
	sourceRecorded bool
}

// Branch and origin observations can reach different sessions of one case in either order.
func casePullRequestObservation(
	ctx context.Context, q *sqlcgen.Queries, caseID string, facts *worktree.ForgeStatus, stamp string,
) (recordedCasePullRequest, error) {
	row, err := q.GetCasePullRequestObservation(ctx, sqlcgen.GetCasePullRequestObservationParams{
		CaseID: caseID, Url: facts.PRURL, At: stamp,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return recordedCasePullRequest{}, nil
	}
	if err != nil {
		return recordedCasePullRequest{}, fmt.Errorf("read case pull request observation: %w", err)
	}
	if row.Label != facts.Title {
		return recordedCasePullRequest{}, nil
	}
	var detail casePullRequestDetail
	if err := json.Unmarshal([]byte(row.Detail), &detail); err != nil {
		return recordedCasePullRequest{}, caseBackfillDataError{
			fmt.Errorf("decode case pull request observation: %w", err),
		}
	}
	state, _ := casePullRequestState(facts)
	if !detail.Grouped || detail.Artifact == nil || detail.Artifact.State != state {
		return recordedCasePullRequest{}, nil
	}
	return recordedCasePullRequest{id: row.ID, cutoff: detail.MembershipCutoff}, nil
}

func writeCasePullRequest(
	ctx context.Context,
	q *sqlcgen.Queries,
	link sqlcgen.InsertCasePullRequestLinkParams,
	facts *worktree.ForgeStatus,
	at time.Time,
) error {
	state, strength := casePullRequestState(facts)
	stamp := store.FormatTimestamp(at)
	seen, err := casePullRequestSeen(ctx, q, link, facts, state, stamp)
	if err != nil || seen {
		return err
	}
	// Recheck the saved boundary even if another writer finished the observation after discovery.
	observation, err := casePullRequestObservation(ctx, q, link.CaseID, facts, stamp)
	if err != nil {
		return err
	}
	link.FactID = observation.id
	if observation.cutoff != nil && link.ThroughSeq > *observation.cutoff {
		return nil
	}
	if link.FactID == "" {
		later, err := q.CasePullRequestHasLaterFact(ctx, sqlcgen.CasePullRequestHasLaterFactParams{
			CaseID: link.CaseID, Url: link.Url, At: stamp,
		})
		if err != nil {
			return fmt.Errorf("check for later pull request facts: %w", err)
		}
		detail, err := json.Marshal(casePullRequestDetail{
			Artifact: &cases.Artifact{
				Ref:   casePullRequestRef(facts),
				State: state,
			},
			Evidence:        link.Evidence,
			Rule:            "session_branch",
			Grouped:         true,
			PrecedesHistory: later,
		})
		if err != nil {
			return err
		}
		id, err := store.NewID(caseFactIDPrefix)
		if err != nil {
			return err
		}
		link.FactID = id
		if err := q.InsertCaseFact(ctx, sqlcgen.InsertCaseFactParams{
			ID:          id,
			CaseID:      link.CaseID,
			AttemptID:   sql.NullString{String: link.AttemptID, Valid: true},
			Kind:        globalDBOutcomeKey,
			At:          stamp,
			StatedBy:    "forge",
			OutcomeKind: caseKindPullRequest,
			Label:       facts.Title,
			Url:         link.Url,
			Strength:    strength,
			Detail:      string(detail),
		}); err != nil {
			return err
		}
	}
	if err := q.InsertCasePullRequestLink(ctx, link); err != nil {
		return err
	}
	return q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: link.CaseID, UpdatedAt: stamp})
}

// Only an observation that reached this session can suppress its next update.
func casePullRequestSeen(
	ctx context.Context,
	q *sqlcgen.Queries,
	link sqlcgen.InsertCasePullRequestLinkParams,
	facts *worktree.ForgeStatus,
	state, stamp string,
) (bool, error) {
	last, err := q.GetLatestCasePullRequestLink(
		ctx,
		sqlcgen.GetLatestCasePullRequestLinkParams{CaseID: link.CaseID, SessionID: link.SessionID, Url: link.Url},
	)
	if errors.Is(err, sql.ErrNoRows) {
		// Individual outcomes prove nothing about siblings. Establish coverage once for the whole session.
		return false, nil
	}
	if err != nil {
		return false, err
	}
	prior, err := q.GetCaseFact(ctx, last.FactID)
	if err != nil {
		return false, err
	}
	if facts.FetchedAt != nil && prior.At > stamp {
		return true, nil
	}
	if prior.Label != facts.Title {
		return false, nil
	}
	// A replay must never extend a committed observation to a late, backdated attempt.
	if prior.At != stamp && (last.ThroughSeq != link.ThroughSeq ||
		last.AttemptID != link.AttemptID || last.OriginOnly > link.OriginOnly) {
		return false, nil
	}
	var detail casePullRequestDetail
	if err := json.Unmarshal([]byte(prior.Detail), &detail); err != nil {
		return false, err
	}
	// An intervening legacy event may have changed an attempt even if membership stayed constant.
	if detail.PrecedesHistory && prior.At < stamp {
		return false, nil
	}
	return detail.Artifact != nil && detail.Artifact.State == state, nil
}

func (r *caseRepair) pullRequest(ctx context.Context, fact *sqlcgen.CaseFact, key caseWriteKey) (bool, error) {
	parts := strings.Split(key.sourceID, "\n")
	if len(parts) != 3 {
		return false, nil
	}
	row, err := r.q.GetCasePullRequest(
		ctx,
		sqlcgen.GetCasePullRequestParams{WorkspaceID: parts[0], RepoKey: parts[1], Branch: parts[2]},
	)
	if err != nil {
		return false, caseRepairSourceError(ctx, err)
	}
	target := casePullRequestTarget{caseID: key.caseID, attemptID: key.attemptID}
	var attempt sqlcgen.CaseAttempt
	if key.attemptID != "" {
		attempt, err = r.q.GetCaseAttempt(ctx, key.attemptID)
		if err != nil || attempt.CaseID != key.caseID {
			return false, err
		}
		target.sessionID = attempt.SessionID
	} else {
		target.sessionID, err = r.q.GetCaseBranchSession(ctx, sqlcgen.GetCaseBranchSessionParams{
			CaseID: key.caseID, WorkspaceID: row.WorkspaceID, RepoKey: row.RepoKey, Branch: row.Branch,
		})
		if err != nil {
			return false, err
		}
	}
	for _, written := range r.replayCasePullRequests(ctx, &row, target) {
		if key.attemptID == "" {
			if written.prURL != row.PrUrl {
				continue
			}
		} else if written.prURL != key.prURL || written.originOnly != key.originOnly {
			continue
		}
		link, err := r.q.GetLatestCasePullRequestLink(ctx, sqlcgen.GetLatestCasePullRequestLinkParams{
			CaseID: key.caseID, SessionID: target.sessionID, Url: written.prURL,
		})
		if err != nil {
			return false, err
		}
		outcome, err := r.q.GetCaseFact(ctx, link.FactID)
		if err != nil {
			return false, err
		}
		if outcome.At >= fact.At && (key.attemptID == "" || coversCaseAttempt(&link, &attempt, outcome.At)) {
			return true, nil
		}
	}
	return false, nil
}
