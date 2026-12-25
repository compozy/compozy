package remotehost

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
)

func (s *Sessions) ApplySnapshot(ctx context.Context, snapshot remoteproto.SecuritySnapshot) (bool, error) {
	s.serial.Lock()
	defer s.serial.Unlock()
	changed, err := s.security.ApplySnapshot(snapshot, func(next remoteproto.SecuritySnapshot) error {
		return s.reconcileSnapshot(ctx, next)
	})
	if changed {
		s.snapshotBlocked = false
	}
	if err == nil && !s.snapshotBlocked && s.security.Snapshot().SecurityEpoch == snapshot.SecurityEpoch {
		// A current snapshot confirms phone access, an equal-epoch reconnect included.
		s.ConfirmAccess()
		err = s.applyEntitlement(ctx)
	}
	return changed, err
}

func (s *Sessions) ApplyIncremental(
	ctx context.Context,
	msg remoteproto.ControlMessage,
) (bool, *remoteproto.SnapshotRequest, error) {
	s.serial.Lock()
	defer s.serial.Unlock()
	changed, request, err := s.security.ApplyIncremental(msg, func(next remoteproto.SecuritySnapshot) error {
		return s.reconcileSnapshot(ctx, next)
	})
	if changed {
		s.snapshotBlocked = false
		s.ConfirmAccess()
		err = s.applyEntitlement(ctx)
	}
	return changed, request, err
}

func (s *Sessions) Snapshot() remoteproto.SecuritySnapshot {
	s.serial.Lock()
	defer s.serial.Unlock()
	return s.security.Snapshot()
}

func (s *Sessions) ApplyLease(ctx context.Context, lease remoteproto.EntitlementLease) error {
	s.serial.Lock()
	defer s.serial.Unlock()
	now := s.now()
	if lease.ComputerID != s.identity.ComputerID || lease.AccountID != s.identity.AccountID {
		return remoteproto.ErrLeaseInvalid
	}
	if lease.Sequence <= s.leaseSequence {
		return nil
	}
	next := *s.security
	result, err := next.ApplyLease(lease, now)
	if err != nil || result == remoteproto.LeaseIgnored {
		return err
	}
	if err := s.store.WriteRemote(ctx, func(ctx context.Context, tx Tx) error {
		return tx.AdvanceLeaseSequence(ctx, s.identity.ComputerID, lease.Sequence)
	}); err != nil {
		return err
	}
	s.mu.RLock()
	previous := s.admission.lease
	s.mu.RUnlock()
	s.logLease(ctx, previous, lease)
	s.leaseSequence, s.security = lease.Sequence, &next
	if result != remoteproto.LeaseApplied || s.snapshotBlocked {
		return nil
	}
	return s.applyEntitlement(ctx)
}

func (s *Sessions) reconcileSnapshot(ctx context.Context, next remoteproto.SecuritySnapshot) error {
	s.snapshotBlocked = true
	if !next.Linked {
		s.blockAndEndRequests(nil, func(Session) error { return ErrDeviceRevoked })
		err := s.store.WriteRemote(ctx, func(ctx context.Context, tx Tx) error { return tx.ClearLink(ctx) })
		if err == nil {
			s.mu.Lock()
			s.minCommitEpoch = max(s.minCommitEpoch, next.SecurityEpoch)
			s.mu.Unlock()
		}
		return err
	}
	policy := s.policy
	state := admissionState{snapshot: next, policy: policy}
	s.blockAndEndRequests(&next, func(session Session) error {
		if !state.allows(session) {
			return ErrDeviceRevoked
		}
		return nil
	})
	err := s.revokeMatching(ctx, func(_ context.Context, _ Tx, session Session) (error, error) {
		if !state.allows(session) {
			return ErrDeviceRevoked, nil
		}
		return nil, nil
	}, func(ctx context.Context, tx Tx) error { return tx.SaveSnapshot(ctx, next, s.now()) })
	if err != nil {
		s.mu.Lock()
		s.admission.pending = nil
		s.mu.Unlock()
	}
	return err
}

func (s *Sessions) applyEntitlement(ctx context.Context) error {
	lease, available := s.security.CurrentLease(s.now())
	s.mu.RLock()
	previous := s.admission.lease
	s.mu.RUnlock()
	if previous.Sequence > 0 &&
		(!available || previous.ValidUntil <= s.now().Unix() || lease.PlanLimited || lostRoutes(previous, lease)) {
		s.blockCommits()
		err := s.revokeMatching(ctx, func(_ context.Context, _ Tx, session Session) (error, error) {
			if !available || previous.ValidUntil <= s.now().Unix() {
				return ErrEntitlement, nil
			}
			if !lease.Allows(session.Route, s.now()) {
				return ErrPlanRequired, nil
			}
			return nil, nil
		}, nil)
		if err != nil {
			return err
		}
	}
	s.publishLocked()
	return nil
}

func lostRoutes(before, after remoteproto.EntitlementLease) bool {
	return slices.ContainsFunc(before.AllowedRoutes, func(route remoteproto.RouteKind) bool {
		return !slices.Contains(after.AllowedRoutes, route)
	})
}

