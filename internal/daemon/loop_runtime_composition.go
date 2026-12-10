package daemon

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	looppkg "github.com/compozy/compozy/internal/loop"
	loopdsl "github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/gate"
	watchpkg "github.com/compozy/compozy/internal/loop/watch"
	toolspkg "github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func newLoopCoordinatorRunner(
	store loopRuntimeStore,
	hooks looppkg.HookDispatcher,
	watchPoller watchpkg.Poller,
	gateEvaluator gate.GateEvaluator,
	actions *looppkg.ActionRegistry,
	runtimeCatalog looppkg.WorkspaceRuntimeCatalog,
	targetHealth looppkg.TargetHealth,
	candidateVerifier looppkg.WorktreeCandidateVerifier,
	logger *slog.Logger,
) (*looppkg.CoordinatorRunner, error) {
	loopStore, ok := requireLoopStoreCapability[looppkg.Store](store, logger, "loop store")
	if !ok {
		return nil, nil
	}
	outputs, ok := requireLoopStoreCapability[looppkg.GenerationOutputReader](
		store,
		logger,
		"generation output reader",
	)
	if !ok {
		return nil, nil
	}
	verdicts, ok := requireLoopStoreCapability[gate.VerdictReader](store, logger, "verdict reader")
	if !ok {
		return nil, nil
	}
	options := []looppkg.CoordinatorRunnerOption{
		looppkg.WithCoordinatorHookDispatcher(hooks),
		looppkg.WithCoordinatorVerdictReader(verdicts),
		looppkg.WithCoordinatorWorktreeCandidateVerifier(candidateVerifier),
	}
	if watchPoller != nil {
		options = append(options, looppkg.WithCoordinatorWatchPoller(watchPoller))
	}
	if watchEventsLedger, ledgerOK := any(store).(looppkg.WatchEventsLedger); ledgerOK {
		options = append(options, looppkg.WithCoordinatorWatchEventsLedger(watchEventsLedger))
	} else if logger != nil {
		logger.Warn("daemon: loop coordinator watch-events ledger unavailable")
	}
	if gateEvaluator != nil {
		options = append(options, looppkg.WithCoordinatorGateEvaluator(gateEvaluator))
	}
	if actions != nil {
		options = append(options, looppkg.WithCoordinatorActionRegistry(actions))
	}
	if runtimeCatalog != nil {
		options = append(options, looppkg.WithCoordinatorRuntimeCatalog(runtimeCatalog))
	}
	if targetHealth != nil {
		options = append(options, looppkg.WithCoordinatorTargetHealth(targetHealth))
	}
	return looppkg.NewCoordinatorRunner(
		store,
		loopStore,
		outputs,
		logger,
		options...,
	)
}

func requireLoopStoreCapability[T any](
	store loopRuntimeStore,
	logger *slog.Logger,
	capability string,
) (T, bool) {
	value, ok := any(store).(T)
	if !ok && logger != nil {
		logger.Warn("daemon: loop coordinator disabled because registry does not implement " + capability)
	}
	return value, ok
}

func newBootLoopCoordinatorRuntime(
	store loopRuntimeStore,
	state *bootState,
	homePaths compozyconfig.HomePaths,
) (*looppkg.CoordinatorRunner, *loopGateJudgeRunner, error) {
	var hooks looppkg.HookDispatcher
	if state.notifier != nil {
		hooks = state.notifier
	}
	var workspaceResolver workspacepkg.RuntimeResolver
	if state.workspaceResolver != nil {
		workspaceResolver = state.workspaceResolver
	}
	toolRegistry := lazyToolRegistry{current: func() toolspkg.Registry {
		if state == nil {
			return nil
		}
		return state.deps.ToolRegistry
	}}
	policyGate := &loopSessionPolicyGate{
		profileNames:      bootProfileNameResolver{state: state},
		workspaceResolver: workspaceResolver,
		agentResolver: agentCatalogDependency(state.agentCatalog, agentSidecarCatalogs{
			soul:      state.soulCatalog,
			heartbeat: state.heartbeatCatalog,
		}),
	}
	judgeRunner := &loopGateJudgeRunner{
		sessions:   state.sessions,
		policyGate: policyGate,
		executions: newLoopJudgeExecutionRegistry(),
	}
	gateEvaluator := gate.NewEvaluator(
		gate.WithCommandRunner(loopGateCommandRunner{
			workspaceResolver: workspaceResolver,
			processRegistry:   state.processRegistry,
		}),
		gate.WithJudgeRunner(judgeRunner),
		gate.WithToolCaller(toolRegistry),
	)
	actions, err := newBootLoopActionRegistry(
		store,
		state,
		toolRegistry,
		policyGate,
		gateEvaluator,
		judgeRunner.executions,
	)
	if err != nil {
		return nil, nil, err
	}
	runner, err := newLoopCoordinatorRunner(
		store,
		hooks,
		daemonExtensionWatchPoller{runtime: state.currentExtensionRuntime},
		gateEvaluator,
		actions,
		loopRuntimeCatalogFactory{
			homePaths: homePaths, workspaceResolver: workspaceResolver,
		},
		state.loopTargetHealth,
		daemonReviewCandidateVerifier{state: state},
		state.logger,
	)
	if err != nil {
		return nil, nil, err
	}
	return runner, judgeRunner, nil
}

