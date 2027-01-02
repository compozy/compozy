package session

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
)

type RemoteDelegator interface {
	Plan(context.Context, *store.SessionSubagent, *RemoteTarget) (DelegationPlan, error)
	Dispatch(context.Context, string) error
	Cancel(context.Context, string, string) error
	Owns(context.Context, string) (bool, error)
}

// A remote plan reserves the row and the journal together. A local plan hands its slot to the start queue.
type DelegationPlan struct {
	Reserve func(context.Context, *SubagentPermissionNarrowing) (store.SessionSubagent, bool, error)
	BaseRef string
	Slot    SlotGrant
	Limit   int
	Release func() error
}

// RemoteTarget is private launch state. Only the operator's choice enters the fingerprint.
type RemoteTarget struct {
	DecisionJSON    string
	Reach           func(string) bool
	Local           store.ComputerPlacement
	Profile, Branch string
	ProjectSkills   []string
	Named           bool
	Request         SubagentRequest
	Prompt          string
}

type RemoteRoster interface {
	PublishRemotePart(context.Context, string, func() error) error
	RemoteUpdated(context.Context, *store.SessionSubagent)
	RemoteResultLimit(context.Context, string) (int, error)
	ReleaseRemoteInput(context.Context, *store.SourceDelegation, string, string) (bool, error)
	BindRemote(RemoteDelegator)
	RemoteChanged(context.Context, *store.SessionSubagent)
	ScheduleLocal(context.Context, SubagentRequest, string, func() (*store.SessionSubagent, error)) error
}

func (s *subagentService) BindRemote(d RemoteDelegator) { s.remote = d }

func (s *subagentService) RemoteChanged(ctx context.Context, saved *store.SessionSubagent) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), subagentFinalizeBudget)
	defer cancel()
	if saved.Status != store.SubagentStatusQueued {
		defer s.forgetFallback(saved.ID, saved.CreatedAt)
	}
	unlock, err := s.lockContext(ctx, saved.ParentSessionID)
	if err != nil {
		s.deferRemoteTerminal(ctx, saved, err)
		return
	}
	defer unlock()
	row, err := s.store.GetSubagentByID(ctx, saved.ID)
	if errors.Is(err, store.ErrSubagentNotFound) {
		return
	}
	if err != nil {
		s.deferRemoteTerminal(ctx, saved, err)
		return
	}
	if row.ParentSessionID != saved.ParentSessionID || !row.CreatedAt.Equal(saved.CreatedAt) || row.RemoteJSON == "" ||
		(row.SettledAt == nil) != (saved.SettledAt == nil) ||
		(row.SettledAt != nil && !row.SettledAt.Equal(*saved.SettledAt)) {
		return
	}
	if row.SettledAt == nil {
		s.publish(ctx, &row)
		s.runtime.PublishParent(ctx, row.ParentSessionID)
		return
	}
	s.publishTerminal(ctx, &row)
	if row.Delivery == store.SubagentDeliveryPending {
		if err := s.planDelivery(ctx, &row); err != nil {
			s.logError(ctx, "remote_delivery", err)
			return
		}
	}
	s.logError(ctx, "remote_settle", s.settleParent(ctx, row.ParentSessionID))
}

// Keep only the identity of a committed result until the parent wake retry can read it.
type remoteTerminal struct {
	created, settled time.Time
}

func (s *subagentService) deferRemoteTerminal(ctx context.Context, row *store.SessionSubagent, err error) {
	s.logError(ctx, "remote_subagent", err)
	if row.SettledAt == nil {
		return
	}
	s.retryRemoteResult(row.ParentSessionID, row.ID, remoteTerminal{row.CreatedAt, *row.SettledAt})
}

func (s *subagentService) retryRemoteResult(parent, id string, saved remoteTerminal) {
	s.mu.Lock()
	if s.remoteTerminals == nil {
		s.remoteTerminals = make(map[string]map[string]remoteTerminal)
	}
	if s.remoteTerminals[parent] == nil {
		s.remoteTerminals[parent] = make(map[string]remoteTerminal)
	}
	s.remoteTerminals[parent][id] = saved
	s.mu.Unlock()
	s.retryFailedWake(parent)
}

