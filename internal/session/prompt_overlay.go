package session

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/soul"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// StartupPromptContext carries the durable session metadata available during
// startup prompt assembly and overlay selection.
type StartupPromptContext struct {
	Permissions              compozyconfig.PermissionMode
	EffectiveWorkspaceAccess string
	LocalComputerName        string
	DistributeSubagents      bool

	StartedBy          store.SessionStartedBy `json:"-"`
	InstanceID         string
	AncestorInstanceID string
	SessionID          string
	ProfileID          string
	SessionName        string
	AgentName          string
	Provider           string
	// Model is the effective model of the runtime this startup prompt is assembled for.
	Model                  string
	ProviderHomePolicy     compozyconfig.ProviderHomePolicy
	NativeToolsUnavailable bool
	HostedCatalog          bool
	RouterListed           bool
	WorkspaceID            string
	Workspace              string
	WorktreeID             string
	SessionType            Type
	SpawnRole              string
	Lineage                *store.SessionLineage
	SoulSnapshot           *soul.Snapshot
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

// StartupPromptAssembler optionally extends PromptAssembler with durable
// startup context so daemon-owned assemblers can select sections before the
// final system prompt is concatenated.
type StartupPromptAssembler interface {
	AssembleStartup(
		ctx context.Context,
		startup StartupPromptContext,
		agent compozyconfig.AgentDef,
		workspace *workspacepkg.ResolvedWorkspace,
	) (string, error)
}

// StartupPromptOverlay applies daemon-owned startup prompt overlays after the
// base assembler has produced the startup prompt.
type StartupPromptOverlay interface {
	Apply(ctx context.Context, startup StartupPromptContext, prompt string) (string, error)
}

// StartupManifestAssembler retains the section boundaries of an assembled prompt.
type StartupManifestAssembler interface {
	AssembleStartupWithManifest(
		context.Context,
		StartupPromptContext,
		compozyconfig.AgentDef,
		*workspacepkg.ResolvedWorkspace,
	) (string, acp.StartupManifest, error)
}
