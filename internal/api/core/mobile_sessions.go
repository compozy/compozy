package core

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

// InteractionOutcomeRetention bounds how long a settled interaction stays readable.
const InteractionOutcomeRetention = 24 * time.Hour

const interactionNotFoundCode = "interaction_not_found"

var interactionOutcomeStatuses = []string{
	store.PendingInteractionStatusPending,
	store.PendingInteractionStatusOrphaned,
	store.PendingInteractionStatusResolved,
	store.PendingInteractionStatusTimedOut,
	store.PendingInteractionStatusCanceled,
}

// MobileRequest reports whether the request comes from a remote phone principal.
func MobileRequest(ctx context.Context) bool {
	principal, remote := remotehost.PrincipalFromContext(ctx)
	return remote && principal.Mobile()
}

// transcriptEntriesFor leaves out the bytes of inline tool images for a phone. The app does not
// show them, and one screenshot can make a page too large to load. A caller that asked for
// references gets the address of each image instead. Other callers get every byte. Each caller
// sees only the agents that it can read behind the decisions.
func transcriptEntriesFor(ctx context.Context, sessionID string, entries []transcript.Entry) []transcript.Entry {
	if entries == nil {
		return []transcript.Entry{}
	}
	entries = entriesWithVisibleResolvers(ctx, sessionID, entries)
	if toolImageReferences(ctx) {
		return transcript.ReferenceToolImages(entries)
	}
	if !MobileRequest(ctx) {
		return entries
	}
	return transcript.OmitToolImages(entries)
}

// sessionEventFor applies the rule of transcriptEntriesFor to one stored event.
func sessionEventFor(ctx context.Context, event store.SessionEvent) store.SessionEvent {
	event = EventWithVisibleResolver(ctx, event)
	if MobileRequest(ctx) {
		event.Content = transcript.OmitEventToolImages(event.Type, event.Content)
	}
	return event
}

