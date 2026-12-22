// SPDX-License-Identifier: FSL-1.1-MIT

package auth

import (
	"context"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/remoteproto"
)

const (
	refreshAAD        = "compozy-refresh-v1"
	refreshPrefix     = "rfr_"
	refreshRetryGrace = 2 * time.Minute
)

type DeviceProof struct {
	Token, Proof, Method, Path string
	RotationID                 string
}

func RequestDeviceProof(r *http.Request) DeviceProof {
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "DPoP") && !strings.EqualFold(scheme, "Bearer") {
		token = ""
	}
	return DeviceProof{
		Token: token, Proof: r.Header.Get("DPoP"), Method: r.Method, Path: r.URL.EscapedPath(),
	}
}

type DevicePrincipal struct {
	AccountID string
	DeviceID  remoteproto.DeviceID
	JKT       string
	Admin     bool
	SessionID string `json:"-"`
	Kind      remoteproto.DeviceKind
}

func (s *Service) AuthenticateDevice(r *http.Request) (DevicePrincipal, error) {
	credentials := RequestDeviceProof(r)
	if IsAccountTokenCredential(credentials.Token) {
		return DevicePrincipal{}, errAccountTokenLocalOnly
	}
	if credentials.Token == "" || len(credentials.Token) > 4096 {
		return DevicePrincipal{}, errSessionInvalid
	}
	ctx, now := r.Context(), s.now()
	claims, err := s.access.VerifyDeviceAccess(ctx, credentials.Token, now)
	if err != nil {
		return DevicePrincipal{}, errSessionInvalid
	}
	session, err := s.db.ReadDeviceSession(ctx, claims.SessionID, claims.AccountID)
	if errors.Is(err, store.ErrAuthNotFound) {
		return DevicePrincipal{}, errSessionInvalid
	}
	if err != nil {
		return DevicePrincipal{}, err
	}
	if session.DeviceID != string(claims.DeviceID) || session.JKT != claims.Cnf.JKT {
		return DevicePrincipal{}, errSessionInvalid
	}
	if err := s.verifyDeviceProof(ctx, credentials, session.JKT, credentials.Token, now); err != nil {
		return DevicePrincipal{}, err
	}
	if err := requireActive(store.AuthAccount{State: session.AccountState}); err != nil {
		return DevicePrincipal{}, err
	}
	if session.DeviceRevoked || session.KeyState == store.KeyRevoked {
		return DevicePrincipal{}, errDeviceRevoked
	}
	if err := validSession(session); err != nil {
		return DevicePrincipal{}, err
	}
	return DevicePrincipal{
		AccountID: session.AccountID,
		DeviceID:  claims.DeviceID,
		JKT:       session.JKT,
		Admin:     session.Admin,
		SessionID: session.ID,
		Kind:      remoteproto.DeviceKind(session.DeviceKind),
	}, nil
}

func (s *Service) verifyDeviceProof(
	ctx context.Context, credentials DeviceProof, jkt, access string, now time.Time,
) error {
	raw, err := s.proofs.VerifyDPoP(credentials.Proof, remoteproto.DPoPBinding{
		Method: credentials.Method, URL: s.issuer + credentials.Path, JKT: jkt, Credential: access,
	}, now)
	if errors.Is(err, remoteproto.ErrDPoPReplayed) {
		return errReplayedProof
	}
	if err != nil {
		return errInvalidProof
	}
	err = s.db.RememberDeviceProof(ctx, jkt, raw.JTI, now)
	if errors.Is(err, store.ErrAuthNotFound) {
		return errReplayedProof
	}
	return err
}

type refreshSession struct {
	SessionID string `json:"sid"`
	AccountID string `json:"account_id"`
	JKT       string `json:"jkt"`
}

func (s *Service) issueTokens(d store.AuthDeviceSession, now time.Time) (remoteproto.DeviceSessionTokens, error) {
	var tokens remoteproto.DeviceSessionTokens
	var err error
	tokens.AccessToken, err = s.issueAccessToken(d, now)
	if err != nil {
		return tokens, err
	}
	claims, err := marshalRefreshSession(d)
	if err != nil {
		return tokens, err
	}
	// The sealed account and key locator still authenticates after the session's account is deleted.
	// #nosec G407 -- NewGCMWithRandomNonce generates and prepends the nonce.
	sealed := s.seal.Seal(nil, nil, claims, []byte(refreshAAD))
	tokens.RefreshToken = encodeRefresh(sealed)
	return tokens, nil
}

func (s *Service) issueAccessToken(d store.AuthDeviceSession, now time.Time) (string, error) {
	token, err := s.signer.SignDeviceAccess(remoteproto.DeviceAccessClaims{
		Issuer: s.issuer, AccountID: d.AccountID, SessionID: d.ID, DeviceID: remoteproto.DeviceID(d.DeviceID),
		Cnf: remoteproto.Confirmation{JKT: d.JKT}, IssuedAt: now.Unix(), JTI: Secret(),
		ExpiresAt: now.Add(remoteproto.DeviceAccessTTL).Unix(),
	})
	if err != nil {
		return "", fmt.Errorf("sign device access token: %w", err)
	}
	return token, nil
}

