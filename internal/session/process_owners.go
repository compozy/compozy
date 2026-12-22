package session

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// ProcessOwner holds the live session fields that attribute operating system processes.
type ProcessOwner struct {
	ID, WorkspaceID, ProfileID, Name string
	State                            State
	RuntimeStatus                    RuntimeStatus
	LeaderPID                        int
	LeaderStartedAt                  time.Time
	LeaderKernelToken                string
	ToolBusy                         bool
}

// ProcessOwners reads the sessions that List returns without cloning their read models.
// The process scanner calls it several times per second while a tool runs.
func (m *Manager) ProcessOwners(ctx context.Context) ([]ProcessOwner, error) {
	sessions := m.activeSessions()
	owners := make([]ProcessOwner, 0, len(sessions))
	for _, target := range sessions {
		owners = append(owners, m.processOwner(target))
	}
	reader := m.moveReader()
	if reader == nil || len(owners) == 0 {
		return owners, nil
	}
	ids := make([]string, len(owners))
	for i := range owners {
		ids[i] = owners[i].ID
	}
	moves, _, err := reader.SessionMoveProjections(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("session: read process owner move visibility: %w", err)
	}
	visible := owners[:0]
	for i := range owners {
		if move, ok := moves[owners[i].ID]; ok && preparedMoveTarget(&move) {
			continue
		}
		visible = append(visible, owners[i])
	}
	return visible, nil
}

// LiveProcessOwner reads one live session, or reports false when only stored state can answer.
func (m *Manager) LiveProcessOwner(id string) (ProcessOwner, bool) {
	target, ok := m.Get(id)
	if !ok {
		return ProcessOwner{}, false
	}
	return m.processOwner(target), true
}

func (m *Manager) processOwner(target *Session) ProcessOwner {
	target.mu.RLock()
	leaderKernelToken := ""
	if target.process != nil {
		leaderKernelToken = target.process.KernelToken
	}
	owner := ProcessOwner{
		ID: target.ID, WorkspaceID: target.WorkspaceID, ProfileID: target.ProfileID, Name: target.Name,
		State: target.State, RuntimeStatus: target.RuntimeStatus, LeaderKernelToken: leaderKernelToken,
	}
	if liveness := target.Liveness; liveness != nil {
		owner.LeaderPID = liveness.SubprocessPID
		if liveness.SubprocessStartedAt != nil {
			owner.LeaderStartedAt = liveness.SubprocessStartedAt.UTC()
		}
		owner.ToolBusy = liveness.Activity != nil && strings.TrimSpace(liveness.Activity.CurrentTool) != ""
	}
	target.mu.RUnlock()
	// Reuse the start projection so both reads report Starting for the same interval.
	info := Info{ID: owner.ID, State: owner.State}
	m.projectPendingSessionStart(&info)
	owner.State = info.State
	return owner
}
