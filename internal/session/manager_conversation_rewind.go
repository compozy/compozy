package session

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/sessioncheckpoint"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

// RewindConversation archives the selected user message and the active suffix,
// then restarts the same logical session with a fresh ACP conversation context.
func (m *Manager) RewindConversation(
	ctx context.Context,
	id string,
	opts ConversationRewindOptions,
) (ConversationRewindResult, error) {
	if m == nil {
		return ConversationRewindResult{}, errors.New("session: manager is required")
	}
	if ctx == nil {
		return ConversationRewindResult{}, errors.New("session: conversation rewind context is required")
	}
	defer m.trackSessionStartAdmission()()
	if err := m.checkNewWorkAdmission(ctx); err != nil {
		return ConversationRewindResult{}, err
	}
	request, err := normalizeConversationRewindRequest(id, opts)
	if err != nil {
		return ConversationRewindResult{}, err
	}
	if err := m.awaitTurnRecord(ctx, request.sessionID); err != nil {
		return ConversationRewindResult{}, err
	}
	ctx, releaseMove, err := m.guardMove(ctx, request.sessionID, moveWrite)
	if err != nil {
		return ConversationRewindResult{}, err
	}
	reselect := false
	defer func() {
		releaseMove()
		if reselect && err != nil {
			m.startNextQueuedInputPrompt(request.sessionID)
		}
	}()

	ctx, unlockConversation, err := m.lockConversationOperation(ctx, request.sessionID)
	if err != nil {
		return ConversationRewindResult{}, err
	}
	defer unlockConversation()
	if err := m.refuseReplacedSession(ctx, request.sessionID, false); err != nil {
		return ConversationRewindResult{}, err
	}
	if m.isPending(request.sessionID) {
		return ConversationRewindResult{}, fmt.Errorf("%w: %s", ErrConversationRewindBusy, request.sessionID)
	}
	request.requestHash, err = conversationRewindRequestHash(request.sessionID, request.messageID, opts)
	if err != nil {
		return ConversationRewindResult{}, err
	}
	result, err := m.rewindConversationLocked(ctx, request, &reselect)
	return result, err
}

func normalizeConversationRewindRequest(
	id string,
	options ConversationRewindOptions,
) (conversationRewindRequest, error) {
	request := conversationRewindRequest{
		sessionID:      strings.TrimSpace(id),
		messageID:      strings.TrimSpace(options.MessageID),
		idempotencyKey: strings.TrimSpace(options.IdempotencyKey),
		options:        options,
	}
	if request.sessionID == "" || request.messageID == "" || request.idempotencyKey == "" {
		return conversationRewindRequest{}, fmt.Errorf(
			"%w: session id, message id, and idempotency key are required",
			ErrValidation,
		)
	}
	if options.ExpectedEpoch < 0 || options.ExpectedGeneration < 0 || options.ExpectedMaxSequence < 0 {
		return conversationRewindRequest{}, fmt.Errorf(
			"%w: conversation rewind fences cannot be negative",
			ErrValidation,
		)
	}
	if options.RestoreFiles && strings.TrimSpace(options.ExpectedRestorePlanDigest) == "" {
		return conversationRewindRequest{}, ErrRewindPlanDigestRequired
	}
	return request, nil
}

