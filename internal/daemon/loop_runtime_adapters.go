package daemon

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/admission"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/gate"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/session/verdict"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/toolruntime"
	"github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const loopRuntimeSessionPrefix = "loop"

type loopPromptSessionManager interface {
	Create(ctx context.Context, opts *session.CreateOpts) (*session.Session, error)
	Status(ctx context.Context, id string) (*session.Info, error)
	Prompt(ctx context.Context, id string, msg string) (<-chan acp.AgentEvent, error)
	CancelPrompt(ctx context.Context, id string) (session.PromptCancelResult, error)
}

type loopJudgeSessionManager interface {
	loopPromptSessionManager
	PromptWithOpts(ctx context.Context, id string, opts session.PromptOpts) (<-chan acp.AgentEvent, error)
	StopWithCause(ctx context.Context, id string, cause session.StopCause, detail string) error
}

type loopVerdictSessions struct{ loopJudgeSessionManager }

func (s loopVerdictSessions) Archive(ctx context.Context, workspaceID, id string) (*session.Info, error) {
	archiver, ok := s.loopJudgeSessionManager.(interface {
		Archive(context.Context, string, string) (*session.Info, error)
	})
	if !ok {
		return nil, errors.New("daemon: session archive is unavailable")
	}
	return archiver.Archive(ctx, workspaceID, id)
}

type loopCancellationSessionManager interface {
	StopWithCause(context.Context, string, session.StopCause, string) error
}

type loopCancellationSessionController struct {
	sessions loopCancellationSessionManager
}

var _ looppkg.CancellationSessionController = loopCancellationSessionController{}

// StopLoopSession settles cancellation without re-entering an already stopped session's lifecycle.
func (c loopCancellationSessionController) StopLoopSession(ctx context.Context, id, reason string) error {
	if reader, ok := c.sessions.(loopSessionStatusReader); ok {
		info, err := reader.Status(ctx, id)
		if err == nil && info != nil && (info.State == session.StateStopped || info.State == session.StateOrphaned) {
			return nil
		}
		if err != nil && !errors.Is(err, session.ErrSessionNotFound) {
			return err
		}
	}
	err := c.sessions.StopWithCause(session.WithDaemonStopActor(ctx), id, session.CauseUserRequested, reason)
	if errors.Is(err, session.ErrSessionNotFound) || errors.Is(err, session.ErrSessionNotActive) {
		return nil
	}
	return err
}

type loopGateJudgeRunner struct {
	sessions loopJudgeSessionManager

	policyGate *loopSessionPolicyGate
	executions *loopJudgeExecutionRegistry
}

var _ gate.JudgeRunner = (*loopGateJudgeRunner)(nil)

func (r *loopGateJudgeRunner) Judge(
	ctx context.Context,
	req gate.JudgeRequest,
) (_ gate.JudgeResponse, err error) {
	if r == nil || r.sessions == nil || r.policyGate == nil {
		return gate.JudgeResponse{}, errors.New("daemon: loop judge sessions are unavailable")
	}
	if ctx == nil {
		return gate.JudgeResponse{}, errors.New("daemon: loop judge context is required")
	}
	judgeCtx, finishExecution, err := r.beginExecution(ctx, req.CorrelationID)
	if err != nil {
		return gate.JudgeResponse{}, err
	}
	var executionCleanupErr error
	defer func() { finishExecution(executionCleanupErr) }()
	// Loop judges are daemon-initiated and yield to host CPU pressure at admission.
	ctx = admission.WithBackgroundWork(judgeCtx)
	agent := strings.TrimSpace(req.Agent)
	if agent == "" {
		return gate.JudgeResponse{}, fmt.Errorf("%w: judge agent is required", looppkg.ErrValidation)
	}
	opts := r.judgeCreateOptions(req, agent)
	if err := r.policyGate.apply(ctx, &opts, agent, nil); err != nil {
		return gate.JudgeResponse{}, err
	}
	judgeMeta := acp.PromptJudgeMeta{
		Role:          acp.PromptJudgeRoleAgent,
		Attempt:       req.Attempt,
		CorrelationID: req.CorrelationID,
		GateID:        req.GateID,
		CriterionID:   req.CriterionID,
	}
	result, runErr := (verdict.Runner{Sessions: loopVerdictSessions{r.sessions}}).Run(ctx, &verdict.Request{
		Create:    opts,
		Prompt:    session.PromptOpts{Message: req.Rubric, PromptMeta: acp.PromptMeta{Judge: &judgeMeta}},
		OnCreated: func(id string) error { return r.bindExecution(req.CorrelationID, id, looppkg.RunID(req.LoopRunID)) },
	})
	executionCleanupErr = result.CleanupErr
	// A revoked judge is a clean join for the Loop contract: the gate has always
	// treated caller cancellation as an ordinary teardown, not as a judge failure,
	// and it stops with CauseUserRequested either way. Exact comparison keeps a
	// joined cleanup failure visible instead of swallowing it.
	// A revoked judge is a clean join for the Loop contract only when the
	// cancellation is bare (the runner's own ctx.Err). A wrapped cancellation
	// from Create/PromptWithOpts is a failure the revoker must see: the exact
	// comparison is deliberate, and errors.Is would swallow it.
	if runErr == context.Canceled || runErr == context.DeadlineExceeded {
		runErr = nil
	}
	// The Loop owns its judge record: a teardown failure must reach the revoker
	// instead of being reported as a clean verdict.
	if runErr == nil && result.CleanupErr != nil {
		runErr = result.CleanupErr
	}
	return gate.JudgeResponse{
		Raw:            result.Text,
		TokensUsed:     result.TokensUsed,
		TokensReported: result.TokensReported,
	}, runErr
}

