package globaldb

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	looppkg "github.com/compozy/compozy/internal/loop"
	watchpkg "github.com/compozy/compozy/internal/loop/watch"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const watchEventsPendingOutputKind = "watch_events_pending"

var _ looppkg.ParkedWatchRetirementStore = (*GlobalDB)(nil)

// ListParkedWatchEventSubscriptions returns one bounded page of parked watch-events
// and node-deduped event-backed wait subscriptions strictly after cursor.
func (g *WatchEventsRepo) ListParkedWatchEventSubscriptions(
	ctx context.Context,
	after looppkg.ParkedWatchEventScanCursor,
	limit int,
) ([]looppkg.ParkedWatchEventSubscription, error) {
	if err := g.checkReady(ctx, "list parked watch-events subscriptions"); err != nil {
		return nil, err
	}
	if limit <= 0 {
		return nil, fmt.Errorf("%w: parked watch-events page limit must be positive", looppkg.ErrValidation)
	}
	watchSubs, err := g.ListParkedWatchEventSubscriptionsPage(ctx, after, limit)
	if err != nil {
		return nil, err
	}
	waitSubs, err := g.listParkedLoopWaitEventSubscriptionsPage(ctx, after, limit)
	if err != nil {
		return nil, err
	}
	return mergeParkedWatchSubscriptions(watchSubs, waitSubs, limit), nil
}

// ListParkedWatchEventSubscriptionsForLoopRun returns the current parked
// subscriptions for one loop run without rebuilding the global index.
func (g *WatchEventsRepo) ListParkedWatchEventSubscriptionsForLoopRun(
	ctx context.Context,
	loopRunID string,
) ([]looppkg.ParkedWatchEventSubscription, error) {
	if err := g.checkReady(ctx, "list parked watch-events subscriptions for loop run"); err != nil {
		return nil, err
	}
	loopRunID = strings.TrimSpace(loopRunID)
	if loopRunID == "" {
		return []looppkg.ParkedWatchEventSubscription{}, nil
	}
	rows, err := g.readQueries.ListParkedWatchEventSubscriptionsForLoopRun(
		ctx,
		sqlcgen.ListParkedWatchEventSubscriptionsForLoopRunParams{
			Status:     string(looppkg.StatusWatching),
			OutputKind: nullableWatchEventsString(watchEventsPendingOutputKind),
			LoopRunID:  loopRunID,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("store: list parked watch-events subscriptions for loop run %q: %w", loopRunID, err)
	}
	return parkedWatchEventSubscriptionsForLoopRunFromGenerated(rows), nil
}

// ListParkedWatchEventSubscriptionsPage returns one bounded recovery page
// strictly after cursor in the same order as the full parked index.
func (g *WatchEventsRepo) ListParkedWatchEventSubscriptionsPage(
	ctx context.Context,
	cursor looppkg.ParkedWatchEventScanCursor,
	limit int,
) ([]looppkg.ParkedWatchEventSubscription, error) {
	if err := g.checkReady(ctx, "list parked watch-events subscriptions page"); err != nil {
		return nil, err
	}
	if limit <= 0 {
		return nil, fmt.Errorf("%w: parked watch-events page limit must be positive", looppkg.ErrValidation)
	}
	rows, err := g.readQueries.ListParkedWatchEventSubscriptionsPage(
		ctx,
		sqlcgen.ListParkedWatchEventSubscriptionsPageParams{
			Status:            string(looppkg.StatusWatching),
			OutputKind:        nullableWatchEventsString(watchEventsPendingOutputKind),
			CursorWorkspaceID: strings.TrimSpace(cursor.WorkspaceID),
			CursorLoopRunID:   strings.TrimSpace(cursor.LoopRunID),
			CursorNodeID:      strings.TrimSpace(cursor.NodeID),
			RowLimit:          int64(limit),
		},
	)
	if err != nil {
		return nil, fmt.Errorf("store: list parked watch-events subscriptions page: %w", err)
	}
	return parkedWatchEventSubscriptionsPageFromGenerated(rows), nil
}

func (g *WatchEventsRepo) listParkedLoopWaitEventSubscriptionsPage(
	ctx context.Context,
	after looppkg.ParkedWatchEventScanCursor,
	limit int,
) (returnSubscriptions []looppkg.ParkedWatchEventSubscription, returnErr error) {
	ws := strings.TrimSpace(after.WorkspaceID)
	runID := strings.TrimSpace(after.LoopRunID)
	nodeID := strings.TrimSpace(after.NodeID)
	rows, err := g.readDB.QueryContext(ctx, `WITH ranked AS (
		SELECT run.workspace_id, run.profile_id, run.id, run.loop_name, run.inputs_json,
			run.definition_digest, snapshot.definition_json, wait.generation, wait.node_id,
			wait.item_index, wait.issued_epoch, wait.ahead_payload_json,
			ROW_NUMBER() OVER (
				PARTITION BY run.workspace_id, run.id, wait.node_id
				ORDER BY wait.generation ASC, wait.item_index ASC
			) AS rn
		FROM loop_node_waits AS wait
		JOIN loop_runs AS run ON run.id = wait.loop_run_id
		JOIN loop_definition_snapshots AS snapshot ON snapshot.workspace_id = run.workspace_id
		 AND snapshot.profile_id = CASE WHEN run.workspace_id = '' THEN run.profile_id ELSE '' END
		 AND snapshot.definition_digest = run.definition_digest
		JOIN loop_generation_outputs AS output ON output.loop_run_id = wait.loop_run_id
		 AND output.generation = wait.generation AND output.node_id = wait.node_id
		 AND output.item_index = wait.item_index
		LEFT JOIN loop_node_controls AS control ON control.loop_run_id = wait.loop_run_id
		 AND control.node_id = wait.node_id
		WHERE wait.kind = 'event' AND wait.claim_state = 'waiting' AND output.status = 'waiting'
		 AND output.epoch = wait.issued_epoch
		 AND run.status NOT IN ('paused','done','no-op','blocked','failed','exhausted','stalled','canceled')
		 AND COALESCE(control.paused, 0) = 0 AND COALESCE(control.quarantined, 0) = 0
		 AND COALESCE(control.cancel_state, '') = ''
		 AND (
			run.workspace_id > ?
			OR (run.workspace_id = ? AND run.id > ?)
			OR (run.workspace_id = ? AND run.id = ? AND wait.node_id > ?)
		 )
	)
	SELECT workspace_id, profile_id, id, loop_name, inputs_json,
		definition_digest, definition_json, generation, node_id,
		item_index, issued_epoch, ahead_payload_json
	FROM ranked
	WHERE rn = 1
	ORDER BY workspace_id ASC, id ASC, node_id ASC
	LIMIT ?`, ws, ws, runID, ws, runID, nodeID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: query parked Loop event waits page: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("store: close parked Loop event waits page: %w", closeErr))
		}
	}()
	subscriptions := make([]looppkg.ParkedWatchEventSubscription, 0, limit)
	for rows.Next() {
		subscription, scanErr := scanParkedLoopWaitEventSubscription(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		subscriptions = append(subscriptions, subscription)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate parked Loop event waits page: %w", err)
	}
	return subscriptions, nil
}

