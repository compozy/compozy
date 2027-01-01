package globaldb

import (
	"cmp"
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

func storedOriginEntry(row sqlcgen.ForgePullRequest) (worktree.PullRequestEntry, error) {
	key := worktree.PullRequestKey{
		WorkspaceID: row.WorkspaceID,
		RepoKey:     row.RepoKey,
		Branch:      row.Branch,
		OriginOnly:  true,
	}
	var o originObservation
	if err := json.Unmarshal([]byte(row.OriginObservation.String), &o); err != nil {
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
	err := store.ExecuteWriteOperation(
		ctx, g.db, "globaldb.UpsertForgeOriginObservation",
		func(ctx context.Context, tx *store.WriteTx) error {
			if entry.LookupState == "error" {
				// A parent refresh can preserve the old origin after this attempt began.
				// Reuse its facts under the write lock instead of clearing them.
				prior, err := linkedOriginCandidates(
					ctx,
					sqlcgen.New(tx),
					[]map[string]string{pullRequestKeyInput(entry.Key)},
					true,
				)
				if err != nil {
					return err
				}
				if len(prior) > 0 {
					entry.Facts = prior[0].Facts
				}
			}
			return writeOriginObservation(ctx, tx, entry, g.now())
		},
	)
	if err == nil {
		g.projectDeliveryLinks(ctx, entry.Key)
		g.recordCasePullRequest(ctx, entry.Key)
	}
	return err
}

func writeOriginObservation(
	ctx context.Context,
	tx *store.WriteTx,
	entry worktree.PullRequestEntry,
	now time.Time,
) error {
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
	if err := sqlcgen.New(tx).UpsertForgeOriginObservation(ctx, sqlcgen.UpsertForgeOriginObservationParams{
		WorkspaceID: entry.Key.WorkspaceID, RepoKey: entry.Key.RepoKey,
		Branch: entry.Key.Branch, OriginObservation: nullableString(new(string(data))),
	}); err != nil {
		return fmt.Errorf("store: upsert origin observation: %w", err)
	}
	return queueCasePullRequest(ctx, sqlcgen.New(tx), entry, now)
}

func pullRequestKeyInput(key worktree.PullRequestKey) map[string]string {
	return map[string]string{"workspace_id": key.WorkspaceID, "repo_key": key.RepoKey, "branch": key.Branch}
}

// A branch observation has no rename proof. Only a successful origin-only
// observation can supply a canonical repository that differs from the link.
func matchesLinkedOrigin(entry worktree.PullRequestEntry, number int64) bool {
	facts := entry.Facts
	if facts == nil || facts.PRNumber == nil || number <= 0 || int64(*facts.PRNumber) != number {
		return false
	}
	repository := entry.Key.RepoKey
	if entry.Key.OriginOnly {
		repository = cmp.Or(facts.CanonicalOrigin, repository)
	}
	repo, observed, ok := worktree.PullRequestURLIdentity(facts.PRURL)
	return ok && repo == repository && int64(observed) == number
}

// Upgrades leave the origin slot empty. Require both an active link to the
// stored number and a URL that resolves to the exact project and number.
func linkedOriginCandidates(
	ctx context.Context, q *sqlcgen.Queries, keys []map[string]string, includeStored bool,
) ([]worktree.PullRequestEntry, error) {
	data, err := json.Marshal(keys)
	if err != nil {
		return nil, err
	}
	rows, err := q.ReadLinkedOriginCandidates(ctx, string(data))
	if err != nil {
		return nil, fmt.Errorf("store: read linked origin candidates: %w", err)
	}
	var entries []worktree.PullRequestEntry
	for _, row := range rows {
		// A concurrent refresh may have filled the slot since the batch read.
		if row.OriginObservation.Valid {
			if includeStored {
				entry, err := storedOriginEntry(row)
				if err != nil {
					return nil, err
				}
				entries = append(entries, entry)
			}
			continue
		}
		entry, err := pullRequestEntry(row)
		if err != nil {
			return nil, err
		}
		if matchesLinkedOrigin(entry, row.PrNumber.Int64) {
			entry.Key.OriginOnly = true
			entries = append(entries, entry)
		}
	}
	return entries, nil
}

// Preserve an exact link before the first parent-aware refresh can replace
// the old branch fields. This runs in the same transaction as the replacement.
func preserveLinkedOrigin(
	ctx context.Context,
	tx *store.WriteTx,
	key worktree.PullRequestKey,
	now time.Time,
) error {
	candidates, err := linkedOriginCandidates(
		ctx,
		sqlcgen.New(tx),
		[]map[string]string{pullRequestKeyInput(key)},
		false,
	)
	if err != nil || len(candidates) == 0 {
		return err
	}
	return writeOriginObservation(ctx, tx, candidates[0], now)
}
