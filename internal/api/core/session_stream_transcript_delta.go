package core

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/transcript"
)

var errTranscriptEpochChanged = errors.New("transcript epoch changed during replay")

func (h *BaseHandlers) writeTranscriptChangePages(
	ctx context.Context,
	writer FlushWriter,
	sessionID string,
	info *session.Info,
	afterSequence int64,
	limit int,
	first *transcript.ChangePage,
	patches *transcriptRevisions,
) (int64, int64, error) {
	cursor := afterSequence
	var epoch, generation int64
	fenceSet := false
	page := first
	for {
		if page == nil {
			next, err := h.queryTranscriptChangesPage(ctx, patches, sessionID, info, cursor, limit)
			if err != nil {
				return cursor, generation, err
			}
			page = &next
		}
		if fenceSet && page.Epoch != epoch {
			return cursor, generation, errTranscriptEpochChanged
		}
		if fenceSet && page.Generation != generation {
			return cursor, generation, fmt.Errorf(
				"%w: generation changed from %d to %d while draining changes",
				transcript.ErrProjectionIncompatible,
				generation,
				page.Generation,
			)
		}
		epoch, generation = page.Epoch, page.Generation
		fenceSet = true

		nextCursor := page.NextAfter
		if !page.HasMore && page.MaxSequence > nextCursor {
			nextCursor = page.MaxSequence
		}
		if page.HasMore && nextCursor <= cursor {
			return cursor, generation, fmt.Errorf(
				"%w: change page did not advance beyond %d",
				transcript.ErrProjectionCorrupt,
				cursor,
			)
		}
		if nextCursor < cursor {
			return cursor, generation, fmt.Errorf(
				"%w: change cursor regressed from %d to %d",
				transcript.ErrProjectionCorrupt,
				cursor,
				nextCursor,
			)
		}
		if nextCursor > cursor || len(page.Entries) > 0 {
			if err := h.writeTranscriptDeltaPage(ctx, writer, sessionID, info, *page, nextCursor, patches); err != nil {
				return cursor, generation, err
			}
			cursor = nextCursor
		}
		if !page.HasMore {
			return cursor, generation, nil
		}
		page = nil
	}
}

// Each opted-in connection retains one delivered revision, independent of the writer for each frame.
type transcriptRevisions struct {
	base *transcript.PatchBase
}

func (patches *transcriptRevisions) remember(entries []transcript.Entry, epoch, generation int64, reset bool) {
	if patches == nil {
		return
	}
	if reset {
		patches.base = nil
	}
	for _, entry := range entries {
		if entry.Message.Role != transcript.UIRoleAssistant ||
			(patches.base != nil && patches.base.StartSequence > entry.StartSequence) {
			continue
		}
		count := len(entry.Message.Parts)
		if entry.PartsPatch != nil {
			count = entry.PartsPatch.PartCount
		}
		patches.base = &transcript.PatchBase{
			Epoch:         epoch,
			StartSequence: entry.StartSequence,
			Sequence:      entry.Sequence,
			PartCount:     count,
			Generation:    generation,
		}
	}
}

func (h *BaseHandlers) queryTranscriptChangesPage(
	ctx context.Context,
	patches *transcriptRevisions,
	sessionID string,
	info *session.Info,
	afterSequence int64,
	limit int,
) (transcript.ChangePage, error) {
	startedAt := time.Now()
	var base *transcript.PatchBase
	if patches != nil {
		base = patches.base
	}
	page, err := h.Sessions.TranscriptChanges(ctx, sessionID, transcript.ChangeQuery{
		Details:       streamToolDetails(ctx),
		PatchBase:     base,
		AfterSequence: afterSequence,
		Limit:         limit,
	})
	h.logTranscriptAssembly(
		ctx,
		sessionID,
		info,
		"delta",
		afterSequence,
		0,
		len(page.Entries),
		time.Since(startedAt),
		err,
	)
	if err != nil {
		return transcript.ChangePage{}, fmt.Errorf("query transcript changes: %w", err)
	}
	return page, nil
}

func (h *BaseHandlers) writeTranscriptDeltaPage(
	ctx context.Context,
	writer FlushWriter,
	sessionID string,
	info *session.Info,
	page transcript.ChangePage,
	cursor int64,
	patches *transcriptRevisions,
) error {
	workspaceID, workspacePath := h.streamWorkspaceFields(info)
	entries := transcriptEntriesFor(ctx, sessionID, page.Entries)
	err := WriteSSE(writer, SSEMessage{
		ID:   strconv.FormatInt(cursor, 10),
		Name: contract.SessionStreamEventTranscriptDelta,
		Data: contract.TranscriptDeltaPayload{
			SessionID:     sessionID,
			WorkspaceID:   workspaceID,
			WorkspacePath: workspacePath,
			Epoch:         page.Epoch,
			Generation:    page.Generation,
			Entries:       entries,
			Cursor:        cursor,
			MaxSequence:   page.MaxSequence,
			HasMore:       page.HasMore,
		},
	})
	if err == nil {
		patches.remember(entries, page.Epoch, page.Generation, false)
	}
	return err
}
