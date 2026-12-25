package daemon

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/resources"
	settingspkg "github.com/compozy/compozy/internal/settings"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type ConsentDecision = settingspkg.ConsentDecision
type MCPApproval = store.MCPApproval

type MCPApprovalStore interface {
	ListMCPServerApprovals(context.Context, string, string) ([]MCPApproval, error)
	PutMCPServerApproval(context.Context, MCPApproval) error
	DeleteMCPServerApproval(context.Context, string, string, string, string) error
}

type mcpApprovalCache struct {
	mu     sync.Mutex
	scopes map[mcpApprovalScope][]MCPApproval
}

type mcpApprovalScope struct{ profile, workspace string }

func (s *bootState) mcpApprovalRecords(ctx context.Context, profileID, workspaceID string) ([]MCPApproval, error) {
	s.mcpApprovals.mu.Lock()
	defer s.mcpApprovals.mu.Unlock()
	key := mcpApprovalScope{profileID, workspaceID}
	if records, ok := s.mcpApprovals.scopes[key]; ok {
		return records, nil
	}
	repository, ok := s.registry.(MCPApprovalStore)
	if !ok {
		return nil, nil
	}
	records, err := repository.ListMCPServerApprovals(ctx, profileID, workspaceID)
	if err != nil {
		return nil, err
	}
	if s.mcpApprovals.scopes == nil {
		s.mcpApprovals.scopes = make(map[mcpApprovalScope][]MCPApproval)
	}
	s.mcpApprovals.scopes[key] = records
	return records, nil
}

func (s *bootState) invalidateMCPApprovals(profileID, workspaceID string) {
	s.mcpApprovals.mu.Lock()
	delete(s.mcpApprovals.scopes, mcpApprovalScope{profileID, workspaceID})
	s.mcpApprovals.mu.Unlock()
	if clearer, ok := s.mcpAuthStatus.(interface{ ClearCatalogPolls() }); ok {
		clearer.ClearCatalogPolls()
	}
	if s.toolProjectionEpoch != nil {
		s.toolProjectionEpoch.Advance()
	}
	s.signalMCPCatalogRefresh()
}

func mcpDefinitionConsent(
	ctx context.Context,
	state *bootState,
	scope toolspkg.Scope,
	record resources.Record[config.MCPServer],
	server config.MCPServer,
) (ConsentDecision, error) {
	digest, err := state.mcpDefinitionDigest(server)
	if err != nil {
		return ConsentDecision{}, err
	}
	decision := ConsentDecision{DefinitionDigest: digest}
	if mcpRecordNeedsNoApproval(record) {
		decision.Admitted = true
		return decision, nil
	}
	profileID := strings.TrimSpace(scope.ProfileID)
	if profileID == "" {
		profileID = store.DefaultProfileID
	}
	workspaceID, _, err := mcpResourceProjectionWorkspace(record.Scope)
	if err != nil {
		return decision, err
	}
	if scope.WorkspaceID != "" && scope.WorkspaceID != workspaceID {
		return decision, nil
	}
	externalDefault := state.currentConfig().Tools.Policy.ExternalDefault
	var resolvedRootDir string
	if state.workspaceResolver != nil && scope.WorkspaceID != "" {
		profileName := daemonDefaultProfileName
		if state.profiles != nil {
			profileName, err = state.profiles.ProfileName(ctx, profileID)
			if err != nil {
				return decision, err
			}
		}
		resolved, resolveErr := state.workspaceResolver.ResolveAgentConfig(ctx, scope.WorkspaceID, profileName)
		if resolveErr != nil {
			return decision, resolveErr
		}
		externalDefault = resolved.Config.Tools.Policy.ExternalDefault
		resolvedRootDir = resolved.RootDir
	}
	if externalDefault == config.ToolsExternalDefaultEnabled {
		decision.Admitted = true
		return decision, nil
	}
	decision.Waiting = true
	decision.Reason = "new"
	records, err := state.mcpApprovalRecords(ctx, profileID, workspaceID)
	if err != nil {
		return decision, err
	}
	sourceID, err := mcpApprovalSourceIDWithRoot(ctx, state, workspaceID, resolvedRootDir, server.DefinitionSource)
	if err != nil {
		return decision, err
	}
	return matchMCPApproval(decision, records, server.Name, sourceID, digest), nil
}

