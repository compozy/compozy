package acp

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/config"
)

// ProviderAction contains only the proposed action and permission facts from the process.
type ProviderAction struct {
	SessionID, TurnID, Kind, Cwd                                      string
	Roots                                                             []string
	Input                                                             json.RawMessage
	Level                                                             config.PermissionMode
	Denied, Rejected, Permitted, Inspection, ContainedEdit, Escalated bool
}

type ProviderActionResult struct {
	Decision       PermissionDecision
	Source, Reason string
	OnceOnly       bool
	Answered       func(context.Context, bool) error
}

type ProviderActionGate func(context.Context, ProviderAction) (ProviderActionResult, error)

func WithProviderActionGate(gate ProviderActionGate) Option {
	return func(driver *Driver) { driver.actionGate = gate }
}

type hostedQuestionKey struct{}

// WithHostedQuestion prevents the ACP level from answering a question reserved for a person.
func WithHostedQuestion(ctx context.Context) context.Context {
	return context.WithValue(ctx, hostedQuestionKey{}, true)
}

func (p *AgentProcess) providerReviewerActive() bool {
	p.capsMu.RLock()
	defer p.capsMu.RUnlock()
	return p.permissions.mode == config.PermissionModeAuto && !p.providerReviewerMissing(p.caps)
}

func (p *AgentProcess) providerAction(ctx context.Context, request RequestPermissionRequest, turnID string,
	decision permissionDecision, source string) (ProviderActionResult, error) {
	kind, _ := request.ToolCall.Kind.Value()
	raw, _ := request.ToolCall.RawInput.Value()
	cwd := p.permissions.root
	if kind == acpsdk.ToolKindExecute {
		var input struct {
			Cwd string `json:"cwd"`
		}
		if json.Unmarshal(raw, &input) == nil && input.Cwd != "" {
			resolved, err := p.permissions.resolvePath(input.Cwd)
			if err != nil {
				decision = decisionRejectOnce
			} else {
				cwd = resolved
			}
		}
	}
	return p.actionGate(ctx, ProviderAction{
		SessionID:     p.compozySessionID,
		TurnID:        turnID,
		Kind:          string(kind),
		Cwd:           cwd,
		Roots:         p.permissions.roots,
		Input:         raw,
		Level:         p.permissions.mode,
		Denied:        decision == decisionRejectOnce || decision == decisionRejectAlways,
		Rejected:      p.permissionDenials.Contains(permissionRequestDigest(request)),
		Permitted:     source == permissionSourceRule && decision == decisionAllowOnce,
		Inspection:    source == permissionSourceInspection,
		ContainedEdit: kind == acpsdk.ToolKindEdit && decision == decisionAllowOnce,
		Escalated:     p.providerReviewerActive(),
	})
}

func onceOptions(options []acpsdk.PermissionOption) []acpsdk.PermissionOption {
	return slices.DeleteFunc(slices.Clone(options), func(option acpsdk.PermissionOption) bool {
		return option.Kind == acpsdk.PermissionOptionKindAllowAlways ||
			option.Kind == acpsdk.PermissionOptionKindRejectAlways
	})
}

func permissionAnswerAllowed(response RequestPermissionResponse, options []acpsdk.PermissionOption) bool {
	if response.Outcome.Selected == nil {
		return false
	}
	for _, option := range options {
		if option.OptionId == response.Outcome.Selected.OptionId {
			return option.Kind == acpsdk.PermissionOptionKindAllowOnce ||
				option.Kind == acpsdk.PermissionOptionKindAllowAlways
		}
	}
	return false
}

func (p *AgentProcess) hasProviderGate() bool {
	return p.actionGate != nil && strings.TrimSpace(p.compozySessionID) != ""
}
