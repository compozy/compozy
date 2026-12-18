package store

import (
	"context"
	"time"
)

type SessionCheckpoint struct {
	MessageID               string
	TurnID                  string
	Sequence                int64
	DraftText               string
	AttachmentCount         int64
	CheckpointIndex         int64
	CheckoutRoot            string
	CheckoutIdentityJSON    string
	HeadSHA                 string
	BaselineTreeOID         string
	BaselineRef             string
	AfterTreeOID            string
	AfterRef                string
	FileState               string
	UnavailableReason       string
	SkippedPathsJSON        string
	BaselineIgnoreRulesJSON string
	FilesChanged            int64
	Insertions              int64
	Deletions               int64
	ChangedFilesJSON        string
	Rewound                 bool
	CreatedAt               time.Time
	UpdatedAt               time.Time
}

type CheckpointReader interface {
	ListCheckpoints(ctx context.Context, q string, before int64, limit int) ([]SessionCheckpoint, error)
	Checkpoint(ctx context.Context, messageID string) (SessionCheckpoint, bool, error)
	CheckpointForTurn(ctx context.Context, turnID string) (SessionCheckpoint, bool, error)
	CheckpointRefs(context.Context) ([]SessionCheckpoint, error)
	PendingRewind(context.Context) (ConversationRewindResult, bool, error)
}

type CheckpointRepository interface {
	CheckpointReader
	SaveCheckpoint(context.Context, SessionCheckpoint) error
	PruneCheckpoints(ctx context.Context, before time.Time, keep int) ([]SessionCheckpoint, error)
	FinalizeRewind(ctx context.Context, key string, generation, maxSequence int64) error
	RewindBarrier(context.Context) error
}
