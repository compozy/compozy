package session

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

type memorySubagents struct {
	mu                   sync.Mutex
	rows                 map[string]store.SessionSubagent
	wakes                map[string]store.SessionSubagentWake
	writes               int
	worktreeCleanupErr   error
	worktreeCleanupCalls int
	rewrites             map[string]string
	orphans              []string
	committedAdmission   bool
	pendingErr           error
	settleWakeErr        error
	finalizeFailures     int
	markFailures         int
	readWakeErrs         []error
	rewriteErrs          []error
	finalizeCalls        int
	finalizeErrIDs       map[string]error
	worktreeFactsErrIDs  map[string]error
}

var _ store.SubagentStore = (*memorySubagents)(nil)

func (d *memorySubagents) ReserveSubagent(
	_ context.Context,
	row *store.SessionSubagent,
) (store.SessionSubagent, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for key := range d.rows {
		old := d.rows[key]
		if old.ParentSessionID == row.ParentSessionID && old.IdempotencyKey == row.IdempotencyKey {
			if old.RequestFingerprint != row.RequestFingerprint {
				return old, false, store.ErrSubagentIdempotencyConflict
			}
			return old, false, nil
		}
	}
	d.rows[row.ID] = *row
	return *row, true, nil
}
func (d *memorySubagents) LinkChild(_ context.Context, id, child string, at time.Time) (store.SessionSubagent, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	row := d.rows[id]
	row.ChildSessionID = new(child)
	row.StartedAt = new(at)
	row.Status = store.SubagentStatusRunning
	row.ChildActivity = store.SubagentChildActivityWorking
	d.rows[id] = row
	return row, nil
}
func (d *memorySubagents) MarkFirstPromptAdmitted(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.markFailures > 0 {
		d.markFailures--
		return fmt.Errorf("store: wait for local sqlite writer admission: %w", context.DeadlineExceeded)
	}
	row := d.rows[id]
	row.PendingTask = nil
	d.rows[id] = row
	return nil
}
func (d *memorySubagents) DeleteReserved(_ context.Context, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	row := d.rows[id]
	if row.Status == store.SubagentStatusQueued && row.ChildSessionID == nil {
		delete(d.rows, id)
	}
	return nil
}

func (d *memorySubagents) DeleteSubagent(_ context.Context, workspaceID, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	row, ok := d.rows[id]
	if !ok || (workspaceID != "" && row.WorkspaceID != workspaceID) {
		return store.ErrSubagentNotFound
	}
	delete(d.rows, id)
	return nil
}
func (d *memorySubagents) GetSubagent(_ context.Context, ws, id string) (store.SessionSubagent, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	row, ok := d.rows[id]
	if !ok || (ws != "" && row.WorkspaceID != ws) {
		return row, store.ErrSubagentNotFound
	}
	return row, nil
}
func (d *memorySubagents) GetSubagentByChild(_ context.Context, child string) (store.SessionSubagent, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for key := range d.rows {
		row := d.rows[key]
		if row.ChildSessionID != nil && *row.ChildSessionID == child {
			return row, nil
		}
	}
	return store.SessionSubagent{}, store.ErrSubagentNotFound
}
func (d *memorySubagents) ListSubagents(_ context.Context, q store.SubagentListQuery) (store.SubagentPage, error) {
	if q.WorkspaceID == "" && q.ParentSessionID == "" {
		return store.SubagentPage{}, errors.New("subagent workspace or parent required")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	var page store.SubagentPage
	for key := range d.rows {
		row := d.rows[key]
		if (q.WorkspaceID == "" || q.WorkspaceID == row.WorkspaceID) &&
			(q.ParentSessionID == "" || q.ParentSessionID == row.ParentSessionID) {
			page.Items = append(page.Items, row)
		}
	}
	slices.SortFunc(page.Items, func(a, b store.SessionSubagent) int { return cmp.Compare(a.ID, b.ID) })
	return page, nil
}
func (d *memorySubagents) Summaries(_ context.Context, ids []string) (map[string]store.SubagentSummary, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	result := make(map[string]store.SubagentSummary)
	for _, id := range ids {
		sum := store.SubagentSummary{}
		for key := range d.rows {
			row := d.rows[key]
			if row.ParentSessionID == id {
				sum.Total++
				if !store.IsSubagentStatusTerminal(row.Status) {
					sum.Live++
				}
			}
		}
		result[id] = sum
	}
	return result, nil
}
func (d *memorySubagents) UpdateProgress(_ context.Context, id, text string, at time.Time) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	row := d.rows[id]
	row.Progress = text
	row.UpdatedAt = at
	d.rows[id] = row
	d.writes++
	return nil
}

