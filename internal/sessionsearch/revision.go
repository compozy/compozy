package sessionsearch

import "slices"

// previewReads is the first read of a preview and one more after a change.
const previewReads = 2

// removedLocked records that a session lost text. The caller records it after the removal, so that
// a read that starts later cannot have the older text.
func (x *Indexer) removedLocked(sessionID string) {
	x.revision++
	x.removals[sessionID] = x.revision
}

func (x *Indexer) removed(sessionID string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.removedLocked(sessionID)
}

// currentRevision is the start of a read. A database snapshot stays readable after a removal, so
// the answer must check each session against this value.
func (x *Indexer) currentRevision() uint64 {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.revision
}

func (x *Indexer) removedSince(revision uint64, sessionID string) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.removals[sessionID] > revision
}

// DropRemoved takes the threads that lost text after the search started out of its answer. Their rows
// and their counts can come from the text that is gone. A caller that reads more data for the answer
// calls it again after that read, because a removal can complete in the meantime.
func (x *Indexer) DropRemoved(result *Result) {
	roots := x.removedRoots(result.revision, result.refs)
	if len(roots) == 0 {
		return
	}
	result.Sessions = slices.DeleteFunc(result.Sessions, func(hit SessionHit) bool { return roots[hit.SessionID] })
	result.Messages = slices.DeleteFunc(result.Messages, func(hit MessageHit) bool { return roots[hit.SessionID] })
	result.Targets = slices.DeleteFunc(result.Targets, func(hit TargetHit) bool { return roots[hit.SessionID] })
}

func (x *Indexer) removedRoots(revision uint64, refs []SessionRef) map[string]bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.revision == revision {
		return nil
	}
	roots := make(map[string]bool)
	for index := range refs {
		if x.removals[refs[index].ID] > revision {
			roots[refs[index].RootID] = true
		}
	}
	return roots
}