func (m *Manager) rewindConversationLocked(
	ctx context.Context,
	request conversationRewindRequest,
	reselect *bool,
) (ConversationRewindResult, error) {
	id, opts := request.sessionID, request.options
	if _, err := m.reconcilePendingRewind(ctx, id); err != nil {
		return ConversationRewindResult{}, err
	}
	receipt, found, err := m.rewindRequestReceipt(ctx, request)
	if err != nil {
		return ConversationRewindResult{}, err
	}
	if found {
		if !receipt.Finalized {
			return ConversationRewindResult{}, ErrRecoveryPersistence
		}
		current, err := m.rewindSessionView(ctx, id)
		if err != nil {
			return ConversationRewindResult{}, err
		}
		return conversationRewindResult(current, receipt, receipt.TranscriptEpoch)
	}
	boundary, err := m.prepareRewindBoundary(ctx, request)
	if err != nil {
		return ConversationRewindResult{}, err
	}
	active, turn := boundary.active, boundary.turn
	if active != nil {
		if turn == "" {
			err = active.reserveConversationRewind()
		} else {
			err = active.reserveConversationRewindWithStop(turn)
		}
		if err != nil {
			return ConversationRewindResult{}, err
		}
		// A turn that finishes during the reservation can release a queued
		// input without dispatching it. Retry only after both locks are free.
		*reselect = turn != ""
		defer active.releaseConversationRewind()
	}
	boundary.prefix, err = m.conversationActivePrefixDigest(ctx, id, boundary.start-1)
	if err != nil {
		return ConversationRewindResult{}, err
	}
	if active != nil {
		if err := m.checkRewindFences(ctx, boundary.info, turn, opts); err != nil {
			return ConversationRewindResult{}, err
		}
	}
	if turn != "" {
		if err := m.stopRewindTurn(ctx, id, turn); err != nil {
			return ConversationRewindResult{}, err
		}
	}
	if active != nil {
		if err := m.StopWithCause(ctx, id, CauseConversationRewind, "conversation rewound"); err != nil {
			return ConversationRewindResult{}, err
		}
	}
	if err := m.beginConversationFinalization(id); err != nil {
		return ConversationRewindResult{}, err
	}
	defer m.endConversationFinalization(id)

	cut, err := m.settledRewindCut(ctx, request, boundary)
	if err != nil {
		return ConversationRewindResult{}, err
	}
	result, err := m.commitCheckpointRewind(ctx, id, cut, opts)
	if err != nil {
		return ConversationRewindResult{}, err
	}
	return m.resumeCommittedConversationRewind(ctx, id, result)
}

type rewindBoundary struct {
	info                   *Info
	active                 *Session
	turn                   string
	start, queueGeneration int64
	prefix                 [sha256.Size]byte
}

// Resolve the target only after the caller's fences pass. A losing caller
// must receive a fence conflict even when the winner archived that target.
func (m *Manager) prepareRewindBoundary(
	ctx context.Context,
	request conversationRewindRequest,
) (rewindBoundary, error) {
	id, opts := request.sessionID, request.options
	info, err := m.checkpointSessionInfo(ctx, id)
	if err != nil {
		return rewindBoundary{}, err
	}
	if err := m.rewindEligibility(ctx, info); err != nil {
		return rewindBoundary{}, err
	}
	active, _ := m.Get(id)
	turn := active.CurrentTurnID()
	if turn != "" && opts.StopIfRunning && strings.TrimSpace(opts.ExpectedTurnID) == "" {
		return rewindBoundary{}, ErrRewindExpectedTurnRequired
	}
	if err := m.checkRewindFences(ctx, info, turn, opts); err != nil {
		return rewindBoundary{}, err
	}
	target, err := m.rewindTarget(ctx, id, request.messageID)
	if err != nil {
		return rewindBoundary{}, err
	}
	if target.StartSequence > opts.ExpectedMaxSequence {
		return rewindBoundary{}, ErrConversationRewindFenceConflict
	}
	queue, err := m.InputQueueSummary(ctx, id)
	if err != nil {
		return rewindBoundary{}, err
	}
	if queue.PendingInputs > 0 {
		return rewindBoundary{}, ErrConversationRewindPendingInputs
	}
	if opts.RestoreFiles {
		if err := m.preflightRestore(ctx, id, request.messageID, opts); err != nil {
			return rewindBoundary{}, err
		}
		if err := sessioncheckpoint.ValidateRef(
			ctx,
			sessioncheckpoint.RecoveryRef(id, request.idempotencyKey),
		); err != nil {
			return rewindBoundary{}, ErrRewindFilesUnavailable
		}
	}

	return rewindBoundary{
		info:            info,
		active:          active,
		turn:            turn,
		start:           target.StartSequence,
		queueGeneration: queue.QueueGeneration,
	}, nil
}