func (d *memorySubagents) UpdateSubagentState(
	_ context.Context,
	id, status, work string,
	at time.Time,
) (store.SessionSubagent, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	row := d.rows[id]
	changed := !store.IsSubagentStatusTerminal(row.Status) && (row.Status != status || row.WorkState != work)
	if changed {
		row.Status = status
		row.WorkState = work
		row.UpdatedAt = at
		d.rows[id] = row
	}
	return row, changed, nil
}
func (d *memorySubagents) UpdateSubagentChildActivity(
	_ context.Context,
	id string,
	activity store.SubagentChildActivity,
	at time.Time,
) (store.SessionSubagent, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	row := d.rows[id]
	changed := row.Origin == store.SubagentOriginDelegated && row.ChildSessionID != nil && row.ChildActivity != activity
	if changed {
		row.ChildActivity = activity
		row.UpdatedAt = at
		d.rows[id] = row
		d.writes++
	}
	return row, changed, nil
}
func (d *memorySubagents) ReconcileStoppedChildActivity(context.Context) ([]store.SessionSubagent, error) {
	return nil, nil
}
func (d *memorySubagents) RewriteSubagentWakeInput(_ context.Context, id, text string, _ json.RawMessage) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.rewriteErrs) > 0 {
		err := d.rewriteErrs[0]
		d.rewriteErrs = d.rewriteErrs[1:]
		return err
	}
	d.rewrites[id] = text
	return nil
}

func (d *memorySubagents) FinalizeSubagent(
	ctx context.Context,
	in store.SubagentFinalize,
) (store.SessionSubagent, bool, error) {
	if err := ctx.Err(); err != nil {
		return store.SessionSubagent{}, false, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.finalizeErrIDs[in.ID]; err != nil {
		return store.SessionSubagent{}, false, err
	}
	d.finalizeCalls++
	if d.finalizeFailures > 0 {
		d.finalizeFailures--
		return store.SessionSubagent{}, false,
			fmt.Errorf("store: wait for local sqlite writer admission: %w", context.DeadlineExceeded)
	}
	row, ok := d.rows[in.ID]
	if !ok {
		return row, false, store.ErrSubagentNotFound
	}
	if store.IsSubagentStatusTerminal(row.Status) {
		if in.WorktreeFacts != nil && row.WorktreeState().Facts.PRStatus == "" {
			wt := row.WorktreeState()
			wt.Facts = *in.WorktreeFacts
			row.Worktree = &wt
			d.rows[row.ID] = row
		}
		return row, false, nil
	}
	row.Status = in.Status
	row.WorkState = in.WorkState
	if in.WorktreeFacts != nil {
		wt := row.WorktreeState()
		wt.Facts = *in.WorktreeFacts
		row.Worktree = &wt
	}
	row.Result = in.Result
	row.Error = in.Error
	row.ResultTruncated = in.ResultTruncated
	if in.ChildActivity != store.SubagentChildActivityUnknown {
		row.ChildActivity = in.ChildActivity
	}
	row.SettledAt = new(in.SettledAt)
	row.PendingTask = nil
	d.rows[row.ID] = row
	return row, true, nil
}

func (d *memorySubagents) RecordSubagentWorktreeFacts(
	_ context.Context, observed *store.SessionSubagent,
) (store.SessionSubagent, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.worktreeFactsErrIDs[observed.ID]; err != nil {
		return store.SessionSubagent{}, err
	}
	current, ok := d.rows[observed.ID]
	if !ok || current.WorkspaceID != observed.WorkspaceID || !current.CreatedAt.Equal(observed.CreatedAt) ||
		current.WorktreeState().ID == "" || current.WorktreeState().ID != observed.WorktreeState().ID ||
		!store.IsSubagentStatusTerminal(current.Status) {
		return store.SessionSubagent{}, store.ErrSubagentNotFound
	}
	wt := current.WorktreeState()
	if wt.Facts.PRStatus == "" && observed.WorktreeState().Facts.PRStatus != "" {
		wt.Facts = observed.WorktreeState().Facts
		current.Worktree = &wt
		d.rows[current.ID] = current
	}
	return current, nil
}

func (d *memorySubagents) OpenOrJoinWake(
	_ context.Context,
	parent string,
	ids []string,
	id string,
) (store.SessionSubagentWake, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	wake := store.SessionSubagentWake{WakeMessageID: id, ParentSessionID: parent, State: store.SubagentWakeStateOpen}
	for _, old := range d.wakes {
		if old.ParentSessionID == parent && old.State == store.SubagentWakeStateOpen {
			wake = old
			break
		}
	}
	for _, id := range ids {
		row := d.rows[id]
		if store.IsSubagentDeliveryFinal(row.Delivery) {
			continue
		}
		if row.WakeMessageID != nil {
			wake.Attempts = max(wake.Attempts, d.wakes[*row.WakeMessageID].Attempts)
		}
		row.Delivery = store.SubagentDeliveryClaimed
		row.WakeMessageID = new(wake.WakeMessageID)
		d.rows[id] = row
		wake.WorkspaceID = row.WorkspaceID
	}
	d.wakes[wake.WakeMessageID] = wake
	return wake, nil
}

func (d *memorySubagents) GetWake(
	_ context.Context,
	id string,
) (store.SessionSubagentWake, []store.SessionSubagent, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.readWakeErrs) > 0 {
		err := d.readWakeErrs[0]
		d.readWakeErrs = d.readWakeErrs[1:]
		return store.SessionSubagentWake{}, nil, err
	}
	wake, ok := d.wakes[id]
	if !ok {
		return wake, nil, store.ErrSubagentWakeNotFound
	}
	var rows []store.SessionSubagent
	for key := range d.rows {
		row := d.rows[key]
		if row.WakeMessageID != nil && *row.WakeMessageID == id && row.Delivery == store.SubagentDeliveryClaimed {
			rows = append(rows, row)
		}
	}
	return wake, rows, nil
}
func (d *memorySubagents) SetWakeInput(_ context.Context, id, route, input string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	wake := d.wakes[id]
	if wake.State != store.SubagentWakeStateOpen {
		return nil
	}
	wake.Route = route
	wake.InputEntryID = input
	d.wakes[id] = wake
	return nil
}
func (d *memorySubagents) MarkWakeSteerRequeued(_ context.Context, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	wake := d.wakes[id]
	if wake.State != store.SubagentWakeStateOpen && wake.State != store.SubagentWakeStateDispatched {
		return nil
	}
	wake.State = store.SubagentWakeStateOpen
	wake.Route = store.SubagentWakeRouteQueue
	wake.SteerRequeued = true
	d.wakes[id] = wake
	return nil
}
func (d *memorySubagents) MarkWakeDispatched(_ context.Context, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	wake := d.wakes[id]
	wake.State = store.SubagentWakeStateDispatched
	d.wakes[id] = wake
	return nil
}
func (d *memorySubagents) SettleWake(_ context.Context, id string, canceled bool) ([]store.SessionSubagent, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.settleWakeErr != nil {
		return nil, d.settleWakeErr
	}
	wake := d.wakes[id]
	wake.State = store.SubagentWakeStateSettled
	if canceled {
		wake.State = store.SubagentWakeStateCanceled
	}
	d.wakes[id] = wake
	var rows []store.SessionSubagent
	for key := range d.rows {
		row := d.rows[key]
		if row.WakeMessageID != nil && *row.WakeMessageID == id && row.Delivery == store.SubagentDeliveryClaimed {
			row.Delivery = store.SubagentDeliveryDelivered
			if canceled {
				row.Delivery = store.SubagentDeliveryPending
				if wake.Attempts == 0 {
					row.WakeMessageID = nil
				}
			}
			d.rows[key] = row
			rows = append(rows, row)
		}
	}
	return rows, nil
}
func (d *memorySubagents) SetPending(_ context.Context, ids []string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.pendingErr != nil {
		return d.pendingErr
	}
	for _, id := range ids {
		row := d.rows[id]
		if row.Delivery != store.SubagentDeliveryClaimed && !store.IsSubagentDeliveryFinal(row.Delivery) {
			row.Delivery = store.SubagentDeliveryPending
			d.rows[id] = row
		}
	}
	return nil
}

