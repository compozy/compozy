package nativeapps

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

const (
	maxElements = 500
	maxSnapshot = 64 << 10
)

type Service struct {
	store     Store
	config    func() Config
	platform  string
	connected func(string, string) bool
	ticket    relayTicket
	queue     chan struct{}
	refusals  atomic.Uint64

	mu            sync.Mutex
	driver        Driver
	generation    chan struct{}
	epoch         uint64
	lastInput     time.Time
	active        *Activity
	activityUntil time.Time
	activityTimer *time.Timer
	notify        func(string)
	runs          map[string]desktopRun
	latest        *target
}

type target struct {
	scope                 Scope
	app, window, snapshot string
	pid                   int
	start                 string
	epoch                 uint64
}

func New(store Store, platform string, cfg func() Config, connected func(string, string) bool) *Service {
	return &Service{
		store:      store,
		platform:   platform,
		config:     cfg,
		connected:  connected,
		runs:       make(map[string]desktopRun),
		queue:      make(chan struct{}, 1),
		generation: make(chan struct{}),
	}
}

func (s *Service) Attach(d Driver) func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.driver != nil {
		return nil
	}
	s.driver = d
	s.invalidateLocked()
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.driver = nil
		s.invalidateLocked()
	}
}
func (s *Service) invalidateLocked() {
	s.epoch++
	s.clearActivityLocked()
	s.latest = nil
	close(s.generation)
	s.generation = make(chan struct{})
}

func (s *Service) PhysicalInput() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastInput = time.Now()
	s.refreshActivityLocked()
	// Keep only the fingerprint for an exact person-approved call. Normal input must match the new epoch.
	s.epoch++
	close(s.generation)
	s.generation = make(chan struct{})
}

func (s *Service) stopLocked() {
	s.invalidateLocked()
	if s.driver != nil {
		s.driver.Stop()
	}
}
func (s *Service) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
}

func (s *Service) stateLocked(a Scope) string {
	switch {
	case !s.config().Enabled:
		return StateOff
	case a.Remote:
		return stateRemoteSession
	case !s.supported():
		return stateUnsupportedPlatform
	case s.driver != nil:
		return StateReady
	case s.connected != nil && s.connected(a.ProfileID, ""):
		return stateDesktopAppUpdateRequired
	default:
		return "desktop_app_required"
	}
}

func (s *Service) Status(ctx context.Context, a Scope) Status {
	s.mu.Lock()
	d := s.driver
	status := Status{
		Enabled:  s.config().Enabled,
		Platform: s.platform,
		State:    s.stateLocked(a),
		Refusals: s.refusals.Load(),
	}
	s.mu.Unlock()
	if status.State == StateReady {
		s.readDriverStatus(ctx, d, a.Operator, &status)
	}
	if a.Operator && !a.Remote {
		s.mu.Lock()
		s.operatorStatusLocked(ctx, a.ProfileID, &status)
		s.mu.Unlock()
	}
	return status
}

func (s *Service) readDriverStatus(ctx context.Context, d Driver, operator bool, status *Status) {
	ctx, cancel := context.WithTimeout(ctx, s.config().ActionTimeout)
	defer cancel()
	reply, err := d.Exchange(ctx, Command{Op: OpStatus, QuietMS: s.config().OperatorQuiet.Milliseconds()})
	if err != nil || reply.Status == nil {
		status.State = stateDriverStopped
		return
	}
	info := reply.Status
	switch info.State {
	case StateReady, "permission_missing", stateDriverStopped, Active, stateDesktopAppUpdateRequired,
		stateUnsupportedPlatform, stateRemoteSession:
		status.State = info.State
	default:
		status.State = stateDriverStopped
	}
	if s.platform == macPlatform {
		status.Permissions = info.Permissions
	}
	if operator {
		status.Apps = info.Apps
		for i := range status.Apps {
			app := &status.Apps[i]
			app.Access = ""
			if reason := s.refusal(app.AppID); reason != "" {
				app.Refusal = reason
			}
		}
	}
}

func isWrite(op string) bool { return op == OpAct || op == OpOpen }

