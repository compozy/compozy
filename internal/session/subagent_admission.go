package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/admission"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
)

type subagentStart struct {
	reservation subagentReservation
	req         SubagentRequest
	parent      *Info
	row         store.SessionSubagent
	opts        SpawnOpts
	finish      func()
	release     func()
	endWait     func()
	yield       bool
}

type subagentStartQueue struct {
	manager                *Manager
	slots                  *agentLimit
	mu                     sync.Mutex
	startLimit, queueLimit int
	starting               int
	running                bool
	pending                []*subagentStart
	changed                chan struct{}
	lastPressureSample     time.Time
	waiting                map[string]int
}

func newSubagentStartQueue(manager *Manager) *subagentStartQueue {
	if manager.agentLimit == nil {
		manager.agentLimit = newAgentLimit(0)
	}
	return &subagentStartQueue{
		manager: manager, slots: manager.agentLimit, startLimit: 3, queueLimit: 256,
		changed: make(chan struct{}, 1), waiting: make(map[string]int),
	}
}

// WithSubagentStartLimits bounds simultaneous starts and queued requests. Nonpositive values keep the defaults.
func WithSubagentStartLimits(starts, queued int) SubagentOption {
	return func(s *subagentService) {
		if starts > 0 {
			s.starts.startLimit = starts
		}
		if queued > 0 {
			s.starts.queueLimit = queued
		}
	}
}

