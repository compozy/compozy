package situation

import (
	"context"

	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"

	skillspkg "github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/soul"
	taskpkg "github.com/compozy/compozy/internal/task"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

const (
	// DefaultSectionLimit is the MVP bound for list sections inside agent context.
	DefaultSectionLimit = 8
	// ProvenanceSource identifies the local daemon context assembler.
	ProvenanceSource = "daemon.situation"

	defaultMaxActiveTaskLeases = 1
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

// TaskStore is the narrowed task read surface required by agent context.
type TaskStore interface {
	GetTask(ctx context.Context, id string) (taskpkg.Task, error)
	GetTaskRun(ctx context.Context, id string) (taskpkg.Run, error)
	ListTaskRuns(ctx context.Context, query taskpkg.RunQuery) ([]taskpkg.Run, error)
	ListTaskEvents(ctx context.Context, query taskpkg.EventQuery) ([]taskpkg.Event, error)
	ListTaskEventRecords(ctx context.Context, query taskpkg.EventRecordQuery) ([]taskpkg.EventRecord, error)
	GetExecutionProfile(ctx context.Context, taskID string) (taskpkg.ExecutionProfile, error)
	GetRunReview(ctx context.Context, reviewID string) (taskpkg.RunReview, error)
	LookupRunReviewBySession(ctx context.Context, sessionID string) (taskpkg.RunReview, error)
	ListRunReviews(ctx context.Context, query taskpkg.RunReviewQuery) ([]taskpkg.RunReview, error)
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
	TaskStore             TaskStore
	TaskStoreFunc         func() TaskStore

	SoulSnapshots     SoulSnapshotStore
	SoulSnapshotsFunc func() SoulSnapshotStore

	SpawnAllowance     SpawnAllowanceResolver
	SpawnAllowanceFunc func() SpawnAllowanceResolver
}

// Service assembles contract.AgentContextPayload and renders prompt sections.
type Service struct {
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
	taskStore             TaskStore
	taskStoreFunc         func() TaskStore

	soulSnapshots      SoulSnapshotStore
	soulSnapshotsFunc  func() SoulSnapshotStore
	spawnAllowance     SpawnAllowanceResolver
	spawnAllowanceFunc func() SpawnAllowanceResolver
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
		taskStore:             deps.TaskStore,
		taskStoreFunc:         deps.TaskStoreFunc,

		soulSnapshots:      deps.SoulSnapshots,
		soulSnapshotsFunc:  deps.SoulSnapshotsFunc,
		spawnAllowance:     deps.SpawnAllowance,
		spawnAllowanceFunc: deps.SpawnAllowanceFunc,
		promptSections:     newPromptSectionCache(),
	}
}
