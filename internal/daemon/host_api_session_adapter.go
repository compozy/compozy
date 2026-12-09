package daemon

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/core"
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
	conversationsDay core.SessionConversationsDayManager
}

type hostAPISessionAcceptance struct {
	acceptance core.SessionAcceptanceManager
}

type hostAPIAcceptanceSessionManagerAdapter struct {
	hostAPISessionManagerAdapter
	hostAPISessionAcceptance
}

var (
	_ hostAPIPromptOptsSessionManager           = (*hostAPISessionManagerAdapter)(nil)
	_ core.SessionArchiveManager                = (*hostAPISessionManagerAdapter)(nil)
	_ core.SessionRuntimeSelectionManager       = (*hostAPISessionManagerAdapter)(nil)
	_ core.SessionConversationsDayManager       = (*hostAPISessionManagerAdapter)(nil)
	_ core.SessionAcceptanceManager             = (*hostAPIAcceptanceSessionManagerAdapter)(nil)
	_ core.SessionWorktreeForkAcceptanceManager = (*hostAPIAcceptanceSessionManagerAdapter)(nil)
)

func newHostAPISessionManagerAdapter(sessions SessionManager) SessionManager {
	adapter := hostAPISessionManagerAdapter{SessionManager: sessions}
	if archive, ok := sessions.(core.SessionArchiveManager); ok {
		adapter.archive = archive
	}
	if runtimeSelection, ok := sessions.(core.SessionRuntimeSelectionManager); ok {
		adapter.runtimeSelection = runtimeSelection
	}
	if conversationsDay, ok := sessions.(core.SessionConversationsDayManager); ok {
		adapter.conversationsDay = conversationsDay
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

// ConversationsDay answers the daily session digest. The embedded
// core.SessionManager does not carry the method, so the adapter forwards it
// explicitly: without it the extension Host API always reports that the
// conversations day reader is not configured.
func (a hostAPISessionManagerAdapter) ConversationsDay(
	ctx context.Context,
	params session.ConversationsDayParams,
) (session.ConversationsDayResult, error) {
	if a.conversationsDay == nil {
		return session.ConversationsDayResult{}, errors.New(
			"daemon: session manager does not support the conversations day digest",
		)
	}
	return a.conversationsDay.ConversationsDay(ctx, params)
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
