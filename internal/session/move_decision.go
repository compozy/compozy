package session

import (
	"context"

	"github.com/compozy/compozy/internal/remoteproto"
)

type MoveDecisionSigner func(context.Context, remoteproto.SignedDecision) (string, error)
type MoveDecisionVerifier func(string, remoteproto.JWK) (remoteproto.SignedDecision, error)

// SetMoveDecisionCrypto binds move decisions to the installation's linked computer identity.
func (m *Manager) SetMoveDecisionCrypto(signer MoveDecisionSigner, verifier MoveDecisionVerifier) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.moveDecisionSigner = signer
	m.moveDecisionVerifier = verifier
}

// SignMoveDecision signs with the linked source identity wired at daemon boot.
func (m *Manager) SignMoveDecision(ctx context.Context, decision remoteproto.SignedDecision) (string, error) {
	m.mu.RLock()
	signer := m.moveDecisionSigner
	m.mu.RUnlock()
	if signer == nil {
		return "", remoteproto.ErrMoveDecisionInvalid
	}
	return signer(ctx, decision)
}

// VerifyMoveDecision verifies against the peer public key bound to a prepare receipt.
func (m *Manager) VerifyMoveDecision(token string, key remoteproto.JWK) (remoteproto.SignedDecision, error) {
	m.mu.RLock()
	verifier := m.moveDecisionVerifier
	m.mu.RUnlock()
	if verifier == nil {
		return remoteproto.SignedDecision{}, remoteproto.ErrMoveDecisionInvalid
	}
	return verifier(token, key)
}
