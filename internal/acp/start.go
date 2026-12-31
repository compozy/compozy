package acp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/diagnostics"
	authproviders "github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/telemetry"
)

// ProviderPreStarter classifies provider readiness before ACP process launch.
// The daemon owns the concrete cache instance and injects it at composition.
type ProviderPreStarter interface {
	PreStart(context.Context, compozyconfig.ProviderConfig, *authproviders.ProbeEnv) authproviders.PreStartReport
}

// Start launches a subprocess, completes ACP initialization, and creates or resumes a session. A failed
// start returns a process only when its cleanup could not stop it.
func (d *Driver) Start(ctx context.Context, opts StartOpts) (process *AgentProcess, startErr error) {
	if ctx == nil {
		return nil, errors.New("acp: context is required")
	}
	trace := d.newStartTrace(opts)
	ctx = withStartTrace(ctx, trace)
	defer func() { trace.finish(ctx, process, startErr) }()

	normalized, err := normalizeStartOpts(opts)
	if err != nil {
		return nil, WrapFailure(store.FailureStartup, "invalid ACP start options", err)
	}
	normalized, launchIdentityErr := d.prepareLaunchIdentity(ctx, normalized)
	if launchIdentityErr != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}

	stageStartedAt := time.Now()
	err = d.runProviderPreStart(ctx, normalized)
	trace.stage("provider_pre_start", stageOutcome(err, normalized.ProviderName == ""), stageStartedAt)
	if err != nil {
		return nil, err
	}
	if launchIdentityErr != nil {
		return nil, WrapFailure(
			store.FailureStartup,
			"agent executable resolution failed",
			launchIdentityErr,
		)
	}

	stageStartedAt = time.Now()
	err = validateReasoningApplication(normalized)
	trace.stage("reasoning_validation", stageOutcome(err, normalized.ReasoningEffort == ""), stageStartedAt)
	if err != nil {
		return nil, WrapFailure(store.FailureProtocol, "ACP reasoning strategy validation failed", err)
	}

	ctx, spawn := startSpawnSpan(ctx, cmp.Or(normalized.ProviderName, spawnProvider(ctx)))
	defer func() { telemetry.EndSpan(spawn, startErr) }()
	attempts := max(1, d.startAttempts)
	for attempt := range attempts {
		process, err = d.startSessionAttempt(ctx, normalized)
		if err == nil {
			return process, nil
		}
		startErr = d.cleanupFailedStart(process, err)
		if !errors.Is(err, errSessionNewTimeout) || ctx.Err() != nil || attempt+1 == attempts ||
			!d.failedStartProcessExited(process) {
			return survivingProcess(process, startErr), startErr
		}
		// A completed bind consumes the launch identity even if session/new times out.
		if renew := normalized.MCPStartup.Value().Renew; renew != nil {
			normalized.MCPServers, err = renew(ctx)
			if err != nil {
				return nil, WrapFailure(
					store.FailureStartup,
					"failed to renew the hosted MCP launch",
					errors.Join(startErr, err),
				)
			}
		}
		trace.logger.Warn("acp: retry session/new on a fresh process", "attempt", attempt+2)
	}
	return nil, startErr
}

func (d *Driver) failedStartProcessExited(process *AgentProcess) bool {
	if process == nil {
		return false
	}
	select {
	case <-process.Done():
		return process.Wait() == nil && d.verifyStoppedProcess(process) == nil
	default:
		return false
	}
}

func (d *Driver) startInitializedProcess(ctx context.Context, normalized StartOpts) (*AgentProcess, error) {
	stageStartedAt := time.Now()
	process, err := d.launchAgentProcess(ctx, normalized)
	startTraceFrom(ctx).stage("process_launch", stageOutcome(err, false), stageStartedAt)
	if err != nil {
		return process, WrapFailure(store.FailureStartup, "agent subprocess startup failed", err)
	}
	stageStartedAt = time.Now()
	err = d.initializeConnection(ctx, process, normalized.AgentName, normalized.ProviderConfig)
	startTraceFrom(ctx).stage("initialize", stageOutcome(err, false), stageStartedAt)
	return process, err
}

