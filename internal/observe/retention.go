package observe

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
)

const (
	defaultRetentionSweepInterval = 24 * time.Hour

	retentionSweepStatusDisabled = "disabled"
	retentionSweepStatusPending  = "pending"
	retentionSweepStatusOK       = "ok"
	retentionSweepStatusError    = "error"
)

// RetentionConfig controls observer retention sweeps.
type RetentionConfig struct {
	Enabled       bool
	RetentionDays int
	SweepInterval time.Duration
}

// RetentionHealth captures the operator-visible state of observability retention.
type RetentionHealth struct {
	Enabled                  bool       `json:"enabled"`
	RetentionDays            int        `json:"retention_days"`
	SweepIntervalSeconds     int64      `json:"sweep_interval_seconds"`
	LastSweepStatus          string     `json:"last_sweep_status"`
	LastSweepAt              *time.Time `json:"last_sweep_at,omitempty"`
	LastCutoffAt             *time.Time `json:"last_cutoff_at,omitempty"`
	LastSweepError           string     `json:"last_sweep_error,omitempty"`
	DeletedEventSummaries    int64      `json:"deleted_event_summaries"`
	DeletedTokenStats        int64      `json:"deleted_token_stats"`
	DeletedTokenUsageDaily   int64      `json:"deleted_token_usage_daily"`
	DeletedPermissionLogRows int64      `json:"deleted_permission_log_rows"`
}

type observabilityRetentionStore interface {
	SweepObservability(ctx context.Context, cutoff time.Time) (store.ObservabilityRetentionSweepResult, error)
}

// retentionRun is one owned background goroutine: the sweep loop, or the first count for the overview.
type retentionRun struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// RetentionConfigFromObservability maps daemon configuration into observer retention settings.
func RetentionConfigFromObservability(cfg compozyconfig.ObservabilityConfig) RetentionConfig {
	return RetentionConfig{
		Enabled:       cfg.Enabled && cfg.RetentionDays > 0,
		RetentionDays: cfg.RetentionDays,
		SweepInterval: defaultRetentionSweepInterval,
	}
}

func normalizeRetentionConfig(cfg RetentionConfig) RetentionConfig {
	if cfg.SweepInterval <= 0 {
		cfg.SweepInterval = defaultRetentionSweepInterval
	}
	if cfg.RetentionDays <= 0 {
		cfg.Enabled = false
	}
	return cfg
}

func (cfg RetentionConfig) disabled() bool {
	return !cfg.Enabled || cfg.RetentionDays <= 0
}

// Cutoff returns the time before which a sweep at now deletes rows. It is zero without retention.
func (cfg RetentionConfig) Cutoff(now time.Time) time.Time {
	if cfg.disabled() {
		return time.Time{}
	}
	return now.UTC().AddDate(0, 0, -cfg.RetentionDays)
}

// StartRetention starts the owned retention sweep loop.
func (o *Observer) StartRetention(ctx context.Context) error {
	if o == nil {
		return nil
	}
	if ctx == nil {
		return errors.New("observe: retention context is required")
	}

	if o.retention.disabled() {
		o.setRetentionHealth(o.initialRetentionHealth())
		return nil
	}

	o.retentionMu.Lock()
	if current := o.retentionRun; current != nil {
		select {
		case <-current.done:
			o.retentionRun = nil
		default:
			o.retentionMu.Unlock()
			return nil
		}
	}
	runCtx, cancel := context.WithCancel(ctx)
	run := &retentionRun{cancel: cancel, done: make(chan struct{})}
	o.retentionRun = run
	o.retentionMu.Unlock()

	go o.runRetentionLoop(runCtx, run)
	return nil
}

// ShutdownRetention stops the owned retention sweep loop and waits for it to exit.
func (o *Observer) ShutdownRetention(ctx context.Context) error {
	if o == nil {
		return nil
	}
	if ctx == nil {
		return errors.New("observe: retention shutdown context is required")
	}

	o.retentionMu.Lock()
	run := o.retentionRun
	o.retentionMu.Unlock()

	if run == nil {
		return nil
	}
	run.cancel()

	select {
	case <-run.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("observe: shutdown retention: %w", ctx.Err())
	}
}

