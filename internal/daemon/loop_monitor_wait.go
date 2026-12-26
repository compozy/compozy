package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/profiling"
)

const (
	monitorWaitStatusSettled = "settled"
	monitorWaitStatusFailed  = "failed"

	monitorWaitReasonLimit       = "monitor_wait_limit"
	monitorWaitReasonUnavailable = "monitor_unavailable"

	monitorWaitClaimedByKind = "monitor"
	monitorWaitReconcileTick = 15 * time.Second
)

// MonitorWaitCaps bounds simultaneous native monitor waits. Exceeding a cap fails
// the parked cell with a named cause instead of silently holding the run open.
type MonitorWaitCaps struct {
	MaxPerRun       int
	MaxPerWorkspace int
	MaxPerDaemon    int
}

func defaultMonitorWaitCaps() MonitorWaitCaps {
	return MonitorWaitCaps{MaxPerRun: 8, MaxPerWorkspace: 64, MaxPerDaemon: 256}
}

func (c MonitorWaitCaps) normalized() MonitorWaitCaps {
	if c.MaxPerRun <= 0 {
		c.MaxPerRun = 8
	}
	if c.MaxPerWorkspace <= 0 {
		c.MaxPerWorkspace = 64
	}
	if c.MaxPerDaemon <= 0 {
		c.MaxPerDaemon = 256
	}
	return c
}

// monitorWaitOutcome is the uniform envelope a settled wait resumes with. Exactly
// one kind-specific object accompanies it.
type monitorWaitOutcome struct {
	Kind        string                              `json:"kind"`
	Status      string                              `json:"status"`
	Reason      string                              `json:"reason"`
	ObservedAt  time.Time                           `json:"observed_at"`
	ElapsedMS   int64                               `json:"elapsed_ms"`
	Terminal    *monitorTerminalOutcome             `json:"terminal,omitempty"`
	PullRequest *contract.SessionPullRequestPayload `json:"pull_request,omitempty"`
	Session     *monitorSessionOutcome              `json:"session,omitempty"`
	Timer       *monitorTimerOutcome                `json:"timer,omitempty"`
}

type monitorTerminalOutcome struct {
	TerminalID string `json:"terminal_id"`
	ExitCode   *int   `json:"exit_code,omitempty"`
	Screen     string `json:"screen"`
	Untrusted  bool   `json:"untrusted"`
}

type monitorSessionOutcome struct {
	Until   string                 `json:"until"`
	States  []string               `json:"states"`
	Targets []monitorSessionTarget `json:"targets"`
}

type monitorSessionTarget struct {
	SessionID string `json:"session_id"`
	State     string `json:"state"`
	Matched   bool   `json:"matched"`
}

type monitorTimerOutcome struct {
	DelayMS int64 `json:"delay_ms"`
}

func failedMonitorWaitOutcome(kind, reason string) monitorWaitOutcome {
	return monitorWaitOutcome{Kind: kind, Status: monitorWaitStatusFailed, Reason: reason}
}

// monitorWaitTarget is one parked wait decoded into its observation request.
type monitorWaitTarget struct {
	WorkspaceID string
	ProfileID   string
	RunID       string
	NodeID      string
	Generation  int
	ItemIndex   int
	IssuedEpoch int64
	CreatedAt   time.Time
	Spec        dsl.MonitorWait
}

// MonitorWaiter observes one kind of external work until it settles.
type MonitorWaiter interface {
	Wait(context.Context, monitorWaitTarget) (monitorWaitOutcome, error)
}

type monitorWaitStore interface {
	ListParkedMonitorWaits(context.Context) ([]looppkg.ParkedMonitorWait, error)
	ResumeWait(context.Context, looppkg.WaitResumeMutation) (looppkg.WaitResumeResult, error)
}

type activeMonitorWait struct {
	cancel      context.CancelFunc
	workspaceID string
	runID       string
	token       uint64
}

// monitorWaitRunner owns daemon-native wait watchers. It starts one watcher per
// parked wait and resumes the cell once with the observation envelope.
type monitorWaitRunner struct {
	store     monitorWaitStore
	waiters   map[string]MonitorWaiter
	activator looppkg.CoordinatorRunActivator
	caps      MonitorWaitCaps
	now       func() time.Time
	logger    *slog.Logger

	mu     sync.Mutex
	active map[string]activeMonitorWait
	stop   context.CancelFunc
	done   chan struct{}
	token  uint64
	wg     sync.WaitGroup
}

