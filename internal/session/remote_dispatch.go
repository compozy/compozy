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
	Reserve func(context.Context) (store.SessionSubagent, bool, error)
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
	ScheduleLocal(context.Context, SubagentRequest, string, func() error) error
}

func (s *subagentService) BindRemote(d RemoteDelegator) { s.remote = d }

func (s *subagentService) RemoteChanged(ctx context.Context, saved *store.SessionSubagent) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), subagentFinalizeBudget)
	defer cancel()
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

// ScheduleLocal transfers ownership under the parent lock before the queue sees the row.
func (s *subagentService) ScheduleLocal(
	ctx context.Context,
	req SubagentRequest,
	id string,
	detach func() error,
) error {
	unlock := s.lock(req.Caller.SessionID)
	defer unlock()
	snap, err := s.runtime.Snapshot(ctx, req.Caller.SessionID)
	if err != nil {
		return err
	}
	if snap.Info == nil || snap.Info.State != StateActive {
		return ErrSubagentParentNotActive
	}
	resolution, err := s.resolveDelegationTarget(ctx, snap.Info, req)
	if err != nil {
		return err
	}
	if err := detach(); err != nil {
		return err
	}
	row, err := s.store.GetSubagentByID(ctx, id)
	if err != nil {
		return err
	}
	if row.Status != store.SubagentStatusQueued || row.RemoteJSON != "" || s.inFlight(id) {
		return store.ErrDelegationConflict
	}
	req.Mode = SubagentModeAsync
	if row.PendingTask != nil {
		req.Task = *row.PendingTask
	}
	start := s.prepareDelegationStart(ctx, &req, snap.Info, &row, &resolution)
	queued, err := s.scheduleSubagent(ctx, start, resolution.limit)
	if err != nil {
		if slot, ok := ctx.Value(subagentSlotKey{}).(subagentReservation); ok && start.reservation.grant.ID == "" {
			err = errors.Join(err, s.starts.manager.ReleaseSlot(slot.grant.Owner, slot.grant.ID))
		}
		start.finish()
		s.launch(func() {
			_, failure := s.failDelegation(s.ctx, &row, "", err)
			s.logError(s.ctx, "local_fallback", failure)
		})
		return nil
	}
	if !queued {
		s.launch(
			func() { _, failure := s.runSubagentStart(s.ctx, start); s.logError(s.ctx, "local_fallback", failure) },
		)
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
	return s.remote.Cancel(ctx, row.ID, reason)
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
	depth, err := s.depth(ctx, req.Caller.SessionID)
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
	if err != nil {
		return store.SessionSubagent{}, false, err
	}
	resolution.plan = plan
	if _, err := s.caller(ctx, req.Caller); err != nil {
		return store.SessionSubagent{}, false, err
	}
	if plan.Reserve != nil {
		return plan.Reserve(ctx)
	}
	if plan.BaseRef != "" {
		req.BaseRef = plan.BaseRef
	}
	return s.store.ReserveSubagent(ctx, row)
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
	return s.remote.Plan(ctx, row, &to)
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
