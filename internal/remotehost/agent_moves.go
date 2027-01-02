package remotehost

import (
	"context"
	"crypto/ed25519"
	"errors"
	"net/http"

	"github.com/compozy/compozy/internal/cloudclient"
	"github.com/compozy/compozy/internal/instancemove"
	"github.com/compozy/compozy/internal/remoteproto"
)

// AgentMoveCloud keeps the linked computer key inside the host. Decision reads
// deliberately use only the move reference and still work after unlink.
type AgentMoveCloud struct {
	Host   *Host
	Client *cloudclient.Client
}

func (m AgentMoveCloud) ReadAgentMove(
	ctx context.Context,
	ref remoteproto.AgentMoveRef,
) (remoteproto.AgentMoveDecision, error) {
	d, err := m.Client.ReadAgentMove(ctx, ref)
	if f, ok := errors.AsType[*cloudclient.Failure](err); ok {
		switch f.Status {
		case http.StatusUnauthorized:
			return d, instancemove.ErrMissing
		case http.StatusNotFound:
			return d, &instancemove.Refusal{Code: instancemove.Unsupported}
		}
	}
	return d, err
}

func (m AgentMoveCloud) key(ctx context.Context, account string) (remoteproto.ComputerID, ed25519.PrivateKey, error) {
	identity, err := m.Host.store.RemoteIdentity(ctx)
	if err != nil {
		return "", nil, err
	}
	if identity.AccountID != account || identity.ComputerID == "" || identity.ComputerKeyRef == "" {
		return "", nil, ErrNotLinked
	}
	key, err := loadSigningKey(m.Host.account, identity.ComputerKeyRef, false)
	return identity.ComputerID, key, err
}

func (m AgentMoveCloud) Sign(ctx context.Context, p remoteproto.AgentMoveProof) (string, error) {
	id, key, err := m.key(ctx, p.AccountID)
	if err != nil {
		return "", err
	}
	defer clear(key)
	if p.SourceComputerID != id {
		return "", ErrNotLinked
	}
	return remoteproto.SignAgentMoveProof(key, p)
}

func (m AgentMoveCloud) Change(
	ctx context.Context,
	op string,
	r remoteproto.AgentMoveRequest,
) (remoteproto.AgentMoveDecision, error) {
	var d remoteproto.AgentMoveDecision
	id, key, err := m.key(ctx, r.AccountID)
	if err != nil {
		return d, err
	}
	defer clear(key)
	if (op == remoteproto.AgentMovePreflight || op == remoteproto.AgentMoveReserve) && r.SourceComputerID != id {
		return d, ErrNotLinked
	}
	switch op {
	case remoteproto.AgentMovePreflight:
		d, err = m.Client.PreflightAgentMove(ctx, id, key, r)
	case remoteproto.AgentMoveReserve:
		d, err = m.Client.ReserveAgentMove(ctx, id, key, r)
	case remoteproto.AgentMoveConfirm:
		d, err = m.Client.ConfirmAgentMove(ctx, id, key, r.AgentMoveRef, r.Proof)
	case remoteproto.AgentMoveRelease:
		d, err = m.Client.ReleaseAgentMove(ctx, id, key, r)
	case remoteproto.AgentMoveActivate:
		d, err = m.Client.ActivateAgentMove(ctx, id, key, r.AgentMoveRef)
	case remoteproto.AgentMoveRestore:
		err = m.Host.account.UseDevice(ctx, func(ctx context.Context, device cloudclient.Credentials) error {
			var failure error
			d, failure = m.Client.RestoreAgentMove(ctx, id, key, device, r)
			return failure
		})
	default:
		return d, remoteproto.ErrMoveDecisionInvalid
	}
	return d, moveChangeError(op, err)
}

func moveChangeError(op string, err error) error {
	if f, ok := errors.AsType[*cloudclient.Failure](err); ok && !f.Temporary() {
		code := f.Code
		switch {
		case f.Status == http.StatusNotFound:
			code = instancemove.Unsupported
		case code == computerNotOwnedCode &&
			(op == remoteproto.AgentMoveReserve || op == remoteproto.AgentMovePreflight):
			code = instancemove.Unavailable
		case code == instancemove.Lost, code == instancemove.InProgress:
		case code == planRequiredCode:
			code = "move_requires_pro"
		default:
			code = instancemove.Invalid
		}
		err = &instancemove.Refusal{
			Code:         code,
			ComputerID:   string(f.OwnerComputerID),
			ComputerName: f.OwnerComputerName,
		}
	}
	return err
}
