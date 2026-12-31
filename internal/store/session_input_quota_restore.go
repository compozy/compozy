package store

import (
	"errors"
	"slices"
	"strings"
)

// restoredInputInfix joins the message id of a refused batch follower and the turn that the provider
// refused. The refused turn already recorded the input, so the next turn of the row records it no more.
const restoredInputInfix = ":quota-retry:"

// SessionInputRefusedBatch names the queue rows that one refused turn carried. It exists only during the
// insert of the quota wait row and is not stored.
type SessionInputRefusedBatch struct {
	// HeadID is the row that started the turn. The wait row takes its priority and task run.
	HeadID string
	// Followers are the other rows of the turn in dispatch order.
	Followers []SessionInputRefusedFollower
}

// SessionInputRefusedFollower maps one refused queue row to the row that carries its message again.
type SessionInputRefusedFollower struct {
	EntryID    string
	RestoredID string
	TurnID     string
}

// Clone returns an isolated copy of the refused batch.
func (b *SessionInputRefusedBatch) Clone() *SessionInputRefusedBatch {
	if b == nil {
		return nil
	}
	return &SessionInputRefusedBatch{HeadID: b.HeadID, Followers: slices.Clone(b.Followers)}
}

// RestoredInputMessageID returns the message id of the row that carries a refused input again. originalID is
// the id that the sender used, so a second refusal keeps the first id.
func RestoredInputMessageID(originalID, sourceTurnID string) string {
	return strings.TrimSpace(originalID) + restoredInputInfix + strings.TrimSpace(sourceTurnID)
}

// OriginalInputMessageID returns the message id that the sender used. restoredTurnID is the stored origin of
// the row. The text of the id never decides, because a sender can use the same text in an id.
func OriginalInputMessageID(messageID, restoredTurnID string) string {
	if restoredTurnID == "" {
		return messageID
	}
	return strings.TrimSuffix(messageID, restoredInputInfix+restoredTurnID)
}

// OriginalMessageID returns the message id that the sender used.
func (entry *SessionInputQueueEntry) OriginalMessageID() string {
	return OriginalInputMessageID(entry.MessageID, entry.RestoredTurnID)
}

func (r *SessionInputQueueInsert) validateRestoredTurn() error {
	if r.RestoredTurnID == "" {
		return nil
	}
	if r.QuotaWait != nil || r.PromptAdmissionID != "" {
		return errors.New("store: restored input cannot be a quota wait or an admitted prompt")
	}
	if !strings.HasSuffix(r.MessageID, restoredInputInfix+r.RestoredTurnID) {
		return errors.New("store: restored input message id must end with its source turn")
	}
	return nil
}
