package session

import (
	"errors"
	"time"

	"github.com/compozy/compozy/internal/sessioncheckpoint"
	"github.com/compozy/compozy/internal/store"
)

// checkpointSweep decides which sessions one retention pass can leave closed. A nil sweep
// belongs to boot recovery, which must read each session.
type checkpointSweep struct {
	owners *sessioncheckpoint.RefOwners
	// empty holds the files of each session that had no checkpoint reference. The previous
	// pass supplies known, so the maps never hold more than the sessions on disk.
	known map[string]store.SessionFilesStamp
	empty map[string]store.SessionFilesStamp
}

// unchanged reports a session that had no checkpoint reference and whose files did not
// change after that read. A capture during the pass protects its own pins.
func (s *checkpointSweep) unchanged(id, sessionDir string) bool {
	if s == nil {
		return false
	}
	known, ok := s.known[id]
	if !ok {
		return false
	}
	stamp, found, err := store.StatSessionFiles(sessionDir)
	if err != nil || !found || !stamp.Equal(known) {
		return false
	}
	s.empty[id] = known
	return true
}

// recordEmpty keeps the stamp that precedes a read without references. Files that changed
// a moment ago can change again without a new stamp, so the next pass reads them.
func (s *checkpointSweep) recordEmpty(id string, stamp store.SessionFilesStamp) {
	if stamp.Settled(time.Now()) {
		s.empty[id] = stamp
	}
}

// tolerates keeps the pins of a session that does not accept a prune now. One moved or busy
// session must not stop the retention of all other sessions.
func (s *checkpointSweep) tolerates(id string, err error) bool {
	if s == nil {
		return false
	}
	// Even a failed guard can leave this session's pins beyond the reach of the callback.
	s.owners.KeepSession(id)
	if errors.Is(err, ErrSessionNotFound) {
		return true
	}
	_, moved := errors.AsType[*ErrSessionMoved](err)
	if !moved && !errors.Is(err, ErrSessionMoveInProgress) && !errors.Is(err, ErrPromptInProgress) {
		return false
	}
	return true
}
