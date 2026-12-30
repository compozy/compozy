package acp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/diagnostics"
	authproviders "github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/store"
)

func (d *Driver) negotiateSession(ctx context.Context, process *AgentProcess, normalized StartOpts) error {
	// The same session meta requests raw SDK task messages on every route.
	process.claudeTasks.enabled.Store(claudeCodeSessionMeta(normalized) != nil)
	if normalized.ResumeSessionID != "" {
		return d.loadSession(ctx, process, normalized)
	}
	return d.createSession(ctx, process, normalized)
}

func (d *Driver) loadSession(ctx context.Context, process *AgentProcess, normalized StartOpts) error {
	stageStartedAt := time.Now()
	method := acpsdk.AgentMethodSessionLoad
	caps := process.CapsSnapshot()
	if !caps.SupportsLoadSession && caps.SupportsResumeSession {
		method = acpsdk.AgentMethodSessionResume
	}
	if !caps.SupportsLoadSession && !caps.SupportsResumeSession {
		err := WrapFailure(store.FailureLoad, "ACP session/load is not supported", fmt.Errorf(
			"%w: agent %q does not support session/load for resume %q",
			ErrAgentDoesNotSupportSession,
			normalized.AgentName,
			normalized.ResumeSessionID,
		))
		startTraceFrom(ctx).stage("session_load", startOutcomeFailed, stageStartedAt)
		return err
	}

	sessionID := acpsdk.SessionId(normalized.ResumeSessionID)
	setup := process.sessionSetupRequest(normalized, caps, method)
	d.logMCPServerShape(method, setup.McpServers)
	var request any = wireLoadSessionRequest{wireNewSessionRequest: setup, SessionID: sessionID}
	if method == acpsdk.AgentMethodSessionResume {
		request = wireResumeSessionRequest{
			Meta: setup.Meta, Cwd: setup.Cwd, McpServers: setup.McpServers, SessionID: sessionID,
			wireSessionSetupOptions: setup.wireSessionSetupOptions,
		}
	}
	process.expectAdvertisedCommands(sessionID)
	loadResponse, err := process.sendControlRequest[wireSessionSetupResponse](ctx,
		method,
		request,
	)
	startTraceFrom(ctx).stage("session_load", stageOutcome(err, false), stageStartedAt)
	if err != nil {
		return WrapFailure(store.FailureLoad, "ACP session/load failed", fmt.Errorf(
			"%w: load session %q for %q: %w",
			ErrLoadSessionFailed,
			normalized.ResumeSessionID,
			normalized.AgentName,
			err,
		))
	}

	// session/load returned: ACP accepted this binding. Every later failure is an
	// accepted failure so fallback-chain owners never try another route.
	process.SessionID = normalized.ResumeSessionID
	process.bindSessionRoute(acpsdk.SessionId(normalized.ResumeSessionID))
	if err := process.checkpointProcessOwner(ctx); err != nil {
		return WrapAcceptedStart(process.SessionID, err)
	}
	process.setCaps(captureSessionSetupCaps(process.CapsSnapshot(), loadResponse))
	return WrapAcceptedStart(
		process.SessionID,
		d.applySessionConfiguration(ctx, process, normalized, setup.ConfigOptions),
	)
}

func (d *Driver) createSession(ctx context.Context, process *AgentProcess, normalized StartOpts) error {
	stageStartedAt := time.Now()
	newWireRequest := process.sessionSetupRequest(normalized, process.CapsSnapshot(), acpsdk.AgentMethodSessionNew)
	d.logMCPServerShape(acpsdk.AgentMethodSessionNew, newWireRequest.McpServers)
	newResponse, err := process.sendControlRequest[wireSessionSetupResponse](ctx,
		acpsdk.AgentMethodSessionNew,
		newWireRequest,
	)
	if err != nil {
		startTraceFrom(ctx).stage("session_new", startOutcomeFailed, stageStartedAt)
		cause := fmt.Errorf("acp: create session for %q: %w", normalized.AgentName, err)
		if IsAuthRequiredError(err) {
			return providerSignInRequiredFailure(normalized, cause)
		}
		if errors.Is(err, context.DeadlineExceeded) || requestErrorIndicatesDeadline(err) {
			return WrapFailure(store.FailureTimeout, "ACP session/new timed out", cause)
		}
		return WrapFailure(store.FailureProtocol, "ACP session/new failed", cause)
	}

	// session/new returned a session id: ACP accepted this binding (ADR-005).
	process.discardedProbe.recordCreatedSession(string(newResponse.SessionID))
	process.SessionID = string(newResponse.SessionID)
	process.setThreadUnused(true)
	process.bindSessionRoute(newResponse.SessionID)
	startTraceFrom(ctx).stage("session_new", startOutcomeSucceeded, stageStartedAt)
	if err := process.checkpointProcessOwner(ctx); err != nil {
		return WrapAcceptedStart(process.SessionID, err)
	}
	process.setCaps(captureSessionSetupCaps(process.CapsSnapshot(), newResponse))
	return WrapAcceptedStart(
		process.SessionID,
		d.applySessionConfiguration(ctx, process, normalized, newWireRequest.ConfigOptions),
	)
}

