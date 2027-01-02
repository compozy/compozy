package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (h *HostAPIHandler) handleSessionsList(ctx context.Context, raw json.RawMessage) (any, error) {
	if h.sessions == nil {
		return nil, errors.New("extension: session manager is not configured")
	}

	var params hostAPISessionsListParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	archive, err := normalizeHostAPISessionArchiveFilter(params.Archive)
	if err != nil {
		return nil, err
	}

	if params.Annotation != nil {
		return h.listAnnotatedSessions(ctx, &params, archive)
	}

	filterWorkspaceID, filterWorkspaceRoot, err := h.resolveHostAPISessionListWorkspace(
		ctx,
		params.Workspace,
	)
	if err != nil {
		return nil, err
	}
	infos, err := h.hostAPISessionInventory(ctx, filterWorkspaceID)
	if err != nil {
		return nil, err
	}

	byID := make(map[string]*session.Info, len(infos))
	for _, info := range infos {
		if info != nil {
			byID[info.ID] = info
		}
	}
	result := make([]hostAPISessionSummary, 0, len(infos))
	for _, info := range infos {
		if !hostAPISessionListed(info, byID) || !hostAPISessionMatchesArchive(info, archive) ||
			!hostAPISessionMatchesWorkspace(info, filterWorkspaceID, filterWorkspaceRoot) {
			continue
		}
		summary := hostAPISummary(info)
		if err := h.populateSessionSummaryFacts(ctx, info, &summary); err != nil {
			return nil, err
		}
		result = append(result, summary)
	}

	return result, nil
}

// hostAPISessionInventory reads the sessions of one workspace, or of every workspace without a
// filter. The rows carry their archive time and annotation, so the list needs no Status read for
// each session. Both reads cover every profile, because the request has no profile filter.
func (h *HostAPIHandler) hostAPISessionInventory(ctx context.Context, workspaceID string) ([]*session.Info, error) {
	if workspaceID == "" {
		return h.sessions.ListAll(ctx)
	}
	return h.sessions.ListForWorkspace(ctx, workspaceID, store.ReadScope{AllProfiles: true})
}

// hostAPISessionListed keeps the full inventory equal to the public read of one workspace.
func hostAPISessionListed(info *session.Info, byID map[string]*session.Info) bool {
	if info == nil || info.ReplacedBySessionID != "" || info.Type == session.SessionTypeTriage {
		return false
	}
	internal := info.Lineage != nil && session.IsInternalSpawnRole(info.Lineage.SpawnRole)
	return !internal && !hostAPISideFamily(info, byID)
}

func hostAPISummary(info *session.Info) hostAPISessionSummary {
	return hostAPISessionSummary{
		Restart:    info.Restart.WithoutPath(),
		ID:         info.ID,
		Name:       info.Name,
		Agent:      info.AgentName,
		Runtime:    hostAPISessionRuntimePayloadFromInfo(info),
		Workspace:  info.Workspace,
		State:      info.State,
		ArchivedAt: cloneHostAPITime(info.ArchivedAt),
		CreatedAt:  info.CreatedAt,
	}
}

func (h *HostAPIHandler) handleSessionsArchive(ctx context.Context, raw json.RawMessage) (any, error) {
	return h.handleSessionsArchiveState(ctx, raw, true)
}

func (h *HostAPIHandler) handleSessionsUnarchive(ctx context.Context, raw json.RawMessage) (any, error) {
	return h.handleSessionsArchiveState(ctx, raw, false)
}

func (h *HostAPIHandler) handleSessionsArchiveState(
	ctx context.Context,
	raw json.RawMessage,
	archived bool,
) (any, error) {
	var params extensioncontract.SessionArchiveParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.SessionID) == "" {
		return nil, invalidParamsRPCError(errors.New("session_id is required"))
	}
	if params.Processes != "" && (!archived || params.Processes != "keep" && params.Processes != "terminate") {
		return nil, invalidParamsRPCError(errors.New("processes must be keep or terminate when archiving"))
	}
	info, err := h.requireHostAPISessionWorkspace(ctx, params.WorkspaceID, params.SessionID)
	if err != nil {
		return nil, err
	}
	manager, ok := h.sessions.(hostAPISessionArchiveManager)
	if !ok {
		return nil, errors.New("extension: session archive manager is not configured")
	}
	switch {
	case archived && params.Processes == "terminate":
		info, err = h.archiveAndTerminateProcesses(ctx, manager, info)
	case archived:
		info, err = manager.Archive(ctx, info.WorkspaceID, info.ID)
	default:
		info, err = manager.Unarchive(ctx, info.WorkspaceID, info.ID)
	}
	if err != nil {
		return nil, err
	}
	return hostAPISessionStatusFromInfo(info), nil
}

func (h *HostAPIHandler) handleSessionsCreate(ctx context.Context, raw json.RawMessage) (any, error) {
	if h.sessions == nil {
		return nil, errors.New("extension: session manager is not configured")
	}

	var params hostAPISessionCreateParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.Agent) == "" {
		return nil, invalidParamsRPCError(errors.New("agent is required"))
	}

	createOpts := session.CreateOpts{
		ProfileID: hostAPIProfileID(ctx),
		Origin: workspaceaccess.Origin{
			Kind: workspaceaccess.ActorExtension,
			ID:   hostAPIExtensionNameFromContext(ctx),
		},
		AgentName: strings.TrimSpace(params.Agent),
		Workspace: strings.TrimSpace(params.Workspace),
		Type:      session.SessionTypeSystem,
	}
	acceptance, ok := h.sessions.(hostAPISessionAcceptanceManager)
	if !ok {
		return nil, errors.New("extension: session manager does not support durable acceptance")
	}
	info, err := acceptance.CreateAccepted(ctx, new(session.CreateAcceptedOpts{Session: createOpts}))
	if err != nil {
		return nil, err
	}
	return hostAPISessionCreateResult{SessionID: info.ID}, nil
}
