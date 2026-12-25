package remotehost

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
)

type requestKey struct{}

type tunnelLifetimeKey struct{}
type tunnelLifetime struct{ _ byte }

type liveRequest struct {
	principal Principal
	session   Session
	tunnel    *tunnelLifetime
	cancel    context.CancelCauseFunc
	mu        sync.Mutex
	onClose   func(int, string)
	reason    error
}

func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	live, ok := ctx.Value(requestKey{}).(*liveRequest)
	if !ok {
		return Principal{}, false
	}
	return live.principal, true
}

// OnStreamClose sends a policy close on an upgraded stream before returning its acknowledgement.
func OnStreamClose(ctx context.Context, closeStream func(int, string)) {
	live, ok := ctx.Value(requestKey{}).(*liveRequest)
	if !ok {
		return
	}
	live.mu.Lock()
	reason := live.reason
	if reason == nil {
		live.onClose = closeStream
	}
	live.mu.Unlock()
	if reason != nil {
		closeStream(streamClose(reason))
	}
}

// BeginRequest registers a request of an authenticated principal, so a revocation can end it.
func (s *Sessions) BeginRequest(
	ctx context.Context,
	principal Principal,
	mutation bool,
) (context.Context, func(), error) {
	session := principal.session
	// #nosec G118 -- the registered request owns cancel until release or revocation.
	request, cancel := context.WithCancelCause(ctx)
	live := &liveRequest{session: session, cancel: cancel}
	if !mutation {
		if tunnel, ok := ctx.Value(tunnelLifetimeKey{}).(*tunnelLifetime); ok {
			live.tunnel = tunnel
		}
	}
	err := s.whenSettled(&s.mu, func() error {
		if err := s.admitLocked(session, s.now()); err != nil {
			return err
		}
		principal.epoch = s.admission.snapshot.SecurityEpoch
		principal.Kind = s.admission.deviceKind(session.DeviceID)
		live.principal = principal
		s.live[live] = struct{}{}
		return nil
	})
	if err != nil {
		cancel(err)
		return nil, nil, err
	}
	request = context.WithValue(request, requestKey{}, live)
	if mutation {
		request = store.ContextWithMutationCommitGuard(request, s.acquireCommit)
	}
	release := func() {
		s.mu.Lock()
		delete(s.live, live)
		s.mu.Unlock()
		cancel(nil)
	}
	return request, release, nil
}

// whenSettled runs admit under lock. A blocked admission means that a security change is in progress, so admit
// runs again after that change instead of refusing the request.
func (s *Sessions) whenSettled(lock sync.Locker, admit func() error) error {
	lock.Lock()
	err := admit()
	lock.Unlock()
	if !errors.Is(err, ErrSnapshotPending) {
		return err
	}
	s.serial.Lock()
	defer s.serial.Unlock()
	lock.Lock()
	defer lock.Unlock()
	return admit()
}

// admitLocked checks a session row that the caller read before mu. Every revocation is recorded under mu, so a row
// from before the revocation cannot admit a request.
func (s *Sessions) admitLocked(session Session, now time.Time) error {
	if s.locallyRevoked[session.DeviceID] || s.retiredSigningKeys[session.SigningKeyID] ||
		(session.SigningKeyID == "" && len(s.retiredSigningKeys) != 0) {
		return ErrDeviceRevoked
	}
	if _, revoked := s.revokedSessions[session.ID]; revoked {
		session.Revoked = true
	}
	return s.admission.check(session, now)
}

func (s *Sessions) acquireCommit(ctx context.Context) (func(), error) {
	s.mu.RLock()
	if err := s.commitError(ctx); err != nil {
		s.mu.RUnlock()
		return nil, err
	}
	return s.mu.RUnlock, nil
}

func (s *Sessions) validateCommit(ctx context.Context) error {
	s.serial.Lock()
	defer s.serial.Unlock()
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.commitError(ctx)
}

func (s *Sessions) commitError(ctx context.Context) error {
	if err := context.Cause(ctx); err != nil {
		return err
	}
	live, ok := ctx.Value(requestKey{}).(*liveRequest)
	if !ok || live == nil {
		return ErrDeviceRevoked
	}
	if reason := live.closedReason(); reason != nil {
		return reason
	}
	if revoked, ok := s.revokedSessions[live.session.ID]; ok {
		return revoked.reason
	}
	if s.locallyRevoked[live.session.DeviceID] ||
		s.retiredSigningKeys[live.session.SigningKeyID] ||
		(live.session.SigningKeyID == "" && len(s.retiredSigningKeys) != 0) {
		return ErrDeviceRevoked
	}
	if live.principal.epoch <= s.minCommitEpoch || live.principal.epoch > s.admission.snapshot.SecurityEpoch {
		return ErrDeviceRevoked
	}
	return s.admission.checkCommit(live.session, s.now())
}

