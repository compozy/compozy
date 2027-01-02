package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	workspacepkg "github.com/compozy/compozy/internal/workspace"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const (
	// DefaultSpawnRole is used when an agent omits the advisory child role.
	DefaultSpawnRole = "worker"
	// SpawnRoleAutoTitle marks daemon-owned title generator children.
	SpawnRoleAutoTitle    = store.SpawnRoleAutoTitle
	SpawnRoleActionReview = store.SpawnRoleActionReview
	SpawnRoleBackground   = store.SpawnRoleBackground
)

var (
	// ErrSpawnValidation reports a structurally invalid spawn request.
	ErrSpawnValidation = errors.New("session: spawn validation failed")
	// ErrSpawnPermissionDenied reports a failed permission narrowing check.
	ErrSpawnPermissionDenied = errors.New("session: spawn permission denied")
	// ErrSpawnLimitExceeded reports a depth, child, or workspace cap violation.
	ErrSpawnLimitExceeded = errors.New("session: spawn limit exceeded")
)

// SpawnOpts defines the safe child-session creation request accepted by the manager.
type SpawnOpts struct {
	CreatorLimits   *store.CreatorLimits `json:"-"`
	ParentTurnID    string
	Permissions     compozyconfig.PermissionMode
	Subagent        *hookspkg.SubagentSpawnPayload
	ParentSessionID string
	// InheritedWorktreeID is daemon-owned structural context copied from the parent.
	// Public callers cannot select or override it.
	InheritedWorktreeID string
	IsolatedWorktreeID  string
	AgentName           string
	Provider            string
	Model               string
	ReasoningEffort     string
	Speed               speedpkg.Speed
	ACPOptions          []acp.SessionConfigOptionSelection
	Name                string
	Workspace           string
	WorkspacePath       string
	PromptOverlay       string
	SpawnRole           string
	TTL                 time.Duration
	AutoStopOnParent    bool
	NotifyCreator       bool
	NotifyCreatorSet    bool
	PermissionPolicy    store.SessionPermissionPolicy
	// InheritPermissions starts from the parent's ceiling; PermissionNarrowing lists
	// replace only the categories they set. Without it, PermissionPolicy is literal.
	InheritPermissions  bool
	PermissionNarrowing *SubagentPermissionNarrowing
	// Toolsets selects parent-granted tools by toolset ID; it never widens the parent.
	Toolsets       []string
	IdempotencyKey string
	// DiscardStartFailure is reserved for ephemeral internal role attempts.
	DiscardStartFailure bool
	// Command is an explicit launch command for this attempt (a fallback route's account).
	Command    string
	SessionEnv compozyconfig.SessionEnv
	// ChainOwner declares who owns the fallback chain; see CreateOpts.ChainOwner.
	ChainOwner ChainOwner
	// resolvedParentAuthority carries a parent ceiling already computed by the caller
	// (such as subagent delegation) so prepareSpawn does not recompute it.
	resolvedParentAuthority *store.SessionPermissionPolicy
	// Only a reserved delegation can outlive the turn that requested it.
	queuedGrant  *subagentStartGrant
	subagentSlot *agentStartSlot
	// The last folder list that a hook named. Nil means that no hook named one, which differs from an empty list.
	hookFolders []string
}

const workspacePathsPermission = "workspace_paths"

type permissionCategory struct {
	name   string
	values func(store.SessionPermissionPolicy) []string
}

var knownPermissionCategories = []permissionCategory{
	{name: "tools", values: func(p store.SessionPermissionPolicy) []string { return p.Tools }},
	{name: "skills", values: func(p store.SessionPermissionPolicy) []string { return p.Skills }},
	{name: "mcp_servers", values: func(p store.SessionPermissionPolicy) []string { return p.MCPServers }},
	{
		name:   workspacePathsPermission,
		values: func(p store.SessionPermissionPolicy) []string { return p.WorkspacePaths },
	},
}

