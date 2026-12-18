package contract

import "time"

type SessionCheckpointsResponse struct {
	SessionID                   string                      `json:"session_id"`
	TranscriptEpoch             int64                       `json:"transcript_epoch"`
	Generation                  int64                       `json:"generation"`
	MaxSequence                 int64                       `json:"max_sequence"`
	RewindEligible              bool                        `json:"rewind_eligible"`
	RewindIneligibleReason      string                      `json:"rewind_ineligible_reason"`
	FileRestoreSupported        bool                        `json:"file_restore_supported"`
	FileRestoreEligible         bool                        `json:"file_restore_eligible"`
	FileRestoreIneligibleReason string                      `json:"file_restore_ineligible_reason"`
	HasHiddenConflicts          bool                        `json:"has_hidden_conflicts"`
	ConflictingSessions         []SessionCheckpointConflict `json:"conflicting_sessions"`
	Checkpoints                 []SessionCheckpoint         `json:"checkpoints"`
	NextCursor                  string                      `json:"next_cursor"`
}

type SessionCheckpoint struct {
	MessageID         string    `json:"message_id"`
	TurnID            string    `json:"turn_id"`
	CheckpointIndex   int64     `json:"checkpoint_index"`
	Sequence          int64     `json:"sequence"`
	CreatedAt         time.Time `json:"created_at"`
	PromptPreview     string    `json:"prompt_preview"`
	AttachmentCount   int64     `json:"attachment_count"`
	FileState         string    `json:"file_state"`
	UnavailableReason string    `json:"unavailable_reason"`
	FilesChanged      int64     `json:"files_changed"`
	Insertions        int64     `json:"insertions"`
	Deletions         int64     `json:"deletions"`
	CheckoutRoot      string    `json:"checkout_root,omitempty"`
	HeadSHA           string    `json:"head_sha,omitempty"`
}

type SessionCheckpointConflict struct {
	SessionID string `json:"session_id"`
	Title     string `json:"title"`
	State     string `json:"state"`
}

type SessionRewindPreviewRequest struct {
	MessageID   string `json:"message_id"`
	FilesLimit  int    `json:"files_limit,omitempty"`
	FilesCursor string `json:"files_cursor,omitempty"`
}

type SessionRewindPreviewResponse struct {
	RecoveryToken               string                      `json:"recovery_token,omitempty"`
	RecoveryCheckoutRoot        string                      `json:"recovery_checkout_root,omitempty"`
	TargetMessageID             string                      `json:"target_message_id"`
	TargetPromptPreview         string                      `json:"target_prompt_preview"`
	TargetAttachmentCount       int64                       `json:"target_attachment_count"`
	TranscriptEpoch             int64                       `json:"transcript_epoch"`
	Generation                  int64                       `json:"generation"`
	MaxSequence                 int64                       `json:"max_sequence"`
	DiscardedTurns              int64                       `json:"discarded_turns"`
	DiscardedMessages           int64                       `json:"discarded_messages"`
	ActiveTurnRunning           bool                        `json:"active_turn_running"`
	ActiveTurnID                string                      `json:"active_turn_id"`
	HasOpenDecision             bool                        `json:"has_open_decision"`
	PendingInputs               int64                       `json:"pending_inputs"`
	FileRestoreEligible         bool                        `json:"file_restore_eligible"`
	FileRestoreIneligibleReason string                      `json:"file_restore_ineligible_reason"`
	HasHiddenConflicts          bool                        `json:"has_hidden_conflicts"`
	ConflictingSessions         []SessionCheckpointConflict `json:"conflicting_sessions"`
	HeadMoved                   bool                        `json:"head_moved"`
	CheckpointHeadSHA           string                      `json:"checkpoint_head_sha,omitempty"`
	CurrentHeadSHA              string                      `json:"current_head_sha,omitempty"`
	RestorePlanDigest           string                      `json:"restore_plan_digest,omitempty"`
	FilesToRestore              []SessionRewindFileChange   `json:"files_to_restore,omitempty"`
	FilesNextCursor             string                      `json:"files_next_cursor"`
	FilesTruncated              bool                        `json:"files_truncated"`
	TotalFilesToRestore         int64                       `json:"total_files_to_restore"`
}

type SessionRewindFileChange struct {
	Path       string `json:"path"`
	Action     string `json:"action"`
	Insertions int    `json:"insertions"`
	Deletions  int    `json:"deletions"`
}

type SessionRewindRestoredFile struct {
	Path   string `json:"path"`
	Action string `json:"action"`
}

type CheckoutRewindRecoverRequest struct {
	RecoveryToken string `json:"recovery_token"`
	CheckoutRoot  string `json:"checkout_root"`
	Acknowledge   bool   `json:"acknowledge"`
}

type CheckoutRewindRecoverResponse struct {
	AcknowledgedRecoveryIDs []string `json:"acknowledged_recovery_ids,omitempty"`
	AcknowledgedRecords     int      `json:"acknowledged_records"`
	PendingCleanupRefs      int      `json:"pending_cleanup_refs"`
	Recovered               bool     `json:"recovered"`
	CheckoutRoot            string   `json:"checkout_root"`
	UnpinnedRefs            int      `json:"unpinned_refs"`
}
