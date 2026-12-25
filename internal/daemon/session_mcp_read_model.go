package daemon

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"sync"

	compozyconfig "github.com/compozy/compozy/internal/config"
	diagnosticspkg "github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/runtimemcp"
	"github.com/compozy/compozy/internal/session"
	settingspkg "github.com/compozy/compozy/internal/settings"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type sessionMCPReadModel struct {
	state     *bootState
	authority session.MCPAuthorityResolver
	registry  *toolspkg.RuntimeRegistry
	mu        sync.Mutex
	summaries map[string]session.MCPSummary
	snapshots map[string]sessionMCPSummarySnapshot
	scopes    map[string]sessionMCPScopeSnapshot
	refreshMu sync.Mutex
	batch     uint64
}

var _ session.MCPReader = (*sessionMCPReadModel)(nil)

func (r *sessionMCPReadModel) ListSessionMCP(ctx context.Context, id string) (session.MCP, error) {
	ctx = toolspkg.EnsureProjectionListings(toolspkg.WithCachedMCPProjection(ctx))
	ctx = r.registry.ReadContext(toolspkg.WithImmutableProjection(ctx))
	info, err := storedSessionStatus(ctx, r.state.sessions, id)
	if err != nil {
		return session.MCP{}, err
	}
	collection, err := r.sessionMCPCollection(ctx, info)
	if err != nil {
		return session.MCP{}, err
	}
	return r.listSessionMCP(ctx, info, collection)
}

func (r *sessionMCPReadModel) listSessionMCP(
	ctx context.Context, info *session.Info, collection settingspkg.CollectionEnvelope,
) (session.MCP, error) {
	id := info.ID
	ctx = toolspkg.EnsureProjectionListings(toolspkg.WithCachedMCPProjection(ctx))
	ctx = r.registry.ReadContext(toolspkg.WithImmutableProjection(ctx))
	ctx = session.WithMCPAuthoritySession(ctx, info)
	authorityCtx := ctx
	if reader, ok := r.authority.(interface {
		MCPAuthorityReadContext(context.Context) context.Context
	}); ok {
		authorityCtx = reader.MCPAuthorityReadContext(ctx)
	}
	authority, err := r.authority.EffectiveMCPAuthority(authorityCtx, id)
	if err != nil {
		return session.MCP{}, err
	}
	scope := toolspkg.Scope{
		SessionID:   id,
		ProfileID:   info.ProfileID,
		WorkspaceID: info.WorkspaceID,
		AgentName:   info.AgentName,
	}
	catalog, err := r.sessionMCPCatalog(ctx, scope)
	if err != nil {
		return session.MCP{}, err
	}
	runtimeReader, ok := r.state.sessions.(interface {
		MCPReadSnapshot(context.Context, string, toolspkg.AdvertisedCatalog) (session.MCPRuntimeSnapshot, error)
	})
	if !ok {
		return session.MCP{}, errors.New("daemon: session MCP runtime reader unavailable")
	}
	runtime, err := runtimeReader.MCPReadSnapshot(ctx, id, catalog.Advertised)
	if err != nil {
		return session.MCP{}, err
	}
	if build, ok := ctx.Value(projectionPolicyBuildKey{}).(*projectionPolicyBuild); ok {
		build.checkRuntimeSnapshot(&runtime)
	}
	result := composeSessionMCP(
		id,
		collection.MCPServers,
		authority.MCPServers,
		catalog,
		runtime,
	)
	if provider, ok := r.state.mcpToolProvider.(*toolspkg.MCPProvider); ok {
		for i := range result.CompozyServers {
			row := &result.CompozyServers[i]
			if row.State != hookAgentEventsFailedKey {
				continue
			}
			index := slices.IndexFunc(collection.MCPServers, func(item settingspkg.MCPServerItem) bool {
				return item.Name == row.Name && item.Owner == row.Owner
			})
			if index < 0 {
				continue
			}
			item := &collection.MCPServers[index]
			name := cmp.Or(item.RuntimeName, row.Name)
			code, reason := provider.CatalogDiscoveryStatus(ctx, scope, name)
			if code != "" {
				row.FailureClass = mcpFailureClass(code, item.Transport)
			}
			if isSessionMCPOAuthCapable(item) && code.RequiresMCPAuthentication() {
				row.State, row.Reason = mcpNeedsSignIn, "Sign in to "+item.Name+" in CompozyOS"
				continue
			}
			if reason != "" {
				row.Reason = reason
			}
		}
	}
	return result, nil
}