// Spawn creates a bounded child session after enforcing lineage, TTL, caps,
// workspace bounds, and permission narrowing.
func (m *Manager) Spawn(ctx context.Context, opts *SpawnOpts) (*Session, error) {
	if m == nil {
		return nil, errors.New("session: manager is required")
	}
	if ctx == nil {
		return nil, errors.New("session: spawn context is required")
	}

	// The wait comes before the locks below: a stop also takes the spawn admission lock.
	ctx, releaseSlot, err := m.holdSpawnAgentSlot(ctx, opts)
	if err != nil {
		return nil, err
	}
	var started *Session
	defer func() { releaseSlot(started) }()

	if opts != nil {
		moveCtx, releaseMove, err := m.guardMove(ctx, opts.ParentSessionID, moveWrite)
		if err != nil {
			return nil, err
		}
		defer releaseMove()
		ctx = moveCtx
	}

	// The admission of new work covers the complete start, like Create.
	defer m.trackSessionStartAdmission()()
	admitted, err := m.admitSpawn(ctx, opts)
	if err != nil {
		return nil, err
	}
	if admitted.existing != nil {
		if err := waitForSessionStartRun(ctx, admitted.existingStart); err != nil {
			return nil, err
		}
		return admitted.existing, nil
	}
	if err := m.runAcceptedSessionStartAndDispatch(admitted.start); err != nil {
		return nil, err
	}
	child := admitted.start.session
	started = child
	if hookErr := m.dispatchSpawnCreatedWithPolicies(
		ctx, admitted.parent, child.Info(), admitted.parentPolicy, admitted.childPolicy,
	); hookErr != nil {
		return child, fmt.Errorf("session: dispatch spawn created hooks for %q: %w", child.ID, hookErr)
	}
	return child, nil
}

func spawnCreateOptions(
	parent *Info,
	normalized *SpawnOpts,
	lineage *store.SessionLineage,
	desiredID string,
) *CreateOpts {
	workspaceRef, workspacePath := spawnWorkspaceCreateRefs(parent, normalized)
	return &CreateOpts{
		Creator: Creator{Limits: normalized.CreatorLimits},
		Origin: workspaceaccess.Origin{
			Kind:    workspaceaccess.ActorAgentSession,
			ID:      parent.ID,
			Ceiling: parent.EffectiveWorkspaceAccess,
		},
		DesiredSessionID:    desiredID,
		ProfileID:           strings.TrimSpace(parent.ProfileID),
		AgentName:           normalized.AgentName,
		Permissions:         normalized.Permissions,
		Provider:            normalized.Provider,
		Model:               normalized.Model,
		ReasoningEffort:     normalized.ReasoningEffort,
		Speed:               normalized.Speed,
		ACPOptions:          acp.CloneSessionConfigOptionSelections(normalized.ACPOptions),
		Name:                normalized.Name,
		Workspace:           workspaceRef,
		WorkspacePath:       workspacePath,
		Worktree:            normalized.InheritedWorktreeID,
		PromptOverlay:       normalized.PromptOverlay,
		RuntimeMode:         spawnRuntimeMode(normalized.SpawnRole),
		Type:                SessionTypeSpawned,
		Lineage:             lineage,
		ParentSoulDigest:    strings.TrimSpace(parent.SoulDigest),
		DiscardStartFailure: normalized.DiscardStartFailure,
		Command:             normalized.Command,
		SessionEnv:          compozyconfig.MergeSessionEnv(nil, normalized.SessionEnv),
		ChainOwner:          normalized.ChainOwner,
	}
}

func (m *Manager) prepareSpawn(
	ctx context.Context,
	opts *SpawnOpts,
) (SpawnOpts, *Info, *store.SessionLineage, error) {
	normalized, parent, lineage, _, _, err := m.prepareSpawnWithPolicies(ctx, opts)
	return normalized, parent, lineage, err
}

