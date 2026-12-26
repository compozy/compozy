package telemetrydb

import (
	"slices"
	"sync"
	"time"
)

// ScopeDeletion names a profile, workspace or session without a row up to HeadSequence.
type ScopeDeletion struct {
	Kind         string
	ID           string
	HeadSequence int64
}

// Deletions names the rows that the cleanups removed. A reader that keeps counts of the ledger corrects
// them and does not count the complete ledger again.
type Deletions struct {
	// SweptBefore is the latest retention cutoff. Rows before it can be gone.
	SweptBefore time.Time
	Scopes      []ScopeDeletion
	// Incomplete reports a scope cleanup that failed and possibly removed a part of its rows.
	Incomplete bool
}

type deletionLog struct {
	mu      sync.Mutex
	pending Deletions
}

func (l *deletionLog) recordSweep(cutoff time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if cutoff.After(l.pending.SweptBefore) {
		l.pending.SweptBefore = cutoff
	}
}

// recordScope keeps one entry for each scope, so the log stays small when nobody reads the counts.
func (l *deletionLog) recordScope(deletion ScopeDeletion) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pending.Scopes = slices.DeleteFunc(l.pending.Scopes, func(known ScopeDeletion) bool {
		return known.Kind == deletion.Kind && known.ID == deletion.ID
	})
	l.pending.Scopes = append(l.pending.Scopes, deletion)
}

func (l *deletionLog) recordIncomplete() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pending.Incomplete = true
}

// TakeDeletions returns the deletions since the previous call. Only one reader keeps counts.
func (s *Store) TakeDeletions() Deletions {
	s.deletions.mu.Lock()
	defer s.deletions.mu.Unlock()
	taken := s.deletions.pending
	s.deletions.pending = Deletions{}
	return taken
}
