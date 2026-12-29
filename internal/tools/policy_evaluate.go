package tools

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/workspaceaccess"
)

type indexedPolicyEvaluator interface {
	evaluateIndexed(context.Context, Scope, Descriptor) (EffectiveToolDecision, error)
}

// Evaluate defensively validates descriptors supplied outside the registry index.
func (e *EffectivePolicyEvaluator) Evaluate(
	ctx context.Context,
	scope Scope,
	d Descriptor,
) (EffectiveToolDecision, error) {
	if err := d.Validate(); err != nil {
		return EffectiveToolDecision{}, err
	}
	return e.evaluateIndexed(ctx, scope, d)
}

func (e *EffectivePolicyEvaluator) evaluateIndexed(
	ctx context.Context,
	scope Scope,
	d Descriptor,
) (EffectiveToolDecision, error) {
	return e.evaluateCallContext(ctx, scope, d, nil)
}

// evaluateCall keeps all policy restrictions and only refines the approval ceiling.
func (e *EffectivePolicyEvaluator) evaluateCall(d Descriptor, input json.RawMessage) (EffectiveToolDecision, error) {
	return e.evaluateCallContext(context.Background(), Scope{}, d, input)
}

func (e *EffectivePolicyEvaluator) evaluateCallContext(
	ctx context.Context,
	scope Scope,
	d Descriptor,
	input json.RawMessage,
) (EffectiveToolDecision, error) {
	decision := EffectiveToolDecision{
		VisibleToOperator:    true,
		VisibleToSession:     true,
		Callable:             true,
		SystemPermissionMode: string(e.permissionMode()),
		SessionPolicyResult:  policyResultUnrestricted,
		AgentPolicyResult:    policyResultUnrestricted,
		RegistryPolicyResult: policyResultAllowed,
		SourcePolicyResult:   policyResultAllowed,
		AvailabilityResult:   policyResultAllowed,
		HookResult:           policyResultAllowed,
	}

	if !remoteCallerAllowed(scope, d) {
		denyDecision(&decision, ReasonSessionDenied)
		decision.SessionPolicyResult = policyResultDenied
		return decision, nil
	}
	person := calledByPerson(ctx, scope)
	if e.inputs.ToolsDisabled {
		denyDecision(&decision, ReasonSourceDisabled)
		// The restrictions below still apply when tools are disabled: their reasons let callers tell a
		// plain disabled source apart from one that policy would also deny.
		e.applyRestrictions(d, &decision, person)
		decision.RegistryPolicyResult = policyResultDisabled
		return decision, nil
	}
	if e.applyRestrictions(d, &decision, person) || d.ID == ToolIDToolCall {
		return decision, nil
	}

	sourceAllowed, requiresSourceApproval := e.evaluateSourcePolicy(d, &decision)
	if !sourceAllowed {
		return decision, nil
	}
	if requiresSourceApproval {
		requireApproval(&decision, e.inputs.ApprovalAvailable)
	}
	if d.ID == ToolIDMCPAllow || d.ID == ToolIDBrowserEvaluate || d.ID == ToolIDSessionSideDelete {
		requireApproval(&decision, e.inputs.ApprovalAvailable)
	}
	if SessionContinueReplacesSource(d, input) {
		d.Risk, d.Destructive = RiskDestructive, true
	}
	if e.inputs.CheckIn == nil && !e.inputSkipsPermissionCeiling(d, input) {
		e.applyPermissionCeiling(d, &decision)
	}
	if e.inputs.CheckIn != nil {
		if reason := e.inputs.CheckIn.denial(ctx, d, input); reason != "" {
			denyDecision(&decision, reason)
		}
	}
	return decision, nil
}

// applyRestrictions applies visibility, deny-list, session, and agent restrictions in order and
// reports whether one denied the tool.
func (e *EffectivePolicyEvaluator) applyRestrictions(
	d Descriptor, decision *EffectiveToolDecision, person bool,
) bool {
	switch {
	case isSessionVisible(d.Visibility):
	case d.Visibility == VisibilityOperator && person:
		// A person can call the tool, but no session projection can list it.
		decision.VisibleToSession = false
	default:
		denyDecision(decision, ReasonVisibilityDenied)
		decision.RegistryPolicyResult = policyResultDenied
		return true
	}
	if matchesToolPattern(e.inputs.DenyTools, d.ID) {
		denyDecision(decision, ReasonPolicyDenied)
		decision.RegistryPolicyResult = policyResultDenied
		return true
	}
	if matchesToolPattern(e.inputs.Agent.DenyTools, d.ID) {
		denyDecision(decision, ReasonPolicyDenied)
		decision.AgentPolicyResult = policyResultDenied
		return true
	}
	// The router grants no access. Apply allowlists and approval limits to its target.
	if d.ID == ToolIDToolCall {
		return false
	}
	if e.inputs.Session.Enforced {
		_, allowed := e.sessionAllowed[d.ID]
		if d.Source.Kind == SourceExtension && e.inputs.Session.ExtensionsInherit {
			allowed = true
		}
		if d.Source.Kind == SourceMCP {
			allowed = e.sessionAllowsMCP(d)
		}
		if !allowed {
			denyDecision(decision, ReasonSessionDenied)
			decision.SessionPolicyResult = policyResultDenied
			return true
		}
		decision.SessionPolicyResult = policyResultAllowed
	}
	if e.agentPolicyRestricts() {
		if _, ok := e.agentAllowed[d.ID]; !ok && !matchesToolPattern(e.inputs.Agent.Tools, d.ID) &&
			!e.hasSessionToolGrant(d) {
			denyDecision(decision, ReasonPolicyDenied)
			decision.AgentPolicyResult = policyResultDenied
			return true
		}
		decision.AgentPolicyResult = policyResultAllowed
	}
	return false
}