// The parent lock protects publication and the next wake claim. A deleted or reused ID has no event to replay.
func (s *subagentService) retryRemoteTerminals(ctx context.Context, parent string) bool {
	published := false
	s.mu.Lock()
	results := s.remoteTerminals[parent]
	delete(s.remoteTerminals, parent)
	s.mu.Unlock()
	for id, saved := range results {
		row, err := s.store.GetSubagentByID(ctx, id)
		if errors.Is(err, store.ErrSubagentNotFound) {
			continue
		}
		if err != nil {
			s.logError(ctx, "remote_subagent", err)
			s.retryRemoteResult(parent, id, saved)
			continue
		}
		if row.ParentSessionID == parent && row.RemoteJSON != "" && row.CreatedAt.Equal(saved.created) &&
			row.SettledAt != nil && row.SettledAt.Equal(saved.settled) {
			s.publishTerminal(ctx, &row)
			published = true
		}
	}
	return published
}

// A remote attempt can return to the local queue only in the runtime that authorized it.
type localFallback struct {
	grant   *subagentStartGrant
	created time.Time
}

func (s *subagentService) forgetFallback(id string, created time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if saved, ok := s.fallbacks[id]; ok && saved.created.Equal(created) {
		delete(s.fallbacks, id)
	}
}

// ScheduleLocal transfers ownership under the parent lock before the queue sees the row.
func (s *subagentService) ScheduleLocal(
	ctx context.Context,
	req SubagentRequest,
	id string,
	detach func() (*store.SessionSubagent, error),
) error {
	unlock := s.lock(req.Caller.SessionID)
	defer unlock()
	s.mu.Lock()
	fallback := s.fallbacks[id]
	s.mu.Unlock()
	if fallback.grant == nil || s.inFlight(id) {
		return ErrSubagentParentNotActive
	}
	opts := &SpawnOpts{ParentTurnID: req.Caller.TurnID, queuedGrant: fallback.grant}
	snap, err := s.delegationParent(ctx, req.Caller, opts)
	if err != nil {
		return err
	}
	resolution, err := s.resolveDelegationTarget(ctx, snap.Info, req)
	if err != nil {
		return err
	}
	row, err := detach()
	if err != nil {
		return err
	}
	// From this point the journal can only cancel earlier attempts. Every outcome belongs to the queue.
	s.forgetFallback(id, fallback.created)
	if row.PendingTask != nil {
		req.Task = *row.PendingTask
	}
	start := s.prepareDelegationStart(ctx, &req, snap.Info, row, &resolution)
	start.opts.queuedGrant = fallback.grant
	start.opts.resolvedParentAuthority = nil
	if start.opts.Permissions == "" {
		start.opts.Permissions = resolution.limit
	}
	s.mu.Lock()
	s.flights[id].grant = fallback.grant
	s.mu.Unlock()
	queued, err := s.scheduleSubagent(ctx, start, resolution.limit)
	if err != nil && start.reservation.grant.ID == "" {
		if slot, ok := ctx.Value(subagentSlotKey{}).(subagentReservation); ok {
			err = errors.Join(err, s.starts.manager.ReleaseSlot(slot.grant.Owner, slot.grant.ID))
		}
	}
	if !queued {
		s.launch(func() { s.runQueuedSubagent(start, err) })
	}
	return nil
}

func (s *subagentService) acceptRemote(
	ctx context.Context,
	req *SubagentRequest,
	row *store.SessionSubagent,
) (Subagent, error) {
	s.publish(ctx, row)
	s.runtime.PublishParent(ctx, row.ParentSessionID)
	s.launch(func() {
		if err := s.remote.Dispatch(s.ctx, row.ID); err != nil && !errors.Is(err, context.Canceled) {
			s.logError(s.ctx, "remote_dispatch", err)
		}
	})
	if req.Mode != SubagentModeWait {
		return presentSubagent(row), nil
	}
	if s.starts != nil {
		defer s.starts.manager.TrackSlotWait(row.ParentSessionID)()
	}
	return s.wait(ctx, row, req.Timeout)
}

