package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/execution"
)

type executionEscalationActorAdapter struct {
	executions *execution.Service
	actor      actorpkg.Context
	now        func() time.Time
}

func (a executionEscalationActorAdapter) MarkExecutionNeedsAttention(
	ctx context.Context,
	exec *execution.Execution,
	diagnostic string,
) (execution.Execution, error) {
	if a.executions == nil || exec == nil {
		return execution.Execution{}, errors.New(
			"daemon: subprocess health escalation execution service is unavailable",
		)
	}
	at := time.Now().UTC()
	if a.now != nil {
		at = a.now().UTC()
	}
	cmdID := fmt.Sprintf("subprocess-health:%s:%d", strings.TrimSpace(exec.ID), at.UnixNano())
	cmd, err := execution.NewNeedsAttentionTerminalCommand(cmdID, *exec, diagnostic, a.actor, at)
	if err != nil {
		return execution.Execution{}, err
	}
	settlement, err := a.executions.ExecuteTerminalCommand(ctx, cmd)
	if err != nil {
		return execution.Execution{}, err
	}
	return settlement.Execution, nil
}

func bootSubprocessHealthEscalator(
	state *bootState,
	store loopRuntimeStore,
	executions *execution.Service,
	now func() time.Time,
) error {
	actor, err := actorpkg.DeriveDaemonContext(
		"subprocess_health",
		"daemon.subprocess_health",
	)
	if err != nil {
		return fmt.Errorf("daemon: derive subprocess health escalation actor: %w", err)
	}
	escalator, err := newSubprocessHealthEscalator(
		store,
		executionEscalationActorAdapter{executions: executions, actor: actor, now: now},
		state.cfg.Daemon.SubprocessHealthEscalationThreshold,
		state.logger,
	)
	if err != nil {
		return fmt.Errorf("daemon: create subprocess health escalator: %w", err)
	}
	state.subprocessHealth = escalator
	if state.notifier != nil {
		state.notifier.setSubprocessHealthRuntime(escalator)
	}
	return nil
}
