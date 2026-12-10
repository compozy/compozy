package extensionpkg

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionprocess"
)

type hostAPIArchiveProcesses interface {
	Refresh(context.Context) (sessionprocess.Snapshot, error)
	Terminate(context.Context, string, []sessionprocess.Identity, sessionprocess.Scope,
		func(sessionprocess.Owner) bool) ([]sessionprocess.Result, error)
}

// WithHostAPIArchiveProcesses enables opt-in process cleanup on sessions/archive.
func WithHostAPIArchiveProcesses(processes hostAPIArchiveProcesses) HostAPIOption {
	return func(h *HostAPIHandler) { h.archiveProcesses = processes }
}

func (h *HostAPIHandler) captureProcessesBeforeStop(ctx context.Context) {
	if h.archiveProcesses == nil {
		return
	}
	capture, cancel := context.WithTimeout(ctx, sessionprocess.CaptureTimeout)
	defer cancel()
	// Record ownership while the agent is still a live ancestor. Stop keeps
	// processes resumable, and a subsequent archive may ask to terminate them.
	if _, err := h.archiveProcesses.Refresh(capture); err != nil {
		slog.WarnContext(ctx, "Could not capture session process ownership before stop", "error", err)
	}
}

func (h *HostAPIHandler) archiveAndTerminateProcesses(
	ctx context.Context, manager hostAPISessionArchiveManager, info *session.Info,
) (*session.Info, error) {
	if err := requireHostAPIPromptProfile(ctx, info); err != nil {
		return nil, err
	}
	if h.archiveProcesses == nil {
		return nil, unavailableRPCError(errors.New("session process termination is unavailable"))
	}
	snapshot, err := h.archiveProcesses.Refresh(ctx)
	if err != nil {
		return nil, err
	}
	if !snapshot.Supported {
		return nil, unavailableRPCError(errors.New("session process termination is unsupported on this host"))
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	archived, err := manager.Archive(cleanup, info.WorkspaceID, info.ID)
	if err != nil && !errors.Is(err, session.ErrSessionArchived) {
		return nil, err
	}
	if archived == nil {
		archived = info
	}
	results, err := h.archiveProcesses.Terminate(cleanup, info.ID, nil, sessionprocess.AllIncludingTools,
		func(o sessionprocess.Owner) bool {
			return o.ProfileID == info.ProfileID && o.WorkspaceID == info.WorkspaceID
		})
	if err != nil {
		return nil, err
	}
	for _, result := range results {
		if result.Outcome != "terminated" && result.Outcome != "already_exited" {
			return nil, fmt.Errorf("process %d termination is %s", result.PID, result.Outcome)
		}
	}
	return archived, nil
}
