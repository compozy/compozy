package acp

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"slices"
	"strings"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/config"
)

// ProviderAction contains only the proposed action and permission facts from the process.
type ProviderAction struct {
	SessionID, TurnID, Kind, Cwd                            string
	Title, CallID, ToolName                                 string
	Locations                                               []acpsdk.ToolCallLocation
	HasAllowOnce                                            bool
	Rejected                                                func() bool
	Roots                                                   []string
	Input                                                   json.RawMessage
	Level                                                   config.PermissionMode
	Denied, Permitted, Inspection, ContainedEdit, Escalated bool
}

type ProviderActionResult struct {
	originalDenialActor string
	Hold                *ProviderHold
	Decision            PermissionDecision
	Source, Reason      string
	OnceOnly            bool
	Answered            func(context.Context, bool) error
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
		var input providerExecution
		if len(raw) > 0 && (jsonv2.Unmarshal(raw, &input) != nil || !input.normalize()) {
			decision = decisionRejectOnce
		} else if input.Cwd != "" {
			resolved, err := p.permissions.resolvePath(input.Cwd)
			if err != nil {
				decision = decisionRejectOnce
			} else {
				cwd = resolved
			}
		}
	}
	title, _ := request.ToolCall.Title.Value()
	locations, _ := request.ToolCall.Locations.Value()
	name := providerActionName(request)
	var denialActor string
	result, err := p.actionGate(ctx, ProviderAction{
		Title:        title,
		CallID:       string(request.ToolCall.ToolCallId),
		ToolName:     name,
		Locations:    locations,
		HasAllowOnce: offersAllowOnce(request.Options),
		SessionID:    p.compozySessionID,
		TurnID:       turnID,
		Kind:         string(kind),
		Cwd:          cwd,
		Roots:        p.permissions.roots,
		Input:        raw,
		Level:        p.permissions.mode,
		Denied:       decision == decisionRejectOnce || decision == decisionRejectAlways,
		Rejected: func() bool {
			var found bool
			denialActor, found = p.permissionDenials.lookup(permissionRequestDigest(request))
			return found
		},
		Permitted:     source == permissionSourceRule && decision == decisionAllowOnce,
		Inspection:    source == permissionSourceInspection,
		ContainedEdit: kind == acpsdk.ToolKindEdit && decision == decisionAllowOnce,
		Escalated:     p.providerReviewerActive(),
	})
	if err == nil && result.Decision == decision &&
		(source == permissionSourceRule || source == permissionSourceInspection) {
		result.Source = source
	}
	// Reuse the actor from the gate lookup. A new prompt can clear the denial before the receipt.
	if err == nil && denialActor != "" && result.Decision == decisionRejectOnce &&
		result.Reason == "remembered_reject" {
		result.Source = permissionSourceRepeatDenied
		result.originalDenialActor = denialActor
	}
	return result, err
}

func providerActionName(request RequestPermissionRequest) string {
	name, _ := request.ToolCall.Name.Value()
	if name == "" {
		if native, ok, err := decodeProviderNativePermissionRequest(request); ok && err == nil {
			name = native.ToolID
		}
	}
	return name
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

func offersAllowOnce(options []acpsdk.PermissionOption) bool {
	return slices.ContainsFunc(
		options,
		func(o acpsdk.PermissionOption) bool { return o.Kind == acpsdk.PermissionOptionKindAllowOnce },
	)
}

// CheckHeldProviderAction evaluates a child's original locations under the caller's current ACP policy.
func (p *AgentProcess) CheckHeldProviderAction(
	ctx context.Context, a ProviderAction, paths []string,
) (ProviderAction, error) {
	policy := p.permissions
	policy.mode = a.Level
	// Native provider exceptions belong to the process that executes the action.
	policy.nativeAgy = false
	for _, path := range paths {
		a.Locations = append(a.Locations, acpsdk.ToolCallLocation{Path: path})
	}
	if a.Cwd != "" && a.Kind == "execute" {
		cwd, err := policy.resolvePath(a.Cwd)
		if err != nil {
			return ProviderAction{}, err
		}
		a.Cwd = cwd
	}
	req := acpsdk.RequestPermissionRequest{ToolCall: acpsdk.ToolCallUpdate{
		Kind: acpsdk.PatchSet(acpsdk.ToolKind(a.Kind)), Locations: acpsdk.PatchSet(a.Locations),
		RawInput: acpsdk.PatchSet(a.Input),
	}}
	decision, _, source := policy.decide(ctx, req, true)
	a.Roots = slices.Clone(policy.roots)
	a.Denied = decision == decisionRejectOnce || decision == decisionRejectAlways
	a.Permitted = source == permissionSourceRule && decision == decisionAllowOnce
	a.Inspection = source == permissionSourceInspection
	a.ContainedEdit = a.Kind == string(acpsdk.ToolKindEdit) && decision == decisionAllowOnce
	return a, nil
}