func (m *Manager) prepareSpawnWithPolicies(
	ctx context.Context,
	opts *SpawnOpts,
) (
	SpawnOpts, *Info, *store.SessionLineage,
	store.SessionPermissionPolicy, store.SessionPermissionPolicy, error,
) {
	var zeroPolicy store.SessionPermissionPolicy
	normalized, parent, err := m.prepareSpawnParentAndWorkspace(ctx, opts)
	if err != nil {
		return SpawnOpts{}, nil, nil, zeroPolicy, zeroPolicy, err
	}
	parentPolicy, err := m.resolveSpawnParentAuthority(ctx, parent, &normalized)
	if err != nil {
		return SpawnOpts{}, nil, nil, zeroPolicy, zeroPolicy, err
	}
	var childPolicy store.SessionPermissionPolicy
	var hasChildPolicy bool
	normalized.PermissionPolicy, childPolicy, hasChildPolicy, err = m.resolveSpawnPermissionPolicyWithCeiling(
		ctx, parent, &normalized, parentPolicy,
	)
	if err != nil {
		return SpawnOpts{}, nil, nil, zeroPolicy, zeroPolicy, err
	}
	lineage, err := m.spawnLineage(ctx, parent, &normalized)
	if err != nil {
		return SpawnOpts{}, nil, nil, zeroPolicy, zeroPolicy, err
	}
	if !hasChildPolicy {
		childPolicy, err = m.effectiveSpawnAuthority(ctx, parent, &normalized)
		if err != nil {
			return SpawnOpts{}, nil, nil, zeroPolicy, zeroPolicy, err
		}
	}
	if err := normalized.validateSpawnAuthority(parentPolicy, childPolicy); err != nil {
		return SpawnOpts{}, nil, nil, zeroPolicy, zeroPolicy, err
	}

	expectedWorktreeID := normalized.InheritedWorktreeID
	var authorityChanged bool
	normalized, lineage, authorityChanged, err = m.dispatchSpawnPreCreateWithPolicies(
		ctx, parent, &normalized, lineage, parentPolicy, childPolicy,
	)
	if err != nil {
		return SpawnOpts{}, nil, nil, zeroPolicy, zeroPolicy, err
	}
	if strings.TrimSpace(normalized.InheritedWorktreeID) != expectedWorktreeID {
		return SpawnOpts{}, nil, nil, zeroPolicy, zeroPolicy, spawnValidation("inherited worktree binding is immutable")
	}
	if authorityChanged {
		normalized, err = m.validateSpawnWorkspace(ctx, parent, &normalized)
		if err != nil {
			return SpawnOpts{}, nil, nil, zeroPolicy, zeroPolicy, err
		}
		childPolicy, err = m.effectiveSpawnAuthority(ctx, parent, &normalized)
		if err != nil {
			return SpawnOpts{}, nil, nil, zeroPolicy, zeroPolicy, err
		}
		if err := normalized.validateSpawnAuthority(parentPolicy, childPolicy); err != nil {
			return SpawnOpts{}, nil, nil, zeroPolicy, zeroPolicy, err
		}
	}
	return normalized, parent, lineage, parentPolicy, childPolicy, nil
}

func sideSpawnRoleAllowed(role string) bool {
	return role == store.SubagentSpawnRole || IsInternalSpawnRole(role)
}

func (m *Manager) prepareSpawnParentAndWorkspace(
	ctx context.Context, opts *SpawnOpts,
) (SpawnOpts, *Info, error) {
	normalized, err := normalizeSpawnOpts(opts)
	if err != nil {
		return SpawnOpts{}, nil, err
	}
	parent, err := m.spawnParent(ctx, normalized.ParentSessionID)
	if err != nil {
		return SpawnOpts{}, nil, err
	}
	if isSideLineage(parent.Lineage) && !sideSpawnRoleAllowed(normalized.SpawnRole) {
		return SpawnOpts{}, nil, ErrSideSpawnUnsupported
	}
	if parent.Type == SessionTypeTriage {
		return SpawnOpts{}, nil, acp.ErrPermissionDenied
	}
	if normalized.SpawnRole == store.SubagentSpawnRole {
		if err := m.validateSubagentSpawn(ctx, parent, &normalized); err != nil {
			return SpawnOpts{}, nil, err
		}
	}
	if normalized.Speed == "" {
		normalized.Speed = parent.Speed
	}
	normalized.InheritedWorktreeID = strings.TrimSpace(parent.WorktreeID)
	if normalized.IsolatedWorktreeID != "" {
		normalized.InheritedWorktreeID = normalized.IsolatedWorktreeID
	}
	normalized, err = m.validateSpawnWorkspace(ctx, parent, &normalized)
	if err != nil {
		return SpawnOpts{}, nil, err
	}
	return normalized, parent, nil
}