func (m *Manager) settledRewindCut(
	ctx context.Context,
	request conversationRewindRequest,
	boundary rewindBoundary,
) (store.ConversationRewindRequest, error) {
	id, opts := request.sessionID, request.options
	after, err := m.InputQueueSummary(ctx, id)
	if err != nil {
		return store.ConversationRewindRequest{}, err
	}
	if after.PendingInputs != 0 || after.QueueGeneration != boundary.queueGeneration {
		return store.ConversationRewindRequest{}, ErrConversationRewindFenceConflict
	}
	settled, err := m.rewindTarget(ctx, id, request.messageID)
	if err != nil {
		return store.ConversationRewindRequest{}, err
	}
	digest, err := m.conversationActivePrefixDigest(ctx, id, boundary.start-1)
	if err != nil {
		return store.ConversationRewindRequest{}, err
	}
	if digest != boundary.prefix || settled.StartSequence != boundary.start ||
		settled.Generation != opts.ExpectedGeneration || opts.ExpectedMaxSequence > settled.MaxSequence {
		return store.ConversationRewindRequest{}, ErrConversationRewindFenceConflict
	}
	switch {
	case boundary.active != nil:
		if err := m.validateRewindTail(ctx, id, opts.ExpectedMaxSequence, boundary.turn, true); err != nil {
			return store.ConversationRewindRequest{}, err
		}
	case settled.MaxSequence != opts.ExpectedMaxSequence:
		// The preview fence ignores background MCP summary refreshes; the cut archives them.
		if err := m.validateRewindTail(ctx, id, opts.ExpectedMaxSequence, "", false); err != nil {
			return store.ConversationRewindRequest{}, err
		}
	}
	epoch, err := m.nextTranscriptEpoch(ctx, boundary.active, id)
	if err != nil {
		return store.ConversationRewindRequest{}, err
	}
	if epoch != opts.ExpectedEpoch+1 {
		return store.ConversationRewindRequest{}, ErrConversationRewindFenceConflict
	}
	cut := store.ConversationRewindRequest{
		MessageID:           request.messageID,
		IdempotencyKey:      request.idempotencyKey,
		RequestHash:         request.requestHash,
		ExpectedGeneration:  settled.Generation,
		ExpectedMaxSequence: settled.MaxSequence,
		TranscriptEpoch:     epoch,
		StoppedActiveTurn:   boundary.turn != "",
		RestoredFilesJSON:   "[]",
	}

	return cut, nil
}

func (m *Manager) rewindEligibility(ctx context.Context, info *Info) error {
	if info.Type == SessionTypeTriage {
		return ErrSessionNotFound
	}
	if info.ArchivedAt != nil {
		return ErrSessionArchived
	}
	if err := m.requireSessionUnarchived(ctx, info.WorkspaceID, info.ID); err != nil {
		return err
	}
	move, err := m.sessionMove(ctx, info.ID)
	if err != nil {
		return err
	}
	if err := checkMoveOperation(&move, moveWrite); err != nil {
		return err
	}
	if info.Type != SessionTypeUser || info.Lineage != nil && info.Lineage.Kind == store.LineageKindSpawn {
		return ErrConversationRewindManaged
	}
	managed, err := m.Events(
		ctx,
		info.ID,
		store.EventQuery{Type: EventTypeGoalSnapshotChanged, Limit: 1, Archive: store.EventArchiveUnarchived},
	)
	if err != nil {
		return err
	}
	if conversationHasManagedGoal(managed) {
		return ErrConversationRewindManaged
	}
	return nil
}

func (m *Manager) rewindTarget(
	ctx context.Context,
	id, mid string,
) (target store.ConversationRewindTarget, retErr error) {
	r, cleanup, err := m.openQueryRecorder(ctx, id)
	if err != nil {
		return target, err
	}
	defer func() { retErr = errors.Join(retErr, cleanup()) }()
	reader, ok := r.(store.ConversationRewindReader)
	if !ok {
		return target, errTranscriptProjectionUnavailable
	}
	return reader.ConversationRewindTarget(ctx, mid)
}

func (m *Manager) rewindReceipt(
	ctx context.Context,
	id, key, hash string,
) (receipt store.ConversationRewindResult, found bool, retErr error) {
	r, cleanup, err := m.openQueryRecorder(ctx, id)
	if err != nil {
		return receipt, false, err
	}
	defer func() { retErr = errors.Join(retErr, cleanup()) }()
	reader, ok := r.(store.ConversationRewindReader)
	if !ok {
		return receipt, false, errTranscriptProjectionUnavailable
	}
	return reader.ConversationRewindReceipt(ctx, key, hash)
}

