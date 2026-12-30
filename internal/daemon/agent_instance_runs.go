package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/agentinstance"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func reconcileInstanceState(
	ctx context.Context,
	state *bootState,
	repo *globaldb.InstanceRepo,
	instance agentinstance.Instance,
) error {
	if instance.ArchivedAt != nil {
		return nil
	}
	var failures []error
	if instance.State == string(looppkg.StatusPaused) {
		if err := cancelInstanceCheck(ctx, state, instance.ID); err != nil {
			failures = append(failures, err)
		}
	}
	actor, err := actorpkg.DeriveDaemonContext("agent_instance:"+instance.ID, "")
	if err != nil {
		return err
	}
	actor.ReadScope = actorpkg.ReadScope{ProfileID: strings.TrimSpace(instance.ProfileID)}
	after := ""
	for {
		runs, err := repo.ManagedRuns(ctx, instance.ID, after)
		if err != nil {
			return errors.Join(append(failures, err)...)
		}
		for _, run := range runs {
			after = run.ID
			if err := reconcileInstanceRun(ctx, state, instance, run, actor); err != nil {
				failures = append(failures, fmt.Errorf("reconcile instance run %s: %w", run.ID, err))
			}
		}
		if len(runs) < 100 {
			break
		}
	}
	return errors.Join(
		append(
			failures,
			repo.ForgetSettledRuns(ctx, instance.ID),
			releaseInstanceInputs(ctx, state, repo, instance),
		)...)
}

func reconcileInstanceRun(ctx context.Context, state *bootState, instance agentinstance.Instance,
	run globaldb.InstanceManagedRun, actor actorpkg.Context) error {
	pause := instance.State == string(looppkg.StatusPaused) && run.Status == string(looppkg.StatusRunning) &&
		!run.PauseRequested
	resume := instance.State == nativeFilterActiveValue && run.Recorded &&
		(run.Status == string(looppkg.StatusPaused) ||
			(run.Status == string(looppkg.StatusRunning) && run.PauseRequested))
	if !pause && !resume {
		return nil
	}
	if state.deps.Loops == nil {
		return errors.New("instance run controls unavailable")
	}
	workspace := run.WorkspaceID
	if workspace == "" {
		workspace = workspaceaccess.UserSelector
	}
	if pause {
		return state.deps.Loops.PauseLoopRun(ctx, workspace, run.ID, actor)
	}
	err := state.deps.Loops.ResumeLoopRun(ctx, workspace, run.ID, actor)
	if err != nil && run.Status == string(looppkg.StatusRunning) && errors.Is(err, looppkg.ErrTransitionConflict) {
		// The run is still settling the pause this instance requested. It stays recorded, so instance
		// maintenance resumes it once paused instead of failing the already committed instance resume.
		return nil
	}
	return err
}

// releaseInstanceInputs nudges eligible queues; transactional selection still fences held sessions.
func releaseInstanceInputs(
	ctx context.Context,
	state *bootState,
	repo *globaldb.InstanceRepo,
	instance agentinstance.Instance,
) error {
	budgetPaused := instance.PauseReason == "daily_budget" || instance.PauseReason == "daily_budget_recovery"
	if instance.State != nativeFilterActiveValue &&
		(instance.State != string(looppkg.StatusPaused) ||
			(agentinstance.OperatorOnlyResume(instance.PauseReason) && !budgetPaused)) {
		return nil
	}
	releaser, ok := state.sessions.(interface {
		ReleaseInstanceInputs(context.Context, string) error
		ReleaseInstanceChildInputs(context.Context, string) error
	})
	if !ok {
		return errors.New("instance input release unavailable")
	}
	after := ""
	var failures []error
	for {
		sessions, err := repo.QueuedSessions(ctx, instance.ID, after)
		if err != nil {
			return errors.Join(append(failures, err)...)
		}
		for _, id := range sessions {
			after = id
			if id == instance.MainSessionID {
				if err := releaser.ReleaseInstanceInputs(ctx, id); err != nil {
					failures = append(failures, err)
				}
				continue
			}
			// Maintenance retries the durable row. One broken child must not block main rotation or definition checks.
			if err := releaser.ReleaseInstanceChildInputs(ctx, id); err != nil {
				if ctx.Err() != nil {
					return errors.Join(append(failures, ctx.Err())...)
				}
				if state.logger != nil {
					state.logger.WarnContext(ctx, "daemon: cannot release queued child input",
						"instance_id", instance.ID, "session_id", id, "error", err)
				}
			}
		}
		if len(sessions) < 100 {
			return errors.Join(failures...)
		}
	}
}