// Authorize runs after input hooks and before approval. Execute repeats it under the revocation lock.
func (s *Service) Authorize(ctx context.Context, a Scope, op string, in Input) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.authorizeLocked(ctx, a, op, in)
	if err != nil {
		s.refusals.Add(1)
	}
	return err
}

func validText(in Input) bool {
	if in.Text == nil {
		return in.Action != actionTypeText && in.Action != "set_value"
	}
	n := utf8.RuneCountInString(*in.Text)
	if in.Action == actionTypeText {
		return n > 0 && n <= 1000
	}
	return n <= 65536
}

func (s *Service) authorizeLocked(ctx context.Context, a Scope, op string, in Input) ([]App, error) {
	if a.Remote {
		return nil, Disabled(stateRemoteSession)
	}
	if op == OpStatus {
		return nil, nil
	}
	if err := s.validateLocked(a, op, in); err != nil {
		return nil, err
	}
	apps, err := s.permittedApps(ctx, a, op, in)
	if err != nil {
		return nil, err
	}
	if op != OpList {
		if state := s.stateLocked(a); state != StateReady {
			return nil, Disabled(state)
		}
	}
	if op != OpList && !a.Operator && !s.currentRunLocked(a) {
		held, err := s.store.NativeAppStopped(ctx, a.SessionID)
		if err != nil {
			return nil, Disabled("store_unavailable")
		}
		s.retireLocked(a.SessionID)
		s.runs[a.SessionID] = desktopRun{id: a.RunID, profileID: a.ProfileID, stopped: held}
	}
	if isWrite(op) && s.stoppedLocked(a) {
		return nil, stopped(nil)
	}
	return apps, nil
}

func (s *Service) validateLocked(a Scope, op string, in Input) error {
	if !s.config().Enabled {
		return Disabled(StateOff)
	}
	if !s.supported() {
		return Disabled(stateUnsupportedPlatform)
	}
	if op != OpList && s.refusal(in.AppID) != "" {
		return Denied()
	}
	if op != OpList && op != OpWindows && op != OpSnapshot && !isWrite(op) {
		return Denied()
	}
	if a.Operator && op != OpList && (op != OpWindows || a.AgentName == "") {
		return Denied()
	}
	if op == OpAct && !validText(in) {
		return Denied()
	}
	return nil
}

func (s *Service) permittedApps(ctx context.Context, a Scope, op string, in Input) ([]App, error) {
	rows, err := s.Grants(ctx, a)
	if err != nil {
		return nil, err
	}
	apps := make([]App, 0, len(rows))
	allowed := op == OpList
	for _, g := range rows {
		if s.refusal(g.AppID) != "" {
			continue
		}
		apps = append(apps, g.App)
		if g.AppID == in.AppID && (g.Access == "control" || g.Access == "read" && !isWrite(op)) {
			allowed = true
		}
	}
	if !allowed {
		return nil, Denied()
	}
	return apps, nil
}

func (s *Service) Execute(ctx context.Context, a Scope, op string, in Input) (Result, error) {
	if op == OpStatus && !a.Remote {
		status := s.Status(ctx, a)
		return Result{Status: &status}, nil
	}
	if op == OpList {
		if err := s.Authorize(ctx, a, op, in); err != nil {
			return Result{}, err
		}
		rows, err := s.Grants(ctx, a)
		return Result{Grants: rows}, err
	}
	generation, err := s.acquire(ctx, a, op, in)
	if err != nil {
		return Result{}, err
	}
	defer func() { <-s.queue }()
	ctx, cancel := context.WithTimeout(ctx, s.config().ActionTimeout)
	defer cancel()
	cmd, d, err := s.prepare(ctx, a, op, in, generation)
	if err != nil {
		s.refusals.Add(1)
		return Result{}, err
	}
	result, err := d.Exchange(ctx, cmd)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.finishActivityLocked(a)
	if err != nil && isWrite(op) {
		s.stopLocked()
	}
	if failure := s.outcomeLocked(a, cmd, &result, err, generation); failure != nil {
		s.refusals.Add(1)
		return Result{}, failure
	}
	if !a.Operator && !s.currentRunLocked(a) {
		if isWrite(op) {
			return Result{}, unknown()
		}
		return Result{}, stale()
	}
	if err := s.acceptSnapshot(a, cmd, &result); err != nil {
		return Result{}, err
	}
	return result, nil
}