func (d *memorySubagents) Acknowledge(
	_ context.Context,
	id, turn string,
) (store.SessionSubagent, *store.SessionSubagentWake, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	row := d.rows[id]
	row.Delivery = store.SubagentDeliveryAcknowledged
	row.AcknowledgedTurnID = turn
	var wake *store.SessionSubagentWake
	if row.WakeMessageID != nil {
		value := d.wakes[*row.WakeMessageID]
		if value.State == store.SubagentWakeStateOpen {
			wake = &value
			row.WakeMessageID = nil
		}
	}
	d.rows[id] = row
	return row, wake, nil
}
func (d *memorySubagents) Dispose(_ context.Context, f store.SubagentDisposeFilter) ([]store.SessionSubagent, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var rows []store.SessionSubagent
	for id := range d.rows {
		row := d.rows[id]
		selected := len(f.IDs) == 0
		for _, want := range f.IDs {
			selected = selected || want == id
		}
		if row.Origin != store.SubagentOriginProviderNative && row.ParentSessionID == f.ParentSessionID &&
			(f.ParentTurnID == "" || row.ParentTurnID == f.ParentTurnID) &&
			selected &&
			!store.IsSubagentDeliveryFinal(row.Delivery) {
			row.Delivery = store.SubagentDeliveryDisposed
			row.WakeMessageID = nil
			d.rows[id] = row
			rows = append(rows, row)
		}
	}
	return rows, nil
}
func (d *memorySubagents) UpgradeWakePolicy(ctx context.Context, id string) (store.SessionSubagent, error) {
	if err := ctx.Err(); err != nil {
		return store.SessionSubagent{}, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	row := d.rows[id]
	row.WakePolicy = store.SubagentWakePolicyAlways
	d.rows[id] = row
	return row, nil
}
func (d *memorySubagents) ListStaleReserved(_ context.Context, at time.Time) ([]store.SessionSubagent, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var rows []store.SessionSubagent
	for key := range d.rows {
		row := d.rows[key]
		if row.Status == store.SubagentStatusQueued && row.CreatedAt.Before(at) {
			rows = append(rows, row)
		}
	}
	return rows, nil
}
func (d *memorySubagents) ListWaitingSubagentParents(ctx context.Context, ids []string) ([]string, error) {
	rows, err := d.ListUnfinalizedDelegated(ctx)
	if err != nil {
		return nil, err
	}
	wakes, err := d.ListOpenWakes(ctx)
	if err != nil {
		return nil, err
	}
	waiting := make(map[string]bool)
	for i := range rows {
		waiting[rows[i].ParentSessionID] = true
	}
	for _, wake := range wakes {
		waiting[wake.ParentSessionID] = true
	}
	return slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !waiting[id] }), nil
}