func (r *sessionMCPReadModel) sessionMCPCatalog(
	ctx context.Context, scope toolspkg.Scope,
) (toolspkg.SessionMCPCatalog, error) {
	batch, share := ctx.Value(sessionMCPSummaryBatchKey{}).(*sessionMCPSummaryBatch)
	if !share || ctx.Value(projectionPolicyBuildKey{}) != nil {
		return r.registry.SessionMCPCatalog(ctx, scope)
	}
	class, known := r.registry.ProjectionVisibility(ctx, scope)
	if !known {
		return r.registry.SessionMCPCatalog(ctx, scope)
	}
	if catalog, ok := batch.catalogs[class]; ok {
		return catalog, nil
	}
	catalog, err := r.registry.SessionMCPCatalog(ctx, scope)
	if err == nil {
		if batch.catalogs == nil {
			batch.catalogs = make(map[string]toolspkg.SessionMCPCatalog)
		}
		batch.catalogs[class] = catalog
	}
	return catalog, err
}

func composeSessionMCP(
	id string,
	items []settingspkg.MCPServerItem,
	allowed []string,
	catalog toolspkg.SessionMCPCatalog,
	runtime session.MCPRuntimeSnapshot,
) session.MCP {
	result := session.MCP{
		SessionID: id,
		Runtime:   runtime.Inventory.Runtime,
		RuntimeDisplayName: cmp.Or(
			runtime.Inventory.DisplayName,
			runtime.Inventory.Runtime,
		),
		LastReload:     runtime.LastReload,
		PendingReload:  runtime.Pending,
		CompozyServers: make([]session.MCPServerRow, 0, len(items)),
		RuntimeServers: session.RuntimeMCP{
			RuntimeMCP: runtime.Mode,
			Servers:    make([]session.RuntimeMCPRow, 0, len(runtime.Inventory.Servers)),
		},
	}
	var allowedSet map[string]struct{}
	if len(allowed) > 2 {
		allowedSet = make(map[string]struct{}, len(allowed))
		for _, name := range allowed {
			allowedSet[name] = struct{}{}
		}
	}
	for i := range items {
		item := &items[i]
		row := sessionMCPRow(item, allowed, allowedSet, catalog, runtime)
		result.CompozyServers = append(result.CompozyServers, row)
		switch row.State {
		case "ready", "applies_next_message":
			result.Usable++
		case mcpWaitingApproval, mcpNeedsSignIn, hookAgentEventsFailedKey:
			result.Attention++
		}
	}
	slices.SortFunc(
		result.CompozyServers,
		func(a, b session.MCPServerRow) int { return strings.Compare(a.Name, b.Name) },
	)
	for i := range runtime.Inventory.Servers {
		server := &runtime.Inventory.Servers[i]
		state := runtimeMCPRowState(server, runtime.Mode == "off" && runtime.Inventory.RuntimeMCP.CanDisable)
		result.RuntimeServers.Servers = append(
			result.RuntimeServers.Servers,
			session.RuntimeMCPRow{Name: server.Name, Scope: server.Scope, Transport: server.Transport, State: state},
		)
		if state == runtimeMCPLoaded {
			result.Usable++
		}
	}
	return result
}

