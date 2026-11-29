package session

import (
	"context"
	"encoding/json/v2"
	"errors"
	"reflect"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/runtimemcp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/tools"
)

// MCPReadIdentity captures accepted activation and served receipts without loading projections or configuration.
func (m *Manager) MCPReadIdentity(id string) (string, error) {
	s, ok := m.Get(id)
	if !ok {
		return "", nil
	}
	s.mu.RLock()
	data, err := json.Marshal(struct {
		Generation                                                          int64
		Bound                                                               bool
		ReloadRequired                                                      bool
		BoundDigest, RuntimeMode, RuntimeDigest, HostedDigest, DirectDigest string
		LastReload                                                          *reloadRecord
		Selection                                                           *RuntimeSelection
		SelectionRevision                                                   int64
	}{
		s.RuntimeGeneration,
		s.process != nil,
		s.hostedMCPRequiresReload,
		s.activation.boundDigest,
		s.activation.runtimeMCP,
		s.activation.runtimeDigest,
		s.hostedMCPDigest,
		s.directMCPDigest,
		s.activation.lastReload,
		s.SelectedRuntime,
		s.RuntimeSelectionRevision,
	})
	s.mu.RUnlock()
	if err != nil {
		return "", err
	}
	served := ""
	if reader, ok := m.hostedMCP.(interface{ ServedCatalogDigest(string) string }); ok {
		served = reader.ServedCatalogDigest(id)
	}
	return string(data) + served, nil
}

// SessionMCPSummary uses a current summary when the read model supports one.
func (m *Manager) SessionMCPSummary(ctx context.Context, id string) (*MCPSummary, error) {
	if reader, ok := m.mcpReader.(interface {
		SessionMCPSummary(context.Context, string) (*MCPSummary, error)
	}); ok {
		return reader.SessionMCPSummary(ctx, id)
	}
	result, err := m.ListSessionMCP(ctx, id)
	if err != nil || len(result.CompozyServers)+len(result.RuntimeServers.Servers) == 0 {
		return nil, err
	}
	return &result.MCPSummary, nil
}

// SetMCPPermissionPolicy replaces the live lineage ceiling under the session lock.
func (s *Session) SetMCPPermissionPolicy(policy store.SessionPermissionPolicy) {
	s.mu.Lock()
	defer s.mu.Unlock()
	lineage := store.NormalizeSessionLineage(s.ID, s.Lineage)
	lineage.PermissionPolicy = store.NormalizeSessionPermissionPolicy(policy)
	s.Lineage = lineage
}

// MCPPolicyIdentity identifies the active session inputs read by native tool policy.
// Session lineage updates replace the immutable lineage pointer under the session lock.
type MCPPolicyIdentity struct {
	session                   *Session
	lineage                   *store.SessionLineage
	profile, workspace, agent string
	permissions               string
	Kind                      Type
	instance                  string
	access                    string
	storedID, storedLineage   string
}

// Scope returns the observed policy owner.
func (i MCPPolicyIdentity) Scope() tools.Scope {
	return tools.Scope{ProfileID: i.profile, WorkspaceID: i.workspace, AgentName: i.agent}
}

// MatchesPolicyInfo compares the observation with the policy inputs a build consumed.
func (i MCPPolicyIdentity) MatchesPolicyInfo(info *Info, directInstanceID *string) bool {
	if info == nil || (i.session == nil && (i.storedID == "" || i.storedID != info.ID)) {
		return false
	}
	instance := i.instance
	if directInstanceID != nil {
		instance = *directInstanceID
	}
	if instance != info.InstanceID || i.profile != info.ProfileID || i.workspace != info.WorkspaceID ||
		i.agent != info.AgentName || i.permissions != info.EffectivePermissions ||
		i.access != info.EffectiveWorkspaceAccess || normalizeSessionType(i.Kind) != info.Type {
		return false
	}
	if i.session != nil {
		return reflect.DeepEqual(store.NormalizeSessionLineage(info.ID, i.lineage), info.Lineage)
	}
	lineage, err := json.Marshal(info.Lineage, json.Deterministic(true))
	return err == nil && string(lineage) == i.storedLineage
}