type closedRequest struct {
	live        *liveRequest
	reason      error
	closeStream func(int, string)
}

func (s *Sessions) endRequests(match func(Session) error) int {
	s.mu.Lock()
	closed := s.detachRequestsLocked(match)
	s.mu.Unlock()
	finishClosedRequests(closed)
	return len(closed)
}

func (s *Sessions) pruneRevokedSessionsLocked(now time.Time) {
	for id, entry := range s.revokedSessions {
		if !entry.expiresAt.IsZero() && !now.Before(entry.expiresAt) {
			delete(s.revokedSessions, id)
		}
	}
}

func (s *Sessions) recordRevokedSessionLocked(id string, entry revokedSession, now time.Time) {
	if id == "" {
		return
	}
	if s.revokedSessions == nil {
		s.revokedSessions = make(map[string]revokedSession)
	}
	s.pruneRevokedSessionsLocked(now)
	if entry.expiresAt.IsZero() || now.Before(entry.expiresAt) {
		s.revokedSessions[id] = entry
	}
}

func (s *Sessions) recordRevokedAndEndRequests(revoked map[string]revokedSession, now time.Time) {
	if len(revoked) == 0 {
		return
	}
	s.mu.Lock()
	if s.revokedSessions == nil {
		s.revokedSessions = make(map[string]revokedSession, len(revoked))
	}
	s.pruneRevokedSessionsLocked(now)
	for id, entry := range revoked {
		if id != "" && (entry.expiresAt.IsZero() || now.Before(entry.expiresAt)) {
			s.revokedSessions[id] = entry
		}
	}
	closed := s.detachRequestsLocked(func(session Session) error {
		return revoked[session.ID].reason
	})
	s.mu.Unlock()
	finishClosedRequests(closed)
}

func (s *Sessions) blockAndEndRequests(pending *remoteproto.SecuritySnapshot, match func(Session) error) {
	s.mu.Lock()
	if pending != nil && !s.admission.blocked && s.admission.snapshot.Linked && pending.Linked {
		s.admission.pending = new(*pending)
	} else {
		s.admission.pending = nil
	}
	s.admission.blocked = true
	closed := s.detachRequestsLocked(match)
	s.mu.Unlock()
	finishClosedRequests(closed)
}

func (s *Sessions) detachRequestsLocked(match func(Session) error) []closedRequest {
	var closed []closedRequest
	for live := range s.live {
		if reason := match(live.session); reason != nil {
			closed = append(closed, closedRequest{
				live:        live,
				reason:      reason,
				closeStream: live.beginEnd(reason),
			})
			delete(s.live, live)
		}
	}
	return closed
}

func finishClosedRequests(closed []closedRequest) {
	for _, entry := range closed {
		if entry.closeStream != nil {
			entry.closeStream(streamClose(entry.reason))
		}
		entry.live.cancel(entry.reason)
	}
}

func (s *Sessions) renewTunnelRequests(ctx context.Context, session Session, now time.Time) {
	tunnel, ok := ctx.Value(tunnelLifetimeKey{}).(*tunnelLifetime)
	if !ok || tunnel == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for live := range s.live {
		prior := live.session
		if live.tunnel == tunnel && prior.DeviceID == session.DeviceID && prior.JKT == session.JKT &&
			prior.Route == session.Route && slices.Equal(prior.Scopes, session.Scopes) &&
			s.admission.check(prior, now) == nil {
			live.session = session
		}
	}
}

func (r *liveRequest) beginEnd(reason error) func(int, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reason = reason
	closeStream := r.onClose
	r.onClose = nil
	return closeStream
}

func (r *liveRequest) closedReason() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reason
}

func streamClose(err error) (int, string) {
	if errors.Is(err, ErrEntitlement) || errors.Is(err, ErrPlanRequired) {
		return 4402, DescribeError(err).Code
	}
	if errors.Is(err, ErrSessionExpired) {
		return 4401, ErrSessionExpired.Code
	}
	if errors.Is(err, ErrAccessUnconfirmed) {
		return 4503, ErrAccessUnconfirmed.Code
	}
	return 4503, "device_revoked"
}
