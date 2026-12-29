package session

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/sessioncheckpoint"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

type ListCheckpointsOptions struct {
	Query  string
	Limit  int
	Cursor string
	Access CheckpointAccess
}

type PreviewRewindOptions struct {
	MessageID   string
	FilesLimit  int
	FilesCursor string
	Access      CheckpointAccess
}

type Checkpoint struct {
	MessageID, TurnID                   string
	CheckpointIndex, Sequence           int64
	CreatedAt                           time.Time
	PromptPreview                       string
	AttachmentCount                     int64
	FileState, UnavailableReason        string
	FilesChanged, Insertions, Deletions int64
	CheckoutRoot, HeadSHA               string
}

type CheckpointsResult struct {
	SessionID                                 string
	TranscriptEpoch, Generation, MaxSequence  int64
	RewindEligible                            bool
	RewindIneligibleReason                    string
	FileRestoreSupported, FileRestoreEligible bool
	FileRestoreIneligibleReason               string
	HasHiddenConflicts                        bool
	ConflictingSessions                       []CheckpointConflict
	Checkpoints                               []Checkpoint
	NextCursor                                string
}

type RewindPreview struct {
	RecoveryCheckoutRoot, RecoveryToken                             string
	TargetMessageID, TargetPromptPreview                            string
	TargetAttachmentCount, TranscriptEpoch, Generation, MaxSequence int64
	DiscardedTurns, DiscardedMessages                               int64
	ActiveTurnRunning                                               bool
	ActiveTurnID                                                    string
	HasOpenDecision                                                 bool
	PendingInputs                                                   int64
	FileRestoreEligible                                             bool
	FileRestoreIneligibleReason                                     string
	HasHiddenConflicts                                              bool
	ConflictingSessions                                             []CheckpointConflict
	HeadMoved                                                       bool
	CheckpointHeadSHA, CurrentHeadSHA, RestorePlanDigest            string
	FilesToRestore                                                  []sessioncheckpoint.FileChange
	FilesNextCursor                                                 string
	FilesTruncated                                                  bool
	TotalFilesToRestore                                             int64
}

type checkpointCursor struct {
	Version int    `json:"v"`
	Kind    string `json:"kind"`
	Binding string `json:"binding"`
	Offset  int64  `json:"offset"`
}

