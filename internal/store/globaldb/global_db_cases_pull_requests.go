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
	"time"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/worktree"
)

func recordCasePullRequest(
	ctx context.Context,
	exec globalSQLExecutor,
	entry worktree.PullRequestEntry,
	now time.Time,
) []caseWriteKey {
	if entry.Facts == nil || entry.Facts.PRURL == "" {
		return nil
	}
	q := sqlcgen.New(exec)
	rows, err := q.ListCasePullRequestAttempts(
		ctx,
		sqlcgen.ListCasePullRequestAttemptsParams{
			WorkspaceID: entry.Key.WorkspaceID,
			RepoKey:     entry.Key.RepoKey,
			Branch:      entry.Key.Branch,
		},
	)
	if err != nil {
		warnCaseRead(ctx, "case ledger write failed", "transition", caseKindPullRequest, "error", err)
		return nil
	}
	var recorded []caseWriteKey
	// A repair must prove the outcome at the observation time, which can precede the write.
	at := now
	if entry.Facts.FetchedAt != nil {
		at = *entry.Facts.FetchedAt
	}
	source := entry.Key.WorkspaceID + "\n" + entry.Key.RepoKey + "\n" + entry.Key.Branch
	for index := range rows {
		row := &rows[index]
		if !casePullRequestMatches(row, entry) {
			continue
		}
		caseID := row.CaseID
		key := caseWriteKey{
			caseID: caseID, transition: caseKindPullRequest, sourceID: source,
			attemptID: row.ID, prURL: entry.Facts.PRURL, originOnly: entry.Key.OriginOnly,
		}
		if key.savepoint(ctx, exec, &caseID, at, func() error {
			return writeCasePullRequest(ctx, q, row.ID, row.Evidence, caseID, entry.Facts, at)
		}) {
			recorded = append(recorded, key)
		}
	}
	return recorded
}

// A numbered link selects the origin slot even on the session's own branch.
// An old observation cannot establish an outcome for a later attempt.
func casePullRequestMatches(row *sqlcgen.ListCasePullRequestAttemptsRow, entry worktree.PullRequestEntry) bool {
	if row.LinkedNumber == 0 {
		return !entry.Key.OriginOnly
	}
	if !entry.Key.OriginOnly || !matchesLinkedOrigin(entry, row.LinkedNumber) {
		return false
	}
	if at := entry.Facts.FetchedAt; at != nil && row.StartedAt != "" {
		started, err := store.ParseTimestamp(row.StartedAt)
		return err == nil && !at.Before(started)
	}
	return false
}

// Replay both slots independently. A branch lookup can name a parent, while
// a numbered session on another branch may have only an origin observation.
func replayCasePullRequests(
	ctx context.Context, exec globalSQLExecutor, row sqlcgen.ForgePullRequest, now time.Time,
) []caseWriteKey {
	var recorded []caseWriteKey
	branch, err := pullRequestEntry(row)
	if err != nil {
		warnCaseRead(ctx, "case branch observation unavailable", "error", err)
	} else {
		recorded = recordCasePullRequest(ctx, exec, branch, now)
	}
	if row.OriginObservation.Valid {
		origin, err := storedOriginEntry(row)
		if err != nil {
			warnCaseRead(ctx, "case origin observation unavailable", "error", err)
			return recorded
		}
		return append(recorded, recordCasePullRequest(ctx, exec, origin, now)...)
	}
	if err == nil && matchesLinkedOrigin(branch, row.PrNumber.Int64) {
		branch.Key.OriginOnly = true
		recorded = append(recorded, recordCasePullRequest(ctx, exec, branch, now)...)
	}
	return recorded
}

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

// casePullRequestSeen suppresses repeated evidence and out-of-order observations.
func casePullRequestSeen(
	ctx context.Context,
	q *sqlcgen.Queries,
	attemptID, title, state string,
	prURL string,
	observed *time.Time,
) (bool, error) {
	previous, err := q.GetLatestCasePullRequestFact(ctx, sqlcgen.GetLatestCasePullRequestFactParams{
		AttemptID: sql.NullString{String: attemptID, Valid: true}, Url: prURL,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if observed != nil {
		at, err := store.ParseTimestamp(previous.At)
		if err != nil || observed.Before(at) {
			return true, err
		}
	}
	var prior struct {
		Artifact cases.Artifact `json:"artifact"`
	}
	if err := json.Unmarshal([]byte(previous.Detail), &prior); err != nil {
		return false, err
	}
	return previous.Label == title && prior.Artifact.State == state, nil
}

func writeCasePullRequest(
	ctx context.Context,
	q *sqlcgen.Queries,
	attemptID, evidence, caseID string,
	facts *worktree.ForgeStatus,
	at time.Time,
) error {
	state, strength := casePullRequestState(facts)
	seen, err := casePullRequestSeen(ctx, q, attemptID, facts.Title, state, facts.PRURL, facts.FetchedAt)
	if err != nil || seen {
		return err
	}
	detail, err := json.Marshal(struct {
		Artifact cases.Artifact `json:"artifact"`
		Evidence string         `json:"evidence"`
		Rule     string         `json:"rule,omitempty"`
	}{cases.Artifact{Ref: casePullRequestRef(facts), State: state}, evidence, "session_branch"})
	if err != nil {
		return err
	}
	id, err := store.NewID(caseFactIDPrefix)
	if err != nil {
		return err
	}
	if err := q.InsertCaseFact(
		ctx,
		sqlcgen.InsertCaseFactParams{
			ID:          id,
			CaseID:      caseID,
			AttemptID:   sql.NullString{String: attemptID, Valid: true},
			Kind:        globalDBOutcomeKey,
			At:          store.FormatTimestamp(at),
			StatedBy:    "forge",
			OutcomeKind: caseKindPullRequest,
			Label:       facts.Title,
			Url:         facts.PRURL,
			Strength:    strength,
			Detail:      string(detail),
		},
	); err != nil {
		return err
	}
	return q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: caseID, UpdatedAt: store.FormatTimestamp(at)})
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
