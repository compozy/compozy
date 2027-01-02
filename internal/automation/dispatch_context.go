package automation

import (
	"context"
	"errors"
	"strings"

	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (d *Dispatcher) createOpts(req DispatchRequest) session.CreateOpts {
	opts := session.CreateOpts{
		Origin: workspaceaccess.Origin{
			Kind:    workspaceaccess.ActorAutomation,
			ID:      req.definitionID(),
			Ceiling: req.grantCeiling(),
		},
		AgentName: req.agentName(),
		ProfileID: req.profileID(),
		Provider:  "",
		Name:      req.name(),
		Type:      session.SessionTypeSystem,
	}

	switch req.scope() {
	case AutomationScopeWorkspace:
		opts.Workspace = req.workspaceID()
	default:
		opts.Scope = "user"
	}

	return opts
}

// runtimeOwnedContext drops the request authorization of a run that is already durable. The request
// can end or lose its access before the agent finishes, and the run must still store its result.
func runtimeOwnedContext(ctx context.Context) context.Context {
	return store.WithoutMutationCommitFence(store.WithoutMutationCommitGuard(ctx))
}

// trackSessionDepth remembers the hook nesting level of one automation session until it stops. The
// turns and tool calls of a session use contexts that do not carry the level.
func (d *Dispatcher) trackSessionDepth(ctx context.Context, sessionID string) func() {
	key := strings.TrimSpace(sessionID)
	d.sessionDepths.Store(key, hookspkg.DispatchDepth(ctx))
	return func() { d.sessionDepths.Delete(key) }
}

// nextSessionDepth returns the nesting level of an event from a session that a dispatch runs now.
func (d *Dispatcher) nextSessionDepth(sessionID string) int {
	depth, ok := d.sessionDepths.Load(strings.TrimSpace(sessionID))
	if !ok {
		return 0
	}
	level, ok := depth.(int)
	if !ok {
		return 0
	}
	return level + 1
}

func (d *Dispatcher) tryAcquire() bool {
	select {
	case d.gate <- struct{}{}:
		return true
	default:
		return false
	}
}

func (d *Dispatcher) release() {
	d.capacityMu.Lock()
	defer d.capacityMu.Unlock()
	select {
	case <-d.gate:
		if d.capacityChanged != nil {
			close(d.capacityChanged)
			d.capacityChanged = nil
		}
	default:
	}
}

func (r DispatchRequest) agentName() string {
	if r.Job != nil {
		return strings.TrimSpace(r.Job.AgentName)
	}
	return strings.TrimSpace(r.Trigger.AgentName)
}

func (r DispatchRequest) name() string {
	if r.Job != nil {
		return strings.TrimSpace(r.Job.Name)
	}
	return strings.TrimSpace(r.Trigger.Name)
}

func (r DispatchRequest) scope() Scope {
	if r.Job != nil {
		return r.Job.Scope
	}
	return r.Trigger.Scope
}

func (r DispatchRequest) workspaceID() string {
	if r.Job != nil {
		return strings.TrimSpace(r.Job.WorkspaceID)
	}
	return strings.TrimSpace(r.Trigger.WorkspaceID)
}

func (r DispatchRequest) profileID() string {
	if r.Job != nil {
		return strings.TrimSpace(r.Job.ProfileID)
	}
	return strings.TrimSpace(r.Trigger.ProfileID)
}

func (r DispatchRequest) envelopeData() map[string]any {
	if r.reading != nil && r.reading.ChangeCount > 0 {
		if r.Job.EffectiveDeliveryMode() == DeliveryModeAct {
			return map[string]any{"change_count": r.reading.ChangeCount}
		}
		items := make([]any, 0, len(r.reading.Items))
		for _, item := range r.reading.Items {
			if data, err := itemData(item); err == nil {
				items = append(items, data)
			}
		}
		return map[string]any{"items": items, "change_count": r.reading.ChangeCount}
	}
	if r.Envelope == nil {
		return nil
	}
	return r.Envelope.Data
}

func (r DispatchRequest) retryConfig() RetryConfig {
	if r.Job != nil {
		return r.Job.Retry
	}
	return r.Trigger.Retry
}

func (r DispatchRequest) fireLimitConfig() FireLimitConfig {
	if r.Job != nil {
		return r.Job.FireLimit
	}
	return r.Trigger.FireLimit
}

func (r DispatchRequest) prompt() (string, error) {
	source := strings.TrimSpace(r.Prompt)
	if source == "" {
		if r.Job != nil {
			source = strings.TrimSpace(r.Job.Prompt)
		} else {
			source = strings.TrimSpace(r.Trigger.Prompt)
		}
	}
	if source == "" {
		return "", errors.New("automation: dispatch prompt is required")
	}

	if r.Job != nil {
		return r.withReading(source)
	}

	return renderTriggerPrompt(source, r.Envelope)
}

// The pre-fire hook can edit rendered text. Only the stored template is an instruction.
func (r *DispatchRequest) sessionMessage(rendered string) (string, error) {
	if r.Trigger == nil || r.Trigger.TemplateID == "" {
		return rendered, nil
	}
	return withSourceData(r.Trigger.Prompt, struct {
		Prompt   string              `json:"prompt"`
		Envelope *ActivationEnvelope `json:"envelope"`
	}{Prompt: rendered, Envelope: r.Envelope})
}

// CapacityAvailable wakes existing schedule loops when the shared admission gate opens.
func (d *Dispatcher) CapacityAvailable() <-chan struct{} {
	d.capacityMu.Lock()
	defer d.capacityMu.Unlock()
	if d.capacityChanged == nil {
		d.capacityChanged = make(chan struct{})
	}
	if len(d.gate) < cap(d.gate) {
		ready := d.capacityChanged
		close(ready)
		d.capacityChanged = nil
		return ready
	}
	return d.capacityChanged
}

func (r DispatchRequest) grantCeiling() string {
	if r.Job != nil {
		return r.Job.GrantCeiling
	}
	return r.Trigger.GrantCeiling
}
