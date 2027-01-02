package terminal

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/retry"
)

const secretLaunchReason = "secret"

type continuity struct {
	relaunchPolicy RelaunchPolicy
	cancelRelaunch context.CancelFunc
	relaunchDone   chan struct{}
	records        RecordStore
	instance       string
	stopping       atomic.Bool
	captureOnce    sync.Once
	scan           func(context.Context) (procutil.ProcessSnapshot, error)
}

func WithRecordStore(store RecordStore) Option {
	return func(m *Service) error {
		if store == nil {
			return errors.New("terminal: record store is required")
		}
		m.records = store
		m.instance = rand.Text()
		m.scan = procutil.ScanProcessesForExit
		return nil
	}
}

// Only caller inputs belong here. A ProcSpec can contain expanded credentials.
type launchRequest struct {
	RestartableSet bool `json:"restartable_set,omitempty"`
	restartable    bool
	ready          *ReadyCheck
	automatic      bool
	digest         string
	Argv           []string                  `json:"argv"`
	Env            map[string]string         `json:"env,omitempty"`
	Credentials    []credential.FieldBinding `json:"credentials,omitempty"`
	Shell          bool                      `json:"shell,omitempty"`
	Visible        bool                      `json:"visible,omitempty"`
}

func secretEnvironment(env map[string]string) bool {
	for k, v := range env {
		if redact.IsSecretName(k) || redact.String(k) != k || redact.String(v) != v ||
			redact.ContainsRegisteredSecret(v) {
			return true
		}
	}
	return false
}

func (r *Record) setLaunch(req launchRequest, declared map[string]string) {
	argv := diagnostics.RedactArgs(req.Argv)
	r.Command = redact.String(strings.Join(argv, " "))
	r.LaunchJSON = ""
	if !slices.Equal(argv, req.Argv) || r.Command != strings.Join(req.Argv, " ") || secretEnvironment(req.Env) ||
		secretEnvironment(declared) ||
		redact.String(r.Cwd) != r.Cwd ||
		redact.String(r.WorktreeID) != r.WorktreeID {
		r.Cwd = redact.String(r.Cwd)
		r.WorktreeID = redact.String(r.WorktreeID)
		r.NotRunnableReason = secretLaunchReason
		return
	}
	encoded, err := json.Marshal(req)
	if err != nil || redact.ContainsRegisteredSecret(string(encoded)) {
		r.NotRunnableReason = secretLaunchReason
		return
	}
	r.LaunchJSON = string(encoded)
}

func (m *Service) execTerminalID(previous *Record) (ID, error) {
	if previous != nil {
		return previous.ID, nil
	}
	return newTerminalID(m.entropy)
}

func (m *Service) execOwner(ctx context.Context, request *ExecRequest) *Owner {
	if request.previous != nil {
		return request.previous.owner()
	}
	if m.records == nil {
		return nil
	}
	return m.agentOwner(ctx, request.WS, request.Actor)
}

