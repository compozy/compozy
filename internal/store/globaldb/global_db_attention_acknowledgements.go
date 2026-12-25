package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/observe/attention"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var _ attention.Store = (*NotificationRepo)(nil)

const attentionSnapshotLifetime = 24 * time.Hour

// ListUnreadAutomationFailures uses the receipt index before building a bell snapshot.
func (r *NotificationRepo) ListUnreadAutomationFailures(
	ctx context.Context, scope attention.Scope, readScope store.ReadScope, workspaceIDs []string,
) ([]attention.AutomationFailure, error) {
	if err := r.checkReady(ctx, "list unread automation failures"); err != nil {
		return nil, err
	}
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	if err := readScope.Validate(); err != nil {
		return nil, err
	}
	workspaceJSON, err := json.Marshal(workspaceIDs)
	if err != nil {
		return nil, fmt.Errorf("store: encode automation failure workspaces: %w", err)
	}
	rows, err := r.readQueries.ListUnreadAutomationFailures(ctx, sqlcgen.ListUnreadAutomationFailuresParams{
		AllProfiles:      readScope.AllProfiles,
		SourceProfileID:  sql.NullString{String: readScope.ProfileID, Valid: !readScope.AllProfiles},
		WorkspaceIds:     string(workspaceJSON),
		ReceiptProfileID: scope.ProfileID,
		ActorKind:        scope.ActorKind,
		ActorID:          scope.ActorID,
	})
	if err != nil {
		return nil, fmt.Errorf("store: list unread automation failures: %w", err)
	}
	failures := make([]attention.AutomationFailure, 0, len(rows))
	for _, row := range rows {
		at, err := store.ParseTimestamp(row.OccurredAt)
		if err != nil {
			return nil, fmt.Errorf("store: decode automation failure timestamp: %w", err)
		}
		failures = append(failures, attention.AutomationFailure{
			OccurrenceID:  row.OccurrenceID,
			ProfileID:     row.ProfileID.String,
			RunID:         row.RunID,
			JobID:         row.JobID.String,
			TriggerID:     row.TriggerID.String,
			WorkspaceID:   row.WorkspaceID.String,
			OccurredAt:    at,
			FailureStreak: int(row.FailureStreak),
			PausedJob:     row.PausedJob != 0,
		})
	}
	return failures, nil
}

// CaptureAttentionSnapshot freezes the complete unread population before any display limit.
func (r *NotificationRepo) CaptureAttentionSnapshot(
	ctx context.Context, scope attention.Scope, occurrences []string,
) (snapshot string, unread []string, err error) {
	if err := r.checkReady(ctx, "capture attention snapshot"); err != nil {
		return "", nil, err
	}
	if err := scope.Validate(); err != nil {
		return "", nil, err
	}
	_, ids := attention.SnapshotIdentity(scope, occurrences)
	if len(ids) > 0 {
		raw, err := json.Marshal(ids)
		if err != nil {
			return "", nil, fmt.Errorf("store: encode attention occurrences: %w", err)
		}
		acknowledged, err := r.readQueries.ListAcknowledgedAttention(ctx, sqlcgen.ListAcknowledgedAttentionParams{
			ProfileID: scope.ProfileID, ActorKind: scope.ActorKind, ActorID: scope.ActorID, OccurrenceIds: string(raw),
		})
		if err != nil {
			return "", nil, fmt.Errorf("store: read attention receipts: %w", err)
		}
		if len(acknowledged) > 0 {
			seen := make(map[string]struct{}, len(acknowledged))
			for _, id := range acknowledged {
				seen[id] = struct{}{}
			}
			unread = slices.DeleteFunc(ids, func(id string) bool { _, ok := seen[id]; return ok })
		} else {
			unread = ids
		}
	}
	snapshot, unread = attention.SnapshotIdentity(scope, unread)
	if unread == nil {
		unread = []string{}
	}
	now := r.now().UTC()
	// Skip acquiring the single SQLite writer when this deterministic snapshot is
	// already stored with at least half of its lifetime remaining.
	if _, getErr := r.readQueries.GetAttentionSnapshot(ctx, sqlcgen.GetAttentionSnapshotParams{
		ID: snapshot, ProfileID: scope.ProfileID, ActorKind: scope.ActorKind, ActorID: scope.ActorID,
		Population: scope.Population, Now: store.FormatTimestamp(now.Add(attentionSnapshotLifetime / 2)),
	}); getErr == nil {
		return snapshot, unread, nil
	}
	raw, err := json.Marshal(unread)
	if err != nil {
		return "", nil, fmt.Errorf("store: encode attention snapshot: %w", err)
	}
	// The receipt read is the snapshot's observation point. A receipt committed
	// afterwards may also acknowledge this population, just as it can after save.
	// Hashing and JSON encoding never reserve the writer.
	err = r.executeWriteQuery(
		ctx,
		"capture attention snapshot",
		func(ctx context.Context, queries *sqlcgen.Queries) error {
			if err := queries.DeleteExpiredAttentionSnapshots(ctx, store.FormatTimestamp(now)); err != nil {
				return fmt.Errorf("store: expire attention snapshots: %w", err)
			}
			return queries.SaveAttentionSnapshot(ctx, sqlcgen.SaveAttentionSnapshotParams{
				ID: snapshot, ProfileID: scope.ProfileID, ActorKind: scope.ActorKind,
				ActorID: scope.ActorID, Population: scope.Population, OccurrenceIds: string(raw),
				ExpiresAt: store.FormatTimestamp(now.Add(attentionSnapshotLifetime)),
			})
		},
	)
	if err != nil {
		return "", nil, fmt.Errorf("store: save attention snapshot: %w", err)
	}
	return snapshot, unread, nil
}