func (r *loopGateJudgeRunner) judgeCreateOptions(
	req gate.JudgeRequest,
	agent string,
) session.CreateOpts {
	contractOverlay := looppkg.RenderContractBlock(req.Contract)
	opts := session.CreateOpts{
		Origin: workspaceaccess.Origin{
			Kind:    workspaceaccess.ActorAutomation,
			ID:      req.LoopRunID,
			Ceiling: req.GrantCeiling,
		},
		ProvenanceParentSessionID: strings.TrimSpace(req.ParentSessionID),
		ProfileID:                 strings.TrimSpace(req.ProfileID),
		AgentName:                 agent,
		Provider:                  strings.TrimSpace(req.Runtime.Provider),
		Model:                     strings.TrimSpace(req.Runtime.Model),
		ReasoningEffort:           strings.TrimSpace(req.Runtime.Reasoning),
		Speed:                     req.Runtime.Speed,
		ACPOptions:                loopACPOptionsForSession(req.Runtime.ACPOptions),
		Name:                      loopRuntimeSessionName("gate", agent, req.CriterionID),

		PromptOverlay:   contractOverlay,
		ContractOverlay: contractOverlay,
		Type:            session.SessionTypeSystem,
		RuntimeMode:     session.RuntimeModeVerdictOnly,
	}
	if workspaceID := strings.TrimSpace(req.WorkspaceID); workspaceID != "" {
		opts.Workspace = workspaceID
		return opts
	}
	opts.Scope = workspacepkg.ScopeUser
	return opts
}

type loopGateCommandRunner struct {
	workspaceResolver workspacepkg.RuntimeResolver
	processRegistry   *toolruntime.Registry
	// shutdownGrace bounds SIGTERM before the command's process group is killed; zero uses the default.
	shutdownGrace time.Duration
	// drainTimeout bounds the captured output drain after the shell exits; zero uses the default.
	drainTimeout time.Duration
}

var _ gate.CommandRunner = loopGateCommandRunner{}

// outputDrainTimeout resolves the output drain bound with the same zero-means-default rule as the
// shutdown grace.
func (r loopGateCommandRunner) outputDrainTimeout() time.Duration {
	if r.drainTimeout <= 0 {
		return loopGateCommandOutputDrain
	}
	return r.drainTimeout
}