const (
	runtimeMCPLoaded           = "loaded_by_runtime"
	runtimeMCPOffInCompozy     = "off_in_compozy_sessions"
	runtimeMCPOffInRuntime     = "off_in_runtime"
	runtimeMCPWaitingInRuntime = "waiting_in_runtime"
	runtimeMCPApprovalPending  = "pending"
	runtimeMCPApprovalRejected = "rejected"
)

// runtimeMCPRowState keeps the runtime's own enablement and approval visible: a server the runtime
// will not load is never shown as loaded.
func runtimeMCPRowState(server *runtimemcp.Server, offInCompozy bool) string {
	switch {
	case offInCompozy:
		return runtimeMCPOffInCompozy
	case !server.EnabledInRuntime || server.Approval == runtimeMCPApprovalRejected:
		return runtimeMCPOffInRuntime
	case server.Approval == runtimeMCPApprovalPending:
		return runtimeMCPWaitingInRuntime
	default:
		return runtimeMCPLoaded
	}
}

func sessionMCPRow(
	item *settingspkg.MCPServerItem,
	allowed []string,
	allowedSet map[string]struct{},
	catalog toolspkg.SessionMCPCatalog,
	runtime session.MCPRuntimeSnapshot,
) session.MCPServerRow {
	source := item.SourceMetadata.EffectiveSource
	row := session.MCPServerRow{
		Name: item.Name, Owner: item.Owner, State: "ready",
		Scope: string(source.Scope), WorkspaceID: source.WorkspaceID, Profile: source.ProfileName,
		Transport: strings.TrimSpace(string(item.Transport)),
		Source:    session.MCPServerSource{Kind: string(source.Kind)},
	}
	if row.Scope == "" {
		row.Scope, row.WorkspaceID, row.Profile = string(item.Scope), item.WorkspaceID, item.ProfileName
	}
	if item.Disabled {
		row.State, row.Reason = string(settingspkg.MCPServerRuntimeStateOff), "Turned off in CompozyOS"
		return row
	}
	if item.Approval.State == mcpApprovalWaiting {
		row.Approval = &session.MCPServerApproval{
			Reason:           item.Approval.Reason,
			DefinitionDigest: item.Approval.DefinitionDigest,
		}
		// Consent belongs to the listing profile even when the definition is inherited.
		row.Scope, row.WorkspaceID, row.Profile = string(item.Scope), item.WorkspaceID, item.ProfileName
	}
	name := item.RuntimeName
	if name == "" {
		name = item.Name
	}
	row.ToolCount = catalog.ToolCounts[name]
	row.CallableCount = catalog.CallableCounts[name]
	authBlocked := false
	if item.AuthStatus != nil && item.AuthStatus.Status != "" {
		_, authBlocked = runtimeStateFromMCPAuthStatus(*item.AuthStatus)
	}
	serverAllowed := false
	if allowedSet != nil {
		_, serverAllowed = allowedSet[item.Name]
	} else {
		serverAllowed = slices.Contains(allowed, item.Name)
	}
	switch {
	case item.Approval.State == mcpApprovalWaiting:
		row.State, row.Reason = mcpWaitingApproval, "Project server waiting for approval"
		setSessionMCPPreview(&row, item)
	case !serverAllowed:
		row.State, row.Reason = "not_available", "Limited by the parent session"
	case authBlocked:
		row.FailureClass = mcpFailureAuth
		row.State, row.Reason = mcpNeedsSignIn, "Sign in to "+item.Name+" in CompozyOS"
	case row.CallableCount == 0:
		row.State, row.Reason = hookAgentEventsFailedKey, "No callable tools available"
		if item.RuntimeStatus != nil {
			row.FailureClass = item.RuntimeStatus.FailureClass
		}
	case runtime.Pending && (runtime.PendingServers[name] || runtime.BoundServers[name] != row.CallableCount):
		row.State = "applies_next_message"
	}
	return row
}

