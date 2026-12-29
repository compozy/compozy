package session

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

const (
	actingSessionActorKind = "agent_session"
	// actingDeviceActorKind prefixes the resolver of an answer from a remote device.
	actingDeviceActorKind = "device"
)

type actingSessionContextKey struct{}

type actingDeviceContextKey struct{}
type remoteActorKey struct{}

// WithToolActor records the verified agent separately from the target session.
func WithToolActor(ctx context.Context, scope toolspkg.Scope) context.Context {
	if scope.RemoteCaller != nil {
		ctx = context.WithValue(ctx, remoteActorKey{}, scope.RemoteCaller)
	}
	return WithActingSession(ctx, scope.SenderKey())
}

// ActingRemoteCaller supplies the source identity for a continuation without a local session lookup.
func ActingRemoteCaller(ctx context.Context) *toolspkg.RemoteCaller {
	if ctx == nil {
		return nil
	}
	caller, ok := ctx.Value(remoteActorKey{}).(*toolspkg.RemoteCaller)
	if !ok {
		return nil
	}
	return caller
}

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

// interactionResolver names the agent that decides an interaction, with the names of this moment.
// It is nil for a person. A local agent that the catalog no longer has keeps only its session ID,
// because a failed read of a name must not fail the decision.
func (m *Manager) interactionResolver(ctx context.Context) *store.InteractionResolver {
	if remote := ActingRemoteCaller(ctx); remote != nil {
		kind := remoteDeviceSenderKind
		if remote.ComputerID != "" {
			kind = remoteComputerSenderKind
		}
		return store.SanitizeInteractionResolver(&store.InteractionResolver{
			Kind: kind, AgentName: remote.AgentName,
			ComputerID: remote.ComputerID, ComputerName: remote.DisplayName,
			SessionID: remote.SessionID, SessionTitle: remote.Title,
		})
	}
	actorID := actingSessionID(ctx)
	if actorID == "" {
		return nil
	}
	resolver := store.InteractionResolver{Kind: acp.PromptOriginKindSession, SessionID: actorID}
	if info, err := m.Status(ctx, actorID); err == nil && info != nil {
		resolver.AgentName, resolver.SessionTitle = info.AgentName, info.Name
	}
	return store.SanitizeInteractionResolver(&resolver)
}

// interactionAnswerOrigin attributes an agent's answer to that agent, so its continuation is queued as
// agent input: held while the lineage is paused, counted rather than resetting the brake, and never human
// provenance for a child it spawns. Only an operator answer, with no acting session, stays human input.
func (m *Manager) interactionAnswerOrigin(ctx context.Context) (json.RawMessage, error) {
	if remote := ActingRemoteCaller(ctx); remote != nil {
		origin, err := m.RemoteMessageOrigin(remote, "", false)
		if err != nil {
			return nil, err
		}
		return encodePromptOrigin(origin)
	}
	actorID := actingSessionID(ctx)
	if actorID == "" {
		return nil, nil
	}
	origin, err := m.localActionOrigin(ctx, actorID)
	if err != nil {
		return nil, err
	}
	return encodePromptOrigin(origin)
}