// The parent lock keeps a cancellation from passing the reservation before the queue owns it.
func (s *subagentService) scheduleSubagent(
	ctx context.Context, start *subagentStart, permissionLimit compozyconfig.PermissionMode,
) (bool, error) {
	q := s.starts
	if q == nil {
		return false, nil
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if reservation, ok := ctx.Value(subagentSlotKey{}).(subagentReservation); ok {
		grant := reservation.grant
		q.slots.mu.Lock()
		current, exists := q.slots.grants[grant.ID]
		if !exists || current.SlotRequest != grant.SlotRequest || q.slots.queued[grant.ID] {
			q.slots.mu.Unlock()
			return false, ErrSlotReservation
		}
		q.slots.queued[grant.ID] = true
		q.slots.mu.Unlock()
		start.reservation = reservation
		finish := start.finish
		start.finish = func() {
			q.slots.mu.Lock()
			delete(q.slots.grants, grant.ID)
			delete(q.slots.queued, grant.ID)
			q.slots.mu.Unlock()
			finish()
		}
	}
	if len(q.pending) == 0 && q.reserve(start) {
		q.trackWait(start, false)
		return false, nil
	}
	if len(q.pending) >= q.queueLimit {
		return false, fmt.Errorf("%w: the subagent queue contains %d requests", ErrSpawnLimitExceeded, q.queueLimit)
	}
	parent, ok := q.manager.Get(start.row.ParentSessionID)
	if !ok || !parent.permitsSubagentStart(&start.opts) {
		return false, ErrSubagentParentNotActive
	}
	if start.opts.queuedGrant == nil {
		start.opts.queuedGrant = newSubagentStartGrant(parent, start.parent, start.opts.resolvedParentAuthority)
	}
	if !parent.permitsSubagentStart(&start.opts) {
		return false, ErrSubagentParentNotActive
	}
	if start.opts.Permissions == "" {
		start.opts.Permissions = permissionLimit
	}
	start.opts.resolvedParentAuthority = nil
	q.trackWait(start, true)
	start.opts.PermissionPolicy = store.NormalizeSessionPermissionPolicy(start.opts.PermissionPolicy)
	start.opts.ACPOptions = acp.CloneSessionConfigOptionSelections(start.opts.ACPOptions)
	start.req = SubagentRequest{
		Caller: start.req.Caller, Task: start.req.Task, Isolation: start.req.Isolation, BaseRef: start.req.BaseRef,
	}
	s.mu.Lock()
	s.flights[start.row.ID].grant = start.opts.queuedGrant
	s.mu.Unlock()
	q.pending = append(q.pending, start)
	s.logger.InfoContext(ctx, "subagent.start.queued", "subagent_id", start.row.ID,
		"parent_session_id", start.row.ParentSessionID, "depth", len(q.pending))
	if !q.running {
		q.running = true
		s.launch(s.drainSubagentStarts)
	}
	return true, nil
}

// The FIFO uses one timer for all waiting starts. A released start can wake it before the next load sample.
func (s *subagentService) drainSubagentStarts() {
	q := s.starts
	ticker := time.NewTicker(agentLimitPollInterval)
	defer ticker.Stop()
	for {
		q.mu.Lock()
		if len(q.pending) == 0 {
			q.running = false
			q.mu.Unlock()
			return
		}
		start := q.pending[0]
		err := admission.CheckRuntime(s.ctx, s.workAdmission)
		if err != nil || q.reserve(start) {
			q.pending[0] = nil
			q.pending = q.pending[1:]
			q.mu.Unlock()
			if err != nil {
				s.runQueuedSubagent(start, err)
			} else {
				s.launch(func() { s.runQueuedSubagent(start, nil) })
			}
			continue
		}
		q.mu.Unlock()
		select {
		case <-s.ctx.Done():
		case <-q.changed:
		case <-ticker.C:
		}
	}
}

func (q *subagentStartQueue) signal() {
	select {
	case q.changed <- struct{}{}:
	default:
	}
}

func (q *subagentStartQueue) remove(id string) {
	if q == nil {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for i, start := range q.pending {
		if start.row.ID == id {
			q.pending = slices.Delete(q.pending, i, i+1)
			start.finish()
			q.signal()
			return
		}
	}
}

// reserve holds the global slot before worktree provisioning. It never waits under a parent or spawn lock.
func (q *subagentStartQueue) reserve(start *subagentStart) bool {
	if q.starting >= q.startLimit {
		return false
	}
	m := q.manager
	load, maxWorking := q.capacity()
	if load.Pressured && (q.starting > 0 || m.now().Sub(start.row.CreatedAt) < load.MaxWait ||
		q.lastPressureSample.Equal(load.SampledAt)) {
		return false
	}
	if maxWorking > 0 {
		select {
		case q.slots.queue <- struct{}{}:
			defer func() { <-q.slots.queue }()
		default:
			return false
		}
	}
	slot, held := m.queueSlot(start.reservation, maxWorking)
	if !held {
		return false
	}
	if load.Pressured {
		q.lastPressureSample = load.SampledAt
	}
	q.starting++
	start.opts.subagentSlot = slot
	start.release = func() {
		slot.release(nil)
		q.mu.Lock()
		q.starting--
		q.mu.Unlock()
		q.signal()
	}
	return true
}

type queuedStartKey struct{}

func queuedStart(ctx context.Context, row *store.SessionSubagent) bool {
	return ctx.Value(queuedStartKey{}) == row.ID
}

func (s *subagentService) runSubagentStart(ctx context.Context, start *subagentStart) (Subagent, error) {
	defer start.finish()
	if start.release != nil {
		defer start.release()
	}
	return s.launchDelegation(ctx, start.req, start.parent, &start.row, &start.opts, start.finish)
}

func (s *subagentService) runQueuedSubagent(start *subagentStart, cause error) {
	defer admission.Track(s.workAdmission)()
	defer start.finish()
	ctx := context.WithValue(s.ctx, queuedStartKey{}, start.row.ID)
	defer func() {
		if start.release != nil {
			start.release()
		}
	}()
	if start.row.Isolation == SubagentIsolationWorktree {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		if !s.bindQueuedIsolation(start, cancel) {
			return
		}
	}
	if cause == nil {
		cause = s.checkQueuedSubagent(ctx, start)
	}
	var result Subagent
	var err error
	if cause != nil {
		if errors.Is(cause, store.ErrSubagentNotFound) {
			return
		}
		result, err = s.failDelegation(ctx, &start.row, "", cause)
	} else {
		s.logger.InfoContext(ctx, "subagent.start.admitted", "subagent_id", start.row.ID,
			"parent_session_id", start.row.ParentSessionID, "waited", s.now().Sub(start.row.CreatedAt))
		result, err = s.launchDelegation(ctx, start.req, start.parent, &start.row, &start.opts, start.finish)
	}
	if err == nil && result.Status != store.SubagentStatusFailed {
		return
	}
	if err != nil {
		s.logError(ctx, "queued_start", err)
	}
	s.reportQueuedFailure(ctx, &start.row)
}

// The tool returned a reservation. Report a failed launch through the same wake as a failed turn.
func (s *subagentService) reportQueuedFailure(ctx context.Context, reserved *store.SessionSubagent) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), subagentFinalizeBudget)
	defer cancel()
	unlock := s.lock(reserved.ParentSessionID)
	row, err := s.store.GetSubagent(cleanup, reserved.WorkspaceID, reserved.ID)
	if err != nil {
		unlock()
		if !errors.Is(err, store.ErrSubagentNotFound) {
			s.logError(cleanup, "queued_failure", err)
		}
		return
	}
	if row.Status != store.SubagentStatusFailed || row.Result != nil || !row.CreatedAt.Equal(reserved.CreatedAt) {
		unlock()
		return
	}
	if row.Delivery == store.SubagentDeliveryNone {
		s.logError(cleanup, "queued_failure_delivery", s.planDelivery(cleanup, &row))
	}
	deleting := s.deletingDelivery(row.ID)
	if !deleting {
		s.logError(cleanup, "queued_failure_settlement", s.settleParent(cleanup, row.ParentSessionID))
	}
	unlock()
	if !deleting {
		s.propagateUnlinkedSettlement(ctx, &row)
	}
}