func (m *Service) reserveRecord(
	ctx context.Context,
	info *Info,
	previous *Record,
	worktree string,
	req launchRequest,
	spec ProcSpec,
) (*Record, error) {
	info.Run = 1
	info.Title = redact.String(info.Title)
	info.Shell = redact.String(info.Shell)
	if m.records == nil {
		if req.restartable {
			return nil, ErrServiceUnavailable
		}
		return nil, nil
	}
	if m.stopping.Load() {
		return nil, ErrShuttingDown
	}
	r := &Record{
		Restartable: req.restartable, Ready: req.ready, ApprovedDigest: req.digest,
		OwnerKind:  "operator",
		WorktreeID: worktree,
		Mode:       info.Mode,
		Title:      info.Title,
		Shell:      info.Shell,
		Cwd:        info.Cwd,
		Cols:       spec.Cols,
		Rows:       spec.Rows,
		InstanceID: m.instance,
		State:      Launching,
		StartedAt:  info.CreatedAt,
	}
	r.setOwner(info.Owner)
	req.RestartableSet = req.restartable || previous != nil && previous.RestartableSet
	r.RestartableSet, info.RestartableSet = req.RestartableSet, req.RestartableSet
	r.setLaunch(req, spec.Env)
	if req.restartable && r.NotRunnableReason != "" {
		return nil, restartSecret()
	}
	if req.automatic {
		r.startAttempt(*previous)
	}
	info.Restartable, info.Relaunch = r.Restartable, r.Relaunch
	if req.Shell {
		r.Command = ""
	}
	if err := r.nextRun(info, previous); err != nil {
		return nil, err
	}
	r.RunRef = info.ref()
	r.SeqLimit = r.SeqBase + SequenceBlock
	if err := m.records.ReserveTerminalRun(ctx, *r); err != nil {
		typed, ok := errors.AsType[*Error](err)
		if req.restartable || previous != nil || ctx.Err() != nil || ok && typed.Code == ErrorCodeRunChanged {
			return nil, err
		}
		m.logger.Warn("terminal: cannot reserve the run", "terminal_id", info.ID)
		return nil, nil
	}
	if m.stopping.Load() {
		m.failRecord(ctx, r, false)
		return nil, ErrShuttingDown
	}
	return r, nil
}

func (i Info) ref() RunRef {
	return RunRef{ID: i.ID, Run: i.Run, WorkspaceID: i.WS, ProfileID: i.ProfileID}
}

func (s *session) activateRecord(ctx context.Context) {
	r := s.record
	if r == nil {
		return
	}
	change := RunChange{PID: s.proc.PID(), ProcessStartedAt: s.proc.StartedAt(), KernelToken: processToken(s.proc)}
	ok, err := s.manager.records.AdvanceTerminalRun(ctx, r.RunRef, Launching, Live, change)
	if err != nil || !ok {
		s.manager.logger.Warn("terminal: cannot record the process identity", "terminal_id", r.ID)
		return
	}
	r.PID, r.ProcessStartedAt, r.KernelToken = change.PID, change.ProcessStartedAt, change.KernelToken
	r.State = Live
	r.LaunchJSON = ""
}

func (m *Service) failRecord(ctx context.Context, r *Record, started bool) {
	if r == nil {
		return
	}
	m.releaseRecord(ctx, r, RunChange{Reason: DidNotStart, ProcessStarted: started, At: m.now()})
}

func (m *Service) releaseRecord(ctx context.Context, r *Record, change RunChange) {
	var to RunState
	if change.Reason == DidNotStart && r.Run > 1 {
		to = EndedState
		if r.Relaunch != nil && r.Relaunch.State == RelaunchStarting {
			reason := startFailedReason
			if r.State == Live {
				reason = "exited_before_ready"
			} else if change.ProcessStarted {
				reason = previousUncertain
			}
			m.logger.WarnContext(
				ctx,
				"terminal: automatic start failed",
				"terminal_id",
				r.ID,
				"run",
				r.Run,
				"reason",
				reason,
			)
		}
	}
	cleanup, cancel := boundedCleanupContext(ctx, processCleanupTimeout)
	defer cancel()
	if _, err := m.records.AdvanceTerminalRun(cleanup, r.RunRef, r.State, to, change); err != nil {
		m.logger.Warn("terminal: cannot release the run", "terminal_id", r.ID, "error", err)
	}
}

func (s *session) finishRecord(ctx context.Context, failed bool) {
	if s.record == nil {
		return
	}
	if s.manager.stopping.Load() {
		s.restartEnded.Store(true)
		return
	}
	if failed {
		s.manager.failRecord(ctx, s.record, true)
		return
	}
	s.manager.releaseRecord(ctx, s.record, RunChange{})
}

