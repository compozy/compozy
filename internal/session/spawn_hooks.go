package session

import (
	"context"
	"errors"

	"fmt"
	"slices"
	"strings"
	"time"

	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) dispatchSpawnPreCreateWithPolicies(
	ctx context.Context,
	parent *Info,
	optsInput *SpawnOpts,
	lineage *store.SessionLineage,
	parentPolicy store.SessionPermissionPolicy,
	childPolicy store.SessionPermissionPolicy,
) (SpawnOpts, *store.SessionLineage, bool, error) {
	opts := *optsInput
	if m.hooks.Spawn == nil {
		return opts, lineage, false, nil
	}
	expectedSubagent := opts.Subagent
	if expectedSubagent != nil {
		expected := *expectedSubagent
		expectedSubagent = &expected
	}
	payload := hookspkg.SpawnPreCreatePayload{
		Event:             hookspkg.HookSpawnPreCreate,
		Subagent:          opts.Subagent,
		Timestamp:         m.now().UTC(),
		SpawnContext:      spawnHookContext(parent, nil, lineage, opts.AgentName, opts.SpawnRole),
		ParentPermissions: hookPermissionSetFromPolicy(parentPolicy),
		ChildPermissions:  hookPermissionSetFromPolicy(childPolicy),
	}
	result, err := m.hooks.spawn().DispatchSpawnPreCreate(ctx, payload)
	if err != nil {
		if denial, denied := errors.AsType[*hookspkg.DeniedError](
			err,
		); denied &&
			opts.SpawnRole == store.SubagentSpawnRole {
			return SpawnOpts{}, nil, false, &SubagentError{
				Code:    subagentCapabilityDeniedCode,
				Message: denial.Reason,
				Err:     errors.Join(ErrSubagentCapabilityDenied, err),
			}
		}
		return SpawnOpts{}, nil, false, fmt.Errorf("%w: %w", ErrSpawnPermissionDenied, err)
	}
	if result.Denied {
		reason := strings.TrimSpace(result.DenyReason)
		if reason == "" {
			reason = "spawn denied by hook"
		}
		if opts.SpawnRole == store.SubagentSpawnRole {
			return SpawnOpts{}, nil, false, &SubagentError{
				Code:    subagentCapabilityDeniedCode,
				Message: reason,
				Err:     ErrSubagentCapabilityDenied,
			}
		}
		return SpawnOpts{}, nil, false, fmt.Errorf("%w: %s", ErrSpawnPermissionDenied, reason)
	}

	if err := validateSubagentSpawnHook(opts.SpawnRole, expectedSubagent, &result); err != nil {
		return SpawnOpts{}, nil, false, err
	}
	beforeAgent, beforeRole, beforeTTL := opts.AgentName, opts.SpawnRole, opts.TTL
	opts.AgentName = strings.TrimSpace(result.AgentName)
	opts.SpawnRole = normalizeSpawnRole(result.SpawnRole)
	opts.TTL = time.Duration(result.TTLSeconds) * time.Second
	opts.hookFolders = spawnHookFolders(&result)
	narrowed := policyFromHookPermissionSet(result.ChildPermissions)
	if err := ValidatePermissionSubset(childPolicy, narrowed); err != nil {
		return SpawnOpts{}, nil, false, err
	}
	policyChanged := applySpawnHookPermissions(&opts, childPolicy, narrowed)
	authorityChanged := policyChanged || opts.AgentName != beforeAgent
	if !authorityChanged && opts.SpawnRole == beforeRole && opts.TTL == beforeTTL {
		return opts, lineage, false, nil
	}
	normalized, err := normalizeSpawnOpts(&opts)
	if err != nil {
		return SpawnOpts{}, nil, false, err
	}
	lineage, err = m.spawnLineage(ctx, parent, &normalized)
	if err != nil {
		return SpawnOpts{}, nil, false, err
	}
	return normalized, lineage, authorityChanged, nil
}

// spawnHookFolders returns the last folder list that a hook named, or the list in the final payload.
func spawnHookFolders(result *hookspkg.SpawnPreCreatePayload) []string {
	if result.NamedFolders == nil && result.ChildPermissions != nil {
		return result.ChildPermissions.WorkspacePaths
	}
	return result.NamedFolders
}