func (s *Service) prepare(
	ctx context.Context,
	a Scope,
	op string,
	in Input,
	generation chan struct{},
) (Command, Driver, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !a.Operator && !s.currentRunLocked(a) {
		return Command{}, nil, Denied()
	}
	apps, err := s.authorizeLocked(ctx, a, op, in)
	if err != nil {
		return Command{}, nil, err
	}
	quiet := s.config().OperatorQuiet
	if generation != s.generation || isWrite(op) && time.Since(s.lastInput) < quiet {
		return Command{}, nil, interrupted(0, false)
	}
	var approvedEpoch *uint64
	if op == OpAct {
		if !s.latest.matches(a, in, s.epoch) {
			return Command{}, nil, stale()
		}
		if in.PersonApproved {
			approvedEpoch = new(s.latest.epoch)
		}
	}
	if isWrite(op) {
		s.latest = nil
	}
	s.beginActivityLocked(a, op, in, apps)
	deadline, _ := ctx.Deadline()
	return Command{
		ApprovedEpoch: approvedEpoch,
		DeadlineMS:    deadline.Add(-500 * time.Millisecond).UnixMilli(),
		Input:         in,
		Op:            op,
		Grants:        apps,
		QuietMS:       quiet.Milliseconds(),
		Epoch:         s.epoch,
		AgentName:     a.AgentName,
	}, s.driver, nil
}

func (t *target) matches(a Scope, in Input, epoch uint64) bool {
	return t != nil && t.scope == a && t.app == in.AppID && t.window == in.WindowID && t.snapshot == in.SnapshotID &&
		t.pid > 0 && t.start != "" && (t.epoch == epoch || in.PersonApproved)
}

func (s *Service) acceptSnapshot(a Scope, cmd Command, r *Result) error {
	if isWrite(cmd.Op) && r.Effect != "confirmed" {
		return unknown()
	}
	snap := r.Snapshot
	if snap == nil {
		if cmd.Op == OpSnapshot {
			return stale()
		}
		if cmd.Op == OpAct {
			return unknown()
		}
		return nil
	}
	if !cmd.IncludeImage {
		snap.Image = ""
	}
	raw, err := json.Marshal(snap)
	if err != nil || len(raw) > maxSnapshot || len(snap.Elements) > maxElements ||
		snap.AppID != cmd.AppID || snap.PID <= 0 || snap.ProcessStartedAt == "" || snap.WindowID == "" ||
		cmd.WindowID != "" && snap.WindowID != cmd.WindowID || snap.SnapshotID == "" || snap.Epoch != cmd.Epoch {
		if isWrite(cmd.Op) {
			return unknown()
		}
		return stale()
	}
	s.latest = &target{a, snap.AppID, snap.WindowID, snap.SnapshotID, snap.PID, snap.ProcessStartedAt, snap.Epoch}
	return nil
}

func driverError(e *Error) *Error {
	if e.Code == Active {
		sent := 0
		if e.Details != nil {
			sent = e.Details.CharactersSent
		}
		return interrupted(sent, e.EffectMayHaveCommitted)
	}
	if e.Reason == "action_timeout" {
		failure := Disabled("action_timeout")
		failure.Details = e.Details
		failure.EffectMayHaveCommitted = e.EffectMayHaveCommitted
		return failure
	}
	if e.EffectMayHaveCommitted {
		failure := unknown()
		failure.Details = e.Details
		return failure
	}
	switch e.Code {
	case Stale:
		return stale()
	case NotAllowed:
		return Denied()
	default:
		if slices.Contains(
			[]string{"permission_missing", stateDesktopAppUpdateRequired, "desktop_app_required",
				stateUnsupportedPlatform, stateRemoteSession},
			e.Reason,
		) {
			return Disabled(e.Reason)
		}
		return Disabled(stateDriverStopped)
	}
}

func Failure(err error) *Error {
	if e, ok := errors.AsType[*Error](err); ok {
		return e
	}
	return Disabled(stateDriverStopped)
}
