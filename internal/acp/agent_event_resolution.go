package acp

import (
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// WithResolvedBy returns an event carrying the normalized interaction actor.
func (e AgentEvent) WithResolvedBy(resolvedBy string) AgentEvent {
	resolvedBy = strings.TrimSpace(resolvedBy)
	if resolvedBy == e.currentPayload().resolvedBy {
		return e
	}
	payload := e.clonePayload()
	payload.resolvedBy = resolvedBy
	e.payload = normalizeAgentEventPayload(payload)
	return e
}

// ResolvedByValue returns the normalized actor that resolved an interaction.
func (e AgentEvent) ResolvedByValue() string {
	if e.payload == nil {
		return ""
	}
	return e.payload.resolvedBy
}

// WithResolver returns an event carrying an isolated public identity of the agent that decided.
func (e AgentEvent) WithResolver(resolver *store.InteractionResolver) AgentEvent {
	if resolver == nil && e.currentPayload().resolver == nil {
		return e
	}
	payload := e.clonePayload()
	payload.resolver = nil
	if resolver != nil {
		payload.resolver = new(*resolver)
	}
	e.payload = normalizeAgentEventPayload(payload)
	return e
}

// Resolver returns an isolated identity, or nil when the event names no agent.
func (e AgentEvent) Resolver() *store.InteractionResolver {
	if e.payload == nil || e.payload.resolver == nil {
		return nil
	}
	return new(*e.payload.resolver)
}

// WithExpiresAt returns an event carrying an interaction expiry.
func (e AgentEvent) WithExpiresAt(expiresAt time.Time) AgentEvent {
	payload := e.clonePayload()
	payload.expiresAt = new(expiresAt)
	e.payload = normalizeAgentEventPayload(payload)
	return e
}

// ExpiresAtValue returns an isolated interaction expiry.
func (e AgentEvent) ExpiresAtValue() *time.Time {
	if e.payload == nil || e.payload.expiresAt == nil {
		return nil
	}
	return new(*e.payload.expiresAt)
}
