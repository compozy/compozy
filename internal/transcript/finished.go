package transcript

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// FinishedQuery selects finished messages that changed after a cursor.
type FinishedQuery struct {
	AfterUpdated int64
	Limit        int
}

// Normalize applies the bounded page contract.
func (q FinishedQuery) Normalize() (FinishedQuery, error) {
	if q.AfterUpdated < 0 {
		return FinishedQuery{}, errors.New("transcript: finished message cursor cannot be negative")
	}
	if q.Limit < 0 || q.Limit > maxPageLimit {
		return FinishedQuery{}, fmt.Errorf("transcript: finished message limit must be between 0 and %d", maxPageLimit)
	}
	if q.Limit == 0 {
		q.Limit = defaultPageLimit
	}
	return q, nil
}

// FinishedEntry is one user or assistant entry that its turn completed.
type FinishedEntry struct {
	Key             string
	StartSequence   int64
	UpdatedSequence int64
	Kind            EntryKind
	// At is zero when the source event is gone.
	At time.Time
	// Message is nil when the entry has no visible message.
	Message *UIMessage
}

// FinishedPage is one consistent read of a session.
type FinishedPage struct {
	Generation int64
	// LastSequence is the newest change of the complete projection, finished or not.
	LastSequence int64
	// Next is the cursor for the following page.
	Next    int64
	More    bool
	Entries []FinishedEntry
}

// FinishedReader reads finished messages in the order that they changed. A page can return fewer
// entries than its limit when the messages are large.
type FinishedReader interface {
	TranscriptFinished(context.Context, FinishedQuery) (FinishedPage, error)
}
