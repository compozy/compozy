package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store/globaldb"
)

const schedulerDrainPollInterval = 100 * time.Millisecond

type schedulerPauseStore interface {
	GetSchedulerPause(ctx context.Context) (globaldb.SchedulerPauseState, error)
	SetSchedulerPaused(ctx context.Context, actor string, reason string) (globaldb.SchedulerPauseState, error)
	SetSchedulerResumed(ctx context.Context) (globaldb.SchedulerPauseState, error)
	ListOpenExecutions(ctx context.Context) ([]execution.Execution, error)
}

type daemonSchedulerService struct {
	store    schedulerPauseStore
	now      func() time.Time
	onResume func(context.Context)
}

var _ core.SchedulerService = (*daemonSchedulerService)(nil)

func newDaemonSchedulerService(
	registry Registry,
	now func() time.Time,
	onResume func(context.Context),
) core.SchedulerService {
	store, ok := any(registry).(schedulerPauseStore)
	if !ok {
		return nil
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &daemonSchedulerService{store: store, now: now, onResume: onResume}
}

func (s *daemonSchedulerService) Status(
	ctx context.Context,
	actor actorpkg.Context,
) (contract.SchedulerStatusPayload, error) {
	if err := actor.Validate(); err != nil {
		return contract.SchedulerStatusPayload{}, err
	}
	pause, err := s.store.GetSchedulerPause(ctx)
	if err != nil {
		return contract.SchedulerStatusPayload{}, err
	}
	return s.statusPayload(ctx, pause)
}

func (s *daemonSchedulerService) Pause(
	ctx context.Context,
	reason string,
	actor actorpkg.Context,
) (contract.SchedulerStatusPayload, error) {
	if err := requireSchedulerOperator(actor); err != nil {
		return contract.SchedulerStatusPayload{}, err
	}
	pause, err := s.store.SetSchedulerPaused(ctx, schedulerActorRef(actor), strings.TrimSpace(reason))
	if err != nil {
		return contract.SchedulerStatusPayload{}, err
	}
	return s.statusPayload(ctx, pause)
}

func (s *daemonSchedulerService) Resume(
	ctx context.Context,
	_ string,
	actor actorpkg.Context,
) (contract.SchedulerStatusPayload, error) {
	if err := requireSchedulerOperator(actor); err != nil {
		return contract.SchedulerStatusPayload{}, err
	}
	pause, err := s.store.SetSchedulerResumed(ctx)
	if err != nil {
		return contract.SchedulerStatusPayload{}, err
	}
	if s.onResume != nil {
		s.onResume(ctx)
	}
	return s.statusPayload(ctx, pause)
}

func (s *daemonSchedulerService) Drain(
	ctx context.Context,
	reason string,
	timeout time.Duration,
	actor actorpkg.Context,
) (contract.SchedulerDrainResponse, error) {
	if err := requireSchedulerOperator(actor); err != nil {
		return contract.SchedulerDrainResponse{}, err
	}
	if timeout < 0 {
		return contract.SchedulerDrainResponse{}, fmt.Errorf(
			"%w: timeout must be non-negative",
			actorpkg.ErrValidation,
		)
	}
	pause, err := s.store.SetSchedulerPaused(ctx, schedulerActorRef(actor), strings.TrimSpace(reason))
	if err != nil {
		return contract.SchedulerDrainResponse{}, err
	}
	startedAt := s.now().UTC()
	deadline := startedAt.Add(timeout)
	for {
		status, statusErr := s.statusPayload(ctx, pause)
		if statusErr != nil {
			return contract.SchedulerDrainResponse{}, statusErr
		}
		if status.ActiveClaimCount == 0 {
			return contract.SchedulerDrainResponse{
				Scheduler:       status,
				Completed:       true,
				RemainingClaims: 0,
				StartedAt:       startedAt,
				CompletedAt:     s.now().UTC(),
			}, nil
		}
		if timeout == 0 || !s.now().UTC().Before(deadline) {
			return contract.SchedulerDrainResponse{
				Scheduler:       status,
				Completed:       false,
				TimedOut:        true,
				RemainingClaims: status.ActiveClaimCount,
				StartedAt:       startedAt,
				CompletedAt:     s.now().UTC(),
			}, nil
		}
		timer := time.NewTimer(schedulerDrainPollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return contract.SchedulerDrainResponse{}, ctx.Err()
		case <-timer.C:
		}
	}
}

func (s *daemonSchedulerService) statusPayload(
	ctx context.Context,
	pause globaldb.SchedulerPauseState,
) (contract.SchedulerStatusPayload, error) {
	open, err := s.store.ListOpenExecutions(ctx)
	if err != nil {
		return contract.SchedulerStatusPayload{}, err
	}
	var queued, active int
	for i := range open {
		switch open[i].Status.Normalize() {
		case execution.StatusQueued:
			queued++
		case execution.StatusClaimed, execution.StatusStarting, execution.StatusRunning:
			active++
		}
	}
	payload := contract.SchedulerStatusPayload{
		Paused:           pause.Paused,
		PausedBy:         strings.TrimSpace(pause.PausedBy),
		PausedReason:     strings.TrimSpace(pause.Reason),
		QueuedRunCount:   queued,
		ActiveClaimCount: active,
		AsOf:             s.now().UTC(),
	}
	if !pause.PausedAt.IsZero() {
		pausedAt := pause.PausedAt.UTC()
		payload.PausedAt = &pausedAt
	}
	return payload, nil
}

func requireSchedulerOperator(actor actorpkg.Context) error {
	if err := actor.Validate(); err != nil {
		return err
	}
	if !actor.Scope.Operator && actor.Actor.Kind.Normalize() != actorpkg.KindHuman &&
		actor.Actor.Kind.Normalize() != actorpkg.KindDaemon {
		return fmt.Errorf("%w: scheduler mutations require an operator", actorpkg.ErrPermissionDenied)
	}
	return nil
}

func schedulerActorRef(actor actorpkg.Context) string {
	ref := strings.TrimSpace(actor.Actor.Ref)
	if ref != "" {
		return ref
	}
	if kind := strings.TrimSpace(string(actor.Actor.Kind)); kind != "" {
		return kind
	}
	return errors.New("operator").Error()
}
