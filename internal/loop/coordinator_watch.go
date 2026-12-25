package loop

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/loop/dsl"
	watchpkg "github.com/compozy/compozy/internal/loop/watch"
)

const (
	watchSourceNotReadyReason    = "watch_source_not_ready"
	watchSourceSilenceReason     = "watch_source_silence"
	watchSourceSpecInvalidReason = "watch_source_spec_invalid"
	watchSourcePollerReason      = "watch_source_poller_unavailable"
)

const (
	watchSourcePollInterval   = time.Minute
	watchSourcePollMaxDelay   = 15 * time.Minute
	watchSourcePollTimeout    = 30 * time.Second
	watchSourcePollFailureCap = 5
	watchSourcePollErrorLimit = 512
)

type coordinatorWatchRuntime struct {
	poller        WatchPoller
	silenceWindow time.Duration
	now           func() time.Time
	logger        *slog.Logger
}

func (r *CoordinatorRunner) watchRuntime() coordinatorWatchRuntime {
	now := r.now
	if now == nil {
		now = time.Now
	}
	return coordinatorWatchRuntime{
		poller:        r.watchPoller,
		silenceWindow: r.watchSilenceWindow,
		now:           now,
		logger:        r.logger,
	}
}

func isWatchSourceNode(node dsl.Node) bool {
	return node.Class == dsl.NodeClassSource && node.Kind == string(dsl.SourceWatchSource)
}

func evaluateWatchSourceNode(
	ctx context.Context,
	plan *CoordinatorCompletionPlan,
	run Run,
	generation int,
	resolved *ResolvedDefinition,
	topology controlTopology,
	history GenerationHistory,
	output GenerationOutput,
	node dsl.Node,
	outputs []GenerationOutput,
	runtime coordinatorWatchRuntime,
) (GenerationOutput, *CoordinatorTerminal, error) {
	if runtime.poller == nil {
		return output, watchBlockedTerminal(watchSourcePollerReason), nil
	}
	schedule, err := watchpkg.PollScheduleFromOutputRef(output.OutputRef)
	if err != nil {
		return GenerationOutput{}, nil, err
	}
	now := runtime.now().UTC()
	if now.Before(schedule.NextPollAt) {
		return output, parkWatchSource(plan, run), nil
	}
	spec, terminal, err := watchSourceSpec(run, generation, resolved, topology, history, output, node, outputs)
	if err != nil || terminal != nil {
		return output, terminal, err
	}
	// A source parked before periodic polling had no chance to report progress.
	// Start its silence window once, without modifying the run's progress ledger.
	if run.Status == StatusWatching && schedule.Unscheduled && schedule.PollingResumedAt.IsZero() {
		schedule.PollingResumedAt = now
	}
	pollRun := run
	if schedule.PollingResumedAt.After(run.LastProgressAt) {
		pollRun.LastProgressAt = schedule.PollingResumedAt
	}
	result, err := pollWatchSource(ctx, pollRun, output, node, spec, runtime, now)
	if err != nil {
		schedule.Failures++
		if ctx.Err() != nil || schedule.Failures >= watchSourcePollFailureCap {
			return output, nil, newWatchPollFailureError(err)
		}
		return deferFailedWatchPoll(plan, run, output, node, schedule, runtime, now, err)
	}
	switch result.Outcome {
	case watchpkg.OutcomeReady:
		ref, err := watchpkg.ConfirmedOutputRef(result.Response)
		if err != nil {
			return GenerationOutput{}, nil, err
		}
		output.Status = generationOutputSucceeded
		setGenerationOutputRef(&output, ref)
		return output, nil, nil
	case watchpkg.OutcomeStalled:
		ref, err := watchpkg.PendingOutputRef(result.Response, watchpkg.PollSchedule{})
		if err != nil {
			return GenerationOutput{}, nil, err
		}
		setGenerationOutputRef(&output, ref)
		return output, watchStalledTerminal(), nil
	case watchpkg.OutcomeWaiting:
		ref, err := watchpkg.PendingOutputRef(
			result.Response,
			watchpkg.PollSchedule{
				NextPollAt: now.Add(watchSourcePollInterval), PollingResumedAt: schedule.PollingResumedAt,
			},
		)
		if err != nil {
			return GenerationOutput{}, nil, err
		}
		setGenerationOutputRef(&output, ref)
		return output, parkWatchSource(plan, run), nil
	default:
		return GenerationOutput{}, nil, fmt.Errorf("%w: unknown watch outcome %q", ErrValidation, result.Outcome)
	}
}

// parkWatchSource leaves the run in the watching state until the next poll is due.
func parkWatchSource(plan *CoordinatorCompletionPlan, run Run) *CoordinatorTerminal {
	if run.Status == StatusWatching {
		plan.Yield = true
		return nil
	}
	return watchWaitingTerminal()
}