func (s *Sessions) Entitlement() (remoteproto.EntitlementLease, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	lease := s.admission.lease
	lease.AllowedRoutes = slices.Clone(lease.AllowedRoutes)
	return lease, lease.Sequence > 0 && s.now().Unix() < lease.ValidUntil
}

func (s *Sessions) Reconfigure(ctx context.Context, requireApproval bool, maximum []remoteproto.Scope) error {
	s.serial.Lock()
	defer s.serial.Unlock()
	policy := sessionPolicy{requireApproval, slices.Clone(maximum)}
	if s.policy.requireApproval == policy.requireApproval && (s.policy.maxScopes == nil) == (policy.maxScopes == nil) &&
		slices.Equal(s.policy.maxScopes, policy.maxScopes) {
		return nil
	}
	blocked, err := s.blockPolicyCommits(ctx)
	if err != nil {
		return err
	}
	defer func() {
		s.mu.Lock()
		s.admission.blocked = blocked
		s.mu.Unlock()
	}()
	state := admissionState{snapshot: s.security.Snapshot(), policy: policy}
	err = s.revokeMatching(
		store.WithoutMutationCommitGuard(ctx),
		func(ctx context.Context, tx Tx, session Session) (error, error) {
			if !state.allows(session) {
				return ErrDeviceRevoked, nil
			}
			if policy.requireApproval {
				approved, err := tx.Approval(ctx, session.DeviceID, session.JKT)
				if errors.Is(err, ErrMissing) || (err == nil && approved.State != approvalApproved) {
					return ErrDeviceRevoked, nil
				}
				return nil, err
			}
			return nil, nil
		},
		nil,
	)
	s.mu.Lock()
	if err == nil {
		s.policy = policy
		s.admission.policy = policy
	}
	s.mu.Unlock()
	return err
}

func (s *Sessions) blockPolicyCommits(ctx context.Context) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, remote := PrincipalFromContext(ctx); remote {
		if err := CheckScope(p, remoteproto.ScopeAdmin); err != nil {
			return false, err
		}
		if err := s.commitError(ctx); err != nil {
			return false, err
		}
	}
	blocked := s.admission.blocked
	s.admission.blocked = true
	s.admission.pending = nil
	return blocked, nil
}

func (s *Sessions) RevokeDevice(ctx context.Context, device remoteproto.DeviceID) (int, error) {
	s.serial.Lock()
	defer s.serial.Unlock()
	s.mu.Lock()
	if s.locallyRevoked == nil {
		s.locallyRevoked = make(map[remoteproto.DeviceID]bool)
	}
	s.locallyRevoked[device] = true
	s.mu.Unlock()
	return s.revokeLocked(ctx, ErrDeviceRevoked, func(session Session) bool { return session.DeviceID == device })
}

func (s *Sessions) RevokeAll(ctx context.Context, reason string) error {
	err := ErrDeviceRevoked
	if reason == ErrEntitlement.Code {
		err = ErrEntitlement
	}
	s.serial.Lock()
	defer s.serial.Unlock()
	s.mu.Lock()
	blocked := s.admission.blocked
	s.admission.blocked = true
	s.admission.pending = nil
	closed := s.detachRequestsLocked(func(Session) error { return err })
	s.mu.Unlock()
	finishClosedRequests(closed)
	defer func() {
		s.mu.Lock()
		s.admission.blocked = blocked
		s.mu.Unlock()
	}()
	return s.revokeMatching(ctx, func(_ context.Context, _ Tx, _ Session) (error, error) {
		return err, nil
	}, nil)
}

func (s *Sessions) RevokeSession(ctx context.Context, id string) error {
	s.serial.Lock()
	defer s.serial.Unlock()
	now := s.now()
	s.mu.Lock()
	s.recordRevokedSessionLocked(id, revokedSession{
		reason:    ErrDeviceRevoked,
		expiresAt: now.Add(SessionTTL),
	}, now)
	s.mu.Unlock()
	_, err := s.revokeLocked(ctx, ErrDeviceRevoked, func(session Session) bool { return session.ID == id })
	return err
}

func (s *Sessions) revokeLocked(ctx context.Context, reason error, match func(Session) bool) (int, error) {
	closed := s.endRequests(func(session Session) error {
		if match(session) {
			return reason
		}
		return nil
	})
	err := s.revokeMatching(ctx, func(_ context.Context, _ Tx, session Session) (error, error) {
		if match(session) {
			return reason, nil
		}
		return nil, nil
	}, nil)
	return closed, err
}