func (d *Driver) applySessionConfiguration(
	ctx context.Context,
	process *AgentProcess,
	normalized StartOpts,
	initial []acpsdk.InitialSessionConfigOption,
) error {
	if normalized.Inspection {
		return nil
	}
	if err := validateDedicatedConfigOptionConflicts(process.CapsSnapshot().ConfigOptions, RuntimeConfig{
		Model:           normalized.PreferredModel,
		ReasoningEffort: normalized.ReasoningEffort,
		Speed:           normalized.Speed,
		ACPOptions:      normalized.ACPOptions,
	}); err != nil {
		return WrapFailure(
			store.FailureProtocol,
			"ACP session option negotiation failed",
			fmt.Errorf("acp: validate session ACP options for %q: %w", normalized.AgentName, err),
		)
	}
	stageStartedAt := time.Now()
	applied, err := d.applySessionMode(ctx, process, normalized.Permissions)
	startTraceFrom(ctx).stage("set_mode", stageOutcome(err, !applied), stageStartedAt)
	if err != nil {
		return WrapFailure(
			store.FailureProtocol,
			"ACP session mode negotiation failed",
			fmt.Errorf("acp: set session mode for %q: %w", normalized.AgentName, err),
		)
	}
	if normalized.RuntimeStrategy != RuntimeApplicationSessionConfig {
		return nil
	}
	return d.applyStartupRuntimeConfig(ctx, process, normalized, initial)
}

func (d *Driver) applyStartupRuntimeConfig(
	ctx context.Context,
	process *AgentProcess,
	normalized StartOpts,
	initial []acpsdk.InitialSessionConfigOption,
) error {
	stageStartedAt := time.Now()
	applied, err := d.applyStartupSessionModel(ctx, process, normalized, initial)
	startTraceFrom(ctx).stage("set_model", stageOutcome(err, !applied), stageStartedAt)
	if err != nil {
		return WrapFailure(
			store.FailureProtocol,
			"ACP session model negotiation failed",
			fmt.Errorf("acp: provider %q agent %q model: %w", normalized.ProviderName, normalized.AgentName, err),
		)
	}

	stageStartedAt = time.Now()
	applied, err = d.applySessionReasoningEffort(ctx, process, normalized.ReasoningEffort, normalized.ACPOptions, true)
	startTraceFrom(ctx).stage("set_reasoning", stageOutcome(err, !applied), stageStartedAt)
	if err != nil {
		return WrapFailure(
			store.FailureProtocol,
			"ACP session reasoning negotiation failed",
			fmt.Errorf("acp: set session reasoning effort for %q: %w", normalized.AgentName, err),
		)
	}

	stageStartedAt = time.Now()
	applied, err = d.applySessionSpeed(ctx, process, normalized.Speed)
	startTraceFrom(ctx).stage("set_speed", stageOutcome(err, !applied), stageStartedAt)
	if err != nil {
		return WrapFailure(
			store.FailureProtocol,
			"ACP session speed negotiation failed",
			fmt.Errorf("acp: set session speed for %q: %w", normalized.AgentName, err),
		)
	}
	stageStartedAt = time.Now()
	if err := d.applyStartupConfigSelections(ctx, process, normalized.ACPOptions); err != nil {
		startTraceFrom(ctx).stage("set_acp_options", startOutcomeFailed, stageStartedAt)
		return WrapFailure(
			store.FailureProtocol,
			"ACP session option negotiation failed",
			fmt.Errorf("acp: set session ACP options for %q: %w", normalized.AgentName, err),
		)
	}
	startTraceFrom(ctx).stage("set_acp_options", startOutcomeSucceeded, stageStartedAt)
	if process.executionPolicy == ExecutionPolicyTriage {
		_, err := d.applySessionMode(ctx, process, normalized.Permissions)
		return err
	}
	return nil
}

func (d *Driver) applyStartupSessionModel(
	ctx context.Context,
	process *AgentProcess,
	opts StartOpts,
	initial []acpsdk.InitialSessionConfigOption,
) (bool, error) {
	if opts.PreferredModel == "" {
		return false, nil
	}
	caps := process.CapsSnapshot()
	option, ok := ModelConfigOption(caps.ConfigOptions)
	if ok && strings.TrimSpace(option.CurrentValueID) == opts.PreferredModel {
		// A restored value is authoritative even if the picker omits the pinned model.
		if opts.ResumeSessionID != "" {
			return false, nil
		}
		// Fresh sessions can confirm the initial selection through their setup response.
		if len(initial) > 0 && initial[0].ValueId != nil && initial[0].ValueId.ConfigId == sessionConfigModelKey &&
			option.ID == sessionConfigModelKey &&
			!option.ReadOnly && countConfigOptionID(caps.ConfigOptions, option.ID) == 1 &&
			configOptionAllowsValue(option, opts.PreferredModel) {
			return false, nil
		}
	}
	return d.applySessionModel(ctx, process, opts.PreferredModel, true)
}

// providerSignInRequiredFailure classifies an ACP authentication-required
// refusal of session/new as a provider-auth failure carrying the same login
// guidance the readiness probe reports, instead of a raw protocol error.
func providerSignInRequiredFailure(opts StartOpts, cause error) error {
	providerName := cmp.Or(strings.TrimSpace(opts.ProviderName), strings.TrimSpace(opts.AgentName))
	item := authproviders.DiagnosticItem(providerName, ClassifyProbeError(providerName, cause))
	return WrapFailure(
		store.FailureProviderAuth,
		"provider sign-in required",
		diagnostics.NewStructuredError(item, cause),
	)
}