func (s *subagentService) checkQueuedSubagent(ctx context.Context, start *subagentStart) error {
	if err := s.starts.manager.checkSessionCreationAdmission(ctx); err != nil {
		return err
	}
	row, err := s.store.GetSubagent(ctx, start.row.WorkspaceID, start.row.ID)
	if err != nil {
		return err
	}
	if row.Status != store.SubagentStatusQueued || row.RequestFingerprint != start.row.RequestFingerprint ||
		row.ParentTurnID != start.row.ParentTurnID || !row.CreatedAt.Equal(start.row.CreatedAt) {
		return store.ErrSubagentNotFound
	}
	if row.Delivery == store.SubagentDeliveryDisposed {
		return ErrSubagentParentNotActive
	}
	_, err = s.delegationParent(ctx, start.req.Caller, &start.opts)
	return err
}

func (s *subagentService) delegationParent(
	ctx context.Context, caller SubagentCaller, opts *SpawnOpts,
) (subagentSnapshot, error) {
	if opts.queuedGrant == nil {
		return s.caller(ctx, caller)
	}
	parent, ok := s.starts.manager.Get(caller.SessionID)
	if !ok || !parent.permitsSubagentStart(opts) {
		return subagentSnapshot{}, ErrSubagentParentNotActive
	}
	snap, err := s.runtime.Snapshot(ctx, caller.SessionID)
	if err != nil {
		return subagentSnapshot{}, err
	}
	if snap.Info == nil || snap.Info.WorkspaceID != caller.WorkspaceID || snap.Info.State != StateActive {
		return subagentSnapshot{}, ErrSubagentParentNotActive
	}
	return snap, nil
}

func (s *subagentService) acceptSubagentStart(
	ctx context.Context, req SubagentRequest, row *store.SessionSubagent, start *subagentStart, queued bool,
) (Subagent, error) {
	if start.endWait != nil {
		defer start.endWait()
	}
	result := presentSubagent(row)
	if start.yield {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), subagentFinalizeBudget)
		defer cancel()
		if err := s.UpgradeWakePolicy(cleanup, row.ID); err != nil {
			return Subagent{}, err
		}
		return s.Get(cleanup, row.WorkspaceID, row.ID)
	}
	if !queued {
		var err error
		result, err = s.runSubagentStart(ctx, start)
		if err != nil || store.IsSubagentStatusTerminal(result.Status) {
			return result, err
		}
	}
	if req.Mode == SubagentModeWait {
		waited, err := s.wait(ctx, row, req.Timeout)
		waited.Warnings = result.Warnings
		return waited, err
	}
	return result, nil
}

func (q *subagentStartQueue) capacity() (admission.LoadSnapshot, int) {
	var load admission.LoadSnapshot
	if gate, ok := q.manager.workAdmission.(*admission.Gate); ok {
		load = gate.LoadSnapshot()
	}
	maxWorking := 0
	if load.Enabled && load.Supported {
		maxWorking = max(2, load.LogicalCPUs)
	}
	if q.slots.max > 0 && (maxWorking == 0 || q.slots.max < maxWorking) {
		maxWorking = q.slots.max
	}
	return load, maxWorking
}

// A parent waiting for a child still holds a slot. Leave one slot available for the child to start.
func (q *subagentStartQueue) trackWait(start *subagentStart, queued bool) {
	if start.req.Mode != SubagentModeWait {
		return
	}
	start.yield, start.endWait = q.trackParentWait(start.row.ParentSessionID, queued)
}

func (q *subagentStartQueue) trackParentWait(parent string, queued bool) (bool, func()) {
	_, capacity := q.capacity()
	if queued && capacity > 0 && q.waiting[parent] == 0 && len(q.waiting)+1 >= capacity {
		return true, nil
	}
	q.waiting[parent]++
	endWait := q.manager.TrackSlotWait(parent)
	return false, func() {
		endWait()
		q.mu.Lock()
		defer q.mu.Unlock()
		q.waiting[parent]--
		if q.waiting[parent] == 0 {
			delete(q.waiting, parent)
		}
	}
}

// A remote waiter already tracks its automatic slot. Join the local waiters only after takeover.
func (s *subagentService) waitForFallback(row *store.SessionSubagent, current *Subagent) (bool, func()) {
	if current.RemoteJSON != "" {
		return remoteSlotWait(current), nil
	}
	if row.RemoteJSON == "" || current.Status != store.SubagentStatusQueued || s.starts == nil {
		return false, nil
	}
	defer s.lock(row.ParentSessionID)()
	q := s.starts
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, start := range q.pending {
		if start.row.ID == row.ID && start.row.CreatedAt.Equal(row.CreatedAt) {
			return q.trackParentWait(row.ParentSessionID, true)
		}
	}
	return false, nil
}
