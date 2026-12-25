package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	watchpkg "github.com/compozy/compozy/internal/loop/watch"
)

const (
	parkedLoopEventWaitColumns = `run.workspace_id, run.profile_id, run.id, run.loop_name, run.inputs_json,
		run.definition_digest, snapshot.definition_json, wait.generation, wait.node_id,
		wait.item_index, wait.issued_epoch, wait.ahead_payload_json`
	parkedLoopEventWaitSource = `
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
		 AND COALESCE(control.cancel_state, '') = ''`
)

// ListParkedLoopWaitEventSubscriptions rebuilds durable event-wait subscriptions after boot.
func (g *LoopRepo) ListParkedLoopWaitEventSubscriptions(
	ctx context.Context,
) ([]looppkg.ParkedWatchEventSubscription, error) {
	return g.listParkedLoopWaitEventSubscriptions(ctx, "")
}

// ListParkedLoopWaitEventSubscriptionsForLoopRun refreshes one run in the observer index.
func (g *LoopRepo) ListParkedLoopWaitEventSubscriptionsForLoopRun(
	ctx context.Context,
	runID string,
) ([]looppkg.ParkedWatchEventSubscription, error) {
	return g.listParkedLoopWaitEventSubscriptions(ctx, strings.TrimSpace(runID))
}

func (g *LoopRepo) listParkedLoopWaitEventSubscriptions(
	ctx context.Context,
	runID string,
) (returnSubscriptions []looppkg.ParkedWatchEventSubscription, returnErr error) {
	if err := g.checkReady(ctx, "list parked Loop event waits"); err != nil {
		return nil, err
	}
	query := "SELECT " + parkedLoopEventWaitColumns + parkedLoopEventWaitSource
	args := []any{}
	if runID != "" {
		query += " AND run.id = ?"
		args = append(args, runID)
	}
	query += " ORDER BY run.workspace_id, run.id, wait.generation, wait.node_id, wait.item_index"
	rows, err := g.readDB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: query parked Loop event waits: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("store: close parked Loop event waits: %w", closeErr))
		}
	}()
	subscriptions := make([]looppkg.ParkedWatchEventSubscription, 0)
	for rows.Next() {
		subscription, scanErr := scanParkedLoopWaitEventSubscription(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		subscriptions = append(subscriptions, subscription)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate parked Loop event waits: %w", err)
	}
	return subscriptions, nil
}

// ListParkedLoopEventWaitsPage returns one bounded page of parked event waits after the cursor, and
// the cursor of the next page. A zero cursor starts at the first wait, and a returned zero cursor
// means that no wait follows.
func (g *LoopRepo) ListParkedLoopEventWaitsPage(
	ctx context.Context,
	after int64,
	limit int,
) (waits []looppkg.ParkedWatchEventSubscription, next int64, returnErr error) {
	if err := g.checkReady(ctx, "list parked Loop event waits page"); err != nil {
		return nil, after, err
	}
	if limit <= 0 {
		return nil, after, fmt.Errorf("%w: parked event wait page limit must be positive", looppkg.ErrValidation)
	}
	rows, err := g.readDB.QueryContext(ctx, "SELECT wait.rowid, "+parkedLoopEventWaitColumns+
		parkedLoopEventWaitSource+" AND wait.rowid > ? ORDER BY wait.rowid LIMIT ?", after, limit)
	if err != nil {
		return nil, after, fmt.Errorf("store: query parked Loop event waits page: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("store: close parked Loop event waits page: %w", closeErr))
		}
	}()
	waits = make([]looppkg.ParkedWatchEventSubscription, 0, limit)
	var last int64
	for rows.Next() {
		var row parkedLoopEventWaitRow
		if err := rows.Scan(append([]any{&last}, row.targets()...)...); err != nil {
			return nil, after, fmt.Errorf("store: scan parked Loop event wait page: %w", err)
		}
		waits = append(waits, row.subscription())
	}
	if err := rows.Err(); err != nil {
		return nil, after, fmt.Errorf("store: iterate parked Loop event waits page: %w", err)
	}
	if len(waits) < limit {
		return waits, 0, nil
	}
	return waits, last, nil
}

type parkedLoopEventWaitRow struct {
	workspaceID, profileID, loopRunID, loopName, nodeID string
	inputs, digest, snapshot                            string
	aheadPayload                                        sql.NullString
	generation, itemIndex                               int
	issuedEpoch                                         int64
}