// mcpRecordNeedsNoApproval reports records that their owner already admitted, whatever they define.
func mcpRecordNeedsNoApproval(record resources.Record[config.MCPServer]) bool {
	return record.Owner.Kind == extensionResourceOwnerKind || record.Scope.Kind == resources.ResourceScopeKindUser ||
		record.Scope.Kind == resources.ResourceScopeKindProfile
}

// mcpDefinitionAdmission is mcpDefinitionConsent without a digest that cannot change the verdict.
// It still denies every record while the digest key is unavailable.
func mcpDefinitionAdmission(
	ctx context.Context,
	state *bootState,
	scope toolspkg.Scope,
	record resources.Record[config.MCPServer],
	server config.MCPServer,
) (ConsentDecision, error) {
	if !mcpRecordNeedsNoApproval(record) {
		return mcpDefinitionConsent(ctx, state, scope, record, server)
	}
	if _, err := state.mcpDefinitionDigestKey(); err != nil {
		return ConsentDecision{}, err
	}
	return ConsentDecision{Admitted: true}, nil
}

func matchMCPApproval(decision ConsentDecision, records []MCPApproval, name, sourceID, digest string) ConsentDecision {
	for _, approval := range records {
		if approval.ServerName != name || approval.SourceID != sourceID {
			continue
		}
		if approval.DefinitionDigest == digest {
			decision.Admitted, decision.Waiting, decision.Reason = true, false, ""
			return decision
		}
		decision.Reason = "changed"
	}
	return decision
}

func mcpResourceProjectionWorkspace(scope resources.ResourceScope) (string, string, error) {
	if scope.Kind == resources.ResourceScopeKindWorkspace {
		return scope.ID, "", nil
	}
	if scope.Kind == resources.ResourceScopeKindWorkspaceProfile {
		workspace, profile, ok := strings.Cut(scope.ID, "@pf:")
		if ok {
			return workspace, profile, nil
		}
	}
	return "", "", errors.New("daemon: MCP approval requires a workspace record")
}

func mcpApprovalSourceID(ctx context.Context, state *bootState, workspaceID, path string) (string, error) {
	return mcpApprovalSourceIDWithRoot(ctx, state, workspaceID, "", path)
}

func mcpApprovalSourceIDWithRoot(
	ctx context.Context, state *bootState, workspaceID, rootDir, path string,
) (string, error) {
	if path == "" {
		return "", errors.New("daemon: MCP declaring file is unavailable")
	}
	if rootDir == "" {
		if state.workspaceResolver == nil {
			return "", errors.New("daemon: MCP workspace resolver is unavailable")
		}
		workspace, err := state.workspaceResolver.ResolveAgentConfig(ctx, workspaceID, "")
		if err != nil {
			return "", err
		}
		rootDir = workspace.RootDir
	}
	relative, err := filepath.Rel(rootDir, path)
	if err != nil || !filepath.IsLocal(relative) {
		// Normalize system-root aliases while retaining the declaring filename, including
		// symlinks and literal percent escapes used by persisted approval identities.
		parent, canonicalErr := filepath.EvalSymlinks(filepath.Dir(path))
		if canonicalErr != nil {
			return "", canonicalErr
		}
		relative, err = filepath.Rel(rootDir, filepath.Join(parent, filepath.Base(path)))
	}
	if err != nil || !filepath.IsLocal(relative) {
		return "", errors.New("daemon: MCP declaring file is outside the workspace")
	}
	return filepath.ToSlash(relative), nil
}

func mcpSourceConsent(
	ctx context.Context,
	state *bootState,
	scope toolspkg.Scope,
	source toolspkg.SourceRef,
) (ConsentDecision, error) {
	return decideMCPSource(ctx, state, scope, source, mcpDefinitionConsent)
}

// mcpSourceAdmission serves policy and projection reads, which use only the verdict.
// Its DefinitionDigest can be empty. The MCP provider asks for this verdict when it resolves a tool
// (WithMCPConsent), so a source without approval has no tool to call.
func mcpSourceAdmission(
	ctx context.Context,
	state *bootState,
	scope toolspkg.Scope,
	source toolspkg.SourceRef,
) (ConsentDecision, error) {
	return decideMCPSource(ctx, state, scope, source, mcpDefinitionAdmission)
}

