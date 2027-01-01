package globaldb

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/worktree"
)

const forgeFactUnknown = "unknown"

func (g *WorktreeRepo) ReadPullRequests(
	ctx context.Context,
	keys []worktree.PullRequestKey,
) (map[worktree.PullRequestKey]worktree.PullRequestEntry, error) {
	if err := g.checkReady(ctx, "read pull requests"); err != nil {
		return nil, err
	}
	input, requested := pullRequestInputs(keys)
	data, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ReadForgePullRequests(ctx, string(data))
	if err != nil {
		return nil, fmt.Errorf("store: read pull requests: %w", err)
	}
	entries := make(map[worktree.PullRequestKey]worktree.PullRequestEntry, len(rows))
	var candidates []map[string]string
	for _, row := range rows {
		key := worktree.PullRequestKey{WorkspaceID: row.WorkspaceID, RepoKey: row.RepoKey, Branch: row.Branch}
		if requested[key] && !originOnlyRow(row) {
			entry, err := pullRequestEntry(row)
			if err != nil {
				return nil, err
			}
			entries[key] = entry
		}
		key.OriginOnly = true
		if requested[key] && !row.OriginObservation.Valid && row.PrNumber.Valid {
			candidates = append(candidates, pullRequestKeyInput(key))
		}
		if requested[key] && row.OriginObservation.Valid {
			entry, err := storedOriginEntry(row)
			if err != nil {
				return nil, err
			}
			entries[key] = entry
		}
	}
	if len(candidates) > 0 {
		legacy, err := linkedOriginCandidates(ctx, g.readQueries, candidates, true)
		if err != nil {
			return nil, err
		}
		for _, entry := range legacy {
			entries[entry.Key] = entry
		}
	}
	return entries, nil
}

func pullRequestInputs(keys []worktree.PullRequestKey) ([]map[string]string, map[worktree.PullRequestKey]bool) {
	input := make([]map[string]string, 0, len(keys))
	requested := make(map[worktree.PullRequestKey]bool, len(keys))
	for _, key := range keys {
		other := key
		other.OriginOnly = !key.OriginOnly
		seen := requested[key] || requested[other]
		requested[key] = true
		if seen {
			continue
		}
		input = append(input, pullRequestKeyInput(key))
	}
	return input, requested
}

func pullRequestEntry(row sqlcgen.ForgePullRequest) (worktree.PullRequestEntry, error) {
	entry := worktree.PullRequestEntry{
		Key:          worktree.PullRequestKey{WorkspaceID: row.WorkspaceID, RepoKey: row.RepoKey, Branch: row.Branch},
		LookupState:  row.LookupState,
		LookupCause:  row.LookupCause,
		FailureCount: int(row.FailureCount),
	}
	var err error
	if entry.AttemptAt, err = pointerTime(row.AttemptAt); err != nil {
		return entry, err
	}
	if entry.RetryAfter, err = pointerTime(row.RetryAfter); err != nil {
		return entry, err
	}
	if row.ObservedAt.Valid {
		facts := &worktree.ForgeStatus{
			Provider:       row.Provider,
			Title:          row.Title,
			PRNumber:       pointerInt(row.PrNumber),
			PRState:        pointerString(row.PrState),
			PRURL:          row.PrUrl,
			Merged:         pointerBool(row.Merged),
			Draft:          pointerBool(row.Draft),
			HeadSHA:        row.HeadSha,
			Base:           row.BaseRef,
			ReviewDecision: row.ReviewDecision,
			Mergeable:      row.Mergeable,
			Checks: &worktree.ForgeChecks{
				State:   row.ChecksState,
				Passed:  int(row.ChecksPassed),
				Failed:  int(row.ChecksFailed),
				Pending: int(row.ChecksPending),
			},
		}
		if facts.FetchedAt, err = pointerTime(row.ObservedAt); err != nil {
			return entry, err
		}
		if facts.UpdatedAt, err = pointerTime(row.PrUpdatedAt); err != nil {
			return entry, err
		}
		if err = json.Unmarshal([]byte(row.ChecksFailedNames), &facts.Checks.FailedNames); err != nil {
			return entry, fmt.Errorf("store: decode failed check names: %w", err)
		}
		entry.Facts = facts
	}
	return entry, nil
}

func (g *WorktreeRepo) SavePullRequest(ctx context.Context, entry worktree.PullRequestEntry) error {
	if err := g.checkReady(ctx, "save pull request"); err != nil {
		return err
	}
	if entry.Key.OriginOnly {
		return g.saveOriginObservation(ctx, entry)
	}
	facts := entry.Facts
	if facts == nil {
		facts = &worktree.ForgeStatus{}
	}
	checks := facts.Checks
	if checks == nil {
		checks = &worktree.ForgeChecks{State: forgeFactUnknown, FailedNames: []string{}}
	}
	names := checks.FailedNames
	if names == nil {
		names = []string{}
	}
	data, err := json.Marshal(names[:min(len(names), 5)])
	if err != nil {
		return err
	}
	review, mergeable := facts.ReviewDecision, facts.Mergeable
	if review == "" {
		review = forgeFactUnknown
	}
	if mergeable == "" {
		mergeable = forgeFactUnknown
	}
	err = store.ExecuteWriteOperation(
		ctx,
		g.db,
		"globaldb.UpsertForgePullRequest",
		func(ctx context.Context, tx *store.WriteTx) error {
			queries := sqlcgen.New(tx)
			if err := preserveLinkedOrigin(ctx, tx, entry.Key, g.now()); err != nil {
				return err
			}
			if err := queries.UpsertForgePullRequest(ctx, sqlcgen.UpsertForgePullRequestParams{
				WorkspaceID:       entry.Key.WorkspaceID,
				RepoKey:           entry.Key.RepoKey,
				Branch:            entry.Key.Branch,
				Provider:          facts.Provider,
				PrNumber:          nullableInt(facts.PRNumber),
				PrUrl:             facts.PRURL,
				Title:             facts.Title,
				PrState:           nullableString(facts.PRState),
				Merged:            nullableBool(facts.Merged),
				Draft:             nullableBool(facts.Draft),
				HeadSha:           facts.HeadSHA,
				BaseRef:           facts.Base,
				ChecksState:       checks.State,
				ChecksPassed:      int64(checks.Passed),
				ChecksFailed:      int64(checks.Failed),
				ChecksPending:     int64(checks.Pending),
				ChecksFailedNames: string(data),
				ReviewDecision:    review,
				Mergeable:         mergeable,
				PrUpdatedAt:       nullableTime(facts.UpdatedAt),
				ObservedAt:        nullableTime(facts.FetchedAt),
				LookupState:       entry.LookupState,
				LookupCause:       entry.LookupCause,
				AttemptAt:         nullableTime(entry.AttemptAt),
				FailureCount:      int64(entry.FailureCount),
				RetryAfter:        nullableTime(entry.RetryAfter),
			}); err != nil {
				return err
			}
			return queueCasePullRequest(ctx, queries, entry, g.now())
		},
	)
	if err != nil {
		return fmt.Errorf("store: save pull request: %w", err)
	}
	g.projectDeliveryLinks(ctx, entry.Key)
	g.recordCasePullRequest(ctx, entry.Key)
	return nil
}
