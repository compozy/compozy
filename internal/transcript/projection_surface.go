package transcript

import (
	"github.com/compozy/compozy/internal/store"
)

const surfaceTruncatedMarker = "surface truncated"

// projectSurfaceEntry folds every surface message of one surface into a single
// transcript part. The fold is the same one the daemon uses, so a replayed
// surface matches the live one.
func projectSurfaceEntry(events []store.SessionEvent, identity EntryIdentity) (*Entry, error) {
	fold, err := NewSurfaceFold(identity)
	if err != nil {
		return nil, err
	}
	fold.AppendAll(events)
	return fold.Render(identity)
}
