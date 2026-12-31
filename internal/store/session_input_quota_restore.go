package store

import (
	"cmp"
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

// RestoredInputSuffix returns the message id suffix of each row restored after sourceTurnID.
func RestoredInputSuffix(sourceTurnID string) string {
	return restoredInputInfix + strings.TrimSpace(sourceTurnID)
}

// RestoredInputPrefix returns the message id prefix of each row that carries messageID again.
func RestoredInputPrefix(messageID string) string {
	original, _ := OriginalInputMessageID(strings.TrimSpace(messageID))
	return original + restoredInputInfix
}

// RestoredInputMessageID returns the message id of the row that carries a refused input again. A row
// without a message id uses its queue id, so the result is unique in each source turn.
func RestoredInputMessageID(messageID, entryID, sourceTurnID string) string {
	original, _ := OriginalInputMessageID(cmp.Or(strings.TrimSpace(messageID), entryID))
	return original + RestoredInputSuffix(sourceTurnID)
}

// OriginalInputMessageID returns the message id that the sender used and reports a restored row.
func OriginalInputMessageID(messageID string) (string, bool) {
	original, _, restored := strings.Cut(messageID, restoredInputInfix)
	return original, restored
}

// RestoredInputSourceTurnID returns the turn that recorded and lost the input of a restored row.
func RestoredInputSourceTurnID(messageID string) string {
	_, sourceTurnID, _ := strings.Cut(messageID, restoredInputInfix)
	return sourceTurnID
}
