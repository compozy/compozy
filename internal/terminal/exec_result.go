package terminal

import (
	"context"
	"errors"
	"fmt"
	"time"

	terminalpty "github.com/compozy/compozy/internal/terminal/pty"
	"github.com/compozy/compozy/internal/toolruntime"
)

func (m *Service) execResult(ctx context.Context, run *execRun, request ExecRequest) (*ExecResult, error) {
	info := run.item.Info()
	content, captureTruncated, _ := run.item.capturedOutput()
	output, truncated, err := shapeOutput(modelFacingOutput(content), request.Output)
	if err != nil {
		return nil, err
	}
	result := &ExecResult{
		BackgroundCleanupFailed:    info.Exit.BackgroundCleanupFailed,
		BackgroundProcessesStopped: info.Exit.BackgroundProcessesStopped,
		ExitCode:                   info.Exit.Code, Signal: info.Exit.Signal, Output: output,
		Truncated: truncated || captureTruncated, Untrusted: true,
		DurationMs: m.now().Sub(run.startedAt).Milliseconds(), CommandID: run.commandID,
	}
	if run.registered.Load() {
		id := info.ID
		result.TerminalID = &id
	}
	if truncated || captureTruncated {
		spillCtx, cancelSpill := boundedCleanupContext(ctx, defaultJournalShutdownTimeout)
		spill, err := m.journal.WriteArtifact(
			spillCtx,
			info.WS,
			info.ProfileID,
			run.commandID,
			result.TerminalID,
			content,
			m.now().Add(infoSettingsRetention(run.item)),
		)
		cancelSpill()
		if err != nil {
			return nil, fmt.Errorf("terminal: preserve exec spill: %w", err)
		}
		result.Spill = &spill
	}
	return result, nil
}

func infoSettingsRetention(item *session) time.Duration {
	item.mu.RLock()
	defer item.mu.RUnlock()
	return time.Duration(item.policy.RecordingRetentionDays) * 24 * time.Hour
}

func cleanupExecRun(ctx context.Context, run *execRun, cause error) error {
	if run == nil {
		return cause
	}
	run.releaseCommandIdentity()
	item := run.item
	if item == nil {
		return cause
	}
	cleanupCtx, cancelCleanup := boundedCleanupContext(ctx, processCleanupTimeout)
	// TERM gives the command a grace period to release its locks and files before the kill.
	cleanupErr := cleanupProcess(cleanupCtx, item.proc, terminalpty.SignalTERM)
	if !run.lifecycleStarted {
		item.finishRecord(cleanupCtx, true)
		if item.stdin != nil {
			item.stdin = nil
			item.manager.releaseCredentialUse()
		}
		// No process waiter owns the session before publication.
		if item.cancel != nil {
			item.cancel()
		}
		if item.vt != nil {
			cleanupErr = errors.Join(cleanupErr, item.vt.Close())
		}
		item.manager.releaseWorktreeAfterExit(item.proc, item.worktreeRelease)
	}
	cancelCleanup()
	var completeErr error
	if item.processRecord != nil {
		completeCtx, cancelComplete := boundedCleanupContext(ctx, processCleanupTimeout)
		completeErr = item.processRecord.Complete(
			completeCtx,
			toolruntime.ProcessCompletion{Err: cause, Error: "terminal exec rollback"},
		)
		cancelComplete()
	}
	return errors.Join(cause, cleanupErr, completeErr)
}
