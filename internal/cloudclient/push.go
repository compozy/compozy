package cloudclient

import (
	"context"
	"crypto/ed25519"
	"net/http"
	"net/url"

	"github.com/compozy/compozy/internal/remoteproto"
)

// RelayPush posts one computer notification. The cloud answers with the stored state per phone.
func (c *Client) RelayPush(
	ctx context.Context, id remoteproto.ComputerID, key ed25519.PrivateKey, request remoteproto.PushRelayRequest,
) (remoteproto.PushRelayResult, error) {
	var result remoteproto.PushRelayResult
	path := computerPath(id) + "/notifications"
	err := c.computerJSON(ctx, http.MethodPost, path, request, &result, Credentials{}, key)
	return result, err
}

// PushOutcome reads the per-phone delivery state of one event of this computer.
func (c *Client) PushOutcome(
	ctx context.Context, id remoteproto.ComputerID, key ed25519.PrivateKey, eventID string,
) (remoteproto.PushOutcome, error) {
	var outcome remoteproto.PushOutcome
	err := c.computerJSON(ctx, http.MethodGet, computerPath(id)+"/notifications/"+url.PathEscape(eventID), nil,
		&outcome, Credentials{}, key)
	return outcome, err
}