func (s *Sessions) revokeMatching(
	ctx context.Context,
	match func(context.Context, Tx, Session) (error, error),
	finish func(context.Context, Tx) error,
) error {
	var revoked map[string]revokedSession
	now := s.now()
	err := s.store.WriteRemote(ctx, func(ctx context.Context, tx Tx) error {
		revoked = make(map[string]revokedSession)
		sessions, err := tx.ActiveSessions(ctx, now)
		if err != nil {
			return err
		}
		for _, session := range sessions {
			reason, err := match(ctx, tx, session)
			if err != nil {
				return err
			}
			if reason == nil {
				continue
			}
			if err := tx.RevokeSession(ctx, session.ID, now); err != nil {
				return err
			}
			revoked[session.ID] = revokedSession{
				device: session.DeviceID, reason: reason, expiresAt: session.ExpiresAt,
			}
		}
		if finish != nil {
			return finish(ctx, tx)
		}
		return nil
	})
	if err == nil {
		s.recordRevokedAndEndRequests(revoked, now)
		s.logRevoked(ctx, revoked)
	}
	return err
}

func (s *Sessions) expireLiveRequests() {
	now := s.now()
	// endRequests checks the published lease and detaches streams under mu.
	// A host write can hold serial past the deadline for the stream close.
	s.endRequests(func(session Session) error {
		if !now.Before(session.ExpiresAt) {
			return ErrSessionExpired
		}
		if err := s.admission.entitled(session.Route, now); err != nil {
			return err
		}
		return accessFresh(s.admission.deviceKind(session.DeviceID), s.admission.accessConfirmedAt, now)
	})
}

// ConfirmAccess records a successful access confirmation from the control link:
// a current snapshot, an applied incremental change, or a successful ping.
func (s *Sessions) ConfirmAccess() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.admission.accessConfirmedAt = s.now().Round(0)
}

// unconfirmedPhoneAccess returns the age of a stale access confirmation while a phone is
// linked. since stands in for a confirmation that this run never received.
func (s *Sessions) unconfirmedPhoneAccess(since time.Time) (time.Duration, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	confirmedAt := s.admission.accessConfirmedAt
	if confirmedAt.IsZero() {
		confirmedAt = since
	}
	now := s.now()
	if !accessStale(confirmedAt, now) {
		return 0, false
	}
	linked := slices.ContainsFunc(s.admission.snapshot.Devices, func(device remoteproto.SnapshotDevice) bool {
		return s.admission.deviceKind(device.DeviceID) == remoteproto.DeviceKindMobile
	})
	return accessAge(confirmedAt, now), linked
}

// AccessConfirmedAt returns the last access confirmation, or zero before the link is ready.
func (s *Sessions) AccessConfirmedAt() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.admission.accessConfirmedAt
}

func (s *Sessions) expireLease(ctx context.Context) error {
	s.serial.Lock()
	defer s.serial.Unlock()
	// A renewal can publish a new lease while this tick waits for storage.
	now := s.now()
	s.mu.RLock()
	lease := s.admission.lease
	s.mu.RUnlock()
	if lease.Sequence > 0 && lease.ValidUntil <= now.Unix() && !s.snapshotBlocked {
		return s.applyEntitlement(ctx)
	}
	return nil
}

func (s *Sessions) Sweep(ctx context.Context) error {
	return s.store.WriteRemote(ctx, func(ctx context.Context, tx Tx) error { return tx.Sweep(ctx, s.now()) })
}

func (s *Sessions) Stop() {
	s.serial.Lock()
	defer s.serial.Unlock()
	s.mu.Lock()
	s.admission.enabled = false
	s.mu.Unlock()
	s.endRequests(func(Session) error { return ErrEntitlement })
	s.signalSnapshotLocked()
}

func (s *Sessions) blockCommits() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.admission.blocked = true
	s.admission.pending = nil
}

func (s *Sessions) publishLocked() {
	lease, _ := s.security.CurrentLease(s.now())
	s.mu.Lock()
	s.admission.snapshot = s.security.Snapshot()
	s.admission.pending = nil
	s.admission.lease = lease
	s.admission.policy = s.policy
	s.admission.blocked = false
	s.mu.Unlock()
	if s.snapshotRequested <= s.security.Snapshot().SecurityEpoch {
		s.snapshotRequested = 0
	}
	s.signalSnapshotLocked()
}

func (s *Sessions) signalSnapshotLocked() {
	close(s.snapshotChanged)
	s.snapshotChanged = make(chan struct{})
}

func conflict(code, message string) error {
	return &Failure{http.StatusConflict, code, message, nil}
}

func (s *Sessions) ApplySigningKeys(
	ctx context.Context,
	verifier *remoteproto.JWSVerifier,
	keys remoteproto.JWKS,
) error {
	s.serial.Lock()
	defer s.serial.Unlock()
	if err := verifier.ReplaceKeys(keys); err != nil {
		return err
	}
	if len(keys.Retired) == 0 {
		return nil
	}
	s.mu.Lock()
	if s.retiredSigningKeys == nil {
		s.retiredSigningKeys = make(map[string]bool, len(keys.Retired))
	}
	for _, kid := range keys.Retired {
		s.retiredSigningKeys[kid] = true
	}
	s.mu.Unlock()
	_, err := s.revokeLocked(ctx, ErrDeviceRevoked, func(session Session) bool {
		return session.SigningKeyID == "" || s.retiredSigningKeys[session.SigningKeyID]
	})
	return err
}
