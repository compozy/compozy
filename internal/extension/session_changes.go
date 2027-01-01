package extensionpkg

import (
	"cmp"
	"context"
	"log/slog"
	"maps"
	"slices"

	apicontract "github.com/compozy/compozy/internal/api/contract"
	contract "github.com/compozy/compozy/internal/extension/contract"
	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

const (
	sessionActivityStopped = "stopped"
	sessionActivityIdle    = "idle"
	sessionActivityFailed  = "failed"
)

type SessionChangedReader interface {
	ExtensionSessionInfo(context.Context, string) (*session.Info, error)
	Events(context.Context, string, store.EventQuery) ([]store.SessionEvent, error)
}

type sessionChangeQueue struct {
	pending  map[string]queuedSessionChange
	revision int64
	running  bool
}

type queuedSessionChange struct {
	event    session.CatalogEvent
	revision int64
}

// QueueSessionChange records a catalog wake without waiting for a provider or its transport.
func (m *Manager) QueueSessionChange(reader SessionChangedReader, event session.CatalogEvent) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.started || m.stopping || event.SessionID == "" {
		return
	}
	queue := &m.sessionChanges
	if queue.pending == nil {
		queue.pending = make(map[string]queuedSessionChange)
	}
	queue.revision++
	queue.pending[event.SessionID] = queuedSessionChange{event: event, revision: queue.revision}
	if !queue.running {
		queue.running = true
		ctx := m.lifecycleCtx
		m.wg.Go(func() { m.deliverSessionChanges(ctx, reader) })
	}
}

func (m *Manager) deliverSessionChanges(ctx context.Context, reader SessionChangedReader) {
	for {
		batch := m.takeSessionChanges(ctx)
		if len(batch) == 0 {
			return
		}
		for _, change := range batch {
			if ctx.Err() != nil {
				break
			}
			m.deliverSessionChange(ctx, reader, change)
		}
	}
}

func (m *Manager) takeSessionChanges(ctx context.Context) []queuedSessionChange {
	m.mu.Lock()
	defer m.mu.Unlock()
	queue := &m.sessionChanges
	if ctx.Err() != nil || len(queue.pending) == 0 {
		queue.pending = nil
		queue.running = false
		return nil
	}
	batch := slices.Collect(maps.Values(queue.pending))
	queue.pending = nil
	slices.SortFunc(batch, func(a, b queuedSessionChange) int { return cmp.Compare(a.revision, b.revision) })
	return batch
}

func (m *Manager) deliverSessionChange(ctx context.Context, reader SessionChangedReader, change queuedSessionChange) {
	event := change.event
	info := event.DeletedSession
	deleted := event.Kind == session.CatalogEventDeleted
	if !deleted {
		var err error
		info, err = reader.ExtensionSessionInfo(ctx, event.SessionID)
		if err != nil {
			return
		}
	}
	if info == nil || info.Annotation == nil || info.ProfileID != event.ProfileID ||
		info.WorkspaceID != event.WorkspaceID {
		return
	}
	if m.registry != nil {
		enabled, err := m.registry.IsEnabledForProfileContext(
			ctx, info.Annotation.Namespace, cmp.Or(info.ProfileID, store.DefaultProfileID),
		)
		if err != nil || !enabled {
			return
		}
	}
	method := extensionprotocol.ExtensionServiceMethodSessionsChanged
	key := ProfileInstanceKey(info.Annotation.Namespace, info.ProfileID, info.WorkspaceID)
	process, resolved, err := m.resolveExtensionServiceProcess(ctx, key, method)
	if err != nil ||
		cmp.Or(resolved.ProfileID, store.DefaultProfileID) != cmp.Or(info.ProfileID, store.DefaultProfileID) ||
		(resolved.WorkspaceID != "" && resolved.WorkspaceID != key.WorkspaceID) {
		return
	}
	sender, ok := process.(interface {
		Notify(context.Context, string, any) error
	})
	if !ok {
		return
	}
	frame := sessionChangeSnapshot(info, change.revision, deleted)
	if !deleted {
		frame.Turn, err = session.ReadExtensionSessionTurn(ctx, reader, info)
		if err != nil {
			m.logger.DebugContext(ctx, "extension: read latest session turn", "session_id", info.ID, "error", err)
		}
		frame.Activity, frame.LastProviderError = shutdownActivity(
			ctx, reader, info, frame.Activity, frame.LastProviderError,
		)
	}
	if err := sender.Notify(ctx, string(method), frame); err != nil {
		m.logger.DebugContext(ctx, "extension: send session notice", "session_id", info.ID, "error", err)
	}
}

func sessionChangeSnapshot(info *session.Info, revision int64, deleted bool) contract.SessionChangedNotification {
	frame := contract.SessionChangedNotification{
		SessionID:   info.ID,
		WorkspaceID: info.WorkspaceID,
		Revision:    revision,
		Activity:    sessionActivityIdle,
		Turn:        info.DeletedTurn,
		Annotation:  *apicontract.SessionAnnotationPayloadFromStore(info.Annotation),
		Runtime:     hostAPISessionRuntimePayloadFromInfo(info),
		StoppedBy:   info.StopActor,
		StopSeq:     info.StopSeq,
		Archived:    info.ArchivedAt != nil,
		Deleted:     deleted,
		Released: info.State == session.StateActive && info.RuntimeStatus == session.RuntimeStatusUnbound &&
			info.RuntimeGeneration > 0,
		Pending: contract.SessionChangePending{
			Questions: info.PendingClarifyCount, Approvals: info.PendingPermissionCount,
		},
	}
	switch {
	case info.Failure != nil && info.Failure.Kind != store.FailureCanceled:
		frame.Activity = sessionActivityFailed
		frame.LastProviderError = cmp.Or(string(info.Failure.ReasonCode), string(info.Failure.Kind))
	case info.State == session.StateStopped || info.State == session.StateStopping:
		frame.Activity = sessionActivityStopped
	case info.Prompting:
		frame.Activity = "working"
	}
	return frame
}

type sessionEventReader interface {
	Events(context.Context, string, store.EventQuery) ([]store.SessionEvent, error)
}

func shutdownActivity(
	ctx context.Context, reader sessionEventReader, info *session.Info, activity, providerError string,
) (string, string) {
	if info.State != session.StateStopped || info.StopReason != store.StopShutdown || info.StopActor != "daemon" {
		return activity, providerError
	}
	outcome, err := session.ReadShutdownOutcome(ctx, reader, info.ID)
	if err != nil {
		if ctx.Err() == nil {
			slog.WarnContext(ctx, "extension: read shutdown outcome", "session_id", info.ID, "error", err)
		}
		return activity, providerError
	}
	if outcome.Refusal != "" {
		return sessionActivityFailed, "restart_refused:" + outcome.Refusal
	}
	if !outcome.Pending && !outcome.Continued && activity == sessionActivityStopped {
		return sessionActivityIdle, ""
	}
	return activity, providerError
}