func (m *Manager) MCPPolicyIdentity(ctx context.Context, id string) (MCPPolicyIdentity, error) {
	s, ok := m.Get(id)
	if ok {
		s.mu.RLock()
		defer s.mu.RUnlock()
		return s.mcpPolicyIdentityLocked(), ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return MCPPolicyIdentity{}, err
	}
	meta, err := m.readSessionMetaReadOnly(ctx, id)
	if errors.Is(err, ErrSessionNotFound) {
		return MCPPolicyIdentity{}, tools.ErrProjectionSessionNotLive
	}
	if err != nil {
		return MCPPolicyIdentity{}, err
	}
	info := sessionInfoFromMeta(&meta)
	lineage, err := json.Marshal(info.Lineage, json.Deterministic(true))
	if err != nil {
		return MCPPolicyIdentity{}, err
	}
	return MCPPolicyIdentity{
		storedID: info.ID, storedLineage: string(lineage),
		profile: info.ProfileID, workspace: info.WorkspaceID, agent: info.AgentName, Kind: info.Type,
		permissions: info.EffectivePermissions, access: info.EffectiveWorkspaceAccess,
	}, ctx.Err()
}

func (s *Session) mcpPolicyIdentityLocked() MCPPolicyIdentity {
	return MCPPolicyIdentity{
		session:     s,
		lineage:     s.Lineage,
		profile:     s.ProfileID,
		workspace:   s.WorkspaceID,
		agent:       s.AgentName,
		permissions: reportedPermissionMode(s.EffectivePermissions, s.permissionModeDegradedLocked()),
		Kind:        s.Type,
		instance:    s.InstanceID,
		access:      s.EffectiveWorkspaceAccess,
	}
}

func (s *Session) permissionModeDegradedLocked() bool {
	if s.process == nil {
		return s.ACPCaps.PermissionModeDegraded
	}
	if proc, ok := s.process.native.(*acp.AgentProcess); ok {
		return proc.PermissionModeDegraded()
	}
	return s.process.CapsSnapshot().PermissionModeDegraded
}

func (m *Manager) MCPProjectionSessionScope(id string) (tools.Scope, string, bool) {
	s, ok := m.Get(id)
	if !ok {
		return tools.Scope{}, "", false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return tools.Scope{SessionID: s.ID, ProfileID: s.ProfileID, WorkspaceID: s.WorkspaceID, AgentName: s.AgentName},
		s.EffectiveWorkspaceAccess, true
}

// MCPSummaryIdentity captures only inputs to a bound session's MCP summary.
type MCPSummaryIdentity struct {
	policy                                                           MCPPolicyIdentity
	process                                                          *AgentProcess
	generation, selectionRevision                                    int64
	requiresReload                                                   bool
	bound, mode, runtime, hosted, direct, served, provider, worktree string
	request                                                          *runtimemcp.Request
	reload                                                           *reloadRecord
}

func (s *Session) mcpSummaryIdentityLocked() MCPSummaryIdentity {
	return MCPSummaryIdentity{
		policy: s.mcpPolicyIdentityLocked(), process: s.process, generation: s.RuntimeGeneration,
		selectionRevision: s.RuntimeSelectionRevision, requiresReload: s.hostedMCPRequiresReload,
		bound: s.activation.boundDigest, mode: s.activation.runtimeMCP, runtime: s.activation.runtimeDigest,
		hosted: s.hostedMCPDigest, direct: s.directMCPDigest, provider: s.Provider, worktree: s.WorktreeID,
		request: s.activation.runtimeRequest, reload: s.activation.lastReload,
	}
}

func (m *Manager) servedMCPCatalog(id string) (string, bool) {
	if reader, ok := m.hostedMCP.(interface{ ServedCatalogDigest(string) string }); ok {
		return reader.ServedCatalogDigest(id), true
	}
	return "", false
}

// BoundMCPSummaryIdentity avoids cloning the session status and lineage on idle polls.
func (m *Manager) BoundMCPSummaryIdentity(id string) (tools.Scope, MCPSummaryIdentity, bool) {
	s, exists := m.Get(id)
	if !exists {
		return tools.Scope{}, MCPSummaryIdentity{}, false
	}
	s.mu.RLock()
	if s.process == nil {
		s.mu.RUnlock()
		return tools.Scope{}, MCPSummaryIdentity{}, false
	}
	identity := s.mcpSummaryIdentityLocked()
	s.mu.RUnlock()
	identity.served, _ = m.servedMCPCatalog(id)
	policy := identity.policy
	return tools.Scope{
		SessionID:   id,
		ProfileID:   policy.profile,
		WorkspaceID: policy.workspace,
		AgentName:   policy.agent,
	}, identity, true
}
