package session

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (m *Manager) prepareCreateStart(ctx context.Context, opts *CreateOpts) (sessionStartSpec, error) {
	opts, err := m.dispatchSessionPreCreate(ctx, opts)
	if err != nil {
		return sessionStartSpec{}, err
	}
	return m.resolveCreateStartSpec(ctx, opts)
}

func (m *Manager) resolveCreateStartSpec(ctx context.Context, opts *CreateOpts) (sessionStartSpec, error) {
	sessionType := normalizeSessionType(opts.Type)
	if err := validateCoordinatorExecutionTarget(opts, sessionType); err != nil {
		return sessionStartSpec{}, err
	}

	location, err := m.resolveCreateLocation(ctx, opts)
	if err != nil {
		return sessionStartSpec{}, err
	}

	agentName, err := compozyconfig.ResolveAgentName(opts.AgentName, location.workspace.Config.Defaults)
	if err != nil {
		return sessionStartSpec{}, fmt.Errorf("session: resolve agent name: %w", err)
	}
	sessionID, lineage, err := m.createSessionLineage(ctx, sessionType, location.workspace.ID, opts)
	if err != nil {
		return sessionStartSpec{}, err
	}
	requestedSpeed, acpOptions, err := normalizeCreateRuntimeOptions(opts)
	if err != nil {
		return sessionStartSpec{}, err
	}
	selectedRuntime, selectionRevision, err := deriveSelectedRuntime(opts, requestedSpeed, acpOptions)
	if err != nil {
		return sessionStartSpec{}, err
	}
	if opts.Creator.Limits != nil && opts.Creator.Origin.Kind != "" {
		opts.Origin = opts.Creator.Origin
	}
	initiatorKind, initiatorID, err := m.resolveCreateInitiator(ctx, opts.Origin, sessionID, lineage)
	if err != nil {
		return sessionStartSpec{}, err
	}
	return sessionStartSpec{
		computerPlacement: opts.ComputerPlacement,
		creator:           opts.Creator,
		initiatorKind:     initiatorKind, initiatorID: initiatorID,
		instanceID:               opts.InstanceID,
		sessionID:                sessionID,
		origin:                   opts.Origin,
		profileID:                normalizeCreateProfileID(opts.ProfileID),
		sessionName:              strings.TrimSpace(opts.Name),
		agentName:                strings.TrimSpace(agentName),
		provider:                 strings.TrimSpace(opts.Provider),
		model:                    strings.TrimSpace(opts.Model),
		command:                  strings.TrimSpace(opts.Command),
		sessionEnv:               compozyconfig.MergeSessionEnv(nil, opts.SessionEnv),
		chainOwner:               opts.ChainOwner,
		reasoningEffort:          strings.TrimSpace(opts.ReasoningEffort),
		speed:                    requestedSpeed,
		acpOptions:               acpOptions,
		selectedRuntime:          selectedRuntime,
		runtimeSelectionRevision: selectionRevision,
		permissions:              opts.Permissions,
		workspace:                location.workspace,
		worktreeID:               location.worktreeID,
		worktreeRoot:             location.worktreeRoot,
		cwd:                      location.cwd,
		promptOverlay:            overlayWithSideBoundary(lineage, opts.PromptOverlay),
		contractOverlay:          strings.TrimSpace(opts.ContractOverlay),
		runtimeMode:              strings.TrimSpace(opts.RuntimeMode),
		sessionType:              sessionType,
		lineage:                  lineage,
		preserveDelegationPolicy: opts.Lineage != nil,
		allowedToolsOverride:     append([]string(nil), opts.AllowedToolsOverride...),
		deniedToolsOverride:      append([]string(nil), opts.DeniedToolsOverride...),
		creationProfile:          cloneCreationProfile(opts.CreationProfile),
		creationIdentity:         cloneCreationIdentity(opts.CreationIdentity),
		creationIdentityPinned:   opts.CreationProfile != nil || opts.CreationIdentity != nil,
		creationIdentityEnabled:  true,
		discardStartFailure:      opts.DiscardStartFailure,
		discardStartFailureWhen:  opts.DiscardStartFailureWhen,
		parentSoulDigest:         strings.TrimSpace(opts.ParentSoulDigest),
		derivation:               store.CloneSessionDerivation(opts.Derivation),
		importedContext:          store.CloneSessionImportedContext(opts.ImportedContext),
		deriveReceipt:            cloneDerivationReceipt(opts.deriveReceipt),
		postEvent:                hookspkg.HookSessionPostCreate,
		startAction:              sessionStartActionCreate,
		createSessionDir:         true,
	}, nil
}

// deriveSelectedRuntime returns the selected runtime a continued or forked child starts
// with: the runtime its derive chose, recorded as the first selection write.
func deriveSelectedRuntime(
	opts *CreateOpts,
	speed speedpkg.Speed,
	acpOptions []acp.SessionConfigOptionSelection,
) (*RuntimeSelection, int64, error) {
	// A runtime without a provider (a model or speed alone) refines the agent default at
	// the bind and records no selection.
	if !opts.deriveSelectsRuntime || strings.TrimSpace(opts.Provider) == "" {
		return nil, 0, nil
	}
	selection, err := NormalizeRuntimeSelection(RuntimeSelection{
		Provider: opts.Provider, Model: opts.Model, ReasoningEffort: opts.ReasoningEffort,
		Speed: speed, ACPOptions: acpOptions,
	})
	if err != nil {
		return nil, 0, err
	}
	return &selection, 1, nil
}

