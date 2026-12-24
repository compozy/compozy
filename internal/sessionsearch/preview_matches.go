package sessionsearch

import (
	"slices"

	"github.com/compozy/compozy/internal/store/searchdb"
)

// previewMatches bounds the window of matches in one preview.
const previewMatches = 50

// matchWindow keeps the matches around one sequence, in transcript order. A reader steps through a
// long conversation with one window after another, so a window names its place in the complete list.
type matchWindow struct {
	// sequence is the center. Without it, the window has the first matches.
	sequence *int64
	// authors is empty for every author. The other authors are not in the window and not in the count.
	authors []searchdb.Author
	// before has the last matches before the center, and after starts with the first match at the center
	// or behind it.
	before []searchdb.Message
	after  []searchdb.Message
	// passed counts every match before the center, also the matches that before does not keep.
	passed int
	count  int
}

func (w *matchWindow) add(message *searchdb.Message) {
	if len(w.authors) > 0 && !slices.Contains(w.authors, message.Author) {
		return
	}
	w.count++
	switch {
	case w.sequence != nil && message.Sequence < *w.sequence:
		w.passed++
		w.before = keepLast(w.before, *message, previewMatches)
	case len(w.after) < previewMatches:
		w.after = append(w.after, *message)
	}
}

// rows returns the window and the number of matches before it. Each side of the center gives its free
// places to the other side.
func (w *matchWindow) rows() (matches []searchdb.Message, offset int) {
	after := min(len(w.after), max(previewMatches/2, previewMatches-len(w.before)))
	before := min(len(w.before), previewMatches-after)
	matches = make([]searchdb.Message, 0, before+after)
	matches = append(matches, w.before[len(w.before)-before:]...)
	return append(matches, w.after[:after]...), w.passed - before
}