func (d *Driver) startSessionAttempt(ctx context.Context, normalized StartOpts) (*AgentProcess, error) {
	process, err := d.startInitializedProcess(ctx, normalized)
	if err != nil {
		process, err = d.replaceAdapter(ctx, normalized, process, err)
	}
	if err != nil {
		return process, err
	}
	stageStartedAt := time.Now()
	err = d.applyProviderRoute(ctx, process, normalized)
	startTraceFrom(
		ctx,
	).stage("provider_route", stageOutcome(err, normalized.ProviderRouteValue() == nil), stageStartedAt)
	if err != nil {
		return process, err
	}
	stageStartedAt = time.Now()
	activate := normalized.MCPStartup.Value().Activate
	err = activateMCPServers(ctx, activate)
	startTraceFrom(ctx).stage("mcp_activation", stageOutcome(err, activate == nil), stageStartedAt)
	if err != nil {
		return process, err
	}
	stageStartedAt = time.Now()
	err = d.prepareSessionMCPServers(ctx, process, normalized)
	startTraceFrom(ctx).stage("mcp_bridge", stageOutcome(err, len(normalized.MCPServers) == 0), stageStartedAt)
	if err != nil {
		return process, err
	}
	if err := d.negotiateSession(ctx, process, normalized); err != nil {
		return process, err
	}
	if normalized.FinalizeStartup != nil {
		stageStartedAt = time.Now()
		prompt, manifest, err := normalized.FinalizeStartup(ctx)
		startTraceFrom(ctx).stage("runtime_tools", stageOutcome(err, false), stageStartedAt)
		if err != nil {
			return process, WrapAcceptedStart(process.SessionID,
				WrapFailure(store.FailureStartup, "runtime tool readiness failed", err))
		}
		process.systemPromptMu.Lock()
		process.systemPrompt = prompt
		process.startupManifest = CloneStartupManifest(manifest)
		process.systemPromptMu.Unlock()
	}
	return process, nil
}

func activateMCPServers(ctx context.Context, activate func(context.Context) error) error {
	if activate == nil {
		return nil
	}
	if err := activate(ctx); err != nil {
		return WrapFailure(store.FailureStartup, "hosted MCP activation failed", err)
	}
	return nil
}

func (d *Driver) runProviderPreStart(ctx context.Context, opts StartOpts) error {
	if strings.TrimSpace(opts.ProviderName) == "" {
		return nil
	}
	if d == nil || d.providerPreStarter == nil {
		return WrapFailure(
			store.FailureProviderAuth,
			"provider auth pre-start probe unavailable",
			errors.New("acp: provider pre-starter is required"),
		)
	}
	provider := compozyconfig.ProviderConfig{}
	if opts.ProviderConfig != nil {
		provider = *opts.ProviderConfig
	}
	report := d.providerPreStarter.PreStart(ctx, provider, opts.ProviderAuthEnv)
	if report.Item == nil && report.Cause == nil {
		return nil
	}
	item := report.Item
	if item == nil {
		classification := authproviders.ClassifyError(report.Cause)
		generated := authproviders.DiagnosticItem(opts.ProviderName, classification)
		item = &generated
	}
	message := "provider auth pre-start probe failed"
	code := strings.TrimSpace(item.Code)
	itemMessage := strings.TrimSpace(item.Message)
	switch {
	case code != "" && itemMessage != "":
		message = code + ": " + itemMessage
	case code != "":
		message = code
	case itemMessage != "":
		message = itemMessage
	}
	err := fmt.Errorf(
		"acp: provider auth pre-start probe for %q failed: %s",
		strings.TrimSpace(opts.ProviderName),
		message,
	)
	cause := report.Cause
	if cause == nil {
		cause = err
	}
	return WrapFailure(
		store.FailureProviderAuth,
		"provider auth pre-start probe failed",
		diagnostics.NewStructuredError(*item, cause),
	)
}

func stageOutcome(err error, skipped bool) string {
	if err != nil {
		return startOutcomeFailed
	}
	if skipped {
		return startOutcomeSkipped
	}
	return startOutcomeSucceeded
}