func (d *memorySubagents) ListUnfinalizedDelegated(_ context.Context) ([]store.SessionSubagent, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var rows []store.SessionSubagent
	for key := range d.rows {
		row := d.rows[key]
		if row.Origin == store.SubagentOriginDelegated && !store.IsSubagentStatusTerminal(row.Status) {
			rows = append(rows, row)
		}
	}
	return rows, nil
}
func (d *memorySubagents) ListOpenWakes(_ context.Context) ([]store.SessionSubagentWake, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var wakes []store.SessionSubagentWake
	for _, wake := range d.wakes {
		if wake.State == store.SubagentWakeStateOpen || wake.State == store.SubagentWakeStateDispatched {
			wakes = append(wakes, wake)
		}
	}
	return wakes, nil
}
func (d *memorySubagents) ListPending(_ context.Context, parentID string) ([]store.SessionSubagent, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var rows []store.SessionSubagent
	for key := range d.rows {
		row := d.rows[key]
		if row.Delivery == store.SubagentDeliveryPending && (parentID == "" || row.ParentSessionID == parentID) {
			rows = append(rows, row)
		}
	}
	return rows, nil
}
func (d *memorySubagents) ListOrphanSubagentSessions(context.Context) ([]string, error) {
	return d.orphans, nil
}

type subagentTestRuntime struct {
	permissionLimit                 *SubagentPermissionLimit
	permissionLimitErr              error
	resolveErr                      error
	stopDescendants                 func(context.Context, string) error
	deleteSettles                   func(context.Context, string) error
	terminationBudget               time.Duration
	publishParent                   func(context.Context, string)
	wakeInputs                      map[string]store.SessionInputQueueEntry
	parentAtWakeInput               *subagentSnapshot
	afterSnapshot                   func(subagentSnapshot) error
	wakeTurnErr                     error
	errorResume                     error
	resumeAttempts                  []int
	mu                              sync.Mutex
	snapshots                       map[string]subagentSnapshot
	spawned                         []SpawnOpts
	admitted                        map[string]string
	stopped                         []string
	deleted                         []string
	results                         map[string]string
	completedTurns                  map[string]bool
	turnErrors                      map[string]string
	quotaStopped                    map[string]bool
	attemptLimits                   map[string]bool
	queues                          map[string]string
	publishes                       []string
	settles                         int
	spawnErr, errorAdmit, errorStop error
	errorDelete                     error
	steer                           acp.SteerResult
	steerErr                        error
	spawnBlock                      chan struct{}
	queueFull                       int
	queueErrs                       []error
	afterAdmit                      func()
	completedWakeTurns              map[string]bool
	nativeTasks                     []store.SessionEvent
	nativeTurnReads                 int
	beforeNativeRead                func() error
}

var _ subagentRuntime = (*subagentTestRuntime)(nil)

func (r *subagentTestRuntime) Snapshot(_ context.Context, id string) (subagentSnapshot, error) {
	r.mu.Lock()
	snap, ok := r.snapshots[id]
	after := r.afterSnapshot
	r.mu.Unlock()
	if !ok {
		return snap, ErrSessionNotFound
	}
	if after != nil {
		if err := after(snap); err != nil {
			return subagentSnapshot{}, err
		}
	}
	return snap, nil
}
func (r *subagentTestRuntime) Resolve(_ context.Context, info *Info, target SubagentTarget) (SubagentTarget, error) {
	if r.resolveErr != nil {
		return SubagentTarget{}, r.resolveErr
	}
	return resolveSubagentTarget(subagentInherited(info), target, SubagentTarget{Model: "default"}, false), nil
}

func (r *subagentTestRuntime) PermissionLimit(
	_ context.Context, info *Info, _ SubagentTarget,
) (SubagentPermissionLimit, error) {
	if r.permissionLimitErr != nil {
		return SubagentPermissionLimit{}, r.permissionLimitErr
	}
	if r.permissionLimit != nil {
		return *r.permissionLimit, nil
	}
	return SubagentPermissionLimit{Mode: permissionMode(info)}, nil
}

func (r *subagentTestRuntime) Capabilities(
	context.Context,
	*Info,
) ([]SubagentAgentOption, []SubagentProviderOption, error) {
	return nil, nil, nil
}
func (r *subagentTestRuntime) Spawn(_ context.Context, opts *SpawnOpts) (string, error) {
	if r.spawnBlock != nil {
		<-r.spawnBlock
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.spawned = append(r.spawned, *opts)
	if r.spawnErr != nil {
		return "", r.spawnErr
	}
	id := fmt.Sprintf("child-%d", len(r.spawned))
	r.snapshots[id] = subagentSnapshot{
		Info:   &Info{ID: id, WorkspaceID: "ws", State: StateActive},
		Active: true,
		TurnID: "child-turn",
	}
	return id, nil
}
func (r *subagentTestRuntime) Admit(_ context.Context, row *store.SessionSubagent, text string, resume bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.errorAdmit != nil {
		return r.errorAdmit
	}
	if row.ChildSessionID != nil && !resume && slices.Contains(r.stopped, *row.ChildSessionID) {
		return ErrSessionNotActive
	}
	r.admitted[row.ID] = text
	if r.afterAdmit != nil {
		r.afterAdmit()
	}
	return nil
}
func (r *subagentTestRuntime) HasAdmission(_ context.Context, row *store.SessionSubagent) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.admitted[row.ID]
	return ok, nil
}
func (r *subagentTestRuntime) TerminationBudget() time.Duration {
	if r.terminationBudget > 0 {
		return r.terminationBudget
	}
	return defaultLifecycleTimeout
}