// The journal owns cancellation until the target acknowledges it.
func (s *subagentService) requestRemoteStop(ctx context.Context, row *store.SessionSubagent, reason string) error {
	if row.RemoteJSON == "" || store.IsSubagentStatusTerminal(row.Status) {
		return nil
	}
	if s.remote == nil {
		return ErrSubagentTargetUnavailable
	}
	if err := s.remote.Cancel(ctx, row.ID, reason); err != nil {
		return err
	}
	s.forgetFallback(row.ID, row.CreatedAt)
	return nil
}

func (s *subagentService) stopRemoteRows(ctx context.Context, rows []store.SessionSubagent) error {
	var result error
	for i := range rows {
		if rows[i].RemoteJSON != "" {
			result = errors.Join(result, s.requestRemoteStop(ctx, &rows[i], "parent_stopped"))
		}
	}
	return result
}

func remoteSlotWait(row *Subagent) bool {
	if row.RemoteJSON == "" || store.IsSubagentStatusTerminal(row.Status) {
		return false
	}
	var state struct {
		WaitingFor string `json:"waiting_for"`
	}
	return json.Unmarshal([]byte(row.RemoteJSON), &state) == nil && state.WaitingFor == "slot"
}

// Serializing cleanup with admission prevents an old journal from deleting a replacement pack.
func (s *subagentService) ReleaseRemoteInput(
	ctx context.Context,
	j *store.SourceDelegation,
	parent, created string,
) (bool, error) {
	unlock, err := s.lockContext(ctx, parent)
	if err != nil {
		return false, err
	}
	defer unlock()
	row, err := s.store.GetSubagentByID(ctx, j.SubagentID)
	if errors.Is(err, store.ErrSubagentNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if row.ParentSessionID != parent || store.FormatTimestamp(row.CreatedAt) != created {
		return true, nil
	}
	if row.RemoteJSON == "" {
		return row.WorktreeState().ID != "" || row.SettledAt != nil, nil
	}
	if row.FilesJSON != "" {
		if err := s.deletePack(row.ID, false); err != nil {
			return false, err
		}
	}
	return true, nil
}

const delegationLockPrefix = "delegation:"

// Keep only the request lock during a probe. Other children and stops can still take the parent lock.
func (s *subagentService) lockAdmission(ctx context.Context, parent, id string) (*subagentParentLock, func(), error) {
	done, err := s.lockContext(ctx, delegationLockPrefix+id)
	if err != nil {
		return nil, nil, err
	}
	lock, release := s.retainParentLock(parent)
	if err := lock.mu.LockContext(ctx); err != nil {
		release()
		done()
		return nil, nil, err
	}
	return lock, func() { lock.mu.Unlock(); release(); done() }, nil
}

func (s *subagentService) reserveWithFiles(
	ctx context.Context, req *SubagentRequest, snap subagentSnapshot, resolution *subagentResolution,
	fingerprint string, parent *subagentParentLock,
) (store.SessionSubagent, bool, error) {
	depth, err := s.depth(ctx, snap.Info)
	if err != nil {
		return store.SessionSubagent{}, false, err
	}
	id := subagentID(req.Caller.SessionID, req.IdempotencyKey)
	if err := s.prepareFiles(ctx, req, snap, resolution.authority, id); err != nil {
		return store.SessionSubagent{}, false, err
	}
	row := s.delegationRow(*req, resolution.target, depth, fingerprint)
	saved, created, err := s.reservePlacement(ctx, req, row, resolution, parent)
	if err != nil && req.fileManifest != "" {
		s.removeFiles(ctx, id, true)
	}
	if (err != nil || !created) && resolution.plan.Release != nil {
		err = errors.Join(err, resolution.plan.Release())
	}
	return saved, created, err
}

func (s *subagentService) reservePlacement(ctx context.Context, req *SubagentRequest, row *store.SessionSubagent,
	resolution *subagentResolution, parent *subagentParentLock) (store.SessionSubagent, bool, error) {
	if req.Place == nil && req.Remote == nil {
		return s.store.ReserveSubagent(ctx, row)
	}
	parent.mu.Unlock()
	plan, err := s.planDelegation(ctx, req, row, resolution)
	parent.mu.Lock()
	resolution.plan = plan
	if err != nil {
		return store.SessionSubagent{}, false, err
	}
	snap, err := s.caller(ctx, req.Caller)
	if err != nil {
		return store.SessionSubagent{}, false, err
	}
	if plan.Reserve != nil {
		return s.reserveRemote(ctx, row, snap.Info, resolution, req.Narrowing)
	}
	if plan.BaseRef != "" {
		req.BaseRef = plan.BaseRef
	}
	return s.store.ReserveSubagent(ctx, row)
}

func (s *subagentService) reserveRemote(ctx context.Context, row *store.SessionSubagent, info *Info,
	resolution *subagentResolution, narrowing *SubagentPermissionNarrowing) (store.SessionSubagent, bool, error) {
	parent, ok := s.starts.manager.Get(row.ParentSessionID)
	if !ok || !parent.permitsSubagentStart(&SpawnOpts{ParentTurnID: row.ParentTurnID}) {
		return store.SessionSubagent{}, false, ErrSubagentParentNotActive
	}
	grant := newSubagentStartGrant(parent, info, resolution.authority)
	saved, created, err := resolution.plan.Reserve(ctx, narrowing)
	if err == nil && created {
		s.mu.Lock()
		if s.fallbacks == nil {
			s.fallbacks = make(map[string]localFallback)
		}
		s.fallbacks[saved.ID] = localFallback{grant: grant, created: saved.CreatedAt}
		s.mu.Unlock()
	}
	return saved, created, err
}

func (s *subagentService) planDelegation(ctx context.Context, req *SubagentRequest, row *store.SessionSubagent,
	resolution *subagentResolution) (DelegationPlan, error) {
	if place := req.Place; place != nil {
		req.Place = nil
		if err := place(ctx, req); err != nil {
			return DelegationPlan{}, err
		}
	}
	if req.Remote == nil {
		return DelegationPlan{}, nil
	}
	to := *req.Remote
	req.Remote = nil
	if to.Local.Reason != "" {
		raw, err := json.Marshal(to.Local)
		row.PlacementJSON = string(raw)
		return DelegationPlan{}, err
	}
	if s.remote == nil {
		return DelegationPlan{}, ErrSubagentTargetUnavailable
	}
	to.Request = *req
	to.Request.PermissionMode = cmp.Or(resolution.mode, resolution.limit)
	to.Request.Target = resolution.target
	to.Prompt = s.firstPrompt(ctx, row, req.Task)
	plan, err := s.remote.Plan(ctx, row, &to)
	if err != nil || plan.Reserve == nil {
		return plan, err
	}
	err = s.checkRemoteSpawn(ctx, req, row, resolution)
	if !errors.Is(err, errSpawnRequiresLocal) {
		return plan, err
	}
	if to.Named {
		return plan, ErrSubagentCapabilityDenied
	}
	// A replacement agent or a local folder restriction requires the ordinary launch checks.
	if plan.Release != nil {
		if err := plan.Release(); err != nil {
			return DelegationPlan{}, err
		}
	}
	raw, err := json.Marshal(store.ComputerPlacement{Reason: "not_permitted", StartingCommit: plan.BaseRef})
	row.PlacementJSON = string(raw)
	return DelegationPlan{BaseRef: plan.BaseRef}, err
}

// Transfer the prior pin to the flight while the caller holds the parent lock.
func (s *subagentService) scheduleReservedDelegation(
	ctx context.Context, req *SubagentRequest, parent *Info, row *store.SessionSubagent,
	resolution *subagentResolution, release func(),
) (*subagentStart, bool, error) {
	if plan := resolution.plan; plan.Slot.ID != "" {
		ctx = WithSubagentSlot(ctx, plan.Slot, plan.Limit)
	}
	start := s.prepareDelegationStart(ctx, req, parent, row, resolution)
	finish := start.finish
	start.finish = func() { release(); finish() }
	queued, err := s.scheduleSubagent(ctx, start, resolution.limit)
	if err != nil && resolution.plan.Release != nil && start.reservation.grant.ID == "" {
		err = errors.Join(err, resolution.plan.Release())
	}
	return start, queued, err
}