func (m *Manager) spawnParent(ctx context.Context, parentID string) (*Info, error) {
	parent, err := m.StoredStatus(ctx, parentID)
	if err != nil {
		return nil, fmt.Errorf("%w: parent session %q: %w", ErrSpawnValidation, parentID, err)
	}
	if parent == nil {
		return nil, fmt.Errorf("%w: parent session %q returned nil status", ErrSpawnValidation, parentID)
	}
	if _, err := m.projectSessionMoves(ctx, []*Info{parent}, false); err != nil {
		return nil, fmt.Errorf("%w: parent session %q: %w", ErrSpawnValidation, parentID, err)
	}
	parent.ReplacedBySessionID, err = m.currentSessionReplacement(ctx, parent.ID)
	if err != nil {
		return nil, fmt.Errorf("%w: parent session %q: %w", ErrSpawnValidation, parentID, err)
	}
	if parent.ReplacedBySessionID != "" {
		return nil, &store.SessionReplacedError{SuccessorID: parent.ReplacedBySessionID}
	}
	if parent.State != StateActive {
		return nil, fmt.Errorf("%w: parent session %q is %q", ErrSpawnValidation, parent.ID, parent.State)
	}
	parent.Lineage = store.NormalizeSessionLineage(parent.ID, parent.Lineage)
	return parent, nil
}

func (m *Manager) validateSpawnWorkspace(
	ctx context.Context,
	parent *Info,
	optsInput *SpawnOpts,
) (SpawnOpts, error) {
	opts := *optsInput
	if parent == nil {
		return SpawnOpts{}, spawnValidation("parent session is required")
	}
	refs := make([]string, 0, 2)
	if opts.Workspace != "" {
		refs = append(refs, opts.Workspace)
	}
	if opts.WorkspacePath != "" {
		refs = append(refs, opts.WorkspacePath)
	}
	if len(refs) == 0 {
		return opts, nil
	}
	resolver, err := m.requireWorkspaceResolver()
	if err != nil {
		return SpawnOpts{}, err
	}
	targetWorkspaceID := ""
	for index, ref := range refs {
		resolved, resolveErr := resolveWorkspaceForProfile(ctx, resolver, m.profileNames, ref, parent.ProfileID)
		if resolveErr != nil {
			return SpawnOpts{}, fmt.Errorf(
				"%w: resolve child workspace %q: %w",
				ErrSpawnValidation,
				ref,
				resolveErr,
			)
		}
		resolvedID := strings.TrimSpace(resolved.ID)
		if resolvedID == "" && resolved.Scope != workspacepkg.ScopeUser {
			return SpawnOpts{}, fmt.Errorf("%w: child workspace %q has no id", ErrSpawnValidation, ref)
		}
		if index > 0 && targetWorkspaceID != resolvedID {
			return SpawnOpts{}, fmt.Errorf("%w: child workspace references disagree", ErrSpawnValidation)
		}
		targetWorkspaceID = resolvedID
	}
	if err := m.authorizeSpawnWorkspace(ctx, parent, targetWorkspaceID); err != nil {
		return SpawnOpts{}, err
	}
	opts.Workspace = targetWorkspaceID
	if targetWorkspaceID == "" {
		opts.Workspace = workspaceaccess.UserSelector
		if opts.IsolatedWorktreeID != "" {
			return SpawnOpts{}, spawnValidation("User scope does not support worktrees")
		}
		opts.InheritedWorktreeID = ""
	}
	opts.WorkspacePath = ""
	return opts, nil
}