func newMonitorWaitRunner(
	store monitorWaitStore,
	waiters map[string]MonitorWaiter,
	activator looppkg.CoordinatorRunActivator,
	caps MonitorWaitCaps,
	now func() time.Time,
	logger *slog.Logger,
) (*monitorWaitRunner, error) {
	if store == nil {
		return nil, errors.New("daemon: monitor wait runner requires a store")
	}
	if len(waiters) == 0 {
		return nil, errors.New("daemon: monitor wait runner requires waiters")
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &monitorWaitRunner{
		store: store, waiters: waiters, activator: activator, caps: caps.normalized(),
		now: now, logger: logger, active: map[string]activeMonitorWait{},
	}, nil
}

// Start reconciles immediately once the daemon is ready and then on every tick,
// so a restart re-arms parked waits without a second resume.
func (r *monitorWaitRunner) Start(ctx context.Context, ready <-chan struct{}) error {
	runCtx, cancel := context.WithCancel(ctx)
	r.mu.Lock()
	if r.stop != nil {
		r.mu.Unlock()
		cancel()
		return errors.New("daemon: monitor wait runner already started")
	}
	r.stop = cancel
	r.done = make(chan struct{})
	done := r.done
	r.mu.Unlock()
	go func() {
		defer close(done)
		if ready != nil {
			select {
			case <-ready:
			case <-runCtx.Done():
				return
			}
		}
		profiling.Do(runCtx, r.reconcileLogged, "operation", "monitor.reconcile")
		ticker := time.NewTicker(monitorWaitReconcileTick)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				profiling.Do(runCtx, r.reconcileLogged, "operation", "monitor.reconcile")
			}
		}
	}()
	return nil
}

// Shutdown cancels every watcher and waits for the reconcile loop to exit.
func (r *monitorWaitRunner) Shutdown(ctx context.Context) error {
	r.mu.Lock()
	stop := r.stop
	done := r.done
	r.mu.Unlock()
	if stop == nil {
		return nil
	}
	stop()
	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	watchersDone := make(chan struct{})
	go func() {
		r.wg.Wait()
		close(watchersDone)
	}()
	select {
	case <-watchersDone:
	case <-ctx.Done():
		return ctx.Err()
	}
	return nil
}

func (r *monitorWaitRunner) reconcileLogged(ctx context.Context) {
	if err := r.Reconcile(ctx); err != nil && ctx.Err() == nil {
		r.logger.Warn("daemon: reconcile monitor waits", "error", err)
	}
}

// Reconcile starts watchers for new parked waits, cancels watchers whose wait is
// no longer parked, and fails waits over the active caps with a named cause.
func (r *monitorWaitRunner) Reconcile(ctx context.Context) error {
	parked, err := r.store.ListParkedMonitorWaits(ctx)
	if err != nil {
		return err
	}
	desired := make(map[string]looppkg.ParkedMonitorWait, len(parked))
	for _, wait := range parked {
		desired[monitorWaitParkedKey(wait)] = wait
	}
	r.mu.Lock()
	for key, active := range r.active {
		if _, ok := desired[key]; !ok {
			active.cancel()
			delete(r.active, key)
		}
	}
	toStart := make([]monitorWaitStart, 0, len(parked))
	toLimit := make([]looppkg.ParkedMonitorWait, 0)
	for _, wait := range parked {
		key := monitorWaitParkedKey(wait)
		if _, ok := r.active[key]; ok {
			continue
		}
		if wait.NextEscalationAt != nil && !r.now().Before(*wait.NextEscalationAt) {
			continue // The expiry scanner owns a wait whose deadline already came.
		}
		if r.overCapLocked(wait) {
			toLimit = append(toLimit, wait)
			continue
		}
		watchCtx, cancel := context.WithCancel(ctx)
		r.token++
		start := monitorWaitStart{ctx: watchCtx, wait: wait, token: r.token, cancel: cancel}
		r.active[key] = activeMonitorWait{
			cancel: cancel, workspaceID: wait.WorkspaceID, runID: wait.LoopRunID, token: r.token,
		}
		toStart = append(toStart, start)
	}
	r.mu.Unlock()
	for _, start := range toStart {
		r.wg.Go(func() {
			// Release the child context once the observation and its admission finish, so completed
			// watchers do not accumulate under the daemon context.
			defer start.cancel()
			r.watch(start.ctx, start.wait, start.token)
		})
	}
	// Over-cap resumes activate a coordinator synchronously, so admitted watchers start first and
	// are not pushed past their deadline by that activation.
	for _, wait := range toLimit {
		r.resume(ctx, wait, failedMonitorWaitOutcome(monitorKindFor(wait), monitorWaitReasonLimit))
	}
	return nil
}

type monitorWaitStart struct {
	ctx    context.Context
	wait   looppkg.ParkedMonitorWait
	token  uint64
	cancel context.CancelFunc
}

func (r *monitorWaitRunner) overCapLocked(wait looppkg.ParkedMonitorWait) bool {
	perRun, perWorkspace, total := 0, 0, 0
	for _, active := range r.active {
		total++
		if active.workspaceID == wait.WorkspaceID {
			perWorkspace++
		}
		if active.workspaceID == wait.WorkspaceID && active.runID == wait.LoopRunID {
			perRun++
		}
	}
	return perRun >= r.caps.MaxPerRun || perWorkspace >= r.caps.MaxPerWorkspace ||
		total >= r.caps.MaxPerDaemon
}