func conversationHasManagedGoal(events []store.SessionEvent) bool {
	for _, event := range events {
		var projection struct {
			RunID *string `json:"run_id"`
		}
		if err := json.Unmarshal([]byte(event.Content), &projection); err != nil {
			return true
		}
		if projection.RunID != nil && strings.TrimSpace(*projection.RunID) != "" {
			return true
		}
	}
	return false
}

func (m *Manager) commitConversationRewind(
	ctx context.Context,
	sessionID string,
	cut store.ConversationRewindRequest,
	restored *sessioncheckpoint.RestorePlan,
) (_ store.ConversationRewindResult, retErr error) {
	recorder, cleanup, err := m.openMutationRecorder(ctx, sessionID)
	if err != nil {
		return store.ConversationRewindResult{}, err
	}
	defer func() { retErr = errors.Join(retErr, cleanup()) }()
	rewinder, ok := recorder.(store.ConversationRewinder)
	if !ok {
		return store.ConversationRewindResult{}, errors.New(
			"session: event recorder does not support conversation rewind",
		)
	}
	target, err := rewinder.ConversationRewindTarget(ctx, cut.MessageID)
	if err != nil {
		return store.ConversationRewindResult{}, err
	}
	events, err := recorder.Query(ctx, store.EventQuery{
		BeforeSequence: target.StartSequence,
		Archive:        store.EventArchiveUnarchived,
	})
	if err != nil {
		return store.ConversationRewindResult{}, fmt.Errorf("session: query retained conversation prefix: %w", err)
	}
	messages, err := transcript.Assemble(events)
	if err != nil {
		return store.ConversationRewindResult{}, fmt.Errorf("session: assemble retained conversation prefix: %w", err)
	}
	messages = transcript.Prune(messages, transcript.PruneOptions{Dedup: true})
	baseline, err := json.Marshal(messages)
	if err != nil {
		return store.ConversationRewindResult{}, fmt.Errorf("session: marshal retained conversation prefix: %w", err)
	}
	cut.BaselineJSON = string(baseline)
	// Read the restored paths after assembling the prefix, immediately before the durable cut.
	if restored != nil {
		if err := restored.VerifyRestoredPaths(ctx); err != nil {
			return store.ConversationRewindResult{}, errors.Join(ErrRewindRecoveryIncomplete, err)
		}
	}
	result, err := rewinder.RewindConversation(ctx, cut)
	if err != nil && cut.FilesRestored {
		// An expired caller can leave a write queued on this recorder. Fence that
		// writer before closing it or treating an absent receipt as proof of failure.
		settle, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
		defer cancel()
		repo, ok := recorder.(store.CheckpointRepository)
		if !ok || repo.RewindBarrier(settle) != nil {
			return store.ConversationRewindResult{}, ErrRewindOutcomeUnknown
		}
		receipt, found, readErr := rewinder.ConversationRewindReceipt(settle, cut.IdempotencyKey, cut.RequestHash)
		if readErr != nil {
			return store.ConversationRewindResult{}, ErrRewindOutcomeUnknown
		}
		if found {
			return receipt, nil
		}
	}
	if err != nil {
		if errors.Is(err, store.ErrConversationRewindFenceConflict) {
			return store.ConversationRewindResult{}, ErrConversationRewindFenceConflict
		}
		return store.ConversationRewindResult{}, err
	}
	return result, nil
}

func (m *Manager) conversationActivePrefixDigest(
	ctx context.Context,
	sessionID string,
	maxSequence int64,
) (_ [sha256.Size]byte, retErr error) {
	recorder, cleanup, err := m.openQueryRecorder(ctx, sessionID)
	if err != nil {
		return [sha256.Size]byte{}, err
	}
	defer func() { retErr = errors.Join(retErr, cleanup()) }()
	events, err := recorder.Query(ctx, store.EventQuery{
		BeforeSequence: maxSequence + 1,
		Archive:        store.EventArchiveUnarchived,
	})
	if err != nil {
		return [sha256.Size]byte{}, fmt.Errorf("session: query conversation rewind prefix fence: %w", err)
	}
	payload, err := json.Marshal(events)
	if err != nil {
		return [sha256.Size]byte{}, fmt.Errorf("session: marshal conversation rewind prefix fence: %w", err)
	}
	return sha256.Sum256(payload), nil
}
