package acp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/toolmeta"

	acpsdk "github.com/coder/acp-go-sdk"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

const ExecutionPolicyTriage = "triage"

var ErrTriageUnsupported = errors.New("triage_unsupported")

func triageReadOnlyMode(provider string, modes []string) string {
	for _, mode := range modes {
		switch strings.ToLower(strings.TrimSpace(mode)) {
		case "read-only", "read_only", "readonly":
			return mode
		}
	}
	// These providers advertise a named non-mutating mode for read-only execution.
	// Keep each alias provider-scoped: an arbitrary provider's mode name is not a guarantee.
	switch compozyconfig.CanonicalProviderName(provider) {
	case "claude", "opencode":
		for _, mode := range modes {
			if mode == "plan" {
				return mode
			}
		}
	case "muse":
		for _, mode := range modes {
			if strings.EqualFold(strings.TrimSpace(mode), "denyUnmatched") {
				return mode
			}
		}
	}
	return ""
}

func constrainTriageStart(opts StartOpts) (StartOpts, error) {
	if opts.ExecutionPolicyValue() == "" {
		return opts, nil
	}
	if opts.ExecutionPolicyValue() != ExecutionPolicyTriage {
		return StartOpts{}, fmt.Errorf("unknown execution policy %q", opts.ExecutionPolicyValue())
	}
	if opts.Inspection || opts.ProviderName == "" {
		return StartOpts{}, ErrTriageUnsupported
	}
	if len(opts.ACPOptions) != 0 {
		return StartOpts{}, ErrTriageUnsupported
	}
	opts.Permissions = compozyconfig.PermissionModeApproveReads
	if opts.CheckInTools {
		opts.MCPServers = slices.DeleteFunc(slices.Clone(opts.MCPServers), func(server compozyconfig.MCPServer) bool {
			return server.Name != toolmeta.HostedServerName ||
				!slices.Contains(server.Args, toolmeta.HostedBindNonceFlag)
		})
	} else {
		opts.MCPServers = nil
		opts.ActivateMCPServers = nil
	}
	return opts, nil
}

func (p *AgentProcess) triagePermission(
	ctx context.Context,
	request acpsdk.RequestPermissionRequest,
) (acpsdk.RequestPermissionResponse, error) {
	decision := decisionRejectOnce
	if _, hosted := p.hostedToolCall(request); hosted {
		decision = decisionAllowOnce
	} else if request.ToolCall.Kind != nil && *request.ToolCall.Kind == acpsdk.ToolKindRead {
		if _, err := p.permissions.resolvePathList(request.ToolCall.Locations); err == nil {
			if _, err := p.interceptProviderNativePermissionRequest(ctx, request); err != nil {
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					return acpsdk.RequestPermissionResponse{Outcome: acpsdk.NewRequestPermissionOutcomeCancelled()}, nil
				}
				if !errors.Is(err, ErrPermissionDenied) {
					return acpsdk.RequestPermissionResponse{}, err
				}
			} else {
				decision = decisionAllowOnce
			}
		}
	}
	if decision == decisionRejectOnce {
		p.emitTriageDenial(string(request.ToolCall.ToolCallId))
	}
	outcome, _ := selectPermissionOutcome(request.Options, decision)
	return acpsdk.RequestPermissionResponse{Outcome: outcome}, nil
}

func (p *AgentProcess) emitTriageDenial(toolCallID string) {
	turnID := p.activeTurnID()
	requestID := p.nextPermissionRequestID(
		turnID,
		acpsdk.RequestPermissionRequest{ToolCall: acpsdk.ToolCallUpdate{ToolCallId: acpsdk.ToolCallId(toolCallID)}},
	)
	p.emitPermissionEvent(
		p.SessionID,
		turnID,
		requestID,
		"Read-only triage",
		toolCallID,
		"",
		decisionRejectOnce,
		"triage",
		nil,
	)
}