func (r *monitorWaitRunner) watch(
	ctx context.Context,
	parked looppkg.ParkedMonitorWait,
	token uint64,
) {
	var spec dsl.MonitorWait
	if err := json.Unmarshal(parked.Spec, &spec); err != nil {
		r.finish(ctx, parked, token, failedMonitorWaitOutcome(monitorKindFor(parked), monitorWaitReasonUnavailable))
		return
	}
	waiter, ok := r.waiters[spec.Kind]
	if !ok {
		r.finish(ctx, parked, token, failedMonitorWaitOutcome(spec.Kind, monitorWaitReasonUnavailable))
		return
	}
	outcome, err := waiter.Wait(ctx, monitorWaitTarget{
		WorkspaceID: parked.WorkspaceID, ProfileID: parked.ProfileID, RunID: parked.LoopRunID,
		NodeID: parked.NodeID, Generation: parked.Generation, ItemIndex: parked.ItemIndex,
		IssuedEpoch: parked.IssuedEpoch, CreatedAt: parked.CreatedAt, Spec: spec,
	})
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		r.removeActive(monitorWaitParkedKey(parked), token)
		return
	}
	if err != nil {
		r.logger.Warn("daemon: monitor wait observation failed",
			"run_id", parked.LoopRunID, "node_id", parked.NodeID, "error", err)
		outcome = failedMonitorWaitOutcome(spec.Kind, monitorWaitReasonUnavailable)
	}
	if outcome.Kind == "" {
		outcome.Kind = spec.Kind
	}
	if outcome.ObservedAt.IsZero() {
		outcome.ObservedAt = r.now()
	}
	r.finish(ctx, parked, token, outcome)
}

func (r *monitorWaitRunner) finish(
	ctx context.Context,
	parked looppkg.ParkedMonitorWait,
	token uint64,
	outcome monitorWaitOutcome,
) {
	r.removeActive(monitorWaitParkedKey(parked), token)
	r.resume(ctx, parked, outcome)
}

func (r *monitorWaitRunner) removeActive(key string, token uint64) {
	r.mu.Lock()
	if active, ok := r.active[key]; ok && active.token == token {
		delete(r.active, key)
	}
	r.mu.Unlock()
}

// resume admits the observation exactly once. A lost claim is not an error: the
// expiry route or a duplicate watcher already resolved the cell.
func (r *monitorWaitRunner) resume(ctx context.Context, parked looppkg.ParkedMonitorWait, outcome monitorWaitOutcome) {
	if ctx.Err() != nil {
		return
	}
	if outcome.ObservedAt.IsZero() {
		outcome.ObservedAt = r.now()
	}
	// Measure from the persisted creation time so a re-armed wait reports the same elapsed origin.
	outcome.ElapsedMS = max(r.now().Sub(parked.CreatedAt).Milliseconds(), 0)
	payload, err := json.Marshal(outcome)
	if err != nil {
		r.logger.Error("daemon: marshal monitor wait outcome",
			"run_id", parked.LoopRunID, "node_id", parked.NodeID, "error", err)
		return
	}
	result, err := r.store.ResumeWait(ctx, looppkg.WaitResumeMutation{
		WorkspaceID: looppkg.WorkspaceID(parked.WorkspaceID),
		RunID:       looppkg.RunID(parked.LoopRunID),
		Generation:  parked.Generation,
		NodeID:      looppkg.NodeID(parked.NodeID),
		ItemIndex:   parked.ItemIndex,
		Payload:     payload, ClaimedByKind: monitorWaitClaimedByKind,
		ClaimedByID: parked.MonitorWaitIdentity(), AdmissionAttempts: 1, RequestedAt: r.now(),
	})
	if errors.Is(err, looppkg.ErrTransitionConflict) || errors.Is(err, looppkg.ErrInvalidTransition) {
		return
	}
	if err != nil {
		r.logger.Warn("daemon: resume monitor wait failed",
			"run_id", parked.LoopRunID, "node_id", parked.NodeID, "error", err)
		return
	}
	if !result.Won {
		return
	}
	r.logger.Info("daemon: monitor wait resumed",
		"run_id", parked.LoopRunID, "node_id", parked.NodeID, "kind", outcome.Kind,
		"status", outcome.Status, "reason", outcome.Reason)
	r.activate(ctx, result.Coordinator)
}

// activate starts the reserved coordinator now instead of waiting for the maintenance backstop.
func (r *monitorWaitRunner) activate(ctx context.Context, coordinator *execution.Execution) {
	if coordinator == nil || r.activator == nil {
		return
	}
	activationCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), execution.DefaultLeaseDuration)
	defer cancel()
	r.activator.ActivateCoordinatorRun(activationCtx, coordinator)
}

func monitorWaitParkedKey(wait looppkg.ParkedMonitorWait) string {
	return fmt.Sprintf("%s/%s", wait.WorkspaceID, wait.MonitorWaitIdentity())
}

func monitorKindFor(wait looppkg.ParkedMonitorWait) string {
	var spec dsl.MonitorWait
	if err := json.Unmarshal(wait.Spec, &spec); err != nil {
		return ""
	}
	return spec.Kind
}
