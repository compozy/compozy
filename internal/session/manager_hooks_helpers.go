package session

import (
	"context"
	"encoding/json"

	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/acp"

	hookspkg "github.com/compozy/compozy/internal/hooks"
)

func (m *Manager) warnHookDispatch(ctx context.Context, session *Session, event hookspkg.HookEvent, err error) {
	if err == nil {
		return
	}
	ctx = m.hookLifecycleContext(ctx)

	m.sessionLogger(session).WarnContext(
		ctx,
		"session: hook dispatch failed",
		"hook_event", event.String(),
		"error", err,
	)
}

func promptMessageEvent(eventType string) (deltaType string, endsMessage bool) {
	switch strings.TrimSpace(eventType) {
	case acp.EventTypeAgentMessage:
		return hookMessageDeltaTypeText, false
	case acp.EventTypeThought:
		return hookMessageDeltaTypeThought, false
	case acp.EventTypeUsage, acp.EventTypeRuntimeProgress, acp.EventTypeRuntimeWarning,
		acp.EventTypeNativeTask, acp.EventTypeAvailableCommands:
		return "", false
	default:
		return "", true
	}
}

func nextPromptMessageID(turnID string, sequence int) string {
	base := strings.TrimSpace(turnID)
	if base == "" {
		base = "msg"
	}
	if sequence <= 0 {
		return base + "-message"
	}
	return fmt.Sprintf("%s-message-%d", base, sequence)
}

func cloneSessionRawMessage(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	return append(json.RawMessage(nil), raw...)
}

type lifecycleSessionContextKey struct{}

// hookDispatchContext carries the captured session and owned cleanup context into lifecycle hooks.
func hookDispatchContext(ctx context.Context, manager *Manager, session *Session) context.Context {
	if ctx == nil || session == nil {
		return ctx
	}

	ctx = context.WithValue(ctx, lifecycleSessionContextKey{}, session)
	if manager != nil {
		ctx = hookspkg.WithDispatchEventEmitter(ctx, hookDispatchEventEmitter{
			manager: manager,
			session: session,
		})
	}

	return session.HookRunContext(ctx)
}

// HookRunContext sends the records of the hooks that ctx dispatches to the open store of the session.
// A stopped session has no open store. The hook runtime then uses its own sink.
func (s *Session) HookRunContext(ctx context.Context) context.Context {
	writer, ok := s.recorderHandle().(hookspkg.HookRunWriter)
	if !ok {
		return ctx
	}
	return hookspkg.WithHookRunWriter(ctx, writer)
}

// ToolHookContext attaches the active session's canonical hook audit writers to registry calls.
func (m *Manager) ToolHookContext(ctx context.Context, sessionID string) context.Context {
	if active, ok := m.Get(sessionID); ok {
		return hookDispatchContext(ctx, m, active)
	}
	return ctx
}

// ObserveSessionLifecycle orders native callbacks against the actual session's terminal transition.
// observe receives that session, or nil outside a session dispatch. The hook payload does not
// carry the stop cause or reason, so a native stop observer reads them from this session.
func ObserveSessionLifecycle(ctx context.Context, created bool, observe func(*Session)) {
	session, ok := ctx.Value(lifecycleSessionContextKey{}).(*Session)
	if !ok || session == nil {
		observe(nil)
		return
	}
	session.lifecycleNotifyMu.Lock()
	defer session.lifecycleNotifyMu.Unlock()
	if !created || session.Info().State == StateActive {
		observe(session)
	}
}