func normalizeCreateProfileID(profileID string) string {
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		return store.DefaultProfileID
	}
	return profileID
}

type createLocation struct {
	workspace    workspacepkg.ResolvedWorkspace
	worktreeID   string
	worktreeRoot string
	cwd          string
}

func (m *Manager) resolveCreateLocation(ctx context.Context, opts *CreateOpts) (createLocation, error) {
	resolved, err := m.resolveCreateWorkspace(ctx, opts)
	if err != nil {
		return createLocation{}, err
	}
	worktreeID, worktreeRoot, err := m.resolveSessionWorktree(ctx, resolved.ID, opts.Worktree)
	if err != nil {
		return createLocation{}, err
	}
	executionRoot := resolved.RootDir
	if worktreeRoot != "" {
		executionRoot = worktreeRoot
	}
	cwd, err := ResolveSessionCWD(executionRoot, opts.CWD)
	if err != nil {
		return createLocation{}, err
	}
	return createLocation{
		workspace: resolved, worktreeID: worktreeID, worktreeRoot: worktreeRoot,
		cwd: cwd,
	}, nil
}

func validateCoordinatorExecutionTarget(opts *CreateOpts, sessionType Type) error {
	if sessionType != SessionTypeCoordinator {
		return nil
	}
	if strings.TrimSpace(opts.Worktree) != "" {
		return fmt.Errorf("%w: coordinator sessions cannot bind a worktree", ErrValidation)
	}
	if strings.TrimSpace(opts.CWD) != "" {
		return fmt.Errorf("%w: coordinator sessions cannot set cwd", ErrValidation)
	}
	return nil
}

func (m *Manager) createSessionID(desired string) (string, error) {
	sessionID := strings.TrimSpace(desired)
	if sessionID == "" {
		generated, err := m.newSessionID()
		if err != nil {
			return "", fmt.Errorf("session: generate session id: %w", err)
		}
		sessionID = strings.TrimSpace(generated)
		if sessionID == "" {
			return "", errors.New("session: session id generator returned empty id")
		}
	}
	if sessionID == "." || sessionID == ".." ||
		filepath.Base(sessionID) != sessionID ||
		strings.ContainsAny(sessionID, `/\\`) {
		return "", fmt.Errorf("%w: invalid preallocated session id %q", ErrValidation, sessionID)
	}
	return sessionID, nil
}

// ResolveSessionCWD normalizes a creation CWD and rejects execution-root escape.
func ResolveSessionCWD(root string, requested string) (string, error) {
	target, err := resolveContainedDirectory(root, requested)
	if err != nil {
		return "", fmt.Errorf(
			"%w: session cwd escapes root: %w",
			ErrValidation,
			err,
		)
	}
	return target, nil
}

func (m *Manager) createSessionLineage(
	ctx context.Context,
	sessionType Type,
	workspaceID string,
	opts *CreateOpts,
) (string, *store.SessionLineage, error) {
	sessionID, err := m.createSessionID(opts.DesiredSessionID)
	if err != nil {
		return "", nil, err
	}
	if err := m.unlinkInferredParent(ctx, workspaceID, opts); err != nil {
		return "", nil, err
	}
	lineage, err := m.normalizeCreateOptsLineage(ctx, sessionID, sessionType, workspaceID, opts)
	if err == nil {
		policy := lineage.PermissionPolicy.Thaw()
		if policy.WorkspacePathsMode == "" && len(policy.WorkspacePaths) > 0 {
			policy.WorkspacePathsMode = store.PermissionList
		}
		policy.WorkspacePathsMode = store.EffectivePathsMode(
			policy.WorkspacePathsMode,
			lineage.Kind,
			string(sessionType),
			0,
		)
		if policy.MCPServersMode == "" {
			policy.MCPServersMode = store.PermissionInherit
			if sessionType == SessionTypeSpawned || sessionType == SessionTypeCoordinator ||
				(len(policy.MCPServers) > 0 && !policy.MaterializedMCPServers) {
				policy.MCPServersMode = store.PermissionList
			}
		}
		if policy.ToolsMode == "" {
			policy.ToolsMode = store.PermissionInherit
			if sessionType == SessionTypeSpawned || sessionType == SessionTypeCoordinator {
				policy.ToolsMode = store.PermissionList
			}
		}
		lineage.PermissionPolicy = store.FreezePermissionPolicy(policy)
	}
	return sessionID, lineage, err
}

func (m *Manager) resolveCreateInitiator(
	ctx context.Context,
	origin workspaceaccess.Origin,
	sessionID string,
	lineage *store.SessionLineage,
) (string, string, error) {
	if lineage == nil || lineage.RootSessionID == "" || lineage.RootSessionID == sessionID {
		return string(origin.Kind), origin.ID, nil
	}
	root, err := m.readMetaWithContext(ctx, lineage.RootSessionID)
	if errors.Is(err, ErrSessionNotFound) {
		return "", "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("session: resolve root initiator: %w", err)
	}
	return root.InitiatorKind, root.InitiatorID, nil
}
