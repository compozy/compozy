package extensionpkg

import (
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
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (h *HostAPIHandler) handleSessionsVerdict(ctx context.Context, raw json.RawMessage) (any, error) {
	var p extensioncontract.SessionsVerdictParams
	if err := decodeHostAPIParams(raw, &p); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.Agent) == "" || strings.TrimSpace(p.Prompt) == "" || len(p.Prompt) > 1<<20 || p.TimeoutMS < 0 || p.TimeoutMS > 1800000 || p.MaxTokens < 0 {
		return nil, invalidParamsRPCError(errors.New("invalid verdict parameters"))
	}
	parent := ""
	if p.InvocationID != "" {
		invocation, ok := h.clarifyInvocation(ctx, p.InvocationID)
		if !ok {
			return nil, notFoundRPCError("tool invocation", p.InvocationID, errors.New("extension: active tool invocation not found"))
		}
		parent = invocation.sessionID
	}
	manager, ok := h.sessions.(verdict.Manager)
	if !ok {
		return nil, unavailableRPCError(errors.New("extension: verdict session manager is not configured"))
	}
	name := hostAPIExtensionNameFromContext(ctx)
	h.verdictMu.Lock()
	if h.verdictActive[name] >= 2 {
		h.verdictMu.Unlock()
		return nil, subprocess.NewRPCError(HostAPIRateLimitedCode, "Resource exhausted", map[string]string{"reason": "resource_exhausted"})
	}
	if h.verdictActive == nil {
		h.verdictActive = make(map[string]int)
	}
	h.verdictActive[name]++
	h.verdictMu.Unlock()
	defer func() {
		h.verdictMu.Lock()
		h.verdictActive[name]--
		if h.verdictActive[name] == 0 {
			delete(h.verdictActive, name)
		}
		h.verdictMu.Unlock()
	}()
	timeout := p.TimeoutMS
	if timeout == 0 {
		timeout = 600000
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Millisecond)
	defer cancel()
	opts := session.CreateOpts{ProfileID: hostAPIProfileID(ctx), Origin: workspaceaccess.Origin{Kind: workspaceaccess.ActorExtension, ID: name}, AgentName: strings.TrimSpace(p.Agent), Workspace: strings.TrimSpace(p.Workspace), Type: session.SessionTypeSystem, RuntimeMode: session.RuntimeModeVerdictOnly, Permissions: config.PermissionModeDenyAll, ProvenanceParentSessionID: parent, PromptOverlay: p.Contract, ContractOverlay: p.Contract}
	if p.Runtime != nil {
		selection, err := session.NormalizeRuntimeSelection(*hostAPIPromptRuntimeSelection(p.Runtime))
		if err != nil {
			return nil, invalidParamsRPCError(err)
		}
		opts.Provider, opts.Model, opts.ReasoningEffort, opts.Speed, opts.ACPOptions = selection.Provider, selection.Model, selection.ReasoningEffort, selection.Speed, selection.ACPOptions
	}
	start := time.Now()
	id := ""
	result, err := (verdict.Runner{Sessions: manager}).Run(runCtx, verdict.Request{Create: opts, Prompt: session.PromptOpts{Message: p.Prompt}, TokenLimit: p.MaxTokens, OnCreated: func(created string) error { id = created; return nil }})
	if err != nil {
		return nil, err
	}
	stopReason := result.StopReason
	if stopReason == "" {
		stopReason = "completed"
	}
	response := extensioncontract.SessionsVerdictResult{SessionID: id, Text: result.Text, TokensReported: result.TokensReported, Status: result.Status, StopReason: stopReason, DurationMS: time.Since(start).Milliseconds()}
	if result.TokensReported {
		response.Tokens = new(result.TokensUsed)
	}
	return response, nil
}