func marshalRefreshSession(d store.AuthDeviceSession) ([]byte, error) {
	claims, err := json.Marshal(refreshSession{SessionID: d.ID, AccountID: d.AccountID, JKT: d.JKT})
	if err != nil {
		return nil, fmt.Errorf("marshal refresh session: %w", err)
	}
	return claims, nil
}

func encodeRefresh(sealed []byte) string {
	return refreshPrefix + base64.RawURLEncoding.EncodeToString(sealed)
}

// Keep the predecessor derivation identical on old and new cloud replicas.
func (s *Service) refreshSuccessor(d store.AuthDeviceSession, predecessorHash []byte) (string, error) {
	claims, err := marshalRefreshSession(d)
	if err != nil {
		return "", err
	}
	info := fmt.Sprintf("%s:%d:%s", refreshAAD, d.SecurityEpoch, claims)
	nonce, err := hkdf.Key(sha256.New, s.refreshNonceKey, predecessorHash, info, s.refreshSeal.NonceSize())
	if err != nil {
		return "", fmt.Errorf("derive refresh successor nonce: %w", err)
	}
	// #nosec G407 -- The keyed nonce binds the predecessor, epoch and exact plaintext for deterministic retries.
	sealed := s.refreshSeal.Seal(nil, nonce, claims, []byte(refreshAAD))
	return encodeRefresh(append(nonce, sealed...)), nil
}

func (s *Service) parseRefresh(raw string) (refreshSession, error) {
	var claims refreshSession
	value, ok := strings.CutPrefix(raw, refreshPrefix)
	if !ok || len(value) > 2048 || strings.ContainsAny(value, "\r\n") {
		return claims, errSessionInvalid
	}
	sealed, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if err != nil {
		return claims, errSessionInvalid
	}
	data, err := s.seal.Open(nil, nil, sealed, []byte(refreshAAD))
	if err != nil || json.Unmarshal(data, &claims) != nil || claims.AccountID == "" || claims.SessionID == "" ||
		!ValidSecret(claims.JKT) {
		return refreshSession{}, errSessionInvalid
	}
	return claims, nil
}

func validCredential(token, prefix string) bool {
	secret, ok := strings.CutPrefix(token, prefix)
	return ok && ValidSecret(secret)
}

func (s *Service) Refresh(ctx context.Context, proof DeviceProof) (remoteproto.DeviceSessionTokens, error) {
	var tokens remoteproto.DeviceSessionTokens
	if proof.RotationID != "" && !ValidSecret(proof.RotationID) {
		return tokens, ErrInvalidRequest
	}
	err := s.withRefresh(
		ctx,
		proof,
		func(q *store.Queries, d store.AuthDeviceSession, now time.Time, retry string) error {
			var err error
			tokens.AccessToken, err = s.issueAccessToken(d, now)
			if err != nil {
				return err
			}
			if retry != "" {
				tokens.RefreshToken = retry
				return nil
			}
			tokens.RefreshToken, err = s.refreshSuccessor(d, d.RefreshHash)
			if err != nil {
				return err
			}
			var operationHash []byte
			if proof.RotationID != "" {
				operationHash = hashSecret(proof.RotationID)
			}
			if err := q.RotateAuthDeviceSession(
				ctx,
				d,
				hashSecret(tokens.RefreshToken),
				operationHash,
				now,
			); err != nil {
				return err
			}
			if err := touchDeviceActivity(ctx, q, d, now); err != nil {
				return err
			}
			return sessionEvent(ctx, q, d, "device_session_refreshed", now)
		},
	)
	return tokens, err
}

func (s *Service) Logout(ctx context.Context, proof DeviceProof) error {
	err := s.withRefresh(ctx, proof, func(q *store.Queries, d store.AuthDeviceSession, now time.Time, _ string) error {
		if err := q.RevokeDeviceSessions(ctx, d.DeviceID, now); err != nil {
			return err
		}
		if err := q.SignOutDevicePush(ctx, d.AccountID, remoteproto.DeviceID(d.DeviceID), now); err != nil {
			return err
		}
		return sessionEvent(ctx, q, d, "device_session_signed_out", now)
	})
	if f, ok := errors.AsType[*Failure](err); ok && f.Reason == errAccountSuspended.Code {
		return errAccountSuspended
	}
	return err
}

type sessionWrite func(q *store.Queries, session store.AuthDeviceSession, now time.Time, retry string) error