func mergeParkedWatchSubscriptions(
	watchSubs []looppkg.ParkedWatchEventSubscription,
	waitSubs []looppkg.ParkedWatchEventSubscription,
	limit int,
) []looppkg.ParkedWatchEventSubscription {
	merged := make([]looppkg.ParkedWatchEventSubscription, 0, min(limit, len(watchSubs)+len(waitSubs)))
	i, j := 0, 0
	for len(merged) < limit && (i < len(watchSubs) || j < len(waitSubs)) {
		if j >= len(waitSubs) {
			merged = append(merged, watchSubs[i])
			i++
			continue
		}
		if i >= len(watchSubs) {
			merged = append(merged, waitSubs[j])
			j++
			continue
		}
		order := compareParkedWatchSubscription(&watchSubs[i], &waitSubs[j])
		switch {
		case order < 0:
			merged = append(merged, watchSubs[i])
			i++
		case order > 0:
			merged = append(merged, waitSubs[j])
			j++
		default:
			merged = append(merged, watchSubs[i])
			i++
			j++
		}
	}
	return merged
}

func compareParkedWatchSubscription(
	left *looppkg.ParkedWatchEventSubscription,
	right *looppkg.ParkedWatchEventSubscription,
) int {
	if c := cmp.Compare(left.WorkspaceID, right.WorkspaceID); c != 0 {
		return c
	}
	if c := cmp.Compare(left.LoopRunID, right.LoopRunID); c != 0 {
		return c
	}
	return cmp.Compare(left.NodeID, right.NodeID)
}