func (r *subagentTestRuntime) Stop(ctx context.Context, id string) error {
	// The runtime boundary owns cascading just as Manager.Stop does in production.
	if r.stopDescendants != nil {
		if err := r.stopDescendants(ctx, id); err != nil && r.errorStop == nil {
			return err
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopped = append(r.stopped, id)
	if r.errorStop != nil {
		return r.errorStop
	}
	snap := r.snapshots[id]
	if snap.Info != nil {
		updated := *snap.Info
		updated.State = StateStopped
		snap.Info = &updated
		snap.Active = false
		r.snapshots[id] = snap
	}
	return nil
}
func (*subagentTestRuntime) ReleaseCompleted(context.Context, string, string, int64) error {
	return nil
}

func (r *subagentTestRuntime) Result(_ context.Context, id string) (subagentTurnResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return subagentTurnResult{
		Text:         r.results[id],
		Error:        r.turnErrors[id],
		AttemptLimit: r.attemptLimits[id],
		Completed:    r.completedTurns[id],
	}, nil
}

func (r *subagentTestRuntime) StoppedForQuota(
	_ context.Context, id string, _ *subagentTurnResult,
) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.quotaStopped[id], nil
}

func (r *subagentTestRuntime) DeleteLinkedChild(ctx context.Context, target subagentChildDelete) (bool, error) {
	if target.BeforeDelete != nil {
		if err := r.Stop(ctx, target.child); err != nil {
			return false, err
		}
		snapshot, err := r.Snapshot(ctx, target.child)
		if err != nil {
			return false, err
		}
		if err := target.BeforeDelete(ctx, snapshot.Info); err != nil {
			return false, err
		}
	}
	return false, r.DeleteSession(ctx, target.child)
}

// DeleteSession settles the session before the history is gone.
func (r *subagentTestRuntime) DeleteSession(ctx context.Context, id string) error {
	if r.deleteSettles != nil {
		if err := r.deleteSettles(ctx, id); err != nil {
			return err
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.errorDelete != nil {
		return r.errorDelete
	}
	r.deleted = append(r.deleted, id)
	delete(r.snapshots, id)
	return nil
}

func (r *subagentTestRuntime) QueueWake(
	ctx context.Context,
	wake store.SessionSubagentWake,
	rows []store.SessionSubagent,
) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.queueFull > 0 {
		r.queueFull--
		return "", store.ErrSessionInputQueueFull
	}
	if len(r.queueErrs) > 0 {
		err := r.queueErrs[0]
		r.queueErrs = r.queueErrs[1:]
		return "", err
	}
	r.queues[wake.WakeMessageID] = subagentWakeText(rows)
	return "input-" + wake.WakeMessageID, nil
}
func (r *subagentTestRuntime) CancelWake(_ context.Context, wake store.SessionSubagentWake) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.queues, wake.WakeMessageID)
	return nil
}
func (r *subagentTestRuntime) Steer(context.Context, string, string, string, string) (acp.SteerResult, error) {
	return r.steer, r.steerErr
}
func (r *subagentTestRuntime) PublishParent(ctx context.Context, id string) {
	if r.publishParent != nil {
		r.publishParent(ctx, id)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.publishes = append(r.publishes, id)
}
func (r *subagentTestRuntime) SettleParent(context.Context, string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.settles++
	return nil
}

// A timeout must unwind recovery and release its locks before waiting for the
// callback. Register this join after the fixture so it runs before teardown.
func runSubagentLifecycleDuringRead(t *testing.T, callback func() error) error {
	t.Helper()
	var worker sync.WaitGroup
	t.Cleanup(worker.Wait)
	done := make(chan error, 1)
	worker.Go(func() { done <- callback() })
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		return errors.New("parent lifecycle blocked during recovery read")
	}
}

