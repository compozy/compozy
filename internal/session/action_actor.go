package session

import (
	"context"
	"strings"
)

const (
	actingSessionActorKind = "agent_session"
	// actingDeviceActorKind prefixes the resolver of an answer from a remote device.
	actingDeviceActorKind = "device"
)

type actingSessionContextKey struct{}

type actingDeviceContextKey struct{}

// WithActingDevice records the remote device that sent the request. An acting session
// still wins, so agent attribution never changes.
func WithActingDevice(ctx context.Context, deviceID string) context.Context {
	actorID := strings.TrimSpace(deviceID)
	if ctx == nil || actorID == "" {
		return ctx
	}
	return context.WithValue(ctx, actingDeviceContextKey{}, actorID)
}

func actingDeviceID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	actorID, ok := ctx.Value(actingDeviceContextKey{}).(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(actorID)
}

// ResolvedByFromContext returns the resolver a request records for an interaction answer:
// "agent_session:<id>", "device:<id>", or fallback.
func ResolvedByFromContext(ctx context.Context, fallback string) string {
	return resolvedByFromContext(ctx, fallback)
}

// WithActingSession records the trusted session that initiated a cross-session action.
func WithActingSession(ctx context.Context, sessionID string) context.Context {
	actorID := strings.TrimSpace(sessionID)
	if ctx == nil || actorID == "" {
		return ctx
	}
	return context.WithValue(ctx, actingSessionContextKey{}, actorID)
}

func actingSessionID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	actorID, ok := ctx.Value(actingSessionContextKey{}).(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(actorID)
}

func resolvedByFromContext(ctx context.Context, fallback string) string {
	if actorID := actingSessionID(ctx); actorID != "" {
		return actingSessionActorKind + ":" + actorID
	}
	if deviceID := actingDeviceID(ctx); deviceID != "" {
		return actingDeviceActorKind + ":" + deviceID
	}
	return strings.TrimSpace(fallback)
}
