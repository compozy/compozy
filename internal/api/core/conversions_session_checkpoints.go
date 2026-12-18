package core

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/session"
)

func checkpointText(text string) string {
	return diagnostics.Redact(actor.RedactClaimTokens(text))
}

func checkpointConflicts(
	conflicts []session.CheckpointConflict, hidden bool, access session.CheckpointAccess,
) ([]contract.SessionCheckpointConflict, bool) {
	visible := make([]contract.SessionCheckpointConflict, 0, len(conflicts))
	for _, conflict := range conflicts {
		if access.CanReadSession == nil || !access.CanReadSession(conflict.SessionID) {
			hidden = true
			continue
		}
		visible = append(visible, contract.SessionCheckpointConflict{
			SessionID: conflict.SessionID, Title: checkpointText(conflict.Title), State: conflict.State,
		})
	}
	return visible, hidden
}

func SessionCheckpointsPayload(
	result session.CheckpointsResult,
	access session.CheckpointAccess,
) contract.SessionCheckpointsResponse {
	conflicts, hidden := checkpointConflicts(result.ConflictingSessions, result.HasHiddenConflicts, access)
	response := contract.SessionCheckpointsResponse{
		SessionID: result.SessionID, TranscriptEpoch: result.TranscriptEpoch,
		Generation: result.Generation, MaxSequence: result.MaxSequence,
		RewindEligible: result.RewindEligible, RewindIneligibleReason: result.RewindIneligibleReason,
		FileRestoreSupported: result.FileRestoreSupported, FileRestoreEligible: result.FileRestoreEligible,
		FileRestoreIneligibleReason: result.FileRestoreIneligibleReason,
		HasHiddenConflicts:          hidden, ConflictingSessions: conflicts,
		Checkpoints: make([]contract.SessionCheckpoint, 0, len(result.Checkpoints)), NextCursor: result.NextCursor,
	}
	for _, point := range result.Checkpoints {
		item := contract.SessionCheckpoint{
			MessageID:         point.MessageID,
			TurnID:            point.TurnID,
			CheckpointIndex:   point.CheckpointIndex,
			Sequence:          point.Sequence,
			CreatedAt:         point.CreatedAt,
			PromptPreview:     checkpointText(point.PromptPreview),
			AttachmentCount:   point.AttachmentCount,
			FileState:         point.FileState,
			UnavailableReason: point.UnavailableReason,
			FilesChanged:      point.FilesChanged,
			Insertions:        point.Insertions,
			Deletions:         point.Deletions,
		}
		if !access.DenyFileRead {
			item.CheckoutRoot, item.HeadSHA = checkpointText(point.CheckoutRoot), point.HeadSHA
		}
		response.Checkpoints = append(response.Checkpoints, item)
	}
	return response
}

func SessionRewindPreviewPayload(
	result session.RewindPreview,
	access session.CheckpointAccess,
) contract.SessionRewindPreviewResponse {
	conflicts, hidden := checkpointConflicts(result.ConflictingSessions, result.HasHiddenConflicts, access)
	response := contract.SessionRewindPreviewResponse{
		TargetMessageID:             result.TargetMessageID,
		TargetPromptPreview:         checkpointText(result.TargetPromptPreview),
		TargetAttachmentCount:       result.TargetAttachmentCount,
		TranscriptEpoch:             result.TranscriptEpoch,
		Generation:                  result.Generation,
		MaxSequence:                 result.MaxSequence,
		DiscardedTurns:              result.DiscardedTurns,
		DiscardedMessages:           result.DiscardedMessages,
		ActiveTurnRunning:           result.ActiveTurnRunning,
		ActiveTurnID:                result.ActiveTurnID,
		HasOpenDecision:             result.HasOpenDecision,
		PendingInputs:               result.PendingInputs,
		FileRestoreEligible:         result.FileRestoreEligible,
		FileRestoreIneligibleReason: result.FileRestoreIneligibleReason,
		HasHiddenConflicts:          hidden,
		ConflictingSessions:         conflicts,
	}
	if access.DenyFileRead {
		response.FileRestoreEligible = false
		response.FileRestoreIneligibleReason = "files_read_scope_required"
		return response
	}
	response.RecoveryCheckoutRoot, response.RecoveryToken = recoveryEvidence(
		result.RecoveryCheckoutRoot, result.RecoveryToken,
	)
	response.HeadMoved = result.HeadMoved
	response.CheckpointHeadSHA, response.CurrentHeadSHA = result.CheckpointHeadSHA, result.CurrentHeadSHA
	response.RestorePlanDigest = result.RestorePlanDigest
	response.FilesNextCursor, response.FilesTruncated = result.FilesNextCursor, result.FilesTruncated
	response.TotalFilesToRestore = result.TotalFilesToRestore
	for _, file := range result.FilesToRestore {
		response.FilesToRestore = append(response.FilesToRestore, contract.SessionRewindFileChange{
			Path: checkpointText(file.Path), Action: string(file.Action),
			Insertions: file.Insertions, Deletions: file.Deletions,
		})
	}
	return response
}

func SessionRewindPayload(
	result session.ConversationRewindResult,
	access session.CheckpointAccess,
) contract.SessionConversationRewindPayload {
	response := contract.SessionConversationRewindPayload{
		TranscriptEpoch: result.TranscriptEpoch, TargetMessageID: result.TargetMessageID,
		ArchivedFrom: result.ArchivedFrom, ArchivedThrough: result.ArchivedThrough,
		ArchivedEvents: result.ArchivedEvents, Generation: result.Generation,
		MaxSequence: result.MaxSequence, Replayed: result.Replayed,
		// Keep reusable prompt content intact. Only previews use diagnostic heuristics.
		DraftText:      diagnostics.RedactExact(result.DraftText),
		DiscardedTurns: result.DiscardedTurns, DiscardedMessages: result.DiscardedMessages,
		StoppedActiveTurn: result.StoppedActiveTurn, FilesRestored: result.FilesRestored,
	}
	if !access.DenyFileRead {
		response.RestorePlanDigest = result.RestorePlanDigest
		for _, file := range result.RestoredFiles {
			response.RestoredFiles = append(response.RestoredFiles, contract.SessionRewindRestoredFile{
				Path: checkpointText(file.Path), Action: string(file.Action),
			})
		}
	}
	return response
}

// A redacted path is not a valid recovery target. The operator can still supply the exact path.
func recoveryEvidence(root, token string) (string, string) {
	if len(token) != 2*sha256.Size || checkpointText(token) != token {
		return "", ""
	}
	if _, err := hex.DecodeString(token); err != nil {
		return "", ""
	}
	if checkpointText(root) != root {
		return "", token
	}
	return root, token
}

func CheckoutRecoveryPayload(
	root string,
	result session.CheckoutRecoveryResult,
) contract.CheckoutRewindRecoverResponse {
	return contract.CheckoutRewindRecoverResponse{
		CheckoutRoot: root, Recovered: result.AcknowledgedRecords > 0, UnpinnedRefs: result.UnpinnedRefs,
		AcknowledgedRecords: result.AcknowledgedRecords, PendingCleanupRefs: result.PendingCleanupRefs,
		AcknowledgedRecoveryIDs: result.AcknowledgedRecoveryIDs,
	}
}
