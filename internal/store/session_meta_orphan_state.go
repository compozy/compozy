package store

import (
	"fmt"
	"strings"
)

// validateOrphanedSessionMetaState refuses the orphaned state in a session file. The
// orphaned state belongs to the catalog, never to a live session: a directory that
// still has metadata cannot be resurrected as an orphan.
func validateOrphanedSessionMetaState(state string) error {
	if strings.TrimSpace(state) == SessionStateOrphaned {
		return fmt.Errorf("store: session meta state %q is catalog-only", state)
	}
	return nil
}
