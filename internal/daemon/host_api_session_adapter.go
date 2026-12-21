package daemon

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/core"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/session"
)

type hostAPIPromptOptsSessionManager interface {
	PromptWithOpts(
		ctx context.Context,
		id string,
		opts session.PromptOpts,
	) (<-chan acp.AgentEvent, error)
}

type hostAPISessionManagerAdapter struct {
	core.SessionManager

	archive          core.SessionArchiveManager
	runtimeSelection core.SessionRuntimeSelectionManager
	promptOrigin     extensionpkg.HostAPIPromptOriginManager
	promptStatus     extensionpkg.HostAPIPromptAdmissionStatusManager
}

type hostAPISessionAcceptance struct {
	acceptance core.SessionAcceptanceManager
}

type hostAPIAcceptanceSessionManagerAdapter struct {
	hostAPISessionManagerAdapter
	hostAPISessionAcceptance
}

var (
	_ hostAPIPromptOptsSessionManager                  = (*hostAPISessionManagerAdapter)(nil)
	_ core.SessionArchiveManager                       = (*hostAPISessionManagerAdapter)(nil)
	_ core.SessionRuntimeSelectionManager              = (*hostAPISessionManagerAdapter)(nil)
	_ extensionpkg.HostAPIPromptOriginManager          = (*hostAPISessionManagerAdapter)(nil)
	_ extensionpkg.HostAPIPromptAdmissionStatusManager = (*hostAPISessionManagerAdapter)(nil)
	_ core.SessionAcceptanceManager                    = (*hostAPIAcceptanceSessionManagerAdapter)(nil)
	_ core.SessionWorktreeForkAcceptanceManager        = (*hostAPIAcceptanceSessionManagerAdapter)(nil)
)

func newHostAPISessionManagerAdapter(sessions SessionManager) SessionManager {
	adapter := hostAPISessionManagerAdapter{SessionManager: sessions}
	if archive, ok := sessions.(core.SessionArchiveManager); ok {
		adapter.archive = archive
	}
	if runtimeSelection, ok := sessions.(core.SessionRuntimeSelectionManager); ok {
		adapter.runtimeSelection = runtimeSelection
	}
	if promptOrigin, ok := sessions.(extensionpkg.HostAPIPromptOriginManager); ok {
		adapter.promptOrigin = promptOrigin
	}
	if promptStatus, ok := sessions.(extensionpkg.HostAPIPromptAdmissionStatusManager); ok {
		adapter.promptStatus = promptStatus
	}
	acceptance, supportsAcceptance := sessions.(core.SessionAcceptanceManager)
	acceptanceAdapter := hostAPISessionAcceptance{acceptance: acceptance}
	switch {
	case supportsAcceptance:
		return hostAPIAcceptanceSessionManagerAdapter{
			hostAPISessionManagerAdapter: adapter,
			hostAPISessionAcceptance:     acceptanceAdapter,
		}
	default:
		return adapter
	}
}

func (a hostAPISessionManagerAdapter) Archive(
	ctx context.Context,
	workspaceID string,
	sessionID string,
) (*session.Info, error) {
	if a.archive == nil {
		return nil, errors.New("daemon: session manager does not support session archiving")
	}
	return a.archive.Archive(ctx, workspaceID, sessionID)
}

func (a hostAPISessionManagerAdapter) ArchiveWithStop(
	ctx context.Context,
	workspaceID string,
	sessionID string,
) (*session.Info, error) {
	if a.archive == nil {
		return nil, errors.New("daemon: session manager does not support session archiving")
	}
	return a.archive.ArchiveWithStop(ctx, workspaceID, sessionID)
}

func (a hostAPISessionManagerAdapter) Unarchive(
	ctx context.Context,
	workspaceID string,
	sessionID string,
) (*session.Info, error) {
	if a.archive == nil {
		return nil, errors.New("daemon: session manager does not support session archiving")
	}
	return a.archive.Unarchive(ctx, workspaceID, sessionID)
}

