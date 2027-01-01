package acp

import (
	"context"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

// StartPermissionPolicy binds the session-owned approval policy to a process launch.
type StartPermissionPolicy struct {
	FirstTask          *FirstTaskScope
	RepeatGate         RepeatGate
	InspectionPatterns func(context.Context) [][]string
	ExecutionPolicy    string
	RequireToolGateway bool
	Rules              []compozyconfig.PermissionRule
	Denials            *PermissionDenials
	// ElicitationAsker renders provider questions to the same session operator
	// that answers this policy's approvals. Nil declines provider questions.
	ElicitationAsker ElicitationAsker
	// AsyncElicitationResolved is called after an async (outliving-turn)
	// elicitation answer is accepted, before the response goes back to the
	// provider. It receives the process that owns the bound ACP session and the
	// operator's rendered answer text, which the session host carries into
	// recovery so a transport failure can restate the answer. The session host
	// uses it to register the resumed turn's run binding and event sink before
	// the adapter steers that turn.
	AsyncElicitationResolved func(context.Context, *AgentProcess, string) error
	EventHandler             func(AgentEvent, bool)
}

func (o StartOpts) ExecutionPolicyValue() string {
	if o.PermissionPolicy == nil {
		return ""
	}
	return o.PermissionPolicy.ExecutionPolicy
}

func (o *StartOpts) SetExecutionPolicy(value string) {
	if o.PermissionPolicy == nil {
		o.PermissionPolicy = &StartPermissionPolicy{}
	}
	o.PermissionPolicy.ExecutionPolicy = value
}

func (o StartOpts) PermissionRulesValue() []compozyconfig.PermissionRule {
	if o.PermissionPolicy == nil {
		return nil
	}
	return o.PermissionPolicy.Rules
}

func (o StartOpts) PermissionEventHandlerValue() func(AgentEvent, bool) {
	if o.PermissionPolicy == nil {
		return nil
	}
	return o.PermissionPolicy.EventHandler
}