func parkedWatchEventSubscriptionsForLoopRunFromGenerated(
	rows []sqlcgen.ListParkedWatchEventSubscriptionsForLoopRunRow,
) []looppkg.ParkedWatchEventSubscription {
	parked := make([]looppkg.ParkedWatchEventSubscription, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		subscription, err := parkedWatchEventSubscriptionFromFields(
			row.WorkspaceID, row.ProfileID, row.ID, row.LoopName, row.Generation, row.InputsJson,
			row.DefinitionDigest, row.DefinitionJson, row.NodeID, row.OutputRef,
		)
		if err != nil {
			subscription = brokenParkedWatchEventSubscription(row.WorkspaceID, row.ProfileID, row.ID, row.NodeID, err)
		}
		if subscription.Broken != nil || len(subscription.Subscriptions) > 0 {
			parked = append(parked, subscription)
		}
	}
	return parked
}

func parkedWatchEventSubscriptionsPageFromGenerated(
	rows []sqlcgen.ListParkedWatchEventSubscriptionsPageRow,
) []looppkg.ParkedWatchEventSubscription {
	parked := make([]looppkg.ParkedWatchEventSubscription, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		subscription, err := parkedWatchEventSubscriptionFromFields(
			row.WorkspaceID, row.ProfileID, row.ID, row.LoopName, row.Generation, row.InputsJson,
			row.DefinitionDigest, row.DefinitionJson, row.NodeID, row.OutputRef,
		)
		if err != nil {
			subscription = brokenParkedWatchEventSubscription(row.WorkspaceID, row.ProfileID, row.ID, row.NodeID, err)
		}
		if subscription.Broken != nil || len(subscription.Subscriptions) > 0 {
			parked = append(parked, subscription)
		}
	}
	return parked
}

// brokenParkedWatchEventSubscription keeps the identity of a row that cannot be read. The caller can
// report the row and continue with the rows after it.
func brokenParkedWatchEventSubscription(
	workspaceID string,
	profileID string,
	loopRunID string,
	nodeID string,
	cause error,
) looppkg.ParkedWatchEventSubscription {
	return looppkg.ParkedWatchEventSubscription{
		WorkspaceID: strings.TrimSpace(workspaceID), ProfileID: strings.TrimSpace(profileID),
		LoopRunID: strings.TrimSpace(loopRunID), NodeID: strings.TrimSpace(nodeID), Broken: cause,
	}
}

func parkedWatchEventSubscriptionFromFields(
	workspaceID string,
	profileID string,
	loopRunID string,
	loopName string,
	generation int64,
	inputsRaw string,
	digest string,
	snapshotRaw string,
	nodeID string,
	outputRef string,
) (looppkg.ParkedWatchEventSubscription, error) {
	inputs, err := decodeParkedWatchEventsInputs(inputsRaw)
	if err != nil {
		return looppkg.ParkedWatchEventSubscription{}, err
	}
	state, ok, err := watchpkg.EventsPendingFromOutputRef(outputRef)
	if err != nil {
		return looppkg.ParkedWatchEventSubscription{}, err
	}
	if !ok {
		return looppkg.ParkedWatchEventSubscription{}, nil
	}
	resolved, err := looppkg.LoadExecutedDefinitionSnapshot(json.RawMessage(snapshotRaw), digest)
	if err != nil {
		return looppkg.ParkedWatchEventSubscription{}, fmt.Errorf(
			"store: load parked watch-events definition: %w",
			err,
		)
	}
	return looppkg.ParkedWatchEventSubscription{
		WorkspaceID: strings.TrimSpace(workspaceID), ProfileID: strings.TrimSpace(profileID),
		LoopRunID: strings.TrimSpace(loopRunID),
		LoopName:  strings.TrimSpace(loopName), Generation: int(generation), NodeID: strings.TrimSpace(nodeID),
		Inputs: inputs, Subscriptions: state.Subscriptions, Cursors: state.Cursors,
		Contracts: resolved.WatchEventsContracts,
	}, nil
}

func nullableWatchEventsString(value string) sql.NullString {
	return store.SQLNullString(value)
}

func decodeParkedWatchEventsInputs(raw string) (map[string]any, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return map[string]any{}, nil
	}
	decoder := json.NewDecoder(bytes.NewBufferString(trimmed))
	decoder.UseNumber()
	var inputs map[string]any
	if err := decoder.Decode(&inputs); err != nil {
		return nil, fmt.Errorf("store: decode parked watch-events inputs: %w", err)
	}
	if inputs == nil {
		return map[string]any{}, nil
	}
	return inputs, nil
}
