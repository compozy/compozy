package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	eventspkg "github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/sessioncheckpoint"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

func (m *Manager) resumeCommittedConversationRewind(
	ctx context.Context,
	sessionID string,
	stored store.ConversationRewindResult,
) (ConversationRewindResult, error) {
	// The rewind is committed, so the next read gives only the retained messages.
	m.removeFromSearch(ctx, sessionID)
	m.markSearchPending(ctx, sessionID)
	// The rewind archived the active suffix: cached surface revisions and
	// sequence no longer describe the live conversation.
	m.invalidateSurfaceCache(sessionID)
	resumed, active := m.Get(sessionID)
	if !active || resumed.Info().State != StateActive {
		meta, err := m.readMetaWithContext(ctx, sessionID)
		if err != nil {
			return ConversationRewindResult{}, err
		}
		sanitized := rewoundConversationMeta(&meta, m.now())
		metaPath := store.SessionMetaFile(filepath.Join(m.homePaths.SessionsDir, sessionID))
		if err := store.WriteSessionMeta(metaPath, &sanitized); err != nil {
			return ConversationRewindResult{}, fmt.Errorf(
				"session: persist rewound metadata for %q: %w",
				sessionID,
				err,
			)
		}
		if err := m.persistSessionCatalogFromMeta(ctx, &sanitized); err != nil {
			return ConversationRewindResult{}, err
		}
		if missingRewindWorktree(&sanitized) && !stored.FilesRestored {
			resumed, err = m.rewindSessionView(ctx, sessionID)
		} else {
			resumed, err = m.restartRewoundConversation(ctx, &sanitized)
		}
		if err != nil {
			return ConversationRewindResult{}, fmt.Errorf(
				"session: restart rewound session %q: %w",
				sessionID,
				err,
			)
		}
	}
	epoch, err := m.ensureTranscriptEpoch(ctx, resumed, sessionID, stored.TranscriptEpoch)
	if err != nil {
		return ConversationRewindResult{}, err
	}
	if err := m.recordConversationRewindEvent(ctx, resumed, stored, epoch); err != nil {
		return ConversationRewindResult{}, err
	}
	page, err := m.TranscriptPage(ctx, sessionID, transcript.PageQuery{MetadataOnly: true})
	if err != nil {
		return ConversationRewindResult{}, err
	}
	stored.Generation = page.Generation
	stored.MaxSequence = page.MaxSequence
	if err := m.finalizeReceipt(ctx, sessionID, stored); err != nil {
		return ConversationRewindResult{}, err
	}
	m.logger.InfoContext(
		ctx,
		"session.rewind.committed",
		"session_id",
		sessionID,
		"target_message_id",
		stored.TargetMessageID,
		"discarded_turns",
		stored.DiscardedTurns,
		"discarded_messages",
		stored.DiscardedMessages,
		"archived_events",
		stored.ArchivedEventCount,
		"stopped_active_turn",
		stored.StoppedActiveTurn,
		"files_restored",
		stored.FilesRestored,
		"transcript_epoch",
		epoch,
	)
	return conversationRewindResult(resumed, stored, stored.TranscriptEpoch)
}

// rewoundConversationMeta resets the runtime binding like a clear but keeps a derived
// child's derive record and imported context: a rewind cuts only the child's own
// history, and the carried context still leads every rebuild.
func rewoundConversationMeta(meta *store.SessionMeta, now time.Time) store.SessionMeta {
	if meta == nil {
		return store.SessionMeta{}
	}
	rewound := clearedConversationMeta(meta, now)
	rewound.Derivation = store.CloneSessionDerivation(meta.Derivation)
	rewound.ImportedContext = store.CloneSessionImportedContext(meta.ImportedContext)
	return rewound
}

func (m *Manager) restartRewoundConversation(
	ctx context.Context,
	meta *store.SessionMeta,
) (*Session, error) {
	spec, err := m.prepareResumeStart(ctx, meta)
	if err != nil {
		return nil, err
	}
	spec.acpSessionID = ""
	spec.resumeReplay = true
	spec.resumeReplayReason = "conversation_rewind"
	return m.startSession(ctx, &spec)
}

func conversationRewindResult(
	resumed *Session,
	stored store.ConversationRewindResult,
	epoch int64,
) (ConversationRewindResult, error) {
	files := []sessioncheckpoint.FileChange{}
	if stored.RestoredFilesJSON != "" {
		if err := json.Unmarshal([]byte(stored.RestoredFilesJSON), &files); err != nil {
			return ConversationRewindResult{}, fmt.Errorf("session: decode restored files: %w", err)
		}
	}
	return ConversationRewindResult{
		Session: resumed, TranscriptEpoch: epoch, TargetMessageID: stored.TargetMessageID,
		ArchivedFrom: stored.ArchivedFromSequence, ArchivedThrough: stored.ArchivedToSequence,
		ArchivedEvents: stored.ArchivedEventCount, Generation: stored.Generation,
		MaxSequence: stored.MaxSequence, DraftText: stored.DraftText, Replayed: stored.Replayed,
		DiscardedTurns: stored.DiscardedTurns, DiscardedMessages: stored.DiscardedMessages,
		StoppedActiveTurn: stored.StoppedActiveTurn, FilesRestored: stored.FilesRestored,
		RestorePlanDigest: stored.RestorePlanDigest, RestoredFiles: files,
	}, nil
}

