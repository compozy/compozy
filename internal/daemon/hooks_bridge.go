package daemon

import (
	"context"

	"fmt"

	"strings"

	"time"

	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/session"
)

func (n *hooksNotifier) dispatchAgentEvent(ctx context.Context, sess *session.Session, event any) {
	hooks, agentEventNotify := n.runtime()
	aware, sessionAware := agentEventNotify.(session.AgentEventNotifier)
	dispatchesHook := hooks != nil && agentEventHasHook(event)
	// Most streamed events are text or usage. Copy the session only for a consumer that reads the copy.
	var sessionCtx hookspkg.SessionContext
	if dispatchesHook || (agentEventNotify != nil && !sessionAware) {
		sessionCtx = hookSessionContext(sess)
	}
	if sessionAware {
		aware.OnAgentEventForSession(ctx, sess, event)
	} else if agentEventNotify != nil {
		agentEventNotify.OnAgentEvent(ctx, sessionCtx.SessionID, event)
	}
	if dispatchesHook {
		dispatchACPAgentHookEvent(sess.HookRunContext(ctx), n.logger, hooks, sessionCtx, event, n.timestamp())
	}
}

func (n *hooksNotifier) runtime() (hookRuntime, session.Notifier) {
	n.mu.RLock()
	defer n.mu.RUnlock()

	return n.hooks, n.agentEventNotify
}

func (n *hooksNotifier) hookEventSummaries() hookEventSummaryWriter {
	if n == nil {
		return nil
	}
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.eventSummaries
}

func (n *hooksNotifier) timestamp() time.Time {
	if n == nil || n.now == nil {
		return time.Now().UTC()
	}
	return n.now().UTC()
}

type runtimeDispatchFunc[P any] func(hookRuntime, context.Context, P) (P, error)

func (n *hooksNotifier) dispatchRuntime[P any](
	ctx context.Context,
	event hookspkg.HookEvent,
	payload P,
	dispatch runtimeDispatchFunc[P],
) (P, error) {
	hooks, _ := n.runtime()
	if hooks == nil {
		return payload, nil
	}
	if ctx == nil {
		return payload, fmt.Errorf("daemon: dispatch %s requires a non-nil context", event)
	}
	ctx = n.withGlobalHookDispatchEventEmitter(ctx, payload)
	return dispatch(hooks, ctx, payload)
}

func hookSessionLifecyclePayload(
	sess *session.Session,
	event hookspkg.HookEvent,
	timestamp time.Time,
) hookspkg.SessionLifecyclePayload {
	return hookspkg.SessionLifecyclePayload{
		Event:          event,
		Timestamp:      timestamp,
		SessionContext: hookSessionContext(sess),
	}
}

func hookSessionContext(sess *session.Session) hookspkg.SessionContext {
	if sess == nil {
		return hookspkg.SessionContext{}
	}

	return hookSessionInfoContext(sess.IdentityInfo())
}

func hookSessionInfoContext(info *session.Info) hookspkg.SessionContext {
	if info == nil {
		return hookspkg.SessionContext{}
	}

	value := hookspkg.SessionContext{
		ProfileID:             strings.TrimSpace(info.ProfileID),
		SessionID:             strings.TrimSpace(info.ID),
		SessionName:           strings.TrimSpace(info.Name),
		SessionType:           string(info.Type),
		AgentName:             strings.TrimSpace(info.AgentName),
		WorkspaceID:           strings.TrimSpace(info.WorkspaceID),
		Workspace:             strings.TrimSpace(info.Workspace),
		SessionRuntimeContext: hookspkg.NewSessionRuntimeContext(info.WorktreeID, info.ACPSessionID),
		State:                 string(info.State),
		SessionSoulContext: hookSessionSoulContext(
			info.SoulSnapshotID,
			info.SoulDigest,
		),
		CreatedAt: info.CreatedAt,
		UpdatedAt: info.UpdatedAt,
	}
	if info.Lineage != nil {
		value.LineageKind = string(info.Lineage.Kind)
		value.ParentSessionID = info.Lineage.ParentSessionID
	}
	return value
}

func hookSessionSoulContext(snapshotID string, digest string) *hookspkg.SessionSoulContext {
	trimmedSnapshotID := strings.TrimSpace(snapshotID)
	trimmedDigest := strings.TrimSpace(digest)
	if trimmedSnapshotID == "" && trimmedDigest == "" {
		return nil
	}
	return &hookspkg.SessionSoulContext{
		SoulSnapshotID: trimmedSnapshotID,
		SoulDigest:     trimmedDigest,
	}
}

func sessionFromHookPayload(payload hookspkg.SessionLifecyclePayload) *session.Session {
	return &session.Session{
		ID:           strings.TrimSpace(payload.SessionID),
		Name:         strings.TrimSpace(payload.SessionName),
		AgentName:    strings.TrimSpace(payload.AgentName),
		WorkspaceID:  strings.TrimSpace(payload.WorkspaceID),
		Workspace:    strings.TrimSpace(payload.Workspace),
		Type:         session.Type(strings.TrimSpace(payload.SessionType)),
		State:        session.State(strings.TrimSpace(payload.State)),
		ACPSessionID: strings.TrimSpace(payload.ACPSessionIDValue()),
		CreatedAt:    payload.CreatedAt,
		UpdatedAt:    payload.UpdatedAt,
	}
}

// observeSessionCreateExecutor orders native creation observation against the actual session lifecycle.
func observeSessionCreateExecutor(observer sessionLifecycleObserver) hookspkg.Executor {
	return hookspkg.NewTypedNativeExecutor(
		func(
			ctx context.Context,
			_ hookspkg.RegisteredHook,
			payload hookspkg.SessionLifecyclePayload,
		) (hookspkg.SessionPostCreatePatch, error) {
			session.ObserveSessionLifecycle(ctx, true, func(*session.Session) {
				observer.OnSessionCreated(ctx, sessionFromHookPayload(payload))
			})
			return hookspkg.SessionPostCreatePatch{}, nil
		},
	)
}

// observeSessionStopExecutor serializes native terminal observation with creation.
func observeSessionStopExecutor(observer sessionLifecycleObserver) hookspkg.Executor {
	return hookspkg.NewTypedNativeExecutor(
		func(
			ctx context.Context,
			_ hookspkg.RegisteredHook,
			payload hookspkg.SessionLifecyclePayload,
		) (hookspkg.SessionPostStopPatch, error) {
			session.ObserveSessionLifecycle(ctx, false, func(stopped *session.Session) {
				// The payload has no stop cause or reason. Observers such as the monitor bridge
				// need them, for example to keep the monitors of a session a move stopped.
				if stopped == nil {
					stopped = sessionFromHookPayload(payload)
				}
				observer.OnSessionStopped(ctx, stopped)
			})
			return hookspkg.SessionPostStopPatch{}, nil
		},
	)
}

func sessionMessagePersistedExecutor(
	observer sessionMessagePersistedObserver,
) hookspkg.Executor {
	return hookspkg.NewTypedNativeExecutor(
		func(
			ctx context.Context,
			_ hookspkg.RegisteredHook,
			payload hookspkg.SessionMessagePersistedPayload,
		) (hookspkg.AuthoredContextObservationPatch, error) {
			if err := observer.HandleSessionMessagePersisted(ctx, payload); err != nil {
				return hookspkg.AuthoredContextObservationPatch{}, err
			}
			return hookspkg.AuthoredContextObservationPatch{}, nil
		},
	)
}
