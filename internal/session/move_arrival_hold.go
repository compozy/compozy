package session

import (
	"context"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

// moveArrivalHeldKey identifies the arrival that waits in the input queue. The first send can already own a
// reservation with another text, so the queued arrival has its own identity.
func moveArrivalHeldKey(id string) string { return moveArrivalKey(id) + ":held" }

// holdMoveArrival keeps an arrival that did not reach the agent as queued input of its session. The user can read,
// remove or send it there, and the next provider start sends it once.
func (s *MoveService) holdMoveArrival(
	ctx context.Context, row *store.SessionMove, manifest *MoveManifest, resources *moveTargetResources,
) error {
	sent, found, err := s.lookupMoveArrival(ctx, row, moveArrivalKey(row.MoveID))
	if err != nil {
		return err
	}
	// After the dispatch commit the agent can have the message, and a second send could run it twice.
	if !found || sent.State == store.SessionPromptAdmissionReserved {
		text := formatMoveArrival(manifest, resources, resources.cancelMonitors(manifest))
		if err := s.manager.queueMoveArrival(ctx, row, text); err != nil {
			return fmt.Errorf("session: queue the move message: %w", err)
		}
	}
	return s.settleMoveArrival(ctx, row, resources)
}

func (s *MoveService) settleMoveArrival(
	ctx context.Context, row *store.SessionMove, resources *moveTargetResources,
) error {
	resources.ArrivalSettled = true
	return s.writeMoveTargetResources(ctx, row, resources)
}

// moveArrivalDelivered reports whether the agent or the input queue already has the arrival.
func (s *MoveService) moveArrivalDelivered(ctx context.Context, row *store.SessionMove) (bool, error) {
	if s.manager.deriveFirstMessageDispatched(ctx, row.SessionID, moveArrivalKey(row.MoveID)) {
		return true, nil
	}
	_, held, err := s.lookupMoveArrival(ctx, row, moveArrivalHeldKey(row.MoveID))
	return held, err
}

func (s *MoveService) lookupMoveArrival(
	ctx context.Context, row *store.SessionMove, key string,
) (store.SessionPromptAdmission, bool, error) {
	lookup, ok := s.manager.promptAdmissionStore.(promptAdmissionLookup)
	if !ok {
		return store.SessionPromptAdmission{}, false, nil
	}
	return lookup.LookupSessionPromptAdmission(ctx, row.WorkspaceID, row.SessionID, key)
}

// queueMoveArrival pins no runtime. The message follows the provider that the user selects after the failed start.
func (m *Manager) queueMoveArrival(ctx context.Context, row *store.SessionMove, text string) error {
	req, err := m.parseSendPromptRequest(ctx, row.SessionID, SendPromptOpts{Message: text})
	if err != nil {
		return err
	}
	req.idempotencyKey = moveArrivalHeldKey(row.MoveID)
	req.messageID = deriveFirstMessageID(row.WorkspaceID, req.idempotencyKey)
	admission, err := m.newPromptAdmissionRequest(
		row.WorkspaceID, req, store.SessionPromptOperationPrompt, BusyInputModeQueue,
	)
	if err != nil {
		return err
	}
	_, err = m.enqueueAdmittedOfflinePrompt(ctx, row.SessionID, admission, false, false)
	return err
}

// cancelMonitors lists the monitors of a session that stopped before its first turn. The stop ends each monitor, so
// the notice does not promise one.
func (r *moveTargetResources) cancelMonitors(manifest *MoveManifest) []string {
	r.MonitorsRecreated, r.MonitorsCanceled = nil, nil
	lines := make([]string, 0, len(manifest.Monitors))
	for i := range manifest.Monitors {
		lines = append(lines, r.cancelMonitor(manifest, &manifest.Monitors[i]))
	}
	return lines
}
