package remotehost

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

// Invariant: validateCommit serializes behind in-flight security transitions and re-evaluates
// caller authorization against the committed snapshot, failing closed on revocation or failed
// reconciliation without falsely revoking still-authorized callers.
// Owning layer: remotehost Sessions commit fence (unexported validateCommit / commitError).
func TestSessionsValidateCommit(t *testing.T) {
	t.Parallel()

	t.Run("Should serialize validateCommit behind an in-flight benign epoch reconciliation", func(t *testing.T) {
		t.Parallel()
		sessions, storage, now, snapshot := newValidateCommitFixture(t)
		adminCtx, releaseAdmin := beginValidateRequest(
			t,
			sessions,
			storage,
			now,
			"dev_admin",
			snapshot.Devices[0].JKTs[0],
			remoteproto.ScopeAdmin,
			remoteproto.ScopeSessions,
		)
		defer releaseAdmin()
		memberCtx, releaseMember := beginValidateRequest(
			t,
			sessions,
			storage,
			now,
			"dev_member",
			snapshot.Devices[1].JKTs[0],
			remoteproto.ScopeSessions,
			remoteproto.ScopeTerminal,
		)
		defer releaseMember()

		entered := make(chan struct{})
		releaseWrite := make(chan struct{})
		var enterOnce, releaseOnce sync.Once
		unblock := func() {
			storage.setBeforeWrite(nil)
			releaseOnce.Do(func() { close(releaseWrite) })
		}
		storage.setBeforeWrite(func(ctx context.Context) error {
			enterOnce.Do(func() { close(entered) })
			select {
			case <-releaseWrite:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})

		data, err := json.Marshal(remoteproto.ScopesChanged{
			DeviceID: "dev_member",
			Scopes:   []remoteproto.Scope{remoteproto.ScopeSessions},
		})
		if err != nil {
			t.Fatalf("marshal scopes delta: %v", err)
		}
		msg := remoteproto.ControlMessage{
			Type:          remoteproto.ControlScopesChanged,
			SecurityEpoch: snapshot.SecurityEpoch + 1,
			Data:          data,
		}

		applyErr := make(chan error, 1)
		var wg sync.WaitGroup
		defer wg.Wait()
		defer unblock()
		wg.Go(func() {
			changed, request, err := sessions.ApplyIncremental(t.Context(), msg)
			if err == nil && (!changed || request != nil) {
				err = errors.New("incremental scope change did not apply")
			}
			applyErr <- err
		})

		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			t.Fatal("reconcileSnapshot did not pause at write boundary")
		}

		sessions.mu.RLock()
		blocked := sessions.admission.blocked
		hasPending := sessions.admission.pending != nil
		sessions.mu.RUnlock()
		if !blocked || !hasPending {
			t.Fatalf("in-flight admission state = (blocked=%t, pending=%t), want (true, true)", blocked, hasPending)
		}

		adminStarted := make(chan struct{})
		memberStarted := make(chan struct{})
		adminErr := make(chan error, 1)
		memberErr := make(chan error, 1)
		wg.Go(func() {
			close(adminStarted)
			adminErr <- sessions.validateCommit(adminCtx)
		})
		wg.Go(func() {
			close(memberStarted)
			memberErr <- sessions.validateCommit(memberCtx)
		})
		<-adminStarted
		<-memberStarted

		select {
		case err := <-adminErr:
			t.Fatalf("validateCommit(admin) completed before reconciliation released s.serial: %v", err)
		case err := <-memberErr:
			t.Fatalf("validateCommit(member) completed before reconciliation released s.serial: %v", err)
		case <-time.After(50 * time.Millisecond):
		}

		unblock()

		if err := <-applyErr; err != nil {
			t.Fatalf("ApplyIncremental() error = %v", err)
		}
		if err := <-adminErr; err != nil {
			t.Fatalf("validateCommit(admin) error = %v, want nil", err)
		}
		if err := <-memberErr; !errors.Is(err, ErrDeviceRevoked) {
			t.Fatalf("validateCommit(member) error = %v, want ErrDeviceRevoked", err)
		}
		if got := sessions.Snapshot().SecurityEpoch; got != snapshot.SecurityEpoch+1 {
			t.Fatalf("Snapshot().SecurityEpoch = %d, want %d", got, snapshot.SecurityEpoch+1)
		}
	})

	t.Run(
		"Should fail closed with snapshot pending when validateCommit runs after failed reconciliation",
		func(t *testing.T) {
			t.Parallel()
			sessions, storage, now, snapshot := newValidateCommitFixture(t)
			adminCtx, releaseAdmin := beginValidateRequest(
				t,
				sessions,
				storage,
				now,
				"dev_admin",
				snapshot.Devices[0].JKTs[0],
				remoteproto.ScopeAdmin,
				remoteproto.ScopeSessions,
			)
			defer releaseAdmin()
			memberCtx, releaseMember := beginValidateRequest(
				t,
				sessions,
				storage,
				now,
				"dev_member",
				snapshot.Devices[1].JKTs[0],
				remoteproto.ScopeSessions,
				remoteproto.ScopeTerminal,
			)
			defer releaseMember()

			entered := make(chan struct{})
			releaseWrite := make(chan struct{})
			var enterOnce, releaseOnce sync.Once
			writeErr := errors.New("injected snapshot write failure")
			unblock := func() {
				storage.setBeforeWrite(nil)
				releaseOnce.Do(func() { close(releaseWrite) })
			}
			storage.setBeforeWrite(func(ctx context.Context) error {
				enterOnce.Do(func() { close(entered) })
				select {
				case <-releaseWrite:
					return writeErr
				case <-ctx.Done():
					return ctx.Err()
				}
			})
			data, err := json.Marshal(remoteproto.ScopesChanged{
				DeviceID: "dev_member",
				Scopes:   []remoteproto.Scope{remoteproto.ScopeSessions},
			})
			if err != nil {
				t.Fatalf("marshal scopes delta: %v", err)
			}
			applyErr := make(chan error, 1)
			var wg sync.WaitGroup
			defer wg.Wait()
			defer unblock()
			wg.Go(func() {
				_, _, err := sessions.ApplyIncremental(t.Context(), remoteproto.ControlMessage{
					Type:          remoteproto.ControlScopesChanged,
					SecurityEpoch: snapshot.SecurityEpoch + 1,
					Data:          data,
				})
				applyErr <- err
			})

			select {
			case <-entered:
			case <-time.After(2 * time.Second):
				t.Fatal("reconcileSnapshot did not pause before failing")
			}

			// Without s.serial in validateCommit, admin would observe pending != nil and succeed
			// before the failing write clears pending.
			adminStarted := make(chan struct{})
			adminErr := make(chan error, 1)
			wg.Go(func() {
				close(adminStarted)
				adminErr <- sessions.validateCommit(adminCtx)
			})
			<-adminStarted
			select {
			case err := <-adminErr:
				t.Fatalf("validateCommit(admin) completed before failing reconciliation finished: %v", err)
			case <-time.After(50 * time.Millisecond):
			}

			unblock()
			if err := <-applyErr; !errors.Is(err, writeErr) {
				t.Fatalf("ApplyIncremental() error = %v, want %v", err, writeErr)
			}
			if err := <-adminErr; !errors.Is(err, ErrSnapshotPending) {
				t.Fatalf("validateCommit(admin) error = %v, want ErrSnapshotPending", err)
			}
			if err := sessions.validateCommit(memberCtx); !errors.Is(err, ErrDeviceRevoked) {
				t.Fatalf("validateCommit(member) error = %v, want ErrDeviceRevoked", err)
			}

			storage.setBeforeWrite(nil)
			snapshot.SecurityEpoch++
			snapshot.Devices[1].Scopes = []remoteproto.Scope{remoteproto.ScopeSessions}
			changed, err := sessions.ApplySnapshot(t.Context(), snapshot)
			if err != nil || !changed {
				t.Fatalf("ApplySnapshot() = (%t, %v), want (true, nil)", changed, err)
			}
			if err := sessions.validateCommit(adminCtx); err != nil {
				t.Fatalf("validateCommit(admin) after recovery error = %v, want nil", err)
			}
		})

	t.Run("Should reject validateCommit without a live request or after detachment", func(t *testing.T) {
		t.Parallel()
		sessions, storage, now, snapshot := newValidateCommitFixture(t)
		if err := sessions.validateCommit(t.Context()); !errors.Is(err, ErrDeviceRevoked) {
			t.Fatalf("validateCommit(bare ctx) error = %v, want ErrDeviceRevoked", err)
		}

		adminCtx, releaseAdmin := beginValidateRequest(
			t,
			sessions,
			storage,
			now,
			"dev_admin",
			snapshot.Devices[0].JKTs[0],
			remoteproto.ScopeAdmin,
			remoteproto.ScopeSessions,
		)
		live, ok := adminCtx.Value(requestKey{}).(*liveRequest)
		if !ok || live == nil {
			t.Fatal("missing liveRequest on BeginRequest context")
		}
		// Simulate the window after detaching from s.live before cancel fires.
		sessions.mu.Lock()
		live.beginEnd(ErrDeviceRevoked)
		delete(sessions.live, live)
		sessions.mu.Unlock()
		if err := sessions.validateCommit(adminCtx); !errors.Is(err, ErrDeviceRevoked) {
			t.Fatalf("validateCommit(detached) error = %v, want ErrDeviceRevoked", err)
		}
		releaseAdmin()
		if err := sessions.validateCommit(adminCtx); !errors.Is(err, context.Canceled) {
			t.Fatalf("validateCommit(released) error = %v, want context.Canceled", err)
		}

		postReqCtx, releasePost := beginValidateRequest(
			t,
			sessions,
			storage,
			now,
			"dev_admin",
			snapshot.Devices[0].JKTs[0],
			remoteproto.ScopeAdmin,
			remoteproto.ScopeSessions,
		)
		detachedCtx := context.WithoutCancel(postReqCtx)
		releasePost()
		if err := sessions.validateCommit(detachedCtx); err != nil {
			t.Fatalf("validateCommit(detached post-release) error = %v, want nil", err)
		}
		if _, err := sessions.RevokeDevice(t.Context(), "dev_admin"); err != nil {
			t.Fatalf("RevokeDevice(dev_admin) error = %v", err)
		}
		if err := sessions.validateCommit(detachedCtx); !errors.Is(err, ErrDeviceRevoked) {
			t.Fatalf("validateCommit(detached locally revoked) error = %v, want ErrDeviceRevoked", err)
		}

		memberReqCtx, releaseMemberPost := beginValidateRequest(
			t,
			sessions,
			storage,
			now,
			"dev_member",
			snapshot.Devices[1].JKTs[0],
			remoteproto.ScopeSessions,
			remoteproto.ScopeTerminal,
		)
		detachedMemberCtx := context.WithoutCancel(memberReqCtx)
		releaseMemberPost()

		dropData, err := json.Marshal(remoteproto.ScopesChanged{
			DeviceID: "dev_member",
			Scopes:   []remoteproto.Scope{remoteproto.ScopeSessions},
		})
		if err != nil {
			t.Fatalf("marshal scope drop: %v", err)
		}
		if changed, req, err := sessions.ApplyIncremental(t.Context(), remoteproto.ControlMessage{
			Type:          remoteproto.ControlScopesChanged,
			SecurityEpoch: snapshot.SecurityEpoch + 1,
			Data:          dropData,
		}); err != nil || !changed || req != nil {
			t.Fatalf("ApplyIncremental(drop) = (%t, %v, %v), want (true, nil, nil)", changed, req, err)
		}
		restoreData, err := json.Marshal(remoteproto.ScopesChanged{
			DeviceID: "dev_member",
			Scopes:   []remoteproto.Scope{remoteproto.ScopeSessions, remoteproto.ScopeTerminal},
		})
		if err != nil {
			t.Fatalf("marshal scope restore: %v", err)
		}
		if changed, req, err := sessions.ApplyIncremental(t.Context(), remoteproto.ControlMessage{
			Type:          remoteproto.ControlScopesChanged,
			SecurityEpoch: snapshot.SecurityEpoch + 2,
			Data:          restoreData,
		}); err != nil || !changed || req != nil {
			t.Fatalf("ApplyIncremental(restore) = (%t, %v, %v), want (true, nil, nil)", changed, req, err)
		}
		if err := sessions.validateCommit(detachedMemberCtx); !errors.Is(err, ErrDeviceRevoked) {
			t.Fatalf(
				"validateCommit(detached after drop+restore) error = %v, want ErrDeviceRevoked",
				err,
			)
		}
	})
}

