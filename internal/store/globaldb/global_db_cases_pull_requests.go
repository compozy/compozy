package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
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
) {
	if entry.Facts == nil || entry.Facts.PRURL == "" {
		return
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
		slog.WarnContext(ctx, "case ledger write failed", "transition", caseKindPullRequest, "error", err)
		return
	}
	source := entry.Key.WorkspaceID + "\n" + entry.Key.RepoKey + "\n" + entry.Key.Branch
	for index := range rows {
		row := &rows[index]
		caseID := row.CaseID
		caseSavepoint(ctx, exec, caseKindPullRequest, &caseID, source, now, func() error {
			return writeCasePullRequest(ctx, q, row.ID, row.Evidence, caseID, entry.Facts, now)
		})
	}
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

// casePullRequestSeen reports whether the last fact already holds this title and state.
func casePullRequestSeen(
	ctx context.Context,
	q *sqlcgen.Queries,
	attemptID, title, state string,
	prURL string,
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
	now time.Time,
) error {
	state, strength := casePullRequestState(facts)
	seen, err := casePullRequestSeen(ctx, q, attemptID, facts.Title, state, facts.PRURL)
	if err != nil || seen {
		return err
	}
	at := now
	if facts.FetchedAt != nil {
		at = *facts.FetchedAt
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
