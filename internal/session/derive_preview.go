package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// DerivePreview reports what a continue or fork of the source would carry right now,
// from the same snapshot and bounding the derive uses. It never writes and never
// repairs the source.
func (m *Manager) DerivePreview(
	ctx context.Context,
	workspaceID string,
	sourceSessionID string,
	messageID string,
) (_ DerivePreview, retErr error) {
	if m == nil {
		return DerivePreview{}, errors.New("session: manager is required")
	}
	if ctx == nil {
		return DerivePreview{}, errors.New("session: derive preview context is required")
	}
	spec := deriveSpec{
		kind:        deriveKindForMessage(messageID),
		workspaceID: strings.TrimSpace(workspaceID),
		sourceID:    strings.TrimSpace(sourceSessionID),
		messageID:   strings.TrimSpace(messageID),
		preview:     true,
	}
	timing := deriveTiming{started: time.Now()}
	defer func() { m.logDeriveTiming(ctx, spec, "preview", &timing, retErr) }()
	if spec.sourceID == "" {
		return DerivePreview{}, fmt.Errorf("%w: workspace and source session id are required", ErrValidation)
	}
	snapshot, release, err := m.readDeriveSnapshot(ctx, spec, &timing)
	if err != nil {
		return DerivePreview{}, err
	}
	release()
	spec.profileID = snapshot.meta.ProfileID
	if err := m.validateDeriveSource(ctx, spec, &snapshot); err != nil {
		return DerivePreview{}, err
	}
	imported := snapshot.imported
	// imported counts inherited plus cut messages (carried + omitted); the whole source
	// adds whatever lies after the cut.
	cutTotal := imported.MessageCount + imported.OmittedCount
	preview := DerivePreview{
		MessageCount: imported.MessageCount, ReplayBytes: imported.Bytes,
		SourceMessageCount: cutTotal + max(snapshot.wholeMessageCount-len(snapshot.messages), 0),
		OmittedCount:       imported.OmittedCount, Truncated: imported.Truncated,
		SourceTurnInProgress: imported.SourceTurnInProgress,
		Epoch:                snapshot.epoch, Generation: snapshot.generation, MaxSequence: snapshot.maxSequence,
	}
	switch {
	case snapshot.sealedMove != nil:
		if err := m.previewMovedFork(ctx, snapshot.sealedMove, &preview); err != nil {
			return DerivePreview{}, err
		}
	case spec.messageID != "":
		cut := snapshot.cut
		preview.Cut = &cut
		preview.NativeForkRefusalReason = nativeForkReasonMessageCut
	default:
		decision := m.previewNativeForkDecision(ctx, &snapshot)
		preview.NativeForkPossible, preview.NativeForkRefusalReason = decision.Eligible, decision.Reason
	}
	return preview, nil
}

func deriveKindForMessage(messageID string) store.LineageKind {
	if strings.TrimSpace(messageID) != "" {
		return store.LineageKindFork
	}
	return store.LineageKindContinue
}