func newValidateCommitFixture(t *testing.T) (*Sessions, *stubRemoteStore, time.Time, remoteproto.SecuritySnapshot) {
	t.Helper()
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	identity := Identity{
		ComputerID:      "cmp_fixture",
		AccountID:       "acc_fixture",
		LinkedAt:        now,
		TLSLeafNotAfter: now.Add(time.Hour),
	}
	snapshot := remoteproto.SecuritySnapshot{
		AccountID:     identity.AccountID,
		SecurityEpoch: 7,
		Linked:        true,
		Devices: []remoteproto.SnapshotDevice{
			{
				DeviceID: "dev_admin",
				JKTs:     []string{testStubJKT("dev_admin")},
				Kind:     remoteproto.DeviceKindDesktop,
				Admin:    true,
				Scopes:   remoteproto.DefaultScopesFor(remoteproto.DeviceKindDesktop, true),
			},
			{
				DeviceID: "dev_member",
				JKTs:     []string{testStubJKT("dev_member")},
				Kind:     remoteproto.DeviceKindDesktop,
				Admin:    false,
				Scopes:   remoteproto.DefaultScopesFor(remoteproto.DeviceKindDesktop, false),
			},
		},
	}
	storage := &stubRemoteStore{sessions: make(map[[32]byte]Session)}
	sessions, err := NewSessions(t.Context(), storage, identity, nil, SessionOptions{
		Now: func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewSessions() error = %v", err)
	}
	changed, err := sessions.ApplySnapshot(t.Context(), snapshot)
	if err != nil || !changed {
		t.Fatalf("ApplySnapshot() = (%t, %v), want (true, nil)", changed, err)
	}
	err = sessions.ApplyLease(t.Context(), remoteproto.EntitlementLease{
		ComputerID:    identity.ComputerID,
		AccountID:     identity.AccountID,
		Plan:          "free",
		Sequence:      1,
		AllowedRoutes: []remoteproto.RouteKind{remoteproto.RouteDirect, remoteproto.RouteSSH},
		ValidUntil:    now.Add(remoteproto.LeaseTTL).Unix(),
		SecurityEpoch: snapshot.SecurityEpoch,
	})
	if err != nil {
		t.Fatalf("ApplyLease() error = %v", err)
	}
	return sessions, storage, now, snapshot
}

func beginValidateRequest(
	t *testing.T,
	sessions *Sessions,
	storage *stubRemoteStore,
	now time.Time,
	deviceID remoteproto.DeviceID,
	jkt string,
	scopes ...remoteproto.Scope,
) (context.Context, func()) {
	t.Helper()
	hash := sha256.Sum256([]byte("session-" + string(deviceID)))
	sess := Session{
		ID:             "rs_" + string(deviceID),
		CredentialHash: hash,
		DeviceID:       deviceID,
		JKT:            jkt,
		Scopes:         scopes,
		Route:          remoteproto.RouteSSH,
		CreatedAt:      now,
		ExpiresAt:      now.Add(SessionTTL),
	}
	storage.putSession(sess)
	scopeSet := make(map[remoteproto.Scope]bool, len(scopes))
	for _, scope := range scopes {
		scopeSet[scope] = true
	}
	principal := Principal{
		DeviceID:  sess.DeviceID,
		SessionID: sess.ID,
		Scopes:    scopeSet,
		Route:     sess.Route,
		session:   sess,
	}
	ctx, release, err := sessions.BeginRequest(t.Context(), principal, true)
	if err != nil {
		t.Fatalf("BeginRequest(%s) error = %v", deviceID, err)
	}
	return ctx, release
}

func testStubJKT(label string) string {
	sum := sha256.Sum256([]byte(label))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

type stubRemoteStore struct {
	mu          sync.Mutex
	snapshot    remoteproto.SecuritySnapshot
	leaseSeq    uint64
	sessions    map[[32]byte]Session
	beforeWrite func(context.Context) error
}

func (s *stubRemoteStore) setBeforeWrite(fn func(context.Context) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.beforeWrite = fn
}

func (s *stubRemoteStore) putSession(session Session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[session.CredentialHash] = session
}

func (s *stubRemoteStore) RemoteIdentity(context.Context) (Identity, error) {
	return Identity{}, ErrMissing
}

func (s *stubRemoteStore) SaveRemoteIdentity(context.Context, Identity) error { return nil }

func (s *stubRemoteStore) UpdateRemoteLeaf(context.Context, remoteproto.ComputerID, time.Time) error {
	return nil
}

func (s *stubRemoteStore) UpdateRemoteName(context.Context, remoteproto.ComputerID, string) error {
	return nil
}

func (s *stubRemoteStore) RemoteSnapshot(context.Context, Identity) (remoteproto.SecuritySnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.snapshot.SecurityEpoch == 0 {
		return remoteproto.SecuritySnapshot{}, ErrMissing
	}
	return s.snapshot, nil
}

func (s *stubRemoteStore) RemoteLeaseSequence(context.Context) (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.leaseSeq, nil
}

func (s *stubRemoteStore) RemoteLastMint(context.Context) (remoteproto.SessionMinted, error) {
	return remoteproto.SessionMinted{}, nil
}

func (s *stubRemoteStore) RemoteSession(_ context.Context, hash [32]byte) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[hash]
	if !ok {
		return Session{}, ErrMissing
	}
	return session, nil
}

func (s *stubRemoteStore) RemoteGrantUsed(context.Context, string) (bool, error) { return false, nil }

func (s *stubRemoteStore) RemoteDeviceConnections(context.Context) (map[remoteproto.DeviceID]time.Time, error) {
	return map[remoteproto.DeviceID]time.Time{}, nil
}

func (s *stubRemoteStore) RemoteApprovals(context.Context) ([]Approval, error) { return nil, nil }

func (s *stubRemoteStore) RemoteApprovalByID(context.Context, string) (Approval, error) {
	return Approval{}, ErrMissing
}

func (s *stubRemoteStore) RemoteApproval(context.Context, remoteproto.DeviceID, string) (Approval, error) {
	return Approval{}, ErrMissing
}

func (s *stubRemoteStore) WriteRemote(ctx context.Context, run func(context.Context, Tx) error) error {
	s.mu.Lock()
	hook := s.beforeWrite
	s.mu.Unlock()
	if hook != nil {
		if err := hook(ctx); err != nil {
			return err
		}
	}
	return run(ctx, &stubRemoteTx{store: s})
}

type stubRemoteTx struct {
	store *stubRemoteStore
}

func (tx *stubRemoteTx) UseGrant(context.Context, string, time.Time) (bool, error) { return true, nil }

func (tx *stubRemoteTx) InsertSession(_ context.Context, session Session) error {
	tx.store.putSession(session)
	return nil
}

func (tx *stubRemoteTx) ActiveSessions(context.Context, time.Time) ([]Session, error) {
	tx.store.mu.Lock()
	defer tx.store.mu.Unlock()
	out := make([]Session, 0, len(tx.store.sessions))
	for _, session := range tx.store.sessions {
		if !session.Revoked {
			out = append(out, session)
		}
	}
	return out, nil
}

func (tx *stubRemoteTx) RevokeSession(_ context.Context, id string, _ time.Time) error {
	tx.store.mu.Lock()
	defer tx.store.mu.Unlock()
	for hash, session := range tx.store.sessions {
		if session.ID == id {
			session.Revoked = true
			tx.store.sessions[hash] = session
		}
	}
	return nil
}

func (tx *stubRemoteTx) Approval(context.Context, remoteproto.DeviceID, string) (Approval, error) {
	return Approval{}, ErrMissing
}

func (tx *stubRemoteTx) SetApproval(context.Context, Approval) error { return nil }

func (tx *stubRemoteTx) UseDecision(context.Context, string, time.Time) (bool, error) {
	return true, nil
}

func (tx *stubRemoteTx) SaveSnapshot(_ context.Context, snapshot remoteproto.SecuritySnapshot, _ time.Time) error {
	tx.store.mu.Lock()
	defer tx.store.mu.Unlock()
	tx.store.snapshot = snapshot
	return nil
}

func (tx *stubRemoteTx) AdvanceLeaseSequence(_ context.Context, _ remoteproto.ComputerID, seq uint64) error {
	tx.store.mu.Lock()
	defer tx.store.mu.Unlock()
	tx.store.leaseSeq = seq
	return nil
}

func (tx *stubRemoteTx) ClearLink(context.Context) error {
	tx.store.mu.Lock()
	defer tx.store.mu.Unlock()
	tx.store.snapshot.Linked = false
	return nil
}

func (tx *stubRemoteTx) Sweep(context.Context, time.Time) error { return nil }