func (a hostAPISessionManagerAdapter) SetRuntimeSelection(
	ctx context.Context,
	id string,
	selection session.RuntimeSelection,
	expectedRevision int64,
) (*session.Info, error) {
	if a.runtimeSelection == nil {
		return nil, errors.New("daemon: session manager does not support runtime selection")
	}
	return a.runtimeSelection.SetRuntimeSelection(ctx, id, selection, expectedRevision)
}

func (a hostAPISessionManagerAdapter) ClearRuntimeSelection(
	ctx context.Context,
	id string,
	expectedRevision int64,
) (*session.Info, error) {
	if a.runtimeSelection == nil {
		return nil, errors.New("daemon: session manager does not support runtime selection")
	}
	return a.runtimeSelection.ClearRuntimeSelection(ctx, id, expectedRevision)
}

func (a hostAPISessionManagerAdapter) SessionMessageOrigin(
	ctx context.Context,
	req session.MessageOriginRequest,
) (*acp.PromptOriginMeta, error) {
	if a.promptOrigin == nil {
		return nil, errors.New("daemon: session manager does not support prompt origins")
	}
	return a.promptOrigin.SessionMessageOrigin(ctx, req)
}

// ExtensionSessionTurn keeps the manager's cached turn read reachable through the adapter.
// It passes the wrapped manager, so a manager without the cached read uses the event queries.
func (a hostAPISessionManagerAdapter) ExtensionSessionTurn(
	ctx context.Context,
	info *session.Info,
) (*session.ExtensionSessionTurn, error) {
	return session.ReadExtensionSessionTurn(ctx, a.SessionManager, info)
}

func (a hostAPISessionManagerAdapter) PromptAdmissionReplayOrigin(
	ctx context.Context,
	workspaceID, sessionID, messageID, idempotencyKey string,
) (bool, *acp.PromptOriginMeta, error) {
	if a.promptOrigin == nil {
		return false, nil, errors.New("daemon: session manager does not support prompt origins")
	}
	return a.promptOrigin.PromptAdmissionReplayOrigin(ctx, workspaceID, sessionID, messageID, idempotencyKey)
}

func (a hostAPISessionManagerAdapter) PromptAdmissionStatus(
	ctx context.Context,
	workspaceID, sessionID, idempotencyKey string,
) (session.PromptAdmissionStatus, error) {
	if a.promptStatus == nil {
		return session.PromptAdmissionStatus{}, extensionpkg.ErrPromptAdmissionStatusUnsupported
	}
	return a.promptStatus.PromptAdmissionStatus(ctx, workspaceID, sessionID, idempotencyKey)
}

func (a hostAPISessionAcceptance) CreateAccepted(
	ctx context.Context,
	optsInput *session.CreateAcceptedOpts,
) (*session.Info, error) {
	opts := *optsInput

	info, err := a.acceptance.CreateAccepted(ctx, &(opts))
	if err != nil {
		return nil, fmt.Errorf("daemon: host api CreateAccepted: %w", err)
	}
	return info, nil
}

func (a hostAPISessionAcceptance) CreateWorktreeForkAccepted(
	ctx context.Context,
	originSessionID string,
	optsInput *session.CreateAcceptedOpts,
) (*session.Info, error) {
	opts := *optsInput

	acceptance, ok := a.acceptance.(core.SessionWorktreeForkAcceptanceManager)
	if !ok {
		return nil, errors.New("daemon: atomic worktree fork acceptance is unavailable")
	}
	info, err := acceptance.CreateWorktreeForkAccepted(ctx, originSessionID, &(opts))
	if err != nil {
		return nil, fmt.Errorf("daemon: host api CreateWorktreeForkAccepted: %w", err)
	}
	return info, nil
}

// PromptWithOpts forwards provenance-aware prompts to the concrete session manager.
func (a hostAPISessionManagerAdapter) PromptWithOpts(
	ctx context.Context,
	id string,
	opts session.PromptOpts,
) (<-chan acp.AgentEvent, error) {
	prompter, ok := a.SessionManager.(hostAPIPromptOptsSessionManager)
	if !ok {
		return nil, errors.New("daemon: session manager does not support PromptWithOpts")
	}
	events, err := prompter.PromptWithOpts(ctx, id, opts)
	if err != nil {
		return nil, fmt.Errorf("daemon: host api PromptWithOpts: %w", err)
	}
	return events, nil
}