func (s *session) endCause() string {
	if s.restartEnded.Load() {
		return "restart"
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closeReason != "" {
		return "closed"
	}
	return terminalStateExited
}

// streamMu serializes the reservation with all consumers of the next output frame.
func (s *session) reserveOutput(n uint64) bool {
	r := s.record
	if r == nil {
		return true
	}
	_, next := s.ring.Bounds()
	if next+n < r.SeqLimit {
		return true
	}
	if r.SeqLimit >= SequenceLimit {
		return false
	}
	limit := r.SeqLimit + SequenceBlock
	// Keep this frame until the store commits the block. A stale run cannot publish it.
	backoff := retry.Exponential(
		retry.ExponentialConfig{BaseDelay: 10 * time.Millisecond, MaxDelay: 200 * time.Millisecond},
	)
	var delay time.Duration
	for !s.drainExpired.Load() && !s.manager.stopping.Load() {
		ok, err := s.manager.records.AdvanceTerminalRun(s.ctx, r.RunRef, Live, Live, RunChange{SeqLimit: limit})
		if err == nil {
			if !ok {
				s.manager.logger.Warn("terminal: output sequence no longer matches the live run",
					"terminal_id", r.ID, "run", r.Run, "limit", r.SeqLimit)
				return false
			}
			r.SeqLimit = limit
			return true
		}
		if delay == 0 {
			s.manager.logger.Warn(
				"terminal: cannot reserve output sequence",
				"terminal_id",
				r.ID,
				"run",
				r.Run,
				"error",
				err,
			)
		}
		delay = backoff(retry.DelayInput{Previous: delay, Err: err})
		if retry.Wait(s.ctx, delay) != nil {
			return false
		}
	}
	return false
}

func (r *Record) startAttempt(previous Record) {
	r.Window = &RelaunchWindow{LostAt: previous.Window.LostAt}
	r.Window.Attempts, r.Window.FirstAttempt = previous.Window.Attempts+1, previous.Window.FirstAttempt
	if r.Window.FirstAttempt.IsZero() || r.StartedAt.Sub(r.Window.FirstAttempt) >= 10*time.Minute {
		r.Window.Attempts, r.Window.FirstAttempt = 1, r.StartedAt
	}
	r.Relaunch = &RelaunchInfo{State: RelaunchStarting}
	if r.Ready != nil {
		r.Relaunch.Port = r.Ready.Port
	}
}

func (s *session) saveAttempt(info Info) Info {
	ctx, cancel := boundedCleanupContext(s.ctx, processCleanupTimeout)
	defer cancel()
	s.manager.saveRestartTail(ctx, s, s.record.RunRef)
	if row, err := s.manager.lookupRecord(ctx, s.record.RunRef, false); err == nil && row.Run == info.Run {
		// The journal needs the live identity and exit. The saved record only describes recovery.
		info.Relaunch, info.Ended = row.Relaunch, row.info().Ended
	}
	return info
}

func (r *Record) setOwner(o *Owner) {
	if o != nil {
		r.SessionID, r.HomeSessionID = o.SessionID, o.HomeSessionID
		switch o.OpenedBy {
		case ActorKindRemoteAgent:
			r.OwnerKind, r.OwnerRef = remoteOwnerKind, o.senderKey
		case ActorKindAgent:
			r.OwnerKind, r.OwnerRef = sessionOwnerKind, o.SessionID
		}
	}
}

func (r *Record) nextRun(info *Info, previous *Record) error {
	if previous != nil {
		if r.NotRunnableReason != "" {
			return unavailableRun(r.NotRunnableReason)
		}
		if previous.Cwd != r.Cwd || previous.WorkspaceID != info.WS || previous.ProfileID != info.ProfileID ||
			previous.WorktreeID != r.WorktreeID {
			return unavailableRun(scopeChangedReason)
		}
		info.Run = previous.Run + 1
		r.SeqBase = previous.SeqLimit
		r.OutputRun = previous.OutputRun
	}
	return nil
}
