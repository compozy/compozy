package session

import (
	"context"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/retry"
	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) enterCheckout(ctx context.Context, cwd string) (func(), error) {
	if m.checkpoints == nil || m.checkpoints.reservations == nil {
		return func() {}, nil
	}
	return m.checkpoints.reservations.EnterShared(ctx, cwd)
}

// Unarchive publishes the full inherited family in one catalog transaction.
func (m *Manager) enterUnarchiveCheckouts(ctx context.Context, workspaceID, sid string) (func(), error) {
	if m.checkpoints == nil || m.checkpoints.reservations == nil {
		return func() {}, nil
	}
	archive, ok := m.sessionCatalog.(store.SessionArchiveStore)
	if !ok {
		return nil, ErrSessionArchiveUnavailable
	}
	archivedAt, err := archive.SessionArchivedAt(ctx, workspaceID, sid)
	if err != nil {
		return nil, err
	}
	if archivedAt == nil {
		return func() {}, nil
	}
	ids := []string{sid}
	if tree, ok := m.sessionCatalog.(store.SessionTreeStore); ok {
		children, err := tree.ListSessionDescendants(ctx, workspaceID, sid)
		if err != nil {
			return nil, err
		}
		family := profileMoveArchiveFamily(sid, children)
		for i := range children {
			child := &children[i]
			if family[child.ID] && child.ArchivedAt != nil && child.ArchivedAt.Equal(*archivedAt) {
				ids = append(ids, child.ID)
			}
		}
	}
	locked, unlock, err := m.lockConversationOperations(ctx, ids)
	if err != nil {
		return nil, err
	}
	releases := []func(){unlock}
	releaseAll := func() {
		for _, release := range slices.Backward(releases) {
			release()
		}
	}
	for _, id := range ids {
		meta, err := m.readSessionMetaReadOnly(locked, id)
		if err != nil {
			releaseAll()
			return nil, err
		}
		release, err := m.enterCheckout(locked, deriveSourceCWD(&meta))
		if err != nil {
			releaseAll()
			return nil, err
		}
		releases = append(releases, release)
	}
	return releaseAll, nil
}

func (m *Manager) recordInitialCheckout(ctx context.Context, spec *sessionStartSpec, session *Session) {
	if spec.startAction == sessionStartActionCreate {
		// Missing evidence blocks the child exemption without discarding a durable session.
		if err := m.recordCheckoutActivity(ctx, spec.sessionID, spec.cwd, true); err != nil {
			m.sessionLogger(session).Warn("session: cannot record initial checkout", "error", err)
		}
	}
}

func (m *Manager) beginCheckoutTurn(ctx context.Context, sid, cwd string) (func(), error) {
	if m.checkpoints == nil || m.checkpoints.history == nil {
		return func() {}, nil
	}
	// Approve-reads can still authorize an interactive write.
	// A verdict-only session has no provider tools, so it cannot write the checkout.
	readOnly := false
	if live, ok := m.Get(sid); ok {
		info := live.Info()
		readOnly = info.VerdictOnly ||
			!info.PermissionModeDegraded && info.EffectivePermissions == string(config.PermissionModeDenyAll)
	}
	root, err := checkoutPath(cwd)
	if err != nil {
		return nil, err
	}
	writer := store.CheckoutWriter{SessionID: sid, CheckoutRoot: root}
	if !readOnly {
		writer.ID, err = store.NewID("writer")
		if err != nil {
			return nil, err
		}
	}
	history := m.checkpoints.history
	err = history.RecordCheckoutActivity(ctx, store.CheckoutActivity{
		SessionID: sid, CheckoutRoot: root, LastTurnAt: m.now().UTC(),
		ReadOnlyProven: readOnly, WriterID: writer.ID,
	})
	if err != nil {
		return nil, err
	}
	if readOnly {
		return func() {}, nil
	}
	return func() {
		finishedAt := m.now().UTC()
		closeWriter := func(ctx context.Context) error {
			attempt, cancel := context.WithTimeout(ctx, defaultLifecycleTimeout)
			defer cancel()
			return history.CloseCheckoutWriter(attempt, writer, finishedAt)
		}
		cleanup := context.WithoutCancel(ctx)
		if err := closeWriter(cleanup); err != nil {
			m.logger.ErrorContext(cleanup, "session.checkpoint.writer_close_failed",
				"session_id", sid, "writer_id", writer.ID, "error", err)
			m.startTrackedPromptTask(func() {
				retryCtx, _ := m.checkpoints.writerCloseRetryLifetime()
				m.retryCheckoutWriterClose(retryCtx, writer, closeWriter)
			})
		}
	}, nil
}

func (m *Manager) retryCheckoutWriterClose(
	ctx context.Context, writer store.CheckoutWriter, closeWriter func(context.Context) error,
) {
	var err error
	for _, delay := range m.checkpoints.writerCloseRetryDelays {
		if retry.Wait(ctx, delay) != nil {
			return
		}
		err = closeWriter(ctx)
		if err == nil || ctx.Err() != nil {
			return
		}
	}
	// The open record still blocks restores and remains available for crash recovery.
	m.logger.ErrorContext(ctx, "session.checkpoint.writer_close_retries_exhausted",
		"session_id", writer.SessionID, "writer_id", writer.ID, "error", err)
}

func (m *Manager) cancelCheckoutWriterRetries() {
	if m.checkpoints == nil || m.checkpoints.writerCloseRetryLifetime == nil {
		return
	}
	_, cancel := m.checkpoints.writerCloseRetryLifetime()
	cancel()
}

func (m *Manager) recordCheckoutActivity(ctx context.Context, sid, cwd string, readOnly bool) error {
	if m.checkpoints == nil || m.checkpoints.history == nil {
		return nil
	}
	root, err := checkoutPath(cwd)
	if err != nil {
		return fmt.Errorf("session: resolve checkout activity: %w", err)
	}
	return m.checkpoints.history.RecordCheckoutActivity(ctx, store.CheckoutActivity{
		SessionID: sid, CheckoutRoot: root, LastTurnAt: m.now().UTC(), ReadOnlyProven: readOnly,
	})
}

// Record the old binding before a durable transition can hide it from a restore.
func (m *Manager) recordCheckoutDeparture(ctx context.Context, meta *store.SessionMeta) error {
	return m.recordCheckoutActivity(ctx, meta.ID, deriveSourceCWD(meta), false)
}