func newSubagentTestService(t *testing.T) (*subagentService, *memorySubagents, *subagentTestRuntime) {
	t.Helper()
	db := &memorySubagents{
		rows:     make(map[string]store.SessionSubagent),
		wakes:    make(map[string]store.SessionSubagentWake),
		rewrites: make(map[string]string),
	}
	runtime := &subagentTestRuntime{
		snapshots: map[string]subagentSnapshot{
			"parent": {
				Info: &Info{
					ID:                   "parent",
					WorkspaceID:          "ws",
					State:                StateActive,
					AgentName:            "coder",
					Provider:             "codex",
					Model:                "sol",
					EffectivePermissions: "approve-reads",
				},
				TurnID: "turn",
				Active: true,
			},
		},
		admitted:   make(map[string]string),
		results:    make(map[string]string),
		turnErrors: make(map[string]string),
		queues:     make(map[string]string),
	}
	ctx, cancel := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	s := &subagentService{
		store:              db,
		runtime:            runtime,
		ctx:                ctx,
		now:                func() time.Time { return time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC) },
		resultLimit:        func(context.Context, string) (int, error) { return 60000, nil },
		logger:             slog.New(slog.NewTextHandler(io.Discard, nil)),
		recoveryRetryDelay: defaultSubagentRecoveryRetryDelay,
		parents:            make(map[string]*subagentParentLock),
		flights:            make(map[string]*subagentFlight),
		subscribers:        make(map[string]map[*subagentSubscription]struct{}),
		progress:           make(map[string]*subagentProgress),
	}
	var idMu sync.Mutex
	next := 0
	s.newID = func() (string, error) {
		idMu.Lock()
		defer idMu.Unlock()
		next++
		return fmt.Sprintf("wake-%d", next), nil
	}
	runtime.stopDescendants = s.OnParentStopped
	runtime.deleteSettles = s.OnChildSettled
	s.launch = func(f func()) { wg.Go(f) }
	t.Cleanup(func() { cancel(); wg.Wait() })
	return s, db, runtime
}
func subagentTestRequest() SubagentRequest {
	return SubagentRequest{
		Caller: SubagentCaller{WorkspaceID: "ws", SessionID: "parent", TurnID: "turn", ToolCallID: "call"},
		Task:   "Review this change",
		Title:  "Review",
		Role:   "general",
	}
}
func requireSubagent(t *testing.T, s *subagentService, req SubagentRequest) Subagent {
	t.Helper()
	row, err := s.Delegate(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	return row
}
func settleTestChild(t *testing.T, s *subagentService, r *subagentTestRuntime, row *Subagent) {
	t.Helper()
	r.mu.Lock()
	snap := r.snapshots[*row.ChildSessionID]
	snap.Active = false
	r.snapshots[*row.ChildSessionID] = snap
	r.mu.Unlock()
	if err := s.OnChildSettled(t.Context(), *row.ChildSessionID); err != nil {
		t.Fatal(err)
	}
}
func testSubagentError() error { return errors.New("provider failed") }

func (d *memorySubagents) UpdateNativeSubagentTitle(
	_ context.Context,
	id, title string,
	at time.Time,
) (store.SessionSubagent, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	row := d.rows[id]
	changed := row.Origin == store.SubagentOriginProviderNative && row.Title != title
	if changed {
		row.Title, row.UpdatedAt = title, at
		d.rows[id] = row
	}
	return row, changed, nil
}

func (d *memorySubagents) UpdateNativeSubagentRuntime(
	_ context.Context,
	id, model, role string,
	at time.Time,
) (store.SessionSubagent, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	row := d.rows[id]
	nextModel, nextRole := cmp.Or(model, row.RuntimeModel), cmp.Or(role, row.Role)
	changed := row.Origin == store.SubagentOriginProviderNative &&
		(nextModel != row.RuntimeModel || nextRole != row.Role)
	if changed {
		row.RuntimeModel, row.Role, row.UpdatedAt = nextModel, nextRole, at
		d.rows[id] = row
	}
	return row, changed, nil
}

func (d *memorySubagents) BindNativeSubagentRun(
	_ context.Context, id, turn, runID string, seq int64, usage *store.SubagentUsage, at time.Time,
) (store.SessionSubagent, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	row := d.rows[id]
	if row.Origin != store.SubagentOriginProviderNative || row.Status != store.SubagentStatusRunning ||
		row.ParentTurnID != turn || seq < row.NativeResumeSeq || runID <= row.NativeRunID() {
		return row, false, nil
	}
	if row.NativeRunID() != "" {
		row.Usage = nil
	}
	if row.NativeResumeSeq > 0 {
		row.NativeResumeSeq = seq
	}
	if usage != nil {
		peak := *usage
		if row.Usage != nil {
			peak.TotalTokens = max(peak.TotalTokens, row.Usage.TotalTokens)
			peak.ToolUses = max(peak.ToolUses, row.Usage.ToolUses)
		}
		row.Usage = &peak
	}
	row = row.WithNativeRunID(runID)
	if at.After(row.UpdatedAt) {
		row.UpdatedAt = at
	}
	d.rows[id] = row
	return row, true, nil
}

func (d *memorySubagents) UpdateSubagentUsage(
	_ context.Context,
	id, runID string,
	usage store.SubagentUsage,
	at time.Time,
) (store.SessionSubagent, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	row := d.rows[id]
	currentRun := row.NativeRunID()
	if row.Origin != store.SubagentOriginProviderNative || runID < currentRun ||
		(row.Status == store.SubagentStatusInterrupted && currentRun != "" && runID != currentRun) {
		return row, false, nil
	}
	if row.Usage != nil && (currentRun == "" || currentRun == runID) {
		usage.TotalTokens = max(usage.TotalTokens, row.Usage.TotalTokens)
		usage.ToolUses = max(usage.ToolUses, row.Usage.ToolUses)
		if *row.Usage == usage && currentRun == runID {
			return row, false, nil
		}
	}
	row = row.WithNativeRunID(runID)
	row.Usage, row.UpdatedAt = &usage, at
	d.rows[id] = row
	return row, true, nil
}

func (d *memorySubagents) GetSubagentByID(ctx context.Context, id string) (store.SessionSubagent, error) {
	return d.GetSubagent(ctx, "", id)
}

func (d *memorySubagents) ListWakesByParent(
	_ context.Context,
	parent string,
	states []string,
) ([]store.SessionSubagentWake, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []store.SessionSubagentWake
	for _, wake := range d.wakes {
		if wake.ParentSessionID == parent && (len(states) == 0 || slices.Contains(states, wake.State)) {
			out = append(out, wake)
		}
	}
	return out, nil
}

func storedNativeTaskFrame(
	t *testing.T, seq int64, at time.Time, turn string, task acp.NativeTaskObservation,
) store.SessionEvent {
	t.Helper()
	task.TaskID = task.ToolCallID
	event := acp.AgentEvent{
		Type:       acp.EventTypeNativeTask,
		TurnID:     turn,
		ToolCallID: task.ToolCallID,
	}.WithNativeTask(
		&task,
	)
	content, err := transcript.MarshalAgentEvent(event)
	if err != nil {
		t.Fatal(err)
	}
	return store.SessionEvent{Sequence: seq, TurnID: turn, Type: event.Type, Content: content, Timestamp: at}
}

func (r *subagentTestRuntime) NativeTurnEvents(
	_ context.Context, _, turnID string, types []string, afterSequence int64, limit int,
) ([]store.SessionEvent, error) {
	if r.beforeNativeRead != nil {
		if err := r.beforeNativeRead(); err != nil {
			return nil, err
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.nativeTurnReads++
	events := slices.Clone(r.nativeTasks)
	slices.SortFunc(events, func(a, b store.SessionEvent) int { return cmp.Compare(a.Sequence, b.Sequence) })
	events = slices.DeleteFunc(events, func(event store.SessionEvent) bool {
		return turnID != "" && event.TurnID != turnID || event.Sequence <= afterSequence ||
			!slices.Contains(types, event.Type)
	})
	return events[:min(len(events), limit)], nil
}

func (d *memorySubagents) EnrichNativeSubagentResult(
	_ context.Context,
	in store.NativeSubagentResultEnrichment,
) (store.SessionSubagent, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	row, ok := d.rows[in.ID]
	if !ok || row.Origin != store.SubagentOriginProviderNative || row.Status != in.Status || row.Result != nil ||
		row.WorkspaceID != in.WorkspaceID || row.ParentTurnID != in.ParentTurnID ||
		row.ProviderToolCallID != in.ProviderToolCallID {
		return row, false, nil
	}
	row.Result = new(in.Result)
	row.ResultTruncated = in.ResultTruncated
	if row.Error == nil {
		row.Error = in.Error
	}
	row.UpdatedAt = in.At
	d.rows[row.ID] = row
	d.writes++
	return row, true, nil
}

func (d *memorySubagents) ListNativeReplayCandidates(
	_ context.Context, since time.Time, after store.NativeReplayCursor, limit int,
) ([]store.SessionSubagent, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	newestFirst := func(a, b store.SessionSubagent) int {
		return cmp.Or(b.SettledAt.Compare(*a.SettledAt), cmp.Compare(b.ID, a.ID))
	}
	var rows []store.SessionSubagent
	for key := range d.rows {
		row := d.rows[key]
		if row.Origin == store.SubagentOriginProviderNative && store.IsSubagentStatusTerminal(row.Status) &&
			row.SettledAt != nil &&
			!row.SettledAt.Before(since) && (after.ID == "" ||
			newestFirst(store.SessionSubagent{ID: after.ID, SettledAt: &after.SettledAt}, row) < 0) {
			rows = append(rows, row)
		}
	}
	slices.SortFunc(rows, newestFirst)
	return rows[:min(len(rows), limit)], nil
}

// Run a live transition on either side of the store snapshot, after the
// earlier result scan and before the service receives the list.
type nativeListingStore struct {
	store.SubagentStore
	before     bool
	transition func() error
}

func (d *nativeListingStore) ListUnfinalizedNative(ctx context.Context) ([]store.SessionSubagent, error) {
	if d.before {
		if err := d.transition(); err != nil {
			return nil, err
		}
	}
	rows, err := d.SubagentStore.ListUnfinalizedNative(ctx)
	if err == nil && !d.before {
		err = d.transition()
	}
	return rows, err
}

func (d *memorySubagents) ListUnfinalizedNative(ctx context.Context) ([]store.SessionSubagent, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	var rows []store.SessionSubagent
	for key := range d.rows {
		row := d.rows[key]
		if row.Origin == store.SubagentOriginProviderNative && !store.IsSubagentStatusTerminal(row.Status) {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

func (d *memorySubagents) FailWake(
	_ context.Context,
	id string,
) (store.SessionSubagentWake, []store.SessionSubagent, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	wake := d.wakes[id]
	if wake.State != store.SubagentWakeStateOpen && wake.State != store.SubagentWakeStateDispatched {
		return wake, nil, nil
	}
	wake.Attempts++
	wake.State = store.SubagentWakeStateCanceled
	d.wakes[id] = wake
	var rows []store.SessionSubagent
	for key := range d.rows {
		row := d.rows[key]
		if row.WakeMessageID == nil || *row.WakeMessageID != id || row.Delivery != store.SubagentDeliveryClaimed {
			continue
		}
		row.Delivery = store.SubagentDeliveryPending
		if wake.Attempts >= 3 {
			row.Delivery = store.SubagentDeliveryDisposed
		}
		d.rows[key] = row
		rows = append(rows, row)
	}
	return wake, rows, nil
}

func (r *subagentTestRuntime) WakeInput(
	_ context.Context,
	wake store.SessionSubagentWake,
) (store.SessionInputQueueEntry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.parentAtWakeInput != nil {
		r.snapshots[wake.ParentSessionID] = *r.parentAtWakeInput
	}
	return r.wakeInputs[wake.InputEntryID], nil
}
func (r *subagentTestRuntime) WakeTurnCompleted(_ context.Context, _, turn string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.completedWakeTurns[turn], r.wakeTurnErr
}

func (r *subagentTestRuntime) ResumeChild(
	_ context.Context,
	row *store.SessionSubagent,
	attempt *restartAttempt,
) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.resumeAttempts = append(r.resumeAttempts, attempt.number)
	if r.errorResume != nil {
		return r.errorResume
	}
	snap := r.snapshots[*row.ChildSessionID]
	info := *snap.Info
	info.State = StateActive
	info.StopReason = ""
	snap.Info = &info
	snap.Active = true
	r.snapshots[*row.ChildSessionID] = snap
	return nil
}

func (d *memorySubagents) AssociateSubagentWorktree(_ context.Context, row *store.SessionSubagent) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	old, ok := d.rows[row.ID]
	if !ok {
		return store.ErrSubagentNotFound
	}
	wt := row.WorktreeState()
	wt.Cleanup, wt.Facts = old.WorktreeState().Cleanup, old.WorktreeState().Facts
	old.Worktree = &wt
	d.rows[row.ID] = old
	return nil
}
func (d *memorySubagents) SetSubagentWorktreeCleanup(_ context.Context, id, state string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.worktreeCleanupCalls++
	if d.worktreeCleanupErr != nil {
		return d.worktreeCleanupErr
	}
	row, ok := d.rows[id]
	if !ok {
		return store.ErrSubagentNotFound
	}
	wt := row.WorktreeState()
	wt.Cleanup = state
	row.Worktree = &wt
	d.rows[id] = row
	return nil
}
func (d *memorySubagents) ListSubagentWorktreeCleanupPending(context.Context) ([]store.SessionSubagent, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var rows []store.SessionSubagent
	for key := range d.rows {
		row := d.rows[key]
		if row.WorktreeState().Cleanup == "pending" {
			rows = append(rows, row)
		}
	}
	return rows, nil
}
func (d *memorySubagents) HasSubagentCommittedAdmission(context.Context, string, string, string) (bool, error) {
	return d.committedAdmission, nil
}

type subagentWorktreeStub struct {
	requests                    []SubagentWorktreeRequest
	worktree                    SubagentWorktree
	provisionErr, errorRollback error
	lookupErr                   error
	retained                    bool
	rollbacks                   int
	facts                       SubagentWorktreeFacts
	observe                     func()
	onProvision                 func(context.Context)
	onRollback                  func(context.Context, string, string, string, string)
}

var _ SubagentWorktrees = (*subagentWorktreeStub)(nil)

func (w *subagentWorktreeStub) Provision(ctx context.Context, r SubagentWorktreeRequest) (SubagentWorktree, error) {
	w.requests = append(w.requests, r)
	if w.onProvision != nil {
		w.onProvision(ctx)
	}
	return w.worktree, w.provisionErr
}
func (w *subagentWorktreeStub) FindByRun(context.Context, string, string) (*SubagentWorktree, error) {
	if w.lookupErr != nil {
		return nil, w.lookupErr
	}
	if w.worktree.ID == "" {
		return nil, nil
	}
	return &w.worktree, nil
}
func (w *subagentWorktreeStub) Rollback(context.Context, string, string, string) error {
	w.rollbacks++
	return w.errorRollback
}
func (w *subagentWorktreeStub) SafeRollback(ctx context.Context, ws, id, run, base string) (bool, error) {
	if w.onRollback != nil {
		w.onRollback(ctx, ws, id, run, base)
	}
	if w.retained {
		return true, nil
	}
	return false, w.Rollback(ctx, ws, id, run)
}
func (w *subagentWorktreeStub) Observe(context.Context, string, string, string) SubagentWorktreeFacts {
	if w.observe != nil {
		w.observe()
	}
	return w.facts
}

func (d *memorySubagents) ResumeNativeSubagent(
	_ context.Context,
	id, turn, runID string,
	seq int64,
	at time.Time,
) (store.SessionSubagent, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	row := d.rows[id]
	currentRun := row.NativeRunID()
	changed := row.Origin == store.SubagentOriginProviderNative && store.IsSubagentStatusTerminal(row.Status) &&
		(runID == "" || runID >= currentRun) && row.SettledAt != nil &&
		at.After(*row.SettledAt) && seq > row.NativeResumeSeq
	if changed {
		row.NativeResumeSeq = seq
		if runID > currentRun {
			row.Usage = nil
			row = row.WithNativeRunID(runID)
		}
		row.Status, row.WorkState, row.ParentTurnID = store.SubagentStatusRunning, store.SubagentWorkStateWorking, turn
		row.Result, row.Error, row.SettledAt = nil, nil, nil
		row.ResultTruncated, row.Progress, row.UpdatedAt = false, "", at
		d.rows[id] = row
	}
	return row, changed, nil
}