func (r loopGateCommandRunner) RunCommand(
	ctx context.Context,
	req gate.CommandRequest,
) (gate.CommandResult, error) {
	command := strings.TrimSpace(req.Command)
	if command == "" {
		return gate.CommandResult{}, fmt.Errorf("%w: command check is required", looppkg.ErrValidation)
	}
	workspaceID := strings.TrimSpace(req.WorkspaceID)
	if r.workspaceResolver == nil {
		return gate.CommandResult{}, workspacepkg.ErrWorkspaceResolverUnavailable
	}
	var resolved workspacepkg.ResolvedWorkspace
	var err error
	if workspaceID == "" {
		resolver, ok := r.workspaceResolver.(workspacepkg.UserRuntimeResolver)
		if !ok {
			return gate.CommandResult{}, workspacepkg.ErrWorkspaceResolverUnavailable
		}
		resolved, err = resolver.ResolveUser(ctx, req.ProfileID)
	} else {
		resolved, err = r.workspaceResolver.Resolve(ctx, workspaceID)
	}
	if err != nil {
		return gate.CommandResult{}, fmt.Errorf("daemon: resolve command workspace %q: %w", workspaceID, err)
	}
	rootDir := strings.TrimSpace(resolved.RootDir)
	if rootDir == "" {
		return gate.CommandResult{}, fmt.Errorf(
			"daemon: command workspace %q: %w",
			workspaceID,
			workspacepkg.ErrWorkspaceRootMissing,
		)
	}
	// #nosec G204 -- shell composition is the authored command contract. Runtime values can reach
	// this boundary only through command templates whose emitted actions end in shellQuote.
	//nolint:noctx // CommandContext kills only the shell pid; runLoopGateCommandTree owns group termination.
	cmd := exec.Command("sh", "-c", command)
	cmd.Dir = rootDir
	// The check runs project code. The filter keeps the credentials of the daemon out of it.
	cmd.Env = acp.DaemonMatchedEnv(procutil.FilteredDaemonEnv(cmd.Environ()))
	stdout := newLoopGateCommandOutput(loopGateCommandOutputLimit, req.Contains)
	stderr := newLoopGateCommandOutput(loopGateCommandOutputLimit, "")
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	finished := make(chan struct{})
	defer close(finished)
	var handle *toolruntime.Handle
	err = runLoopGateCommandTree(runCtx, cmd, r.shutdownGrace, r.outputDrainTimeout(), func() error {
		var registerErr error
		handle, registerErr = r.registerCommand(runCtx, req, cmd, cancel, finished)
		return registerErr
	})
	r.completeCommand(ctx, handle, err)
	var result gate.CommandResult
	result.Stdout, result.StdoutTruncated, result.StdoutContained = stdout.snapshot()
	result.Stderr, result.StderrTruncated, _ = stderr.snapshot()
	if err != nil {
		// A process-group cleanup failure is not the command's exit status, so it is reported before
		// the nested exit error is matched.
		if _, cleanupFailed := errors.AsType[*loopGateCommandCleanupError](err); cleanupFailed {
			return result, err
		}
		exitErr, ok := errors.AsType[*loopGateCommandExitError](err)
		if !ok {
			return result, err
		}
		result.ExitCode = exitErr.code
	}
	return result, nil
}

type lazyToolRegistry struct {
	current func() tools.Registry
}

var _ tools.Registry = lazyToolRegistry{}
var _ gate.ToolCaller = lazyToolRegistry{}

func (r lazyToolRegistry) List(ctx context.Context, scope tools.Scope) ([]tools.ToolView, error) {
	registry, err := r.registry()
	if err != nil {
		return nil, err
	}
	return registry.List(ctx, scope)
}

func (r lazyToolRegistry) Search(
	ctx context.Context,
	scope tools.Scope,
	q tools.SearchQuery,
) ([]tools.ToolView, error) {
	registry, err := r.registry()
	if err != nil {
		return nil, err
	}
	return registry.Search(ctx, scope, q)
}

func (r lazyToolRegistry) Get(ctx context.Context, scope tools.Scope, id tools.ToolID) (tools.ToolView, error) {
	registry, err := r.registry()
	if err != nil {
		return tools.ToolView{}, err
	}
	return registry.Get(ctx, scope, id)
}

func (r lazyToolRegistry) Call(
	ctx context.Context,
	scope tools.Scope,
	req tools.CallRequest,
) (tools.ToolResult, error) {
	registry, err := r.registry()
	if err != nil {
		return tools.ToolResult{}, err
	}
	return registry.Call(ctx, scope, req)
}