func cursorBinding(fields ...any) string {
	b, err := json.Marshal(fields)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func encodeCheckpointCursor(kind, binding string, offset int64) (string, error) {
	b, err := json.Marshal(checkpointCursor{Version: 1, Kind: kind, Binding: binding, Offset: offset})
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func decodeCheckpointCursor(raw, kind, binding string, stale error) (int64, error) {
	if raw == "" {
		return 0, nil
	}
	if len(raw) > 1024 {
		return 0, ErrInvalidCheckpointCursor
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	var c checkpointCursor
	if err != nil || json.Unmarshal(b, &c) != nil || c.Version != 1 || c.Kind != kind || c.Offset <= 0 ||
		len(c.Binding) != 64 {
		return 0, ErrInvalidCheckpointCursor
	}
	if c.Binding != binding {
		return 0, stale
	}
	return c.Offset, nil
}

func checkpointPreview(text string) string {
	text = strings.TrimSpace(text)
	n := 0
	for i := range text {
		if n == 180 {
			return text[:i] + "…"
		}
		n++
	}
	return text
}

func (m *Manager) readCheckpoints(
	ctx context.Context,
	id string,
	fn func(store.CheckpointReader) error,
) (retErr error) {
	r, cleanup, err := m.openQueryRecorder(ctx, id)
	if err != nil {
		return err
	}
	defer func() { retErr = errors.Join(retErr, cleanup()) }()
	reader, ok := r.(store.CheckpointReader)
	if !ok {
		return errTranscriptProjectionUnavailable
	}
	return fn(reader)
}

func (m *Manager) checkpoint(ctx context.Context, id, mid string) (row store.SessionCheckpoint, err error) {
	err = m.readCheckpoints(ctx, id, func(reader store.CheckpointReader) error {
		var found bool
		var readErr error
		row, found, readErr = reader.Checkpoint(ctx, mid)
		if readErr == nil && !found {
			return store.ErrConversationRewindTargetNotFound
		}
		return readErr
	})
	return row, err
}

// Keep list and preview free of inactive session repair and provider startup.
func (m *Manager) checkpointSessionInfo(ctx context.Context, id string) (*Info, error) {
	var info *Info
	if live, ok := m.Get(id); ok {
		info = live.Info()
	} else {
		meta, err := m.readSessionMetaReadOnly(ctx, id)
		if err != nil {
			return nil, err
		}
		info = sessionInfoFromMeta(&meta)
		epoch, _, err := m.deriveTranscriptEpoch(ctx, id)
		if err != nil {
			return nil, err
		}
		info.TranscriptEpoch = epoch
	}
	if info.Type == SessionTypeTriage {
		return nil, ErrSessionNotFound
	}
	return info, nil
}

func (m *Manager) ListCheckpoints(
	ctx context.Context,
	id string,
	opts ListCheckpointsOptions,
) (out CheckpointsResult, err error) {
	if opts.Limit == 0 {
		opts.Limit = 50
	}
	if opts.Limit < 1 || opts.Limit > 200 {
		return out, fmt.Errorf("%w: limit must be between 1 and 200", ErrValidation)
	}
	if err := m.awaitTurnRecord(ctx, id); err != nil {
		return out, err
	}
	ctx, unlock, err := m.lockConversationOperation(ctx, id)
	if err != nil {
		return out, err
	}
	defer unlock()
	info, err := m.checkpointSessionInfo(ctx, id)
	if err != nil {
		return out, err
	}
	page, err := m.TranscriptPage(ctx, id, transcript.PageQuery{MetadataOnly: true})
	if err != nil {
		return out, err
	}
	q := store.LowerSessionCatalogSearchText(strings.TrimSpace(opts.Query))
	binding := cursorBinding(id, q, info.TranscriptEpoch, page.Generation)
	before, err := decodeCheckpointCursor(opts.Cursor, "checkpoints", binding, ErrCheckpointCursorStale)
	if err != nil {
		return out, err
	}
	var rows []store.SessionCheckpoint
	if err := m.readCheckpoints(ctx, id, func(reader store.CheckpointReader) error {
		var e error
		rows, e = reader.ListCheckpoints(ctx, q, before, opts.Limit+1)
		return e
	}); err != nil {
		return out, err
	}
	out = CheckpointsResult{
		SessionID:           id,
		TranscriptEpoch:     info.TranscriptEpoch,
		Generation:          page.Generation,
		MaxSequence:         page.MaxSequence,
		Checkpoints:         []Checkpoint{},
		ConflictingSessions: []CheckpointConflict{},
		RewindEligible:      true,
	}
	if err := m.setCheckpointEligibility(ctx, info, &out); err != nil {
		return out, err
	}
	if len(rows) > opts.Limit {
		rows = rows[:opts.Limit]
		out.NextCursor, err = encodeCheckpointCursor("checkpoints", binding, rows[len(rows)-1].Sequence)
		if err != nil {
			return out, err
		}
	}
	m.addCheckpoints(ctx, info, opts.Access, rows, &out)
	return out, nil
}

func (m *Manager) setCheckpointEligibility(ctx context.Context, info *Info, out *CheckpointsResult) error {
	eligibility := m.rewindEligibility(ctx, info)
	switch {
	case errors.Is(eligibility, ErrConversationRewindManaged):
		out.RewindIneligibleReason = "rewind_managed_session"
	case errors.Is(eligibility, ErrSessionArchived):
		out.RewindIneligibleReason = "session_archived"
	case errors.Is(eligibility, ErrSessionMoveInProgress):
		out.RewindIneligibleReason = sessionMovedCode
	case eligibility != nil:
		if _, ok := errors.AsType[*ErrSessionMoved](eligibility); !ok {
			return eligibility
		}
		out.RewindIneligibleReason = sessionMovedCode
	}
	out.RewindEligible = eligibility == nil

	return nil
}

func (m *Manager) addCheckpoints(
	ctx context.Context,
	info *Info,
	access CheckpointAccess,
	rows []store.SessionCheckpoint,
	out *CheckpointsResult,
) {
	var ready *store.SessionCheckpoint
	for i := range rows {
		cp := &rows[i]
		if ready == nil && cp.FileState == checkpointFileReady {
			ready = cp
		}
		item := Checkpoint{
			MessageID:         cp.MessageID,
			TurnID:            cp.TurnID,
			CheckpointIndex:   cp.CheckpointIndex,
			Sequence:          cp.Sequence,
			CreatedAt:         cp.CreatedAt,
			PromptPreview:     checkpointPreview(cp.DraftText),
			AttachmentCount:   cp.AttachmentCount,
			FileState:         cp.FileState,
			UnavailableReason: cp.UnavailableReason,
			FilesChanged:      cp.FilesChanged,
			Insertions:        cp.Insertions,
			Deletions:         cp.Deletions,
		}
		if !access.DenyFileRead {
			item.CheckoutRoot, item.HeadSHA = cp.CheckoutRoot, cp.HeadSHA
		}
		out.Checkpoints = append(out.Checkpoints, item)
	}
	out.FileRestoreSupported = ready != nil
	out.FileRestoreIneligibleReason = checkpointFilesUnavailable
	if ready != nil && out.RewindEligible {
		availability := m.fileAvailability(ctx, info, *ready, access)
		out.FileRestoreEligible = availability.err == nil
		out.FileRestoreIneligibleReason = availability.reason
		out.ConflictingSessions, out.HasHiddenConflicts = availability.visible, availability.hidden
	}
}

func (m *Manager) PreviewRewind(
	ctx context.Context,
	id string,
	opts PreviewRewindOptions,
) (out RewindPreview, err error) {
	opts.MessageID = strings.TrimSpace(opts.MessageID)
	if opts.MessageID == "" {
		return out, fmt.Errorf("%w: message_id is required", ErrValidation)
	}
	if opts.FilesLimit == 0 {
		opts.FilesLimit = 200
	}
	if opts.FilesLimit < 1 || opts.FilesLimit > 500 {
		return out, fmt.Errorf("%w: files_limit must be between 1 and 500", ErrValidation)
	}
	if err := m.awaitTurnRecord(ctx, id); err != nil {
		return out, err
	}
	ctx, unlock, err := m.lockConversationOperation(ctx, id)
	if err != nil {
		return out, err
	}
	defer unlock()
	info, err := m.checkpointSessionInfo(ctx, id)
	if err != nil {
		return out, err
	}
	if err := m.rewindEligibility(ctx, info); err != nil {
		return out, err
	}
	target, err := m.rewindTarget(ctx, id, opts.MessageID)
	if err != nil {
		if opts.FilesCursor != "" && errors.Is(err, store.ErrConversationRewindTargetNotFound) {
			return out, ErrRewindPlanChanged
		}
		return out, err
	}
	cp, err := m.checkpoint(ctx, id, target.MessageID)
	if err != nil {
		return out, err
	}
	queue, err := m.InputQueueSummary(ctx, id)
	if err != nil {
		return out, err
	}
	active, resident := m.Get(id)
	openDecision, err := m.rewindHasOpenDecision(ctx, info, resident)
	if err != nil {
		return out, err
	}
	turn := active.CurrentTurnID()
	// The fence ignores background MCP summary refreshes, so they cannot invalidate file cursors.
	out = RewindPreview{
		TargetMessageID:       target.MessageID,
		TargetPromptPreview:   checkpointPreview(target.DraftText),
		TargetAttachmentCount: cp.AttachmentCount,
		TranscriptEpoch:       info.TranscriptEpoch,
		Generation:            target.Generation,
		MaxSequence:           target.ConversationMaxSequence,
		DiscardedTurns:        target.DiscardedTurns,
		DiscardedMessages:     target.DiscardedMessages,
		ActiveTurnRunning:     turn != "",
		ActiveTurnID:          turn,
		HasOpenDecision:       openDecision,
		PendingInputs:         int64(queue.PendingInputs),
		ConflictingSessions:   []CheckpointConflict{},
	}
	return m.previewCheckpointFiles(ctx, info, cp, opts, out)
}

func (m *Manager) rewindHasOpenDecision(ctx context.Context, info *Info, resident bool) (bool, error) {
	if !resident && m.attentionStore != nil {
		// Only password requests survive an agent crash. Session metadata omits their count.
		attention, err := m.attentionStore.GetSessionAttention(ctx, info.ID)
		if err != nil {
			return false, fmt.Errorf("session: read rewind attention for %q: %w", info.ID, err)
		}
		return attention.PendingCredentialCount > 0, nil
	}
	return info.PendingCredentialCount > 0 || info.PendingPermission || info.PendingPermissionCount > 0 ||
		info.PendingClarifyCount > 0 || HasBlockingInteraction(info.PendingInteractions), nil
}

func (m *Manager) previewCheckpointFiles(
	ctx context.Context,
	info *Info,
	cp store.SessionCheckpoint,
	opts PreviewRewindOptions,
	out RewindPreview,
) (RewindPreview, error) {
	if opts.Access.DenyFileRead {
		out.FileRestoreIneligibleReason = "files_read_scope_required"
		return out, nil
	}
	availability := m.fileAvailability(ctx, info, cp, opts.Access)
	out.ConflictingSessions, out.HasHiddenConflicts = availability.visible, availability.hidden
	if availability.err != nil {
		out.FileRestoreIneligibleReason = availability.reason
		out.RecoveryCheckoutRoot = availability.recoveryRoot
		out.RecoveryToken = availability.recoveryToken
	} else {
		plan, planErr := m.previewFilePlan(ctx, cp)
		switch {
		case errors.Is(planErr, ErrRewindSkippedPathConflict):
			out.FileRestoreIneligibleReason = "skipped_path_conflict"
		case planErr != nil:
			out.FileRestoreIneligibleReason = checkpointFilesUnavailable
		default:
			out.FileRestoreEligible = true
			out.CheckpointHeadSHA, out.CurrentHeadSHA = cp.HeadSHA, plan.CurrentHeadSHA
			out.HeadMoved = cp.HeadSHA != plan.CurrentHeadSHA
			out.RestorePlanDigest = plan.Digest
			err := out.pageFiles(info.ID, opts, plan.Diff.Files)
			return out, err
		}
	}
	if opts.FilesCursor != "" {
		return out, ErrRewindPlanChanged
	}
	return out, nil
}

func (p *RewindPreview) pageFiles(id string, opts PreviewRewindOptions, files []sessioncheckpoint.FileChange) error {
	binding := cursorBinding(id, p.TargetMessageID, p.RestorePlanDigest, p.TranscriptEpoch, p.Generation, p.MaxSequence)
	offset, err := decodeCheckpointCursor(opts.FilesCursor, "files", binding, ErrRewindPlanChanged)
	if err != nil {
		return err
	}
	p.TotalFilesToRestore = int64(len(files))
	if offset > p.TotalFilesToRestore {
		return ErrInvalidCheckpointCursor
	}
	end := min(offset+int64(opts.FilesLimit), p.TotalFilesToRestore)
	p.FilesToRestore = append([]sessioncheckpoint.FileChange{}, files[offset:end]...)
	p.FilesTruncated = end < p.TotalFilesToRestore
	if p.FilesTruncated {
		p.FilesNextCursor, err = encodeCheckpointCursor("files", binding, end)
	}
	return err
}