// AttentionSnapshotOccurrences resolves only members of a valid frozen population.
func (r *NotificationRepo) AttentionSnapshotOccurrences(
	ctx context.Context, scope attention.Scope, snapshot, occurrence string,
) ([]string, error) {
	if err := r.checkReady(ctx, "read attention snapshot"); err != nil {
		return nil, err
	}
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	raw, err := r.readQueries.GetAttentionSnapshot(ctx, sqlcgen.GetAttentionSnapshotParams{
		ID: snapshot, ProfileID: scope.ProfileID, ActorKind: scope.ActorKind, ActorID: scope.ActorID,
		Population: scope.Population, Now: store.FormatTimestamp(r.now()),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, attention.ErrSnapshotUnavailable
	}
	if err != nil {
		return nil, fmt.Errorf("store: read attention snapshot: %w", err)
	}
	var ids []string
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil, fmt.Errorf("store: decode attention snapshot: %w", err)
	}
	if runID, grouped := strings.CutPrefix(occurrence, attention.AutomationFailureGroupPrefix); grouped {
		if scope.Population != "bell" || !slices.Contains(ids, "automation-failure:"+runID) {
			return nil, attention.ErrSnapshotUnavailable
		}
		members, err := r.readQueries.ListSnapshotAutomationFailureGroup(
			ctx,
			sqlcgen.ListSnapshotAutomationFailureGroupParams{
				OccurrenceIds: raw, RunID: runID,
			},
		)
		if err != nil {
			return nil, fmt.Errorf("store: read automation failure group: %w", err)
		}
		if len(members) == 0 {
			return nil, attention.ErrSnapshotUnavailable
		}
		return members, nil
	}
	if occurrence != "" {
		if !slices.Contains(ids, occurrence) {
			return nil, attention.ErrSnapshotUnavailable
		}
		return []string{occurrence}, nil
	}
	return ids, nil
}

// AcknowledgeAttentionSnapshot commits all requested receipts in one statement or none.
func (r *NotificationRepo) AcknowledgeAttentionSnapshot(
	ctx context.Context, scope attention.Scope, snapshot, occurrence string,
) error {
	ids, err := r.AttentionSnapshotOccurrences(ctx, scope, snapshot, occurrence)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return fmt.Errorf("store: encode attention receipts: %w", err)
	}
	if err := r.executeWriteQuery(
		ctx,
		"globaldb.AcknowledgeAttentionOccurrences",
		func(ctx context.Context, queries *sqlcgen.Queries) error {
			return queries.AcknowledgeAttentionOccurrences(ctx, sqlcgen.AcknowledgeAttentionOccurrencesParams{
				ProfileID: scope.ProfileID, ActorKind: scope.ActorKind, ActorID: scope.ActorID,
				OccurrenceIds: string(raw), Now: store.FormatTimestamp(r.now()),
			})
		},
	); err != nil {
		return fmt.Errorf("store: acknowledge attention occurrences: %w", err)
	}
	return nil
}
