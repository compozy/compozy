package remotehost

import (
	"context"

	"github.com/compozy/compozy/internal/remoteproto"
)

const exportReply = "delegation-export-reply"

// Bind the reply to the signed request. A fresh request has a different proof even on a retry.
func (h *Host) SignExport(
	ctx context.Context,
	target remoteproto.ComputerID,
	request string,
	metadata []byte,
) (string, remoteproto.DeviceID, error) {
	token, err := h.SignDelegation(ctx, target, exportReply, request, metadata)
	return token, h.account.Status().Profile.Device.ID, err
}

func (h *Host) VerifyExport(
	ctx context.Context,
	peer remoteproto.ComputerID,
	device remoteproto.DeviceID,
	request, token string,
	metadata []byte,
) error {
	identity, err := h.store.RemoteIdentity(ctx)
	if err != nil {
		return err
	}
	binding := remoteproto.AgentCallBinding{
		AccountID:        identity.AccountID,
		TargetComputerID: identity.ComputerID,
		DeviceID:         device,
		CallDigest:       remoteproto.AgentCallDigest(exportReply, []byte(request), metadata),
	}
	parsed, err := remoteproto.ParseDelegation(token, binding, h.opts.Now())
	if err != nil {
		return ErrCallerInvalid
	}
	source, kid := parsed.KeyHint()
	if source != peer {
		return ErrCallerInvalid
	}
	computer, err := h.callerComputer(ctx, identity.AccountID, peer, kid)
	if err != nil {
		return err
	}
	_, err = parsed.Verify(computer.key, h.opts.Now())
	return err
}