func decideMCPSource(
	ctx context.Context,
	state *bootState,
	scope toolspkg.Scope,
	source toolspkg.SourceRef,
	decide func(
		context.Context, *bootState, toolspkg.Scope, resources.Record[config.MCPServer], config.MCPServer,
	) (ConsentDecision, error),
) (ConsentDecision, error) {
	if source.ResourceID == "" {
		resolved, found, err := mcpSourceResource(ctx, state, source, "")
		if err != nil {
			return ConsentDecision{}, err
		}
		if found {
			source = resolved
		} else {
			resolved, err := resolveDaemonMCPServer(ctx, state, source, "")
			if err != nil {
				return ConsentDecision{}, err
			}
			decision, err := (settingsMCPConsent{state: state}).MCPConsent(
				ctx,
				settingsConsentRequest(resolved.Target, resolved.Server),
			)
			decision.Disabled = resolved.Server.IsDisabled()
			return decision, err
		}
	}
	if state.mcpServerCatalog == nil {
		return ConsentDecision{}, errors.New("daemon: MCP catalog is unavailable")
	}
	record, found := state.mcpServerCatalog.FindByID(source.ResourceID)
	if !found {
		return ConsentDecision{}, nil
	}
	server, err := projectProfileConfigMCPServer(ctx, state, record, scope.ProfileID, record.Spec)
	if err != nil {
		return ConsentDecision{}, err
	}
	if err := applyPublishedMCPEnablement(ctx, state, record, &server); err != nil {
		return ConsentDecision{}, err
	}
	decision, err := decide(ctx, state, scope, record, server)
	decision.Disabled = server.IsDisabled()
	return decision, err
}

func requireMCPSourceConsent(ctx context.Context, state *bootState, source toolspkg.SourceRef) error {
	decision, err := mcpSourceConsent(
		ctx,
		state,
		toolspkg.Scope{ProfileID: source.ProfileID, WorkspaceID: source.WorkspaceID},
		source,
	)
	if err != nil {
		return err
	}
	if decision.Disabled || !decision.Admitted {
		name := firstNonEmpty(source.RawServerName, source.Owner)
		message := fmt.Sprintf("%s was removed from CompozyOS", name)
		if decision.Disabled {
			message = fmt.Sprintf("MCP server %q is off", name)
		} else if decision.DefinitionDigest != "" {
			workspace := source.WorkspaceID
			if state.workspaceResolver != nil {
				if resolved, resolveErr := state.workspaceResolver.Resolve(ctx, workspace); resolveErr == nil {
					workspace = resolved.Name
				}
			}
			message = fmt.Sprintf(
				"%s is waiting for approval in %s. Allow it in Settings → MCP servers.",
				name,
				workspace,
			)
		}
		return toolspkg.NewToolError(
			"source_disabled",
			"",
			message,
			toolspkg.ErrToolDenied,
			toolspkg.ReasonSourceDisabled,
		)
	}
	return nil
}

func (s settingsMCPConsent) RecordWorkspaceMCPWrite(
	ctx context.Context,
	w settingspkg.WorkspaceMCPWrite,
) (string, error) {
	if w.Write == nil {
		return "", errors.New("daemon: MCP write is required")
	}
	if err := w.Write(); err != nil {
		return "", err
	}
	server := w.Server
	if w.ReadCommitted != nil {
		committed, err := w.ReadCommitted()
		if err != nil {
			return "MCP server saved but approval failed; waiting for approval", nil
		}
		server = committed
	}
	server.DefinitionSource = w.SourceID
	digest, err := s.state.mcpDefinitionDigest(server)
	if err == nil {
		_, err = s.ApproveMCP(
			ctx,
			settingspkg.MCPConsentRequest{
				ProfileName: w.ProfileName,
				WorkspaceID: w.WorkspaceID,
				Scope:       resourceScopeWorkspaceKind,
				Server:      server,
			},
			digest,
			false,
		)
	}
	if err != nil {
		return fmt.Sprintf("%s saved but approval failed; waiting for approval", server.Name), nil
	}
	return "", nil
}

func approvalTimestamp() time.Time { return time.Now().UTC() }

func (s *bootState) mcpDefinitionDigestKey() ([]byte, error) {
	if s == nil || s.mcpDigestKeys == nil {
		return nil, errors.New("daemon: MCP digest key provider is required")
	}
	return s.mcpDigestKeys.Key()
}

func (s *bootState) mcpDefinitionDigest(server config.MCPServer) (string, error) {
	key, err := s.mcpDefinitionDigestKey()
	if err != nil {
		return "", err
	}
	return config.MCPDefinitionDigest(server, key)
}
