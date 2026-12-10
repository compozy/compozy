package remotehost

import (
	"context"

	"github.com/compozy/compozy/internal/remoteproto"
)

// SignMoveDecision uses the linked computer key without exposing the private
// key to the move journal or keeping a second copy in the session manager.
func (h *Host) SignMoveDecision(ctx context.Context, decision remoteproto.SignedDecision) (string, error) {
	identity, err := h.store.RemoteIdentity(ctx)
	if err != nil {
		return "", err
	}
	if identity.ComputerID == "" || identity.ComputerKeyRef == "" ||
		identity.ComputerID != decision.Source.ComputerID || identity.AccountID != decision.AccountID {
		return "", ErrNotLinked
	}
	key, err := loadSigningKey(h.account, identity.ComputerKeyRef, false)
	if err != nil {
		return "", err
	}
	defer clear(key)
	if decision.IssuedAt == 0 {
		decision.IssuedAt = h.opts.Now().Unix()
	}
	return remoteproto.SignMoveDecision(key, decision)
}

func (h *Host) retireMoveKey(ctx context.Context, identity Identity, retire func() error) error {
	if h.opts.MoveKeyRetirement != nil {
		return h.opts.MoveKeyRetirement(ctx, identity.ComputerID, retire)
	}
	return retire()
}

func (h *Host) MoveSigningKeyID(ctx context.Context, computer, account string) (string, error) {
	identity, err := h.store.RemoteIdentity(ctx)
	if err != nil {
		return "", err
	}
	if identity.ComputerID == "" || identity.ComputerKeyRef == "" ||
		string(identity.ComputerID) != computer || identity.AccountID != account {
		return "", ErrNotLinked
	}
	key, err := loadSigningKey(h.account, identity.ComputerKeyRef, false)
	if err != nil {
		return "", err
	}
	defer clear(key)
	jwk, err := remoteproto.NewPublicJWK(key.Public())
	if err != nil {
		return "", err
	}
	return jwk.Thumbprint()
}