// deferFailedWatchPoll keeps the run on its source after a failed poll. An extension that restarts or
// a short network failure must not end a run that waits for days.
func deferFailedWatchPoll(
	plan *CoordinatorCompletionPlan,
	run Run,
	output GenerationOutput,
	node dsl.Node,
	schedule watchpkg.PollSchedule,
	runtime coordinatorWatchRuntime,
	now time.Time,
	cause error,
) (GenerationOutput, *CoordinatorTerminal, error) {
	schedule.NextPollAt = now.Add(watchSourcePollDelay(schedule.Failures))
	schedule.LastError = diagnostics.RedactAndBound(cause.Error(), watchSourcePollErrorLimit)
	ref, err := watchpkg.DeferredOutputRef(output.OutputRef, schedule)
	if err != nil {
		return GenerationOutput{}, nil, err
	}
	setGenerationOutputRef(&output, ref)
	if runtime.logger != nil {
		runtime.logger.Warn(
			"loop watch source poll failed",
			"loop_run_id", string(run.ID),
			"workspace_id", string(run.WorkspaceID),
			"node_id", string(node.ID),
			"failures", schedule.Failures,
			"next_poll_at", schedule.NextPollAt,
			"error", schedule.LastError,
		)
	}
	return output, parkWatchSource(plan, run), nil
}

func watchSourcePollDelay(failures int) time.Duration {
	delay := watchSourcePollInterval
	for failure := 1; failure < failures && delay < watchSourcePollMaxDelay; failure++ {
		delay = min(2*delay, watchSourcePollMaxDelay)
	}
	return delay
}

func watchSourceSpec(
	run Run,
	generation int,
	resolved *ResolvedDefinition,
	topology controlTopology,
	history GenerationHistory,
	output GenerationOutput,
	node dsl.Node,
	outputs []GenerationOutput,
) (json.RawMessage, *CoordinatorTerminal, error) {
	namespace, err := runtimeNamespaceWithHistory(
		run,
		generation,
		resolved.Definition.Graph,
		topology,
		outputs,
		history,
		node.ID,
		output.ItemIndex,
	)
	if err != nil {
		return nil, nil, err
	}
	return watchSpecRaw(node, namespace)
}

func pollWatchSource(
	ctx context.Context,
	run Run,
	output GenerationOutput,
	node dsl.Node,
	spec json.RawMessage,
	runtime coordinatorWatchRuntime,
	now time.Time,
) (watchpkg.TickResult, error) {
	expectedDigest, err := watchpkg.ExpectedStateDigestFromOutputRef(output.OutputRef)
	if err != nil {
		return watchpkg.TickResult{}, err
	}
	adapter, err := watchpkg.NewAdapter(runtime.poller)
	if err != nil {
		return watchpkg.TickResult{}, err
	}
	pollCtx, cancel := context.WithTimeout(ctx, watchSourcePollTimeout)
	defer cancel()
	result, err := adapter.Tick(pollCtx, watchpkg.TickRequest{
		Spec:                spec,
		ExpectedStateDigest: expectedDigest,
		LastProgressAt:      run.LastProgressAt,
		SilenceWindow:       runtime.silenceWindow,
		Now:                 now,
	})
	if err != nil {
		return watchpkg.TickResult{}, err
	}
	logWatchTransitions(runtime, run, node, result.Transitions)
	return result, nil
}

func logWatchTransitions(
	runtime coordinatorWatchRuntime,
	run Run,
	node dsl.Node,
	transitions []watchpkg.Transition,
) {
	if len(transitions) == 0 || runtime.logger == nil {
		return
	}
	for _, transition := range transitions {
		runtime.logger.Info(
			"loop watch source transition",
			"loop_run_id", string(run.ID),
			"workspace_id", string(run.WorkspaceID),
			"generation", run.Generation,
			"node_id", string(node.ID),
			"event", transition.Event,
			"from", transition.From,
			"to", transition.To,
		)
	}
}

func watchSpecRaw(node dsl.Node, namespace map[string]any) (json.RawMessage, *CoordinatorTerminal, error) {
	if len(node.WatchSpec) == 0 {
		return nil, watchBlockedTerminal(watchSourceSpecInvalidReason), nil
	}
	rendered, err := renderAny(fmt.Sprintf("nodes.%s.watch", node.ID), node.WatchSpec, namespace)
	if err != nil {
		return nil, nil, err
	}
	specMap, ok := rendered.(map[string]any)
	if !ok {
		return nil, watchBlockedTerminal(watchSourceSpecInvalidReason), nil
	}
	kindValue, ok := specMap["kind"]
	if !ok {
		return nil, watchBlockedTerminal(watchSourceSpecInvalidReason), nil
	}
	kind, ok := kindValue.(string)
	if !ok || strings.TrimSpace(kind) == "" {
		return nil, watchBlockedTerminal(watchSourceSpecInvalidReason), nil
	}
	spec, err := json.Marshal(specMap)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: marshal watch spec for node %q: %w", ErrValidation, node.ID, err)
	}
	return spec, nil, nil
}

func watchBlockedTerminal(reasonCode string) *CoordinatorTerminal {
	return &CoordinatorTerminal{
		Status:     string(StatusBlocked),
		Cause:      string(TransitionCauseContract),
		ReasonCode: reasonCode,
	}
}

func watchWaitingTerminal() *CoordinatorTerminal {
	return &CoordinatorTerminal{
		Status:     string(StatusWatching),
		Cause:      string(TransitionCauseWatchPoll),
		ReasonCode: watchSourceNotReadyReason,
	}
}

func watchStalledTerminal() *CoordinatorTerminal {
	return &CoordinatorTerminal{
		Status:     string(StatusStalled),
		Cause:      string(TransitionCauseNoProgress),
		ReasonCode: watchSourceSilenceReason,
	}
}
