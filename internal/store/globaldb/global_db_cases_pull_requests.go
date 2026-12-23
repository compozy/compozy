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
		slog.WarnContext(ctx, "case ledger write failed", "transition", "pull_request", "error", err)
		return
	}
	for _, row := range rows {
		caseID := row.CaseID
		caseSavepoint(
			ctx,
			exec,
			"pull_request",
			&caseID,
			entry.Key.WorkspaceID+"\n"+entry.Key.RepoKey+"\n"+entry.Key.Branch,
			now,
			func() error {
				facts := entry.Facts
				state, strength := "unknown", int64(0)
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
				previous, err := q.GetLatestCasePullRequestFact(ctx, sqlcgen.GetLatestCasePullRequestFactParams{
					AttemptID: sql.NullString{String: row.ID, Valid: true}, Url: facts.PRURL,
				})
				if err != nil && !errors.Is(err, sql.ErrNoRows) {
					return err
				}
				if err == nil {
					var prior struct {
						Artifact cases.Artifact `json:"artifact"`
					}
					if err := json.Unmarshal([]byte(previous.Detail), &prior); err != nil {
						return err
					}
					if previous.Label == facts.Title && prior.Artifact.State == state {
						return nil
					}
				}
				at := now
				if facts.FetchedAt != nil {
					at = *facts.FetchedAt
				}
				detail, err := json.Marshal(struct {
					Artifact cases.Artifact `json:"artifact"`
					Evidence string         `json:"evidence"`
					Rule     string         `json:"rule,omitempty"`
				}{cases.Artifact{Ref: casePullRequestRef(facts), State: state}, row.Evidence, "session_branch"})
				if err != nil {
					return err
				}
				id, err := store.NewID("fact")
				if err != nil {
					return err
				}
				if err := q.InsertCaseFact(
					ctx,
					sqlcgen.InsertCaseFactParams{
						ID:          id,
						CaseID:      caseID,
						AttemptID:   sql.NullString{String: row.ID, Valid: true},
						Kind:        "outcome",
						At:          store.FormatTimestamp(at),
						StatedBy:    "forge",
						OutcomeKind: "pull_request",
						Label:       facts.Title,
						Url:         facts.PRURL,
						Strength:    strength,
						Detail:      string(detail),
					},
				); err != nil {
					return err
				}
				return q.MarkCaseDirty(
					ctx,
					sqlcgen.MarkCaseDirtyParams{ID: caseID, UpdatedAt: store.FormatTimestamp(at)},
				)
			},
		)
	}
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
