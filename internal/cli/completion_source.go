package cli

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/followups"
	"github.com/compozy/compozy/internal/store"
	"github.com/spf13/cobra"
)

const completionBudget = 400 * time.Millisecond

type completionRuntime struct {
	deps   commandDeps
	once   sync.Once
	client DaemonClient
	err    error
}

// newCompletionRuntime strips command-tree-bound callbacks from deps before
// storing them behind Cobra's process-wide flag completion registry, so
// discarding a root command allows the entire command tree to be garbage-collected.
func newCompletionRuntime(deps commandDeps) *completionRuntime {
	deps.windowManagerWarning = nil
	deps.configLoadWarning = nil
	deps.configOfflineNote = nil
	deps.commandContext = nil
	deps.runMCPServe = nil
	if deps.defaultLoadConfig {
		deps.loadConfig = nil
	}
	if deps.defaultNewClient {
		deps.newClient = nil
	}
	return &completionRuntime{deps: deps}
}

func completionBaseContext(cmd *cobra.Command) context.Context {
	if cmd != nil && cmd.Context() != nil {
		return cmd.Context()
	}
	return context.Background()
}

func completionCommandDeps(ctx context.Context, deps commandDeps, cmd *cobra.Command) commandDeps {
	deps.windowManagerWarning = compozyconfig.WithWindowManagerWarning(func(string, bool) {})
	if deps.defaultLoadConfig {
		deps.loadConfig = nil
	}
	if deps.loadConfig == nil && deps.resolveHome != nil {
		resolveHome := deps.resolveHome
		warningOpt := deps.windowManagerWarning
		deps.loadConfig = func() (compozyconfig.Config, error) {
			homePaths, err := resolveHome()
			if err != nil {
				return compozyconfig.Config{}, err
			}
			return compozyconfig.LoadForHome(homePaths, warningOpt)
		}
	}
	if deps.defaultNewClient {
		deps.newClient = nil
	}
	deps.commandContext = func() context.Context { return ctx }
	if cmd != nil {
		if deps.computerTarget != nil {
			originalTarget := deps.computerTarget
			deps.computerTarget = func() (string, bool) {
				flag := cmd.Flag(computerFlagName)
				if flag == nil || !flag.Changed {
					return "", false
				}
				return originalTarget()
			}
		} else {
			deps.computerTarget = func() (string, bool) {
				flag := cmd.Flag(computerFlagName)
				if flag == nil || !flag.Changed {
					return "", false
				}
				return strings.TrimSpace(flag.Value.String()), true
			}
		}
	}
	return deps.withDefaults()
}

func (r *completionRuntime) ensureClient(ctx context.Context, cmd *cobra.Command) (DaemonClient, error) {
	if r == nil {
		return nil, fmt.Errorf("cli: completion runtime is nil")
	}
	r.once.Do(func() {
		deps := completionCommandDeps(ctx, r.deps, cmd)
		r.client, r.err = clientFromDeps(deps)
	})
	return r.client, r.err
}

func completionProfileContext(ctx context.Context, cmd *cobra.Command) context.Context {
	if cmd == nil {
		return ctx
	}
	if _, ok := completionFlagKind(completionCommandPath(cmd), profileFlagName); !ok {
		return ctx
	}
	if flag := cmd.Flag(allProfilesFlagName); flag != nil && flag.Changed && flag.Value.String() == toolBoolTrue {
		return context.WithValue(ctx, profileReadSelectionContextKey{}, profileReadSelection{AllProfiles: true})
	}
	if flag := cmd.Flag(profileFlagName); flag != nil {
		if name := strings.TrimSpace(flag.Value.String()); name != "" {
			return context.WithValue(ctx, profileReadSelectionContextKey{}, profileReadSelection{Profile: name})
		}
	}
	return ctx
}

func completionWorkspaceRef(
	ctx context.Context,
	cmd *cobra.Command,
	deps commandDeps,
	rt *completionRuntime,
) string {
	if cmd != nil {
		if flag := cmd.Flag(workspaceFlagName); flag != nil {
			if value := strings.TrimSpace(flag.Value.String()); value != "" {
				return value
			}
		}
	}
	getenv := deps.getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	if value := strings.TrimSpace(getenv(workspaceEnvName)); value != "" {
		return value
	}
	if rt == nil {
		return ""
	}
	if deps.getwd == nil {
		deps.getwd = os.Getwd
	}
	cwd, err := currentWorkingDirectory(deps)
	if err != nil {
		return ""
	}
	client, err := rt.ensureClient(ctx, cmd)
	if err != nil || client == nil {
		return ""
	}
	workspaces, err := client.ListWorkspaces(ctx)
	if err != nil {
		return ""
	}
	route, err := nearestCLIWorkspaceRoute(cwd, workspaces)
	if err != nil {
		return ""
	}
	return route
}

