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