// GetMobileSessionOptions returns the workspaces and agents a phone can pick for a new session.
// The agents are the global ones, or those of the workspace that the workspace_id query names.
func (h *BaseHandlers) GetMobileSessionOptions(c *gin.Context) {
	ctx := c.Request.Context()
	profileScope, profileName, err := h.agentResourceProfile(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	workspaces, err := h.mobileWorkspaceOptions(ctx, profileScope)
	if err != nil {
		h.respondError(c, StatusForWorkspaceError(err), err)
		return
	}
	workspaceID, err := mobileOptionsWorkspace(c, workspaces)
	if err != nil {
		h.respondError(c, StatusForWorkspaceError(err), err)
		return
	}
	resolved, err := h.profileAgentEntries(ctx, profileScope.ProfileID, profileName, workspaceID)
	if err != nil {
		h.respondError(c, StatusForWorkspaceError(err), err)
		return
	}
	c.JSON(http.StatusOK, contract.MobileSessionOptionsResponse{
		Workspaces: workspaces, Agents: mobileAgentOptions(&resolved),
	})
}

// mobileOptionsWorkspace reads the workspace_id query. Without one, and for the user scope, the
// result is empty. A workspace that the phone cannot pick is not found.
func mobileOptionsWorkspace(c *gin.Context, workspaces []contract.MobileWorkspaceOption) (string, error) {
	ref := workspacepkg.ParseRef(c.Query("workspace_id"))
	if ref.Kind == workspacepkg.RefUser || ref.Value == "" {
		return "", nil
	}
	for _, workspace := range workspaces {
		if workspace.ID == ref.Value {
			return workspace.ID, nil
		}
	}
	return "", workspacepkg.ErrWorkspaceNotFound
}

// profileAgentEntries resolves the agents of one profile as GET /api/agents does: the global ones,
// or with a workspace its own agents over the global ones.
func (h *BaseHandlers) profileAgentEntries(
	ctx context.Context,
	profileID, profileName, workspaceID string,
) (workspaceAgentEntries, error) {
	if workspaceID == "" {
		return h.globalAgentEntries(ctx, profileID, profileName)
	}
	return h.workspaceAgentEntriesWithDiagnostics(ctx, workspaceID, profileName)
}

// mobileAgentOptions lists the resolved agents by name.
func mobileAgentOptions(resolved *workspaceAgentEntries) []contract.MobileAgentOption {
	defaultAgent := strings.TrimSpace(resolved.Config.Defaults.Agent)
	agents := make([]contract.MobileAgentOption, 0, len(resolved.Entries))
	for i := range resolved.Entries {
		payload := AgentPayloadFromEntryWithConfig(&resolved.Entries[i], &resolved.Config)
		agents = append(agents, mobileAgentOption(&payload, defaultAgent))
	}
	slices.SortFunc(agents, func(a, b contract.MobileAgentOption) int { return cmp.Compare(a.Name, b.Name) })
	return agents
}

// mobileAgentOption reports the resolved runtime when there is one, because a definition can leave
// its provider, model, and effort to the configuration.
func mobileAgentOption(payload *contract.AgentPayload, defaultAgent string) contract.MobileAgentOption {
	option := contract.MobileAgentOption{
		Name:            payload.Name,
		DisplayName:     cmp.Or(payload.DisplayName, payload.Label, payload.Name),
		Appearance:      payload.ResolvedAppearance,
		Provider:        payload.Provider,
		Model:           payload.Model,
		ReasoningEffort: payload.ReasoningEffort,
		Default:         payload.Name == defaultAgent,
	}
	if option.Appearance["avatar"] == "character" && option.Appearance["color"] == nil {
		id, ok := option.Appearance["character"].(string)
		if !ok {
			id = ""
		}
		option.Appearance = compozyconfig.CloneAgentAppearance(option.Appearance)
		option.Appearance["color"] = compozyconfig.AgentCharacterColor(id)
	}
	if runtime := payload.EffectiveRuntime; runtime != nil && runtime.Provider != "" {
		option.Provider = runtime.Provider
		option.Model = runtime.Model
		option.ReasoningEffort = runtime.ReasoningEffort
	}
	return option
}

// mobileWorkspaces lists the registered workspaces a phone can start a session in.
func (h *BaseHandlers) mobileWorkspaces(ctx context.Context) ([]workspacepkg.Workspace, error) {
	if h.Workspaces == nil {
		return nil, errors.New("api: workspace service is required")
	}
	registered, err := h.Workspaces.List(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(registered, func(workspace workspacepkg.Workspace) bool {
		return workspace.ArchivedAt != nil || workspace.RootMissing
	}), nil
}

// mobileWorkspaceOptions keeps the profile's desktop order and moves the last used workspace first.
func (h *BaseHandlers) mobileWorkspaceOptions(
	ctx context.Context,
	scope store.ReadScope,
) ([]contract.MobileWorkspaceOption, error) {
	workspaces, err := h.mobileWorkspaces(ctx)
	if err != nil {
		return nil, err
	}
	rank, err := h.workspaceLayoutRank(ctx, scope.ProfileID)
	if err != nil {
		return nil, err
	}
	lastUsed, err := h.workspacesLastUsed(ctx, scope)
	if err != nil {
		return nil, err
	}
	options := make([]contract.MobileWorkspaceOption, 0, len(workspaces))
	for _, workspace := range workspaces {
		option := contract.MobileWorkspaceOption{ID: workspace.ID, Name: workspace.Name}
		if at, used := lastUsed[workspace.ID]; used {
			option.LastUsedAt = &at
		}
		options = append(options, option)
	}
	slices.SortStableFunc(options, func(a, b contract.MobileWorkspaceOption) int {
		// A workspace without a placement follows the placed ones, as on the desktop.
		return cmp.Compare(cmp.Or(rank[a.ID], len(rank)+1), cmp.Or(rank[b.ID], len(rank)+1))
	})
	latest := -1
	for i := range options {
		if at := options[i].LastUsedAt; at != nil && (latest < 0 || at.After(*options[latest].LastUsedAt)) {
			latest = i
		}
	}
	if latest > 0 {
		option := options[latest]
		options = slices.Insert(slices.Delete(options, latest, latest+1), 0, option)
	}
	return options, nil
}

// workspaceLayoutRank numbers the profile's placed workspaces from 1 in desktop order.
func (h *BaseHandlers) workspaceLayoutRank(ctx context.Context, profileID string) (map[string]int, error) {
	manager, ok := h.Sessions.(WorkspaceLayoutManager)
	if !ok {
		return nil, nil
	}
	layout, err := manager.WorkspaceLayout(ctx, profileID)
	if errors.Is(err, session.ErrSessionLayoutUnavailable) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rank := make(map[string]int, len(layout.Placements))
	for i, placement := range layout.Placements {
		rank[placement.WorkspaceID] = i + 1
	}
	return rank, nil
}

// workspacesLastUsed reads one page of the most recent user sessions, so a workspace that
// was not used recently has no entry.
func (h *BaseHandlers) workspacesLastUsed(
	ctx context.Context,
	scope store.ReadScope,
) (map[string]time.Time, error) {
	pager, ok := h.Sessions.(SessionPageManager)
	if !ok {
		return nil, nil
	}
	page, err := pager.ListPage(ctx, session.ListQuery{
		ReadScope: scope, AllWorkspaces: true, SessionType: session.SessionTypeUser,
		Archive: session.ArchiveInclude, Later: session.LaterInclude, ExcludeAutomation: true,
		Sort: session.ListSortLastActivity, Limit: session.MaxListLimit,
		SkipTotal: true, SkipDecorations: true,
	})
	if err != nil {
		return nil, err
	}
	lastUsed := make(map[string]time.Time)
	for _, info := range page.Sessions {
		at := info.UpdatedAt.UTC()
		if info.Liveness != nil && info.Liveness.LastUpdateAt != nil && !info.Liveness.LastUpdateAt.IsZero() {
			at = info.Liveness.LastUpdateAt.UTC()
		}
		if info.WorkspaceID != "" && at.After(lastUsed[info.WorkspaceID]) {
			lastUsed[info.WorkspaceID] = at
		}
	}
	return lastUsed, nil
}

// GetSessionInteraction returns the stored outcome of one interaction by request id.
func (h *BaseHandlers) GetSessionInteraction(c *gin.Context) {
	if !h.authorizeSessionInteractionDiscovery(c) {
		return
	}
	manager, ok := h.Sessions.(SessionAttentionManager)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("api: session attention is required"))
		return
	}
	sessionID, ok := h.RequireRouteSessionInWorkspace(c)
	if !ok {
		return
	}
	requestID := strings.TrimSpace(c.Param("request_id"))
	interaction, found, err := findSessionInteraction(c.Request.Context(), manager, sessionID, requestID)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, store.ErrSessionNotFound) || errors.Is(err, session.ErrSessionNotFound) {
			status = http.StatusNotFound
		}
		h.respondError(c, status, err)
		return
	}
	if !found || interactionOutcomeExpired(interaction, h.Now()) {
		c.AbortWithStatusJSON(http.StatusNotFound, contract.ErrorPayload{
			Error: "This request is no longer available.", Code: interactionNotFoundCode,
		})
		return
	}
	c.JSON(http.StatusOK, sessionInteractionOutcome(interaction, requestID))
}