// SweepRetention runs one deterministic retention sweep using the observer clock.
func (o *Observer) SweepRetention(ctx context.Context) (RetentionHealth, error) {
	if o == nil {
		return RetentionHealth{}, errors.New("observe: observer is required")
	}
	if ctx == nil {
		return RetentionHealth{}, errors.New("observe: retention context is required")
	}

	cfg := normalizeRetentionConfig(o.retention)
	if cfg.disabled() {
		health := o.initialRetentionHealth()
		o.setRetentionHealth(health)
		return health, nil
	}

	retentionStore, ok := o.registry.(observabilityRetentionStore)
	if !ok {
		err := errors.New("observe: retention store is unavailable")
		health := o.retentionHealthForError(cfg, o.now(), time.Time{}, err)
		o.setRetentionHealth(health)
		return health, err
	}

	now := o.now().UTC()
	cutoff := cfg.Cutoff(now)
	result, err := retentionStore.SweepObservability(ctx, cutoff)
	if err != nil {
		health := o.retentionHealthForError(cfg, now, cutoff, err)
		o.setRetentionHealth(health)
		return health, fmt.Errorf("observe: sweep retention: %w", err)
	}

	health := RetentionHealth{
		Enabled:                  true,
		RetentionDays:            cfg.RetentionDays,
		SweepIntervalSeconds:     int64(cfg.SweepInterval.Seconds()),
		LastSweepStatus:          retentionSweepStatusOK,
		LastSweepAt:              timePtr(now),
		LastCutoffAt:             timePtr(result.CutoffAt),
		DeletedEventSummaries:    result.DeletedEventSummaries,
		DeletedTokenStats:        result.DeletedTokenStats,
		DeletedTokenUsageDaily:   result.DeletedTokenUsageDaily,
		DeletedPermissionLogRows: result.DeletedPermissionLogs,
	}
	o.setRetentionHealth(health)
	o.invalidateSessionDBSizeCache()
	return health, nil
}

func (o *Observer) runRetentionLoop(ctx context.Context, run *retentionRun) {
	defer o.finishRetentionRun(run)

	o.sweepRetentionBestEffort(ctx)

	ticker := time.NewTicker(o.retention.SweepInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			o.sweepRetentionBestEffort(ctx)
		}
	}
}

func (o *Observer) finishRetentionRun(run *retentionRun) {
	if run == nil {
		return
	}
	o.retentionMu.Lock()
	if o.retentionRun == run {
		o.retentionRun = nil
	}
	o.retentionMu.Unlock()
	close(run.done)
}

func (o *Observer) sweepRetentionBestEffort(ctx context.Context) {
	health, err := o.SweepRetention(ctx)
	if err == nil {
		o.logger.Debug(
			"observe: retention sweep completed",
			"deleted_event_summaries",
			health.DeletedEventSummaries,
			"deleted_token_stats",
			health.DeletedTokenStats,
			"deleted_token_usage_daily",
			health.DeletedTokenUsageDaily,
			"deleted_permission_log_rows",
			health.DeletedPermissionLogRows,
		)
		return
	}
	if errors.Is(err, context.Canceled) {
		return
	}
	o.logger.Warn("observe: retention sweep failed", slog.String("error", err.Error()))
}

func (o *Observer) initialRetentionHealth() RetentionHealth {
	cfg := normalizeRetentionConfig(o.retention)
	status := retentionSweepStatusPending
	if cfg.disabled() {
		status = retentionSweepStatusDisabled
	}
	return RetentionHealth{
		Enabled:              !cfg.disabled(),
		RetentionDays:        cfg.RetentionDays,
		SweepIntervalSeconds: int64(cfg.SweepInterval.Seconds()),
		LastSweepStatus:      status,
	}
}

func (o *Observer) retentionHealthForError(
	cfg RetentionConfig,
	now time.Time,
	cutoff time.Time,
	err error,
) RetentionHealth {
	health := RetentionHealth{
		Enabled:              !cfg.disabled(),
		RetentionDays:        cfg.RetentionDays,
		SweepIntervalSeconds: int64(cfg.SweepInterval.Seconds()),
		LastSweepStatus:      retentionSweepStatusError,
		LastSweepAt:          timePtr(now),
		LastSweepError:       err.Error(),
	}
	if !cutoff.IsZero() {
		health.LastCutoffAt = timePtr(cutoff)
	}
	return health
}

func (o *Observer) setRetentionHealth(health RetentionHealth) {
	o.retentionMu.Lock()
	defer o.retentionMu.Unlock()
	o.retentionHealth = cloneRetentionHealth(health)
}

func (o *Observer) retentionHealthSnapshot() RetentionHealth {
	if o == nil {
		return RetentionHealth{}
	}
	o.retentionMu.RLock()
	defer o.retentionMu.RUnlock()
	return cloneRetentionHealth(o.retentionHealth)
}

func cloneRetentionHealth(health RetentionHealth) RetentionHealth {
	health.LastSweepAt = cloneHealthTime(health.LastSweepAt)
	health.LastCutoffAt = cloneHealthTime(health.LastCutoffAt)
	return health
}

func timePtr(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	normalized := value.UTC()
	return &normalized
}
