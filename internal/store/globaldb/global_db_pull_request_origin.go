package globaldb

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/worktree"
)

// An origin lookup can finish before the first branch lookup for this row.
func originOnlyRow(row sqlcgen.ForgePullRequest) bool {
	return row.OriginObservation.Valid && row.LookupState == "pending" && !row.AttemptAt.Valid && !row.ObservedAt.Valid
}

// originObservation stores only display fields. The branch observation can name
// a fork parent. Each writer updates its own fields without replacing the other.
type originObservation struct {
	LookupState     string                `json:"lookup_state"`
	LookupCause     string                `json:"lookup_cause,omitempty"`
	AttemptAt       *time.Time            `json:"attempt_at,omitempty"`
	RetryAfter      *time.Time            `json:"retry_after,omitempty"`
	FailureCount    int                   `json:"failure_count,omitempty"`
	CanonicalOrigin string                `json:"canonical_origin,omitempty"`
	Provider        string                `json:"provider,omitempty"`
	Number          *int                  `json:"number,omitempty"`
	URL             string                `json:"url,omitempty"`
	State           *string               `json:"state,omitempty"`
	Title           string                `json:"title,omitempty"`
	Draft           *bool                 `json:"draft,omitempty"`
	Merged          *bool                 `json:"merged,omitempty"`
	HeadSHA         string                `json:"head_sha,omitempty"`
	Base            string                `json:"base,omitempty"`
	ReviewDecision  string                `json:"review_decision,omitempty"`
	Mergeable       string                `json:"mergeable,omitempty"`
	UpdatedAt       *time.Time            `json:"updated_at,omitempty"`
	FetchedAt       *time.Time            `json:"fetched_at,omitempty"`
	Checks          *worktree.ForgeChecks `json:"checks,omitempty"`
}

func decodeOriginObservation(key worktree.PullRequestKey, data string) (worktree.PullRequestEntry, error) {
	var o originObservation
	if err := json.Unmarshal([]byte(data), &o); err != nil {
		return worktree.PullRequestEntry{}, fmt.Errorf("store: decode origin pull request: %w", err)
	}
	entry := worktree.PullRequestEntry{
		Key: key, LookupState: o.LookupState, LookupCause: o.LookupCause,
		AttemptAt: o.AttemptAt, RetryAfter: o.RetryAfter, FailureCount: o.FailureCount,
	}
	if o.FetchedAt != nil {
		entry.Facts = &worktree.ForgeStatus{
			CanonicalOrigin: o.CanonicalOrigin, Provider: o.Provider, PRNumber: o.Number, PRURL: o.URL,
			Title: o.Title, PRState: o.State, Draft: o.Draft, Merged: o.Merged, HeadSHA: o.HeadSHA,
			Base: o.Base, ReviewDecision: o.ReviewDecision, Mergeable: o.Mergeable,
			UpdatedAt: o.UpdatedAt, FetchedAt: o.FetchedAt, Checks: o.Checks,
		}
	}
	return entry, nil
}

func (g *WorktreeRepo) saveOriginObservation(ctx context.Context, entry worktree.PullRequestEntry) error {
	o := originObservation{
		LookupState: entry.LookupState, LookupCause: entry.LookupCause, AttemptAt: entry.AttemptAt,
		RetryAfter: entry.RetryAfter, FailureCount: entry.FailureCount,
	}
	if facts := entry.Facts; facts != nil {
		o.CanonicalOrigin, o.Provider = facts.CanonicalOrigin, facts.Provider
		o.Number, o.URL, o.State, o.Title = facts.PRNumber, facts.PRURL, facts.PRState, facts.Title
		o.Draft, o.Merged, o.HeadSHA, o.Base = facts.Draft, facts.Merged, facts.HeadSHA, facts.Base
		o.ReviewDecision, o.Mergeable = facts.ReviewDecision, facts.Mergeable
		o.UpdatedAt, o.FetchedAt = facts.UpdatedAt, facts.FetchedAt
		if facts.Checks != nil {
			checks := *facts.Checks
			checks.FailedNames = checks.FailedNames[:min(len(checks.FailedNames), 5)]
			o.Checks = &checks
		}
	}
	data, err := json.Marshal(o)
	if err != nil {
		return fmt.Errorf("store: encode origin pull request: %w", err)
	}
	return store.ExecuteWriteOperation(
		ctx, g.db, "globaldb.UpsertForgeOriginObservation",
		func(ctx context.Context, tx *store.WriteTx) error {
			return sqlcgen.New(tx).UpsertForgeOriginObservation(ctx, sqlcgen.UpsertForgeOriginObservationParams{
				WorkspaceID: entry.Key.WorkspaceID, RepoKey: entry.Key.RepoKey,
				Branch: entry.Key.Branch, OriginObservation: nullableString(new(string(data))),
			})
		},
	)
}