// InteractionResolution names who settled the interaction that one answer targeted, and when.
// The stored row is authoritative. An answer that won can return before its row settles, so
// only a winning outcome falls back to the request actor and the current time.
func (h *BaseHandlers) InteractionResolution(
	ctx context.Context,
	sessionID string,
	identity string,
	outcome string,
) (string, *time.Time) {
	if outcome == store.PendingInteractionOutcomeQueueFull {
		return "", nil
	}
	by, at := h.storedInteractionResolution(ctx, sessionID, identity)
	if outcome == store.PendingInteractionOutcomeAlreadyResolved {
		return by, at
	}
	if by == "" {
		by = session.ResolvedByFromContext(ctx, session.PendingInteractionActorOperator)
	}
	if at == nil {
		at = new(h.Now().UTC())
	}
	return by, at
}

func (h *BaseHandlers) storedInteractionResolution(
	ctx context.Context,
	sessionID string,
	identity string,
) (string, *time.Time) {
	manager, ok := h.Sessions.(SessionAttentionManager)
	if !ok {
		return "", nil
	}
	interaction, found, err := findSessionInteraction(ctx, manager, sessionID, identity)
	if err != nil {
		// The answer is already committed. A failed read must not fail its response.
		h.Logger.WarnContext(ctx, "api: read interaction resolution failed", "session_id", sessionID, "error", err)
		return "", nil
	}
	if !found || !interactionSettled(interaction) {
		return "", nil
	}
	by := strings.TrimSpace(interaction.ResolvedBy)
	if interaction.ResolvedAt == nil {
		return by, nil
	}
	return by, new(interaction.ResolvedAt.UTC())
}

func findSessionInteraction(
	ctx context.Context,
	manager SessionAttentionManager,
	sessionID string,
	requestID string,
) (store.PendingInteraction, bool, error) {
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return store.PendingInteraction{}, false, nil
	}
	interactions, err := manager.PendingInteractions(ctx, sessionID, interactionOutcomeStatuses)
	if err != nil {
		return store.PendingInteraction{}, false, err
	}
	var match store.PendingInteraction
	found := false
	for _, interaction := range interactions {
		if strings.TrimSpace(interaction.InteractionID) == requestID {
			return interaction, true, nil
		}
		if strings.TrimSpace(interaction.ProviderRequestID) != requestID {
			continue
		}
		// An open row wins over an older settled row that reused the provider request id.
		if !found || (interactionSettled(match) && !interactionSettled(interaction)) ||
			(interactionSettled(match) == interactionSettled(interaction) &&
				interaction.CreatedAt.After(match.CreatedAt)) {
			match, found = interaction, true
		}
	}
	return match, found, nil
}

func interactionSettled(interaction store.PendingInteraction) bool {
	switch strings.TrimSpace(interaction.Status) {
	case store.PendingInteractionStatusPending, store.PendingInteractionStatusOrphaned:
		return false
	default:
		return true
	}
}

func interactionOutcomeExpired(interaction store.PendingInteraction, now time.Time) bool {
	if !interactionSettled(interaction) || interaction.ResolvedAt == nil {
		return false
	}
	return now.Sub(*interaction.ResolvedAt) > InteractionOutcomeRetention
}

func sessionInteractionOutcome(
	interaction store.PendingInteraction,
	requestID string,
) contract.SessionInteractionOutcomeResponse {
	payload := PendingInteractionPayloadsFromStore([]store.PendingInteraction{interaction})[0]
	outcome := contract.SessionInteractionOutcomeResponse{
		RequestID: cmp.Or(payload.ProviderRequestID, requestID),
		Kind:      payload.Kind,
		Status:    payload.Status,
	}
	if !interactionSettled(interaction) {
		outcome.Request = &payload
		return outcome
	}
	outcome.ResolvedBy = payload.ResolvedBy
	outcome.ResolvedAt = payload.ResolvedAt
	if payload.Kind == store.PendingInteractionKindPermission {
		outcome.Decision = payload.Resolution
	} else {
		outcome.Answer = payload.Resolution
	}
	return outcome
}