// calledByPerson is true only for a proven human caller. The operator scope alone is not a proof, because
// each API request has it, also the request of an agent, an app or an automation. The request origin tells them apart.
// A command in the shell of a managed session has a human origin, so the CLI marks it. This stops an agent that uses
// the CLI as documented, not a process that hides its environment.
func calledByPerson(ctx context.Context, scope Scope) bool {
	if !scope.HumanOperator() {
		return false
	}
	kind := workspaceaccess.ActorKind(strings.TrimSpace(scope.ActorKind))
	if kind == "" {
		kind = workspaceaccess.OriginFromContext(ctx).Kind
	}
	return kind == workspaceaccess.ActorHuman
}

// evaluateIndexedDescriptor isolates custom evaluators from the registry's immutable descriptors.
func evaluateIndexedDescriptor(
	ctx context.Context,
	scope Scope,
	evaluator PolicyEvaluator,
	descriptor Descriptor,
) (EffectiveToolDecision, error) {
	if indexed, ok := evaluator.(indexedPolicyEvaluator); ok {
		return indexed.evaluateIndexed(ctx, scope, descriptor)
	}
	return evaluator.Evaluate(ctx, scope, cloneDescriptor(descriptor))
}

// Ownership is still checked by the native instance authority before mutation.
func isInstanceSelfServiceCall(d Descriptor, input json.RawMessage) bool {
	if d.Source.Kind != SourceBuiltin || d.Destructive || d.OpenWorld || d.RequiresInteraction {
		return false
	}
	switch d.ID {
	case ToolIDAgentInstancePause, ToolIDAgentInstanceEnsureMain:
		return true
	case ToolIDAgentInstanceChecks, ToolIDAgentInstanceCheck, ToolIDAgentInstanceSkillAutoApprove:
		var options struct {
			Enabled *bool  `json:"enabled"`
			Mode    string `json:"mode"`
			DryRun  bool   `json:"dry_run"`
		}
		if json.Unmarshal(input, &options) != nil {
			return false
		}
		if d.ID == ToolIDAgentInstanceChecks || d.ID == ToolIDAgentInstanceSkillAutoApprove {
			return options.Enabled != nil && !*options.Enabled
		}
		return options.Mode == "dry_run" || options.Mode == "read_preview" && !options.DryRun ||
			options.Mode == "" && options.DryRun
	default:
		return false
	}
}

func (e *EffectivePolicyEvaluator) sessionAllowsMCP(d Descriptor) bool {
	name := mcpSourceServerName(d.Source)
	if e.inputs.MCPResourceNames != nil && d.Source.ResourceID != "" {
		name = e.inputs.MCPResourceNames[d.Source.ResourceID]
		if name == "" {
			return false
		}
	}
	if _, ok := e.sessionAllowedMCPServers[name]; !ok {
		return false
	}
	if _, allowed := e.sessionAllowed[d.ID]; allowed {
		return true
	}
	if !e.inputs.Session.MCPByServer {
		return false
	}
	owner, err := MCPToolOwner(d.ID)
	if err != nil {
		return false
	}
	_, narrowed := e.sessionNarrowedMCPOwners[owner]
	return !narrowed
}

func (e *EffectivePolicyEvaluator) EvaluateInput(d Descriptor, input json.RawMessage) (EffectiveToolDecision, error) {
	return e.evaluateCall(d, input)
}

func (e *EffectivePolicyEvaluator) hasSessionToolGrant(d Descriptor) bool {
	if d.Source.Kind != SourceExtension || e.inputs.CheckIn != nil {
		return false
	}
	for _, grant := range e.inputs.SessionToolGrants {
		if grant.Publisher != d.Source.Owner {
			continue
		}
		if pattern, err := ParseToolPattern(grant.Pattern); err == nil && pattern.Match(d.ID) {
			return true
		}
	}
	return false
}

func remoteCallerAllowed(scope Scope, d Descriptor) bool {
	c := scope.RemoteCaller
	if c == nil {
		return true
	}
	return scope.Operator && c.DeviceID != "" && c.SessionID != "" && d.ExecutionMetadata().RemoteScope != "" &&
		(c.Ceiling.Tools == nil || slices.Contains(*c.Ceiling.Tools, d.ID.String()))
}
