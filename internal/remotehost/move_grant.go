package remotehost

import (
	"context"
	"slices"

	"github.com/compozy/compozy/internal/remoteproto"
)

// AllowsMoveGrant rechecks the durable device grant without requiring a live bridge request.
func (h *Host) AllowsMoveGrant(
	ctx context.Context,
	account string,
	id remoteproto.DeviceID,
	scopes []remoteproto.Scope,
) bool {
	h.mu.Lock()
	run := h.run
	h.mu.Unlock()
	return run != nil && run.sessions.AllowsMoveGrant(ctx, account, id, scopes)
}

func (s *Sessions) AllowsMoveGrant(
	ctx context.Context,
	account string,
	id remoteproto.DeviceID,
	scopes []remoteproto.Scope,
) bool {
	s.serial.Lock()
	defer s.serial.Unlock()
	s.mu.RLock()
	admission := s.admission
	s.mu.RUnlock()
	if account != s.identity.AccountID || admission.blocked || !admission.enabled || !admission.snapshot.Linked ||
		s.locallyRevoked[id] {
		return false
	}
	for _, device := range admission.snapshot.Devices {
		if device.DeviceID != id || len(effectiveScopes(scopes, device, admission.policy.maxScopes)) != len(scopes) {
			continue
		}
		if !admission.policy.requireApproval {
			return len(device.JKTs) > 0
		}
		return slices.ContainsFunc(device.JKTs, func(jkt string) bool {
			approval, err := s.store.RemoteApproval(ctx, id, jkt)
			return err == nil && approval.State == approvalApproved
		})
	}
	return false
}