const (
	mcpFailureAuth             = "auth"
	mcpFailureTransport        = "transport"
	mcpFailureTimeout          = "timeout"
	mcpFailureCommand          = "command"
	mcpFailureSchema           = "schema"
	mcpFailureResponseTooLarge = "response_too_large"
)

// Classify only structured reasons. A server controls the text in a diagnostic.
func mcpFailureClass(reason toolspkg.ReasonCode, transport compozyconfig.MCPServerTransport) string {
	if reason.RequiresMCPAuthentication() || reason == toolspkg.ReasonMCPAuthUnconfigured {
		return mcpFailureAuth
	}
	switch reason {
	case toolspkg.ReasonSchemaInvalid:
		return mcpFailureSchema
	case toolspkg.ReasonResultBudgetExceeded:
		return mcpFailureResponseTooLarge
	case toolspkg.ReasonCallTimedOut:
		return mcpFailureTimeout
	case toolspkg.ReasonMCPUnreachable, toolspkg.ReasonDependencyMissing:
		if transport == compozyconfig.MCPServerTransportStdio {
			return mcpFailureCommand
		}
		return mcpFailureTransport
	default:
		return ""
	}
}

func isSessionMCPOAuthCapable(item *settingspkg.MCPServerItem) bool {
	if item == nil || item.AuthStatus == nil {
		return false
	}
	return item.Transport == "" || item.Transport == compozyconfig.MCPServerTransportHTTP
}

func setSessionMCPPreview(row *session.MCPServerRow, item *settingspkg.MCPServerItem) {
	row.Command = diagnosticspkg.Redact(item.Command)
	row.Args = redact.Args(item.Args)
	row.Source.Path = diagnosticspkg.Redact(item.DefinitionSource)
	if launch := item.Launch; launch != nil {
		row.Launch = &session.MCPServerLaunch{
			Folder:      diagnosticspkg.Redact(launch.Folder),
			FolderError: diagnosticspkg.Redact(launch.FolderError),
			Home:        string(launch.Home),
			HomeFolder:  diagnosticspkg.Redact(launch.HomeFolder),
		}
	}
	if endpoint, err := url.Parse(item.URL); err == nil {
		endpoint.User = nil
		query := endpoint.Query()
		for key := range query {
			query.Set(key, "[redacted]")
		}
		endpoint.RawQuery = query.Encode()
		endpoint.Fragment = ""
		row.URL = diagnosticspkg.Redact(endpoint.String())
	}
}

func bindSessionMCPReader(
	state *bootState,
	authority session.MCPAuthorityResolver,
	registry *toolspkg.RuntimeRegistry,
) {
	reader := &sessionMCPReadModel{
		state:     state,
		authority: authority,
		registry:  registry,
		summaries: map[string]session.MCPSummary{},
	}
	state.sessionMCPReadModel = reader
	if manager, ok := state.sessions.(interface{ SetMCPReader(session.MCPReader) }); ok {
		manager.SetMCPReader(reader)
	}
}

func (r *sessionMCPReadModel) sessionMCPCollection(
	ctx context.Context,
	info *session.Info,
) (settingspkg.CollectionEnvelope, error) {
	var err error
	profile := daemonDefaultProfileName
	if r.state.profiles != nil {
		profile, err = r.state.profiles.ProfileName(ctx, info.ProfileID)
		if err != nil {
			return settingspkg.CollectionEnvelope{}, err
		}
	}
	request := settingspkg.CollectionRequest{
		Collection: settingspkg.CollectionMCPServers, Scope: settingspkg.ScopeUser,
		WorkspaceID: info.WorkspaceID, SkipRuntimeStatus: true,
	}
	if info.WorkspaceID != "" {
		request.Scope = settingspkg.ScopeWorkspace
	}
	if profile != "" && profile != daemonDefaultProfileName {
		request.Scope, request.ProfileName = settingspkg.ScopeProfile, profile
	}
	return r.state.deps.Settings.ListCollection(ctx, request)
}
