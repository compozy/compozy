package cloudclient

import (
	"context"
	"crypto/ed25519"
	"net/http"

	"github.com/compozy/compozy/internal/remoteproto"
)

func (c *Client) ReadAgentMove(
	ctx context.Context,
	ref remoteproto.AgentMoveRef,
) (remoteproto.AgentMoveDecision, error) {
	var result remoteproto.AgentMoveDecision
	err := c.json(ctx, http.MethodPost, "/v1/agent-instance-moves/read", ref, &result, "", nil, false)
	return result, err
}

func (c *Client) PreflightAgentMove(ctx context.Context, id remoteproto.ComputerID, key ed25519.PrivateKey,
	input remoteproto.AgentMoveRequest) (remoteproto.AgentMoveDecision, error) {
	return c.agentMove(ctx, id, key, Credentials{}, remoteproto.AgentMovePreflight, input)
}

func (c *Client) ReserveAgentMove(ctx context.Context, id remoteproto.ComputerID, key ed25519.PrivateKey,
	input remoteproto.AgentMoveRequest) (remoteproto.AgentMoveDecision, error) {
	return c.agentMove(ctx, id, key, Credentials{}, remoteproto.AgentMoveReserve, input)
}

func (c *Client) ConfirmAgentMove(ctx context.Context, id remoteproto.ComputerID, key ed25519.PrivateKey,
	ref remoteproto.AgentMoveRef, proof string) (remoteproto.AgentMoveDecision, error) {
	return c.agentMove(
		ctx,
		id,
		key,
		Credentials{},
		remoteproto.AgentMoveConfirm,
		remoteproto.AgentMoveRequest{AgentMoveRef: ref, Proof: proof},
	)
}

func (c *Client) ReleaseAgentMove(ctx context.Context, id remoteproto.ComputerID, key ed25519.PrivateKey,
	input remoteproto.AgentMoveRequest) (remoteproto.AgentMoveDecision, error) {
	return c.agentMove(ctx, id, key, Credentials{}, remoteproto.AgentMoveRelease, input)
}

func (c *Client) ActivateAgentMove(ctx context.Context, id remoteproto.ComputerID, key ed25519.PrivateKey,
	ref remoteproto.AgentMoveRef) (remoteproto.AgentMoveDecision, error) {
	return c.agentMove(
		ctx,
		id,
		key,
		Credentials{},
		remoteproto.AgentMoveActivate,
		remoteproto.AgentMoveRequest{AgentMoveRef: ref},
	)
}

func (c *Client) RestoreAgentMove(ctx context.Context, id remoteproto.ComputerID, key ed25519.PrivateKey,
	device Credentials, input remoteproto.AgentMoveRequest) (remoteproto.AgentMoveDecision, error) {
	return c.agentMove(ctx, id, key, device, remoteproto.AgentMoveRestore, input)
}

func (c *Client) agentMove(ctx context.Context, id remoteproto.ComputerID, key ed25519.PrivateKey,
	device Credentials, action string, input remoteproto.AgentMoveRequest) (remoteproto.AgentMoveDecision, error) {
	var result remoteproto.AgentMoveDecision
	path := computerPath(id) + "/agent-instance-moves/" + action
	err := c.computerJSON(ctx, http.MethodPost, path, input, &result, device, key)
	return result, err
}
