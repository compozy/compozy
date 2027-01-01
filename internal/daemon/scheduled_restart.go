package daemon

import (
	"context"
	"errors"
	"sync"
	"time"
	"uuid"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/tools"
)

const (
	typingGrace           = 2 * time.Minute
	scheduleWaiting       = "waiting"
	scheduleAsking        = "asking"
	scheduleApplying      = "applying"
	scheduleApplied       = "applied"
	scheduleFailed        = "failed"
	scheduleCanceled      = "canceled"
	scheduleSuperseded    = "superseded"
	scheduleRestartAction = "restart"
	scheduleUpdateAction  = "update"
	swapCommitted         = "committed"
	swapRefused           = "refused"
	swapPreflight         = "preflight"
)

// Count the union of typing intervals across all terminals. Idle gaps cost no time.
type typingBudget struct {
	mu         sync.Mutex
	id         string
	start, end time.Time
	used       time.Duration
}

func (b *typingBudget) wait(row *store.ScheduledRestart, now, last time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.id != row.ID {
		b.id, b.start, b.end, b.used = row.ID, time.Time{}, time.Time{}, 0
	}
	until := last.Add(typingGrace)
	if !until.After(row.RequestedAt) {
		return false
	}
	if last.After(b.end) {
		b.used += b.end.Sub(b.start)
		b.start = last
		if b.start.Before(row.RequestedAt) {
			b.start = row.RequestedAt
		}
	}
	if until.After(b.end) {
		b.end = until
	}
	return now.Before(until) && b.used+now.Sub(b.start) < 10*time.Minute
}

type scheduleStore interface {
	ReadScheduledRestart(context.Context, string) (*store.ScheduledRestart, error)
	CreateScheduledRestart(context.Context, store.ScheduledRestart) (bool, error)
	AdvanceScheduledRestart(context.Context, store.ScheduledRestart) (bool, error)
}

type restartSchedule struct {
	d       *Daemon
	db      scheduleStore
	manager settingsUpdateManager
	worker  *ownedWorkerGroup
	wake    chan struct{}
	swap    scheduledSwap
}

var _ core.RestartScheduler = (*Daemon)(nil)

func (d *Daemon) scheduler() (*restartSchedule, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.runtimeWorkers.schedule == nil {
		return nil, errors.New("daemon: restart scheduler is unavailable")
	}
	return d.runtimeWorkers.schedule, nil
}

func (s *restartSchedule) notify() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *restartSchedule) interval() time.Duration {
	s.d.mu.Lock()
	defer s.d.mu.Unlock()
	if delay := s.d.config.Daemon.Restart.AskAfter; delay > 0 {
		return delay
	}
	return time.Hour
}

func (d *Daemon) ScheduleRestart(
	ctx context.Context,
	req contract.ScheduleRestartRequest,
	scope tools.Scope,
) (*contract.ScheduledRestart, error) {
	s, err := d.scheduler()
	if err != nil {
		return nil, err
	}
	now := d.now().UTC()
	row := store.ScheduledRestart{
		ID:          "srs-" + uuid.NewV4().String(),
		Action:      string(req.Action),
		RequestedBy: "operator",
		RequestedAt: now,
		AskAt:       now.Add(s.interval()),
		State:       scheduleWaiting,
	}
	for _, target := range req.Targets {
		row.Targets = append(row.Targets, string(target))
	}
	result, err := s.project(ctx, &row, scope)
	if err != nil {
		return nil, err
	}
	row.Revision, result.Revision = 1, 1
	ok, err := s.db.CreateScheduledRestart(ctx, row)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, core.ErrRestartAlreadyScheduled
	}
	s.notify()
	return result, nil
}

func (d *Daemon) ScheduledRestart(
	ctx context.Context,
	id string,
	scope tools.Scope,
) (*contract.ScheduledRestart, error) {
	s, err := d.scheduler()
	if err != nil {
		return nil, err
	}
	row, err := s.db.ReadScheduledRestart(ctx, id)
	if err != nil {
		return nil, err
	}
	if row == nil {
		if id != "" {
			return nil, core.ErrNoScheduledRestart
		}
		return nil, nil
	}
	return s.project(ctx, row, scope)
}

