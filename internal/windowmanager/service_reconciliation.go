package windowmanager

import "context"

// A repository that commits repairs during a read reports the affected current windows.
type reconcilingRepository interface {
	LoadWithRepairs(ctx context.Context, workspaceID WorkspaceID) (Snapshot, []WindowID, error)
}

// All reads hold the workspace lock. Publish each repair before another command can commit.
func (m *Manager) readRepository(ctx context.Context, workspaceID WorkspaceID) (Snapshot, error) {
	repository, ok := m.repository.(reconcilingRepository)
	if !ok {
		return m.repository.Load(ctx, workspaceID)
	}
	snapshot, ids, err := repository.LoadWithRepairs(ctx, workspaceID)
	if err != nil || len(ids) == 0 {
		return snapshot, err
	}
	m.mu.Lock()
	lock := m.workspaceLocks[workspaceID]
	if lock.repairTo != snapshot.Revision-1 {
		lock.repairFrom = snapshot.Revision - 1
	}
	lock.repairTo = snapshot.Revision
	m.mu.Unlock()

	m.publishEvent(Event{
		WorkspaceID: workspaceID,
		Revision:    snapshot.Revision,
		CommandID:   CommandLayoutReplace,
		Changes:     ChangeSet{WindowIDs: ids},
		Actor:       Actor{Kind: systemActorKind},
		Origin:      "window-manager.snapshot.reconcile",
		OccurredAt:  m.now().UTC(),
	})
	// A closed session can remove the focused Browser and its tab.
	request := CommandRequest{WorkspaceID: workspaceID, Payload: ReplaceLayoutCommand{}}
	projection, err := m.projectClientViews(workspaceID, snapshot, request)
	if err != nil {
		return Snapshot{}, err
	}
	m.applyClientProjection(workspaceID, projection)
	for _, view := range projection.changed {
		m.publishClient(view)
	}
	return snapshot, nil
}
