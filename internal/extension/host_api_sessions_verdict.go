package extensionpkg

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/config"
	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/session/verdict"
	"github.com/compozy/compozy/internal/subprocess"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (h *HostAPIHandler) handleSessionsVerdict(ctx context.Context, raw json.RawMessage) (any, error) {
	var p extensioncontract.SessionsVerdictParams
	if err := decodeHostAPIParams(raw, &p); err != nil {
		return nil, err
	}
	if err := validateVerdictParams(p); err != nil {
		return nil, err
	}
	parent, err := h.verdictParent(ctx, p.InvocationID)
	if err != nil {
		return nil, err
	}
	manager, ok := h.sessions.(verdict.Manager)
	if !ok {
		return nil, unavailableRPCError(errors.New("extension: verdict session manager is not configured"))
	}
	name := hostAPIExtensionNameFromContext(ctx)
	release, err := h.acquireVerdict(name)
	if err != nil {
		return nil, err
	}
	defer release()
	timeout := p.TimeoutMS
	if timeout == 0 {
		timeout = 600000
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Millisecond)
	defer cancel()
	opts, err := verdictCreateOpts(ctx, p, name, parent)
	if err != nil {
		return nil, err
	}
	if opts.Workspace == "" {
		opts.Scope = workspacepkg.ScopeUser
	}
	if err := h.applyVerdictPolicy(runCtx, &opts, strings.TrimSpace(p.Agent)); err != nil {
		return nil, err
	}
	start := time.Now()
	id := ""
	result, err := (verdict.Runner{Sessions: manager}).Run(
		runCtx,
		&verdict.Request{
			Create:     opts,
			Prompt:     session.PromptOpts{Message: p.Prompt},
			TokenLimit: p.MaxTokens,
			OnCreated:  func(created string) error { id = created; return nil },
			// The host-visible verdict must not linger in the session list.
			ArchiveOnTeardown: true,
		},
	)
	if err != nil {
		return nil, verdictRPCError(err)
	}
	stopReason := result.StopReason
	if stopReason == "" {
		stopReason = "completed"
	}
	response := extensioncontract.SessionsVerdictResult{
		SessionID:      id,
		Text:           result.Text,
		TokensReported: result.TokensReported,
		Status:         result.Status,
		StopReason:     stopReason,
		DurationMS:     time.Since(start).Milliseconds(),
	}
	if result.StopErr != nil {
		response.StopError = result.StopErr.Error()
	}
	if result.ArchiveErr != nil {
		response.ArchiveError = result.ArchiveErr.Error()
	}
	if result.TokensReported {
		response.Tokens = new(result.TokensUsed)
	}
	return response, nil
}

func validateVerdictParams(p extensioncontract.SessionsVerdictParams) error {
	if strings.TrimSpace(p.Agent) == "" || strings.TrimSpace(p.Prompt) == "" || len(p.Prompt) > 1<<20 ||
		p.TimeoutMS < 0 || p.TimeoutMS > 1800000 || p.MaxTokens < 0 {
		return invalidParamsRPCError(errors.New("invalid verdict parameters"))
	}
	return nil
}

func (h *HostAPIHandler) applyVerdictPolicy(
	ctx context.Context,
	opts *session.CreateOpts,
	agentName string,
) error {
	if h.verdictPolicy == nil {
		return nil
	}
	if err := h.verdictPolicy(ctx, opts, agentName); err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return verdictRPCError(err)
		}
		return invalidParamsRPCError(err)
	}
	// The policy narrows the runtime but never relaxes the verdict envelope.
	opts.Type = session.SessionTypeSystem
	opts.RuntimeMode = session.RuntimeModeVerdictOnly
	opts.Permissions = config.PermissionModeDenyAll
	return nil
}

func (h *HostAPIHandler) verdictParent(ctx context.Context, id string) (string, error) {
	if id == "" {
		return "", nil
	}
	invocation, ok := h.activeToolInvocation(ctx, id)
	if !ok {
		return "", notFoundRPCError("tool invocation", id, errors.New("extension: active tool invocation not found"))
	}
	return cmp.Or(invocation.sessionID, invocation.subjectSessionID), nil
}

func (h *HostAPIHandler) acquireVerdict(name string) (func(), error) {
	h.verdictMu.Lock()
	defer h.verdictMu.Unlock()
	if h.verdictActive[name] >= 2 {
		return nil, subprocess.NewRPCError(
			HostAPIRateLimitedCode,
			"Resource exhausted",
			map[string]string{"reason": "resource_exhausted", hostAPIErrorCodeKey: "resource_exhausted"},
		)
	}
	if h.verdictActive == nil {
		h.verdictActive = make(map[string]int)
	}
	h.verdictActive[name]++
	return func() {
		h.verdictMu.Lock()
		defer h.verdictMu.Unlock()
		h.verdictActive[name]--
		if h.verdictActive[name] == 0 {
			delete(h.verdictActive, name)
		}
	}, nil
}

func verdictCreateOpts(
	ctx context.Context,
	p extensioncontract.SessionsVerdictParams,
	name, parent string,
) (session.CreateOpts, error) {
	workspace := strings.TrimSpace(p.Workspace)
	if workspace == "" {
		if boundID, bound, err := hostAPIBoundWorkspaceID(ctx); err != nil {
			return session.CreateOpts{}, err
		} else if bound {
			workspace = boundID
		}
	}
	opts := session.CreateOpts{
		ProfileID: hostAPIProfileID(
			ctx,
		),
		Origin: workspaceaccess.Origin{Kind: workspaceaccess.ActorExtension, ID: name},
		AgentName: strings.TrimSpace(
			p.Agent,
		),
		Workspace:                 workspace,
		Type:                      session.SessionTypeSystem,
		RuntimeMode:               session.RuntimeModeVerdictOnly,
		Permissions:               config.PermissionModeDenyAll,
		ProvenanceParentSessionID: parent,
		ProvenanceInvocationID:    strings.TrimSpace(p.InvocationID),
		PromptOverlay:             p.Contract,
		ContractOverlay:           p.Contract,
	}
	if p.Runtime != nil {
		selection, err := session.NormalizeRuntimeSelection(*hostAPIPromptRuntimeSelection(p.Runtime))
		if err != nil {
			return opts, invalidParamsRPCError(err)
		}
		opts.Provider = selection.Provider
		opts.Model = selection.Model
		opts.ReasoningEffort = selection.ReasoningEffort
		opts.Speed = selection.Speed
		opts.ACPOptions = selection.ACPOptions
	}
	return opts, nil
}

// verdictRPCError gives cancellation and deadline their own protocol codes instead
// of leaking context sentinels through the extension transport.
func verdictRPCError(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return subprocess.NewRPCError(
			HostAPICanceledCode,
			"Canceled",
			map[string]string{hostAPIErrorCodeKey: "canceled"},
		)
	case errors.Is(err, context.DeadlineExceeded):
		return subprocess.NewRPCError(
			HostAPIDeadlineExceededCode,
			"Deadline exceeded",
			map[string]string{hostAPIErrorCodeKey: "deadline_exceeded"},
		)
	default:
		return err
	}
}