func (s *restartSchedule) project(
	ctx context.Context,
	row *store.ScheduledRestart,
	scope tools.Scope,
) (*contract.ScheduledRestart, error) {
	out := &contract.ScheduledRestart{
		ID: row.ID, Immediate: row.Immediate && (row.State == scheduleWaiting || row.State == scheduleAsking),
		Revision:    row.Revision,
		Action:      contract.ScheduledRestartAction(row.Action),
		State:       contract.ScheduledRestartState(row.State),
		RequestedAt: row.RequestedAt,
		AskAt:       row.AskAt,
		OperationID: row.OperationID,
		Failure:     row.Failure,
		WaitsFor:    []contract.RestartWait{},
	}
	for _, t := range row.Targets {
		out.Targets = append(out.Targets, contract.SettingsUpdateTarget(t))
	}
	if row.State == scheduleWaiting || row.State == scheduleAsking {
		if !row.Immediate {
			rows, err := s.d.restartImpactRows(ctx, row, true)
			if err != nil {
				return nil, err
			}
			out.WaitsFor = projectImpact(rows, scope).WaitsFor
			for i := range rows {
				if rows[i].reason != "" && !rows[i].visible(scope) {
					out.Hidden.Items++
				}
			}
		}
		if s.d.IsDraining() && !appOnly(row) {
			out.WaitsFor = append(out.WaitsFor, contract.RestartWait{Reason: "drain_active", Label: "drain"})
		}
	}
	return out, nil
}

func (s *restartSchedule) advance(ctx context.Context, row *store.ScheduledRestart) error {
	ok, err := s.db.AdvanceScheduledRestart(ctx, *row)
	if err != nil {
		return err
	}
	if !ok {
		return core.ErrScheduleChanged
	}
	row.Revision++
	return nil
}

func (d *Daemon) AnswerScheduledRestart(
	ctx context.Context,
	id string,
	answer contract.ScheduledRestartAnswer,
	scope tools.Scope,
) (*contract.ScheduledRestart, error) {
	s, err := d.scheduler()
	if err != nil {
		return nil, err
	}
	row, err := s.db.ReadScheduledRestart(ctx, id)
	if err != nil {
		return nil, err
	}
	if row == nil || row.ID != id || row.Revision != answer.Revision ||
		(row.State != scheduleWaiting && row.State != scheduleAsking) {
		return nil, core.ErrScheduleChanged
	}
	switch answer.Answer {
	case "cancel":
		row.State = scheduleCanceled
	case "keep_waiting", "restart_now":
		row.State = scheduleWaiting
		row.Immediate = answer.Answer == "restart_now"
		row.AskAt = d.now().UTC().Add(s.interval())
	default:
		return nil, core.ErrScheduleChanged
	}
	released, err := d.admission.ChangeOwner(id, func() error { return s.advance(ctx, row) })
	if err != nil {
		return nil, err
	}
	if released {
		d.resumeAfterDrain(ctx)
	}
	s.notify()
	return s.project(ctx, row, scope)
}

func appOnly(row *store.ScheduledRestart) bool {
	return row.Action == scheduleUpdateAction && len(row.Targets) == 1 && row.Targets[0] == "app"
}

// OpenRestartSummary keeps session labels and failure details out of doctor evidence.
func (d *Daemon) OpenRestartSummary(ctx context.Context) (string, string, error) {
	s, err := d.scheduler()
	if err != nil {
		return "", "", nil
	}
	row, err := s.db.ReadScheduledRestart(ctx, "")
	if err != nil || row == nil {
		return "", "", err
	}
	return row.ID, row.State, nil
}

func (d *Daemon) supersedeWaitingRestart(ctx context.Context) {
	s, err := d.scheduler()
	if err != nil {
		return
	}
	row, err := s.db.ReadScheduledRestart(ctx, "")
	if err == nil && row != nil && row.Action == scheduleRestartAction &&
		(row.State == scheduleWaiting || row.State == scheduleAsking) {
		row.State = scheduleSuperseded
		err = s.advance(ctx, row)
	}
	if err != nil && !errors.Is(err, core.ErrScheduleChanged) {
		d.runtimeLogger().WarnContext(ctx, "daemon: supersede waiting restart", "error", err)
	}
}