func (m *Manager) authorizeSpawnWorkspace(ctx context.Context, parent *Info, targetWorkspaceID string) error {
	parentWorkspaceID := strings.TrimSpace(parent.WorkspaceID)

	if parentWorkspaceID != targetWorkspaceID {
		policy := m.workspaceAccessPolicy()
		if policy == nil {
			return spawnWorkspaceAccessDenied(targetWorkspaceID, parentWorkspaceID)
		}
		decision, authorizeErr := workspaceaccess.AuthorizeForCall(ctx, policy, &workspaceaccess.Request{
			Actor: workspaceaccess.ActorRef{
				Kind:        workspaceaccess.ActorAgentSession,
				SessionID:   strings.TrimSpace(parent.ID),
				WorkspaceID: parentWorkspaceID,
				AgentName:   strings.TrimSpace(parent.AgentName),
			},
			Target: workspaceaccess.ScopeTarget(targetWorkspaceID, parent.ProfileID),
			Seam:   workspaceaccess.SeamSpawn,
		})
		if authorizeErr != nil {
			return fmt.Errorf(
				"%w: authorize child workspace %q: %w",
				ErrSpawnValidation,
				targetWorkspaceID,
				authorizeErr,
			)
		}
		if !decision.Allowed {
			return spawnWorkspaceAccessDenied(targetWorkspaceID, parentWorkspaceID)
		}
	}
	return nil
}

func (m *Manager) spawnLineage(
	ctx context.Context,
	parent *Info,
	opts *SpawnOpts,
) (*store.SessionLineage, error) {
	parentLineage := store.NormalizeSessionLineage(parent.ID, parent.Lineage)
	if opts.SpawnRole == store.SubagentSpawnRole {
		return store.NormalizeSessionLineage("", &store.SessionLineage{
			ParentSessionID:  parent.ID,
			RootSessionID:    parentLineage.RootSessionID,
			SpawnDepth:       parentLineage.SpawnDepth + 1,
			SpawnRole:        opts.SpawnRole,
			AutoStopOnParent: true,
			NotifyCreator:    false,
			PermissionPolicy: store.FreezePermissionPolicy(opts.PermissionPolicy),
		}), nil
	}
	budget := m.effectiveSpawnBudget(parentLineage.SpawnBudget)
	governance, err := m.spawnGovernanceForParent(ctx, parent)
	if err != nil {
		return nil, err
	}
	governedChildDepth := governance.depth + 1
	if governedChildDepth > budget.MaxDepth {
		return nil, &SpawnDepthError{Parent: parent.ID, ChildDepth: governedChildDepth, Max: budget.MaxDepth}
	}
	targetWorkspaceID := strings.TrimSpace(opts.Workspace)
	switch targetWorkspaceID {
	case workspaceaccess.UserSelector:
		targetWorkspaceID = ""
	case "":
		targetWorkspaceID = strings.TrimSpace(parent.WorkspaceID)
	}
	if err := m.validateSpawnCaps(ctx, parent, governance, budget, targetWorkspaceID); err != nil {
		return nil, err
	}

	rootID := strings.TrimSpace(parentLineage.RootSessionID)
	if rootID == "" {
		rootID = parent.ID
	}
	if rootID != governance.rootID {
		if _, statusErr := m.StoredStatus(ctx, rootID); statusErr != nil {
			if !errors.Is(statusErr, ErrSessionNotFound) {
				return nil, fmt.Errorf(
					"%w: resolve child lineage root %q: %w",
					ErrSpawnValidation,
					rootID,
					statusErr,
				)
			}
			rootID = governance.rootID
		}
	}
	ttlExpiresAt := m.now().UTC().Add(opts.TTL)
	budget.TTLSeconds = durationSecondsCeil(opts.TTL)
	return store.NormalizeSessionLineage("", &store.SessionLineage{
		ParentSessionID:  parent.ID,
		RootSessionID:    rootID,
		SpawnDepth:       parentLineage.SpawnDepth + 1,
		SpawnRole:        opts.SpawnRole,
		TTLExpiresAt:     &ttlExpiresAt,
		AutoStopOnParent: opts.AutoStopOnParent,
		NotifyCreator:    opts.NotifyCreator,
		SpawnBudget:      budget,
		PermissionPolicy: store.FreezePermissionPolicy(opts.PermissionPolicy),
	}), nil
}
