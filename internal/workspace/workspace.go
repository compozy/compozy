// Package workspace defines workspace domain models, sentinel errors, and
// resolver contracts used across Compozy runtime packages.
package workspace

import (
	"context"
	"errors"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

var (
	// ErrWorkspaceNotFound reports that no registered workspace matched the lookup.
	ErrWorkspaceNotFound = errors.New("workspace not found")
	// ErrWorkspaceRootMissing reports that the registered workspace root no longer exists on disk.
	ErrWorkspaceRootMissing = errors.New("workspace root directory no longer exists")
	// ErrWorkspaceRootPermissionDenied reports that the workspace root cannot be accessed.
	ErrWorkspaceRootPermissionDenied = errors.New("workspace root permission denied")
	// ErrAgentNotAvailable reports that the requested agent cannot be resolved in the workspace.
	ErrAgentNotAvailable = errors.New("agent not available in workspace")
	// ErrWorkspaceResolverUnavailable reports that workspace resolution cannot run because its dependency is absent.
	ErrWorkspaceResolverUnavailable = errors.New("workspace resolver unavailable")
	// ErrWorkspaceNameTaken reports that a workspace name is already registered.
	ErrWorkspaceNameTaken = errors.New("workspace name already in use")
	// ErrWorkspacePathTaken reports that a workspace root path is already registered.
	ErrWorkspacePathTaken = errors.New("workspace path already registered")
	// ErrWorkspaceHasSessions reports that a workspace cannot be deleted because sessions still reference it.
	ErrWorkspaceHasSessions = errors.New("workspace has sessions")
	// ErrWorkspaceHasActiveSessions reports that a workspace cannot be deleted because active sessions are running.
	ErrWorkspaceHasActiveSessions = errors.New("workspace has active sessions")
	// ErrWorkspaceIdentityInvalid reports a malformed .compozy/workspace.toml identity file.
	ErrWorkspaceIdentityInvalid = errors.New("workspace identity invalid")
	// ErrWorkspaceIdentityPermissionDenied reports a fail-closed identity file permission failure.
	ErrWorkspaceIdentityPermissionDenied = errors.New("workspace identity permission denied")
	// ErrWorkspaceValidation reports an invalid mutable workspace field.
	ErrWorkspaceValidation = errors.New("workspace validation failed")
	// ErrWorkspaceDeletionIntentNotFound reports that no pending deletion owns the workspace id.
	ErrWorkspaceDeletionIntentNotFound = errors.New("workspace deletion intent not found")
	// ErrWorkspaceDeletionPending reports that workspace deletion still owns external resources.
	ErrWorkspaceDeletionPending = errors.New("workspace deletion is pending")
	// ErrOperatorHomeWorkspace reports that the operator home cannot be registered as a workspace.
	ErrOperatorHomeWorkspace = errors.New("the home folder cannot be registered as a workspace")
)

// Workspace is the persisted workspace registration stored in the global database.
type Workspace struct {
	ID             string
	RootDir        string
	AdditionalDirs []string
	Name           string
	DefaultAgent   string
	CreatedAt      time.Time
	UpdatedAt      time.Time
	ArchivedAt     *time.Time
	RootMissing    bool // Derived from the filesystem; never persisted.
}

// DeletionIntent preserves the registration snapshot required to finish external cleanup.
type DeletionIntent struct {
	Workspace   Workspace
	RequestedAt time.Time
}

// ResolvedWorkspace is the computed workspace snapshot returned by a resolver.
type ResolvedWorkspace struct {
	Scope ScopeKind
	Workspace
	WorkspaceID         string
	ProfileID           string
	ProfileName         string
	ProfileRoot         string
	ProfileDeclarations []ProfileDeclaration
	Config              compozyconfig.Config
	Agents              []compozyconfig.AgentDef
	AgentDiagnostics    []AgentDiagnostic
	Skills              []SkillPath
	ResolvedAt          time.Time
}

// ResolvedAgentConfig contains workspace identity and the configuration used to resolve agents.
type ResolvedAgentConfig struct {
	Workspace
	WorkspaceID string
	ProfileID   string
	ProfileName string
	Config      compozyconfig.Config
	Agents      []compozyconfig.AgentDef
}

// ProfileDeclaration identifies committed workspace content bound by profile name.
type ProfileDeclaration struct {
	Name string
	Path string
}

// AgentDiagnostic reports one workspace-visible AGENT.md file that could not be loaded.
type AgentDiagnostic struct {
	Name      string
	Path      string
	ErrorKind string
	Message   string
}

// SkillPath identifies a discovered skill directory and its origin.
type SkillPath struct {
	layer  compozyconfig.WorkspaceDiscoverySource
	Name   string
	Dir    string
	Source string
}

// RuntimeResolver resolves persisted workspaces into computed runtime snapshots.
type RuntimeResolver interface {
	Resolve(ctx context.Context, idOrPath string) (ResolvedWorkspace, error)
	ResolveOrRegister(ctx context.Context, path string) (ResolvedWorkspace, error)
}

// ProfileRuntimeResolver resolves a workspace with profile-bound resource layers.
type ProfileRuntimeResolver interface {
	RuntimeResolver
	ResolveForProfile(ctx context.Context, idOrPath string, profileName string) (ResolvedWorkspace, error)
}

// ProfileRegistrationResolver resolves or registers a workspace path while
// applying profile-bound resource layers in the same resolution pass.
type ProfileRegistrationResolver interface {
	ProfileRuntimeResolver
	ResolveOrRegisterForProfile(ctx context.Context, path string, profileName string) (ResolvedWorkspace, error)
}

// DiscoveryLayer distinguishes project roots from personal roots with the same source slug.
func (s SkillPath) DiscoveryLayer() compozyconfig.WorkspaceDiscoverySource {
	if s.layer != "" {
		return s.layer
	}
	return compozyconfig.WorkspaceDiscoverySource(s.Source)
}