func applySpawnHookPermissions(opts *SpawnOpts, childPolicy, narrowed store.SessionPermissionPolicy) bool {
	opts.PermissionPolicy = store.NormalizeSessionPermissionPolicy(opts.PermissionPolicy)
	changed := !slices.Equal(opts.PermissionPolicy.Skills, narrowed.Skills)
	opts.PermissionPolicy.Skills = narrowed.Skills
	if !slices.Equal(childPolicy.WorkspacePaths, narrowed.WorkspacePaths) {
		opts.PermissionPolicy.WorkspacePaths = narrowed.WorkspacePaths
		opts.PermissionPolicy.WorkspacePathsMode = store.PermissionList
		changed = true
	}
	if !slices.Equal(childPolicy.Tools, narrowed.Tools) {
		opts.PermissionPolicy.Tools = narrowed.Tools
		opts.PermissionPolicy.ToolsMode = store.PermissionList
		opts.PermissionPolicy.MaterializedTools = false
		changed = true
	}
	if !slices.Equal(childPolicy.MCPServers, narrowed.MCPServers) {
		opts.PermissionPolicy.MCPServers = narrowed.MCPServers
		opts.PermissionPolicy.MCPServersMode = store.PermissionList
		changed = true
	}
	return changed
}

func validateSubagentSpawnHook(
	role string,
	expectedSubagent *hookspkg.SubagentSpawnPayload,
	result *hookspkg.SpawnPreCreatePayload,
) error {
	if expectedSubagent != nil &&
		(result.Subagent == nil || result.Subagent.Isolation != expectedSubagent.Isolation ||
			result.Subagent.WorktreeID != expectedSubagent.WorktreeID) {
		return &SubagentError{
			Code:    subagentCapabilityDeniedCode,
			Message: "inherited worktree binding is immutable",
			Err:     ErrSubagentCapabilityDenied,
		}
	}
	if role == store.SubagentSpawnRole &&
		(result.TTLSeconds != 0 || result.SpawnRole != store.SubagentSpawnRole) {
		return ErrSubagentCapabilityDenied
	}
	return nil
}

func (m *Manager) dispatchSpawnCreatedWithPolicies(
	ctx context.Context,
	parent *Info,
	child *Info,
	parentPolicy store.SessionPermissionPolicy,
	childPolicy store.SessionPermissionPolicy,
) error {
	if m.hooks.Spawn == nil || parent == nil || child == nil || child.Lineage == nil {
		return nil
	}
	lineage := store.NormalizeSessionLineage(child.ID, child.Lineage)
	payload := hookspkg.SpawnCreatedPayload{
		Event:             hookspkg.HookSpawnCreated,
		Timestamp:         m.now().UTC(),
		SpawnContext:      spawnHookContext(parent, child, lineage, child.AgentName, lineage.SpawnRole),
		ParentPermissions: hookPermissionSetFromPolicy(parentPolicy),
		ChildPermissions:  hookPermissionSetFromPolicy(childPolicy),
	}
	_, err := m.hooks.spawn().DispatchSpawnCreated(ctx, payload)
	return err
}

func spawnHookContext(
	parent *Info,
	child *Info,
	lineage *store.SessionLineage,
	agentName string,
	spawnRole string,
) hookspkg.SpawnContext {
	ctx := hookspkg.SpawnContext{
		AgentName:        strings.TrimSpace(agentName),
		SpawnRole:        strings.TrimSpace(spawnRole),
		ParentSessionID:  strings.TrimSpace(lineage.ParentSessionID),
		RootSessionID:    strings.TrimSpace(lineage.RootSessionID),
		SpawnDepth:       lineage.SpawnDepth,
		AutoStopOnParent: lineage.AutoStopOnParent,
		TTLSeconds:       lineage.SpawnBudget.TTLSeconds,
	}
	if parent != nil {
		ctx.ProfileID = strings.TrimSpace(parent.ProfileID)
		ctx.WorkspaceID = strings.TrimSpace(parent.WorkspaceID)
		ctx.Workspace = strings.TrimSpace(parent.Workspace)
		ctx.ParentSoulDigest = strings.TrimSpace(parent.SoulDigest)
	}
	if child != nil {
		ctx.ProfileID = strings.TrimSpace(child.ProfileID)
		ctx.ChildSessionID = strings.TrimSpace(child.ID)
		ctx.WorkspaceID = strings.TrimSpace(child.WorkspaceID)
		ctx.Workspace = strings.TrimSpace(child.Workspace)
		ctx.SoulSnapshotID = strings.TrimSpace(child.SoulSnapshotID)
		ctx.SoulDigest = strings.TrimSpace(child.SoulDigest)
		if value := strings.TrimSpace(child.ParentSoulDigest); value != "" {
			ctx.ParentSoulDigest = value
		}
	}
	return ctx
}