func (s *Service) withRefresh(ctx context.Context, proof DeviceProof, write sessionWrite) error {
	claims, err := s.parseRefresh(proof.Token)
	if err != nil {
		return err
	}
	if err := s.verifyDeviceProof(ctx, proof, claims.JKT, "", s.now()); err != nil {
		return err
	}
	var reused bool
	err = s.db.Transaction(ctx, func(q *store.Queries) error {
		if err := lockRefreshAccount(ctx, q, claims.AccountID); err != nil {
			return err
		}
		d, err := q.ReadDeviceSession(ctx, claims.SessionID, claims.AccountID)
		if errors.Is(err, store.ErrAuthNotFound) {
			return errSessionInvalid
		}
		if err != nil {
			return err
		}
		if d.JKT != claims.JKT {
			return errSessionInvalid
		}
		if err := validSession(d); err != nil {
			return err
		}
		now := s.now()
		var retry string
		if presented := hashSecret(proof.Token); !equalHash(d.RefreshHash, presented) {
			retry, err = s.retryRefresh(ctx, q, d, presented, proof.RotationID, now)
			if err != nil {
				return err
			}
			if retry == "" {
				reused = true
				return revokeReusedRefresh(ctx, q, d, now)
			}
		}
		if err := s.writeLimit(d.AccountID); err != nil {
			return err
		}
		return write(q, d, now, retry)
	})
	if err == nil && reused {
		return errSessionInvalid
	}
	return err
}

func (s *Service) retryRefresh(
	ctx context.Context,
	q *store.Queries,
	d store.AuthDeviceSession,
	presented []byte,
	rotationID string,
	now time.Time,
) (string, error) {
	if d.RotatedAt.IsZero() {
		return "", nil
	}
	// Logout and legacy clients can prove the immediate predecessor during the original grace period.
	allowed := now.Before(d.RotatedAt.Add(refreshRetryGrace))
	if rotationID != "" {
		rotation, err := q.ReadRefreshRotation(ctx, d)
		switch {
		case err == nil:
			if !equalHash(rotation.OperationHash, hashSecret(rotationID)) {
				return "", nil
			}
			// Another device can advance the account epoch without revoking this session.
			// Use the recorded epoch only to reproduce the current successor after fresh proof.
			d.SecurityEpoch = rotation.SecurityEpoch
			allowed = true
		case !errors.Is(err, store.ErrAuthNotFound):
			return "", fmt.Errorf("read the device refresh operation: %w", err)
		}
	}
	if !allowed {
		return "", nil
	}
	successor, err := s.refreshSuccessor(d, presented)
	if err != nil || !equalHash(d.RefreshHash, hashSecret(successor)) {
		return "", err
	}
	return successor, nil
}

func revokeReusedRefresh(ctx context.Context, q *store.Queries, d store.AuthDeviceSession, now time.Time) error {
	if err := q.RevokeDeviceSessions(ctx, d.DeviceID, now); err != nil {
		return fmt.Errorf("revoke device sessions after refresh reuse: %w", err)
	}
	if err := q.SignOutDevicePush(ctx, d.AccountID, remoteproto.DeviceID(d.DeviceID), now); err != nil {
		return fmt.Errorf("delete push rows after refresh reuse: %w", err)
	}
	if err := q.AppendSecurityEvent(ctx, store.SecurityEvent{
		AccountID: d.AccountID, Actor: accountActorPrefix + d.DeviceID, At: now, Type: "device_session_revoked",
		Details: map[string]any{deviceIDDetail: d.DeviceID, "session_id": d.ID, reasonDetail: "refresh_reuse"},
	}); err != nil {
		return fmt.Errorf("record refresh reuse: %w", err)
	}
	return nil
}

func lockRefreshAccount(ctx context.Context, q *store.Queries, accountID string) error {
	account, err := q.LockAuthAccount(ctx, accountID)
	if errors.Is(err, store.ErrAuthNotFound) {
		deleted, err := q.AuthAccountDeleted(ctx, accountID)
		if err != nil {
			return err
		}
		if deleted {
			return reauth("account_deleted")
		}
		return errSessionInvalid
	}
	if err != nil {
		return err
	}
	return validSession(store.AuthDeviceSession{AccountState: account.State, KeyState: store.KeyActive})
}

func validSession(d store.AuthDeviceSession) error {
	switch {
	case d.AccountState == stateSuspended:
		return reauth(errAccountSuspended.Code)
	case d.AccountState == stateDeleting:
		return reauth("account_deleted")
	case d.DeviceRevoked || d.KeyState == store.KeyRevoked:
		return reauth(errDeviceRevoked.Code)
	case d.AccountState != stateActive || d.KeyState != store.KeyActive || d.Revoked:
		return errSessionInvalid
	default:
		return nil
	}
}

func touchDeviceActivity(ctx context.Context, q *store.Queries, d store.AuthDeviceSession, now time.Time) error {
	if err := q.AdvanceDeviceActivity(ctx, d.DeviceID, now); err != nil {
		return err
	}
	return q.AdvanceAccountActivity(ctx, d.AccountID, now)
}

func sessionEvent(ctx context.Context, q *store.Queries, d store.AuthDeviceSession, event string, now time.Time) error {
	return q.AppendSecurityEvent(ctx, store.SecurityEvent{
		AccountID: d.AccountID, Actor: accountActorPrefix + d.DeviceID, At: now, Type: event,
		Details: map[string]any{deviceIDDetail: d.DeviceID},
	})
}
