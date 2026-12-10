package session

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

const (
	stopActorDaemon     = "daemon"
	stopActorHuman      = "human"
	stopActorAutomation = "automation"
	stopActorExtension  = "extension:"
)

// ErrSessionStoppedByActor indicates that the prompt explicitly disallowed the last stop actor.
var ErrSessionStoppedByActor = errors.New("session: stopped by an actor excluded by this prompt")

type stopActorContextKey struct{}
type promptStopActorsKey struct{}

// WithExtensionStopActor attributes a Host API stop to the authenticated extension.
func WithExtensionStopActor(ctx context.Context, name string) context.Context {
	return withStopActor(ctx, stopActorExtension+name)
}

// WithDaemonStopActor attributes a lifecycle stop to the daemon.
func WithDaemonStopActor(ctx context.Context) context.Context {
	return withStopActor(ctx, stopActorDaemon)
}

// WithAutomationStopActor attributes a requested stop to automation.
func WithAutomationStopActor(ctx context.Context) context.Context {
	return withStopActor(ctx, stopActorAutomation)
}

func withStopActor(ctx context.Context, actor string) context.Context {
	if ctx == nil {
		return nil
	}
	return context.WithValue(ctx, stopActorContextKey{}, actor)
}

func stopActorForRequest(ctx context.Context, cause StopCause) string {
	if ctx != nil {
		if actor, ok := ctx.Value(stopActorContextKey{}).(string); ok {
			return actor
		}
	}
	if cause != CauseUserRequested {
		return stopActorDaemon
	}
	if actingSessionID(ctx) != "" {
		return actingSessionActorKind
	}
	return stopActorHuman
}

func (m *Manager) stopActorForRequest(ctx context.Context, cause StopCause) string {
	if m.daemonShutdown.Load() != nil {
		return stopActorDaemon
	}
	return stopActorForRequest(ctx, cause)
}

func (s *Session) recordStopLocked(actor string) {
	s.stopActor = cmp.Or(actor, stopActorDaemon)
	s.stopSeq++
}

func recordMetadataStop(meta *store.SessionMeta, fallback string) {
	meta.StopActor = cmp.Or(meta.PendingStopActor, fallback)
	meta.PendingStopActor = ""
	meta.StopSeq++
}

// ValidStopActor reports whether actor is part of the public stop attribution vocabulary.
func ValidStopActor(actor string) bool {
	switch actor {
	case stopActorDaemon, stopActorHuman, actingSessionActorKind, stopActorAutomation:
		return true
	default:
		name, ok := strings.CutPrefix(actor, stopActorExtension)
		return ok && name != "" && strings.TrimSpace(name) == name
	}
}

func checkPromptStopActor(ctx context.Context, state State, actor, pending string) error {
	return checkStopActor(state, actor, pending, promptStopActors(ctx))
}

func promptStopActors(ctx context.Context) []string {
	if excluded, ok := ctx.Value(promptStopActorsKey{}).([]string); ok {
		return excluded
	}
	return nil
}

func checkStopActor(state State, actor, pending string, excluded []string) error {
	if state == StateStopping {
		actor = pending
	}
	if (state == StateStopping || state == StateStopped) && slices.Contains(excluded, actor) {
		return ErrSessionStoppedByActor
	}
	return nil
}

func (s *Session) checkPromptStopActor(ctx context.Context) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return checkPromptStopActor(ctx, s.State, s.stopActor, s.pendingStopActor)
}