type daemonExtensionWatchPoller struct {
	runtime func() extensionRuntime
}

var _ watchpkg.Poller = daemonExtensionWatchPoller{}

func (p daemonExtensionWatchPoller) Poll(
	ctx context.Context,
	req watchpkg.PollRequest,
) (watchpkg.PollResponse, error) {
	if p.runtime == nil {
		return watchpkg.PollResponse{}, fmt.Errorf(
			"%w: extension runtime resolver is unavailable",
			watchpkg.ErrPollerRequired,
		)
	}
	runtime := p.runtime()
	poller, ok := runtime.(watchpkg.Poller)
	if !ok || poller == nil {
		return watchpkg.PollResponse{}, fmt.Errorf(
			"%w: extension runtime does not provide watch poller",
			watchpkg.ErrPollerRequired,
		)
	}
	return poller.Poll(ctx, req)
}

type daemonLoopDefinitionResolver struct {
	catalog         *resourceCatalog[looppkg.ResourceSpec]
	compilerFactory func(context.Context, looppkg.WorkspaceID, string) *looppkg.Compiler
	profiles        loopProfileNameResolver
}

var _ looppkg.DefinitionResolver = (*daemonLoopDefinitionResolver)(nil)

func (r *daemonLoopDefinitionResolver) ResolveLoop(
	ctx context.Context,
	ws looppkg.WorkspaceID,
	profileID string,
	name string,
) (*looppkg.ResolvedDefinition, error) {
	if r == nil || r.catalog == nil || r.compilerFactory == nil {
		return nil, fmt.Errorf(
			"%w: loop definition resolver is not initialized",
			looppkg.ErrValidation,
		)
	}
	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" {
		return nil, fmt.Errorf("%w: loop name is required", looppkg.ErrValidation)
	}
	lens, err := resolveLoopResourceLens(ctx, r.profiles, string(ws), profileID)
	if err != nil {
		return nil, err
	}
	records := looppkg.ResolveEffectiveResources(r.catalog.Snapshot(), lens)
	for _, record := range records {
		if strings.TrimSpace(record.Spec.Name) != trimmedName {
			continue
		}
		definition, err := daemonLoopDefinitionFromSpec(record.Spec)
		if err != nil {
			return nil, err
		}
		resolved, err := r.compilerFactory(ctx, ws, profileID).Compile(definition)
		if err != nil {
			return nil, err
		}
		resolved.InstalledFromExtension = strings.TrimSpace(record.Spec.InstalledFromExtension)
		resolved.ExtensionOwner = strings.TrimSpace(record.Spec.ExtensionOwner)
		return resolved, nil
	}
	return nil, fmt.Errorf("%w: loop definition %q not found", looppkg.ErrDefinitionNotFound, trimmedName)
}

func daemonLoopDefinitionFromSpec(spec looppkg.ResourceSpec) (loopdsl.Definition, error) {
	source := spec.Source.Normalize()
	filePath := strings.TrimSpace(spec.FilePath)
	if filePath == "" {
		return loopdsl.Definition{}, fmt.Errorf(
			"%w: loop %q has no file_path",
			looppkg.ErrValidation,
			spec.Name,
		)
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return loopdsl.Definition{}, fmt.Errorf(
			"daemon: read loop definition %q: %w",
			filePath,
			err,
		)
	}
	_, definition, err := looppkg.ParseResource(data, looppkg.ResourceParseOptions{
		Source:                 source,
		Dir:                    strings.TrimSpace(spec.Dir),
		FilePath:               filePath,
		InstalledFromExtension: strings.TrimSpace(spec.InstalledFromExtension),
	})
	if err != nil {
		return loopdsl.Definition{}, fmt.Errorf(
			"daemon: parse loop definition %q: %w",
			filePath,
			err,
		)
	}
	return definition, nil
}
