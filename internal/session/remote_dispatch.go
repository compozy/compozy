package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/store"
)

type RemoteDelegator interface {
	Begin(context.Context, *store.SessionSubagent, RemoteTarget) (store.SessionSubagent, bool, error)
	Dispatch(context.Context, string) error
	Cancel(context.Context, string, string) error
	Owns(context.Context, string) (bool, error)
}

// RemoteTarget is private launch state. Only the operator's choice enters the fingerprint.
type RemoteTarget struct {
	DecisionJSON    string
	Profile, Branch string
	ProjectSkills   []string
	Named           bool
	Request         SubagentRequest
	Prompt          string
}

type RemoteRoster interface {
	BindRemote(RemoteDelegator)
	RemoteChanged(context.Context, string)
	ScheduleLocal(context.Context, SubagentRequest, string, func() error) error
}

func (s *subagentService) BindRemote(d RemoteDelegator) { s.remote = d }

func (s *subagentService) RemoteChanged(ctx context.Context, id string) {
	row, err := s.store.GetSubagentByID(ctx, id)
	if err != nil {
		s.logError(ctx, "remote_subagent", err)
		return
	}
	if row.SettledAt == nil {
		s.publish(ctx, &row)
		s.runtime.PublishParent(ctx, row.ParentSessionID)
		return
	}
	s.publishTerminal(ctx, &row)
	s.logError(ctx, "remote_settle", s.settleParent(ctx, row.ParentSessionID))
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
