package extensionpkg

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionprocess"
	"github.com/compozy/compozy/internal/store"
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

// WithHostAPIArchiveCleanupTimeout overrides the detached cleanup budget.
func WithHostAPIArchiveCleanupTimeout(timeout time.Duration) HostAPIOption {
	return func(h *HostAPIHandler) {
		if timeout > 0 {
			h.archiveCleanupTimeout = timeout
		}
	}
}

// HostAPIArchiveCaptureStore persists process ownership uncertainty across restarts.
type HostAPIArchiveCaptureStore interface {
	MarkExtensionArchiveCaptureFailed(context.Context, string) error
	ExtensionArchiveCaptureFailed(context.Context, string) (bool, error)
}

// WithHostAPIArchiveCaptureStore wires durable pre-stop capture receipts.
func WithHostAPIArchiveCaptureStore(store HostAPIArchiveCaptureStore) HostAPIOption {
	return func(h *HostAPIHandler) { h.archiveCaptureStore = store }
}

func (h *HostAPIHandler) captureProcessesBeforeStop(ctx context.Context, sessionID string) error {
	if h.archiveProcesses == nil {
		return nil
	}
	capture, cancel := context.WithTimeout(ctx, sessionprocess.CaptureTimeout)
	defer cancel()
	// Stop removes a live ancestor. Persist failed attribution before
	// crossing that boundary so a later archive can report uncertainty.
	if _, err := h.archiveProcesses.Refresh(capture); err != nil {
		slog.WarnContext(
			ctx,
			"Could not capture session process ownership before stop",
			"session_id",
			sessionID,
			"error",
			err,
		)
		if h.archiveCaptureStore == nil {
			return fmt.Errorf("record process capture failure for %s: %w", sessionID, err)
		}
		if err := h.archiveCaptureStore.MarkExtensionArchiveCaptureFailed(ctx, sessionID); err != nil {
			return fmt.Errorf("record process capture failure for %s: %w", sessionID, err)
		}
	}
	return nil
}

func (h *HostAPIHandler) archiveAndTerminateProcesses(
	ctx context.Context, manager hostAPISessionArchiveManager, info *session.Info,
) (*session.Info, error) {
	if err := h.authorizeArchiveProcessCleanup(ctx, info); err != nil {
		return nil, err
	}
	snapshot, err := h.archiveProcesses.Refresh(ctx)
	if err != nil {
		return nil, fmt.Errorf("capture process identities for %s: %w", info.ID, err)
	}
	if !snapshot.Supported {
		return nil, processesUnsupported()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	matches := func(o sessionprocess.Owner) bool {
		return o.SessionID == info.ID && o.ProfileID == info.ProfileID && o.WorkspaceID == info.WorkspaceID
	}
	identities := make([]sessionprocess.Identity, 0, len(snapshot.Processes))
	for _, process := range snapshot.Processes {
		if matches(process.Owner) {
			identities = append(identities, sessionprocess.Identity{PID: process.PID, StartedAt: process.StartedAt})
		}
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), h.archiveCleanupTimeout)
	defer cancel()
	archived, err := manager.Archive(cleanup, info.WorkspaceID, info.ID)
	if err != nil && !errors.Is(err, session.ErrSessionArchived) {
		return nil, fmt.Errorf("archive session %s before process cleanup: %w", info.ID, err)
	}
	if archived == nil {
		archived = info
	}
	if len(identities) == 0 {
		return archived, nil
	}
	results, err := h.archiveProcesses.Terminate(cleanup, info.ID, identities, sessionprocess.Captured, matches)
	if err != nil {
		return nil, fmt.Errorf("terminate captured processes for %s: %w", info.ID, err)
	}
	if err := requireCompletedProcessCleanup(cleanup, results); err != nil {
		return nil, err
	}
	return archived, nil
}

func (h *HostAPIHandler) authorizeArchiveProcessCleanup(ctx context.Context, info *session.Info) error {
	if err := requireHostAPIPromptProfile(ctx, info); err != nil {
		return err
	}
	extension := hostAPIExtensionNameFromContext(ctx)
	owned, err := h.hasExtensionChildReceipt(ctx, info, extension)
	if err != nil {
		return fmt.Errorf("verify process cleanup ownership for %s: %w", info.ID, err)
	}
	if !owned || info.Lineage.Kind != store.LineageKindProvenance {
		return hostAPICodedError(CapabilityDeniedCode, "Process termination refused", "processes_not_owned",
			errors.New("process termination requires a child session created by the calling extension"))
	}
	if h.archiveProcesses == nil {
		return processesUnsupported()
	}
	if h.archiveCaptureStore != nil {
		failed, err := h.archiveCaptureStore.ExtensionArchiveCaptureFailed(ctx, info.ID)
		if err != nil {
			return fmt.Errorf("check process capture receipt for %s: %w", info.ID, err)
		}
		if failed {
			return hostAPICodedError(HostAPIInvalidParamsCode, "Process capture incomplete",
				"processes_capture_incomplete", errors.New("process ownership could not be verified before stop"))
		}
	}
	return nil
}

func requireCompletedProcessCleanup(ctx context.Context, results []sessionprocess.Result) error {
	for _, result := range results {
		switch result.Outcome {
		case "terminated", "already_exited":
			continue
		case "unproven":
			if err := ctx.Err(); err != nil {
				return fmt.Errorf("inspect remaining process %d: %w", result.PID, err)
			}
			current, err := procutil.InspectProcess(result.PID)
			if errors.Is(err, procutil.ErrProcessIdentityGone) ||
				(err == nil && (current.Zombie || !current.StartedAt.Equal(result.StartedAt))) {
				continue
			}
		}
		return fmt.Errorf("process %d termination is %s", result.PID, result.Outcome)
	}
	return nil
}

func processesUnsupported() error {
	return hostAPICodedError(HostAPIInvalidParamsCode, "Process termination unsupported", "processes_unsupported",
		errors.New("this host does not support session process inspection and termination"))
}
