package situation

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/api/contract"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/session"
	skillspkg "github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/soul"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

const (
	// DefaultSectionLimit is the MVP bound for list sections inside agent context.
	DefaultSectionLimit = 8
	// ProvenanceSource identifies the local daemon context assembler.
	ProvenanceSource = "daemon.situation"
)

// WorkspaceResolver resolves persisted workspaces into runtime snapshots.
type WorkspaceResolver interface {
	Resolve(ctx context.Context, idOrPath string) (workspacepkg.ResolvedWorkspace, error)
}

// AgentResolver resolves one agent definition for a workspace.
type AgentResolver interface {
	ResolveAgent(name string, resolved *workspacepkg.ResolvedWorkspace) (compozyconfig.AgentDef, error)
}

// SkillRegistry resolves the active skill set for a workspace.
type SkillRegistry interface {
	ForWorkspace(ctx context.Context, resolved *workspacepkg.ResolvedWorkspace) ([]*skillspkg.Skill, error)
	ForAgent(
		ctx context.Context,
		resolved *workspacepkg.ResolvedWorkspace,
		agentName string,
	) ([]*skillspkg.Skill, error)
}

// ExecutionStore is the narrowed Loop execution read surface required by agent context.
type ExecutionStore interface {
	GetExecution(ctx context.Context, id string) (execution.Execution, error)
	ListExecutionsBySession(ctx context.Context, sessionID string) ([]execution.Execution, error)
	ListLoopRunExecutions(ctx context.Context, loopRunID string) ([]execution.Execution, error)
}

// SpawnAllowanceResolver resolves a session's child-spawn allowance with the spawn
// engine's ancestor walk.
type SpawnAllowanceResolver interface {
	ChildSpawnAllowance(ctx context.Context, info *session.Info) (session.ChildSpawnAllowance, error)
}

// SoulSnapshotStore loads immutable Soul snapshots for compact context projection.
type SoulSnapshotStore interface {
	GetSoulSnapshot(ctx context.Context, id string) (soul.Snapshot, error)
}

// Deps wires situation context to daemon-owned services. Function fields are
// evaluated at render time so daemon boot can install the provider before late
// runtime services are available.
type ContextObservation struct {
	Known      bool
	Used, Size int64
	Main       bool
	Threshold  float64
}

type Deps struct {
	Creator            func(context.Context, *session.Info) *contract.SessionStartedBy
	ContextUsage       func(context.Context, *session.Info) (ContextObservation, error)
	CompactionBoundary func(context.Context, string) (*int64, error)
	Subagents          func() SubagentProvider
	Now                func() time.Time
	// Timezone returns the user's IANA zone for the clock section; nil omits the section.
	Timezone func() string

	SectionLimit int

	WorkspaceResolver     WorkspaceResolver
	WorkspaceResolverFunc func() WorkspaceResolver
	AgentResolver         AgentResolver
	AgentResolverFunc     func() AgentResolver
	SkillRegistry         SkillRegistry
	SkillRegistryFunc     func() SkillRegistry
	ExecutionStore        ExecutionStore
	ExecutionStoreFunc    func() ExecutionStore

	SoulSnapshots     SoulSnapshotStore
	SoulSnapshotsFunc func() SoulSnapshotStore

	SpawnAllowance     SpawnAllowanceResolver
	SpawnAllowanceFunc func() SpawnAllowanceResolver
	// SpawnMaxChildren is session.spawn.max_children, the cap of a session without a
	// stored max_children. A non-positive value selects store.DefaultSpawnMaxChildren.
	SpawnMaxChildren int
}

// Service assembles contract.AgentContextPayload and renders prompt sections.
type Service struct {
	creator            func(context.Context, *session.Info) *contract.SessionStartedBy
	contextUsage       func(context.Context, *session.Info) (ContextObservation, error)
	compactionBoundary func(context.Context, string) (*int64, error)
	subagents          func() SubagentProvider
	now                func() time.Time
	timezone           func() string
	sectionLimit       int

	workspaceResolver     WorkspaceResolver
	workspaceResolverFunc func() WorkspaceResolver
	agentResolver         AgentResolver
	agentResolverFunc     func() AgentResolver
	skillRegistry         SkillRegistry
	skillRegistryFunc     func() SkillRegistry
	executionStore        ExecutionStore
	executionStoreFunc    func() ExecutionStore

	soulSnapshots      SoulSnapshotStore
	soulSnapshotsFunc  func() SoulSnapshotStore
	spawnAllowance     SpawnAllowanceResolver
	spawnAllowanceFunc func() SpawnAllowanceResolver
	spawnMaxChildren   int
	promptSections     *promptSectionCache
}

// NewService constructs a deterministic situation context assembler.
func NewService(deps Deps) *Service {
	now := deps.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	limit := deps.SectionLimit
	if limit <= 0 {
		limit = DefaultSectionLimit
	}

	return &Service{
		creator:               deps.Creator,
		contextUsage:          deps.ContextUsage,
		compactionBoundary:    deps.CompactionBoundary,
		subagents:             deps.Subagents,
		now:                   now,
		timezone:              deps.Timezone,
		sectionLimit:          limit,
		workspaceResolver:     deps.WorkspaceResolver,
		workspaceResolverFunc: deps.WorkspaceResolverFunc,
		agentResolver:         deps.AgentResolver,
		agentResolverFunc:     deps.AgentResolverFunc,
		skillRegistry:         deps.SkillRegistry,
		skillRegistryFunc:     deps.SkillRegistryFunc,
		executionStore:        deps.ExecutionStore,
		executionStoreFunc:    deps.ExecutionStoreFunc,

		soulSnapshots:      deps.SoulSnapshots,
		soulSnapshotsFunc:  deps.SoulSnapshotsFunc,
		spawnAllowance:     deps.SpawnAllowance,
		spawnAllowanceFunc: deps.SpawnAllowanceFunc,
		spawnMaxChildren:   deps.SpawnMaxChildren,
		promptSections:     newPromptSectionCache(),
	}
}