func (r *completionRuntime) complete(
	cmd *cobra.Command,
	kind completionKind,
	workspaceOverride string,
	providerOverride string,
) []completionCandidate {
	if kind == kindFollowUpExpects {
		return []completionCandidate{{value: "reply"}, {value: followups.Approval}, {value: followups.ExpectedItem}}
	}
	if kind == kindOutput {
		return r.outputFormats()
	}
	ctx, cancel := context.WithTimeout(completionBaseContext(cmd), completionBudget)
	defer cancel()
	ctx = completionProfileContext(ctx, cmd)

	if _, err := r.ensureClient(ctx, cmd); err != nil {
		return nil
	}

	if kind == kindBrowserTab || kind == kindClosedBrowserTab {
		return r.browserTabs(ctx, cmd, kind == kindClosedBrowserTab)
	}

	workspaceRef := ""
	if kind == kindExtensionComponent && cmd != nil {
		if flag := cmd.Flag(workspaceFlagName); flag != nil && flag.Changed {
			resolution, err := resolveWorkspaceCandidate(
				ctx,
				nil,
				r.client,
				flag.Value.String(),
				workspaceResolutionFlag,
			)
			if err != nil {
				return nil
			}
			workspaceRef = resolution.ID
		}
	}
	if kindNeedsWorkspace(kind) {
		workspaceRef = strings.TrimSpace(workspaceOverride)
		if workspaceRef == "" {
			workspaceRef = completionWorkspaceRef(ctx, cmd, r.deps, r)
		}
	}
	return r.candidates(ctx, kind, workspaceRef, providerOverride)
}

func (r *completionRuntime) candidates(
	ctx context.Context,
	kind completionKind,
	workspaceRef string,
	providerOverride string,
) []completionCandidate {
	switch kind {
	case kindWorkspace:
		return r.workspaces(ctx)
	case kindProfile:
		return r.profiles(ctx)
	case kindAgent:
		return r.agents(ctx, workspaceRef)
	case kindProvider:
		return r.providers(ctx)
	case kindModel:
		return r.models(ctx, providerOverride)
	case kindSession:
		return r.sessions(ctx, workspaceRef)
	case kindSideSession, kindSideSessionWithArchived:
		return r.sideSessions(ctx, workspaceRef, kind == kindSideSessionWithArchived)
	case kindLoop:
		return r.loops(ctx, workspaceRef)
	case kindAutomation:
		return r.automations(ctx, workspaceRef)
	case kindWorktree:
		return r.worktrees(ctx, workspaceRef)
	case kindSessionLabel, kindArchivedSessionLabel, kindSessionLabelGroup:
		return r.sessionLabelCandidates(ctx, kind)
	case kindSessionFolder:
		return r.sessionFolders(ctx, workspaceRef)
	case kindWorkspaceFolder:
		return r.workspaceFolders(ctx)
	case kindExtension:
		return r.extensions(ctx)
	case kindExtensionComponent:
		return r.extensionComponents(ctx, workspaceRef)
	case kindComputer:
		return r.computers(ctx)
	case kindVault:
		return r.vaultSecrets(ctx)
	case kindToolset:
		return r.toolsets(ctx, workspaceRef)
	default:
		return nil
	}
}

func (r *completionRuntime) sessionLabelCandidates(ctx context.Context, kind completionKind) []completionCandidate {
	client, ok := r.client.(interface {
		labelCatalog(context.Context, bool, int, string) (store.SessionLabelCatalog, error)
	})
	if !ok {
		return nil
	}
	archived := kind == kindArchivedSessionLabel
	limit := 0
	if archived {
		limit = 100
	}
	catalog, err := client.labelCatalog(ctx, archived, limit, "")
	if err != nil {
		return nil
	}
	var values []completionCandidate
	if kind == kindSessionLabelGroup {
		for _, group := range catalog.Groups {
			values = append(values, completionCandidate{value: group.ID, description: group.Name})
		}
		return values
	}
	for _, label := range catalog.Labels {
		if label.Archived == archived {
			values = append(values, completionCandidate{value: label.ID, description: label.Name})
		}
	}
	return values
}

func kindNeedsWorkspace(kind completionKind) bool {
	switch kind {
	case kindAgent,
		kindSession,
		kindSideSession,
		kindSideSessionWithArchived,
		kindLoop,
		kindAutomation,
		kindWorktree,
		kindSessionFolder,
		kindToolset:
		return true
	default:
		return false
	}
}

func (r *completionRuntime) outputFormats() []completionCandidate {
	return []completionCandidate{
		{value: string(OutputHuman), description: "Human-readable output"},
		{value: string(OutputJSON), description: "JSON output"},
		{value: string(OutputJSONL), description: "JSON Lines output"},
		{value: string(OutputToon), description: "TOON output"},
	}
}