func (r lazyToolRegistry) registry() (tools.Registry, error) {
	if r.current == nil {
		return nil, errors.New("daemon: tool registry resolver is unavailable")
	}
	registry := r.current()
	if registry == nil {
		return nil, errors.New("daemon: tool registry is unavailable")
	}
	return registry, nil
}

type lazyLoopStarter struct {
	current func() looppkg.ActionLoopStarter
}

var _ looppkg.ActionLoopStarter = lazyLoopStarter{}

func (s lazyLoopStarter) Start(
	ctx context.Context,
	ws looppkg.WorkspaceID,
	name string,
	inputs looppkg.Inputs,
	actor actorpkg.Context,
) (*looppkg.Run, error) {
	if s.current == nil {
		return nil, errors.New("daemon: loop starter resolver is unavailable")
	}
	starter := s.current()
	if starter == nil {
		return nil, errors.New("daemon: loop starter is unavailable")
	}
	return starter.Start(ctx, ws, name, inputs, actor)
}

func collectLoopPromptResult(
	ctx context.Context,
	sessions loopPromptSessionManager,
	sessionID string,
	req looppkg.ActionPromptRequest,
) (looppkg.ActionPromptResult, error) {
	if strings.TrimSpace(sessionID) == "" {
		return looppkg.ActionPromptResult{}, errors.New("daemon: loop prompt session id is required")
	}
	// A run-agent prompt can have a binding without a queued input owner.
	if session.ManagedRunID(ctx) == "" && req.Owner.LoopRunID != "" {
		ctx = session.WithManagedRun(ctx, string(req.Owner.LoopRunID))
	}
	events, err := sessions.Prompt(admission.WithBackgroundWork(ctx), sessionID, req.Message)
	if err != nil {
		return looppkg.ActionPromptResult{}, err
	}
	var agentText strings.Builder
	var allText strings.Builder
	var tokensUsed int64
	tokensReported := false
	var promptFailure *store.SessionFailure
	var eventError string
	var stopReason acp.PromptStopReason
	for event := range events {
		if event.Failure != nil && promptFailure == nil {
			promptFailure = event.Failure
		}
		if event.Error != "" && eventError == "" {
			eventError = event.Error
		}
		if event.PromptStopReason != "" && stopReason == "" {
			stopReason = event.PromptStopReason
		}
		// Streaming deltas must retain every byte inside JSON strings.
		if event.Type == acp.EventTypeAgentMessage {
			agentText.WriteString(event.Text)
		}
		allText.WriteString(event.Text)
		if tokens, ok := loopPromptTokensUsed(event.Usage); ok {
			tokensUsed = tokens
			tokensReported = true
			if req.UsageReporter != nil {
				req.UsageReporter.ReportActionTokensUsed(tokens)
			}
		}
	}
	if failureErr := evaluatePromptProviderFailure(promptFailure, eventError, stopReason); failureErr != nil {
		return looppkg.ActionPromptResult{
			TokensUsed:     tokensUsed,
			TokensReported: tokensReported,
		}, failureErr
	}

	// Agent-message chunks are the action answer; thought and user chunks only
	// backstop providers that never emit an agent message on this turn.
	text := agentText.String()
	if strings.TrimSpace(text) == "" {
		text = allText.String()
	}
	return looppkg.ActionPromptResult{
		Text:           text,
		TokensUsed:     tokensUsed,
		TokensReported: tokensReported,
	}, nil
}

func loopPromptTokensUsed(usage *acp.TokenUsage) (int64, bool) {
	if usage == nil {
		return 0, false
	}
	if usage.TotalTokens != nil {
		return max(*usage.TotalTokens, 0), true
	}
	if usage.InputTokens == nil && usage.OutputTokens == nil {
		return 0, false
	}
	var total int64
	if usage.InputTokens != nil {
		total += max(*usage.InputTokens, 0)
	}
	if usage.OutputTokens != nil {
		total += max(*usage.OutputTokens, 0)
	}
	return total, true
}

func loopRuntimeSessionName(kind string, agent string, suffix string) string {
	parts := []string{
		loopRuntimeSessionPrefix,
		strings.TrimSpace(kind),
		strings.TrimSpace(agent),
		strings.TrimSpace(suffix),
	}
	return strings.Join(nonEmptyStrings(parts), " ")
}

func nonEmptyStrings(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