func (m *Manager) recordConversationRewindEvent(
	ctx context.Context,
	session *Session,
	result store.ConversationRewindResult,
	transcriptEpoch int64,
) error {
	var files []json.RawMessage
	if result.RestoredFilesJSON != "" {
		if err := json.Unmarshal([]byte(result.RestoredFilesJSON), &files); err != nil {
			return err
		}
	}
	payload, err := json.Marshal(map[string]any{
		"discarded_turns": result.DiscardedTurns, "discarded_messages": result.DiscardedMessages,
		"stopped_active_turn": result.StoppedActiveTurn, "files_restored": result.FilesRestored,
		"restore_plan_digest": result.RestorePlanDigest, "restored_file_count": len(files),
		"target_message_id":         result.TargetMessageID,
		"archived_from_sequence":    result.ArchivedFromSequence,
		"archived_through_sequence": result.ArchivedToSequence,
		"archived_event_count":      result.ArchivedEventCount,
		"generation":                result.Generation,
		"transcript_epoch":          transcriptEpoch,
	})
	if err != nil {
		return fmt.Errorf("session: marshal conversation rewind event: %w", err)
	}
	eventID := "rewind:" + result.IdempotencyKey
	_, _, err = m.appendDurableSessionEvent(ctx, session.ID, store.SessionEvent{
		ID: eventID, SessionID: session.ID, TurnID: eventID,
		Type: eventspkg.SessionConversationRewound, AgentName: session.Info().AgentName,
		Content: string(payload), Archived: true, Timestamp: result.CreatedAt,
	})
	if err != nil {
		return fmt.Errorf("session: persist conversation rewind event: %w", err)
	}
	return nil
}

// An empty ACP binding makes normal resume rebuild the retained prefix from SQLite.
func missingRewindWorktree(meta *store.SessionMeta) bool {
	if meta.WorktreeIDValue() == "" || meta.CWDValue() == "" {
		return false
	}
	_, err := os.Stat(meta.CWDValue())
	return errors.Is(err, os.ErrNotExist)
}

func (m *Manager) rewindSessionView(ctx context.Context, id string) (*Session, error) {
	if active, ok := m.Get(id); ok {
		return active, nil
	}
	info, err := m.Status(ctx, id)
	if err != nil {
		return nil, err
	}
	view := NotificationSessionFromInfo(info)
	view.setTranscriptEpoch(info.TranscriptEpoch)
	return view, nil
}

func (m *Manager) finalizeReceipt(
	ctx context.Context,
	id string,
	receipt store.ConversationRewindResult,
) (retErr error) {
	r, cleanup, err := m.openMutationRecorder(ctx, id)
	if err != nil {
		return err
	}
	defer func() { retErr = errors.Join(retErr, cleanup()) }()
	repo, ok := r.(store.CheckpointRepository)
	if !ok {
		return errTranscriptProjectionUnavailable
	}
	return repo.FinalizeRewind(ctx, receipt.IdempotencyKey, receipt.Generation, receipt.MaxSequence)
}

func (m *Manager) pendingRewind(
	ctx context.Context,
	id string,
) (store.ConversationRewindResult, bool, error) {
	return queryPendingRewind(ctx, id, m.openQueryRecorder)
}

func queryPendingRewind(
	ctx context.Context, id string, open func(context.Context, string) (EventReadCloser, func() error, error),
) (receipt store.ConversationRewindResult, found bool, retErr error) {
	r, cleanup, err := open(ctx, id)
	if errors.Is(err, ErrSessionNotFound) {
		return receipt, false, nil
	}
	if err != nil {
		return receipt, false, err
	}
	defer func() { retErr = errors.Join(retErr, cleanup()) }()
	return readPendingRewind(ctx, r)
}

// HasPendingRewind reports whether a stored session holds a rewind that waits for recovery.
func (m *Manager) HasPendingRewind(ctx context.Context, id string) (bool, error) {
	_, found, err := m.pendingRewind(ctx, id)
	return found, err
}

func readPendingRewind(ctx context.Context, r EventReadCloser) (store.ConversationRewindResult, bool, error) {
	reader, ok := r.(store.CheckpointReader)
	if !ok {
		return store.ConversationRewindResult{}, false, nil
	}
	return reader.PendingRewind(ctx)
}

func (m *Manager) reconcilePendingRewind(ctx context.Context, id string) (*Session, error) {
	receipt, found, err := m.pendingRewind(ctx, id)
	if err != nil || !found {
		return nil, err
	}
	return m.reconcileRewindReceipt(ctx, id, receipt)
}

func (m *Manager) reconcileRewindReceipt(
	ctx context.Context, id string, receipt store.ConversationRewindResult,
) (*Session, error) {
	if err := m.beginConversationFinalization(id); err != nil {
		return nil, err
	}
	defer m.endConversationFinalization(id)
	result, err := m.resumeCommittedConversationRewind(ctx, id, receipt)
	return result.Session, err
}

// A failed final receipt write can leave a live replacement runtime.
func (m *Manager) reconcilePromptRewind(ctx context.Context, s *Session) (*Session, error) {
	_, pending, err := readPendingRewind(ctx, s.recorderHandle())
	if err != nil || !pending {
		return s, err
	}
	if !ownsConversationOperation(ctx, s.ID) {
		locked, unlock, lockErr := m.lockConversationOperation(ctx, s.ID)
		if lockErr != nil {
			return nil, lockErr
		}
		defer unlock()
		ctx = locked
	}
	replacement, err := m.reconcilePendingRewind(ctx, s.ID)
	if err != nil || replacement != nil {
		return replacement, err
	}
	// Another caller can finish reconciliation while this caller waits for the lock.
	if current, ok := m.Get(s.ID); ok {
		return current, nil
	}
	return nil, ErrSessionNotActive
}