// targets lists the scan targets in the order of parkedLoopEventWaitColumns.
func (r *parkedLoopEventWaitRow) targets() []any {
	return []any{
		&r.workspaceID, &r.profileID, &r.loopRunID, &r.loopName, &r.inputs, &r.digest, &r.snapshot,
		&r.generation, &r.nodeID, &r.itemIndex, &r.issuedEpoch, &r.aheadPayload,
	}
}

func scanParkedLoopWaitEventSubscription(row rowScanner) (looppkg.ParkedWatchEventSubscription, error) {
	var wait parkedLoopEventWaitRow
	if err := row.Scan(wait.targets()...); err != nil {
		return looppkg.ParkedWatchEventSubscription{}, fmt.Errorf("store: scan parked Loop event wait: %w", err)
	}
	return wait.subscription(), nil
}

// subscription hydrates one parked event wait. A row that cannot be read keeps its identity and the
// reason, so the waits of other runs stay available.
func (r *parkedLoopEventWaitRow) subscription() looppkg.ParkedWatchEventSubscription {
	subscription, err := r.hydrate()
	if err != nil {
		return brokenParkedWatchEventSubscription(r.workspaceID, r.profileID, r.loopRunID, r.nodeID, err)
	}
	return subscription
}

func (r *parkedLoopEventWaitRow) hydrate() (looppkg.ParkedWatchEventSubscription, error) {
	resolved, err := looppkg.LoadExecutedDefinitionSnapshot(json.RawMessage(r.snapshot), r.digest)
	if err != nil {
		return looppkg.ParkedWatchEventSubscription{}, fmt.Errorf(
			"store: hydrate parked Loop event wait definition: %w", err,
		)
	}
	node, found := loopWaitNodeByRuntimeID(resolved.Definition.Graph, "", r.nodeID)
	if !found {
		return looppkg.ParkedWatchEventSubscription{}, fmt.Errorf(
			"%w: parked Loop event wait node %q is absent", looppkg.ErrValidation, r.nodeID,
		)
	}
	var params dsl.WaitParams
	if err := node.Params.Decode(&params); err != nil || params.Event == nil {
		return looppkg.ParkedWatchEventSubscription{}, fmt.Errorf(
			"%w: parked Loop event wait node %q has invalid params", looppkg.ErrValidation, r.nodeID,
		)
	}
	inputs, err := decodeParkedWatchEventsInputs(r.inputs)
	if err != nil {
		return looppkg.ParkedWatchEventSubscription{}, err
	}
	lifecycle, err := looppkg.ResolveNodeLifecycleConfig(node, nil, resolved.EffectiveConfig.Lifecycle)
	if err != nil {
		return looppkg.ParkedWatchEventSubscription{}, fmt.Errorf(
			"store: resolve parked Loop event wait lifecycle: %w", err,
		)
	}
	fence, _, err := looppkg.DecodeWaitEventFence(json.RawMessage(r.aheadPayload.String))
	if err != nil {
		return looppkg.ParkedWatchEventSubscription{}, fmt.Errorf(
			"store: decode parked Loop event wait position: %w", err,
		)
	}
	return looppkg.ParkedWatchEventSubscription{
		WorkspaceID: r.workspaceID, ProfileID: r.profileID, LoopRunID: r.loopRunID, LoopName: r.loopName,
		NodeID: r.nodeID, Generation: r.generation, Inputs: inputs,
		Subscriptions: []watchpkg.EventSubscriptionRef{{
			Kind: strings.TrimSpace(params.Event.Kind), Filter: strings.TrimSpace(params.Event.Filter),
		}},
		Cursors: fence.Cursors, Contracts: resolved.WatchEventsContracts,
		Wait: &looppkg.ParkedNodeWaitEvent{
			ItemIndex: r.itemIndex, IssuedEpoch: r.issuedEpoch,
			AdmissionAttempts: lifecycle.WaitAdmissionAttempts,
		},
	}, nil
}

func loopWaitNodeByRuntimeID(graph dsl.Graph, prefix string, nodeID string) (dsl.Node, bool) {
	for _, node := range graph.Nodes {
		runtimeID := string(node.ID)
		if prefix != "" {
			runtimeID = prefix + "__" + runtimeID
		}
		if runtimeID == nodeID {
			return node, true
		}
		if node.Body != nil {
			if nested, found := loopWaitNodeByRuntimeID(*node.Body, runtimeID, nodeID); found {
				return nested, true
			}
		}
	}
	return dsl.Node{}, false
}
