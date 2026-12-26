package cloudclient

import (
	"context"
	"crypto/ed25519"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

// RelayPush posts one computer notification. The cloud answers with the stored state per phone.
func (c *Client) RelayPush(
	ctx context.Context, id remoteproto.ComputerID, key ed25519.PrivateKey, request remoteproto.PushRelayRequest,
) (remoteproto.PushRelayResult, error) {
	var result remoteproto.PushRelayResult
	path := computerPath(id) + "/notifications"
	err := c.computerJSON(ctx, http.MethodPost, path, request, &result, Credentials{}, key)
	// Remove in v0.8.21. The v0.8.19 relay rejects expires_at before it accepts a notification.
	// Keep explicit request deadlines and use the relay default only for a standard delivery window.
	if failure, ok := errors.AsType[*Failure](err); ok && failure.Status == http.StatusBadRequest &&
		failure.Code == "invalid_request" && request.Kind != remoteproto.PushKindReminder &&
		request.ExpiresAt.Equal(time.UnixMilli(request.Seq).Add(remoteproto.PushDeliveryLifetime)) {
		request.ExpiresAt = time.Time{}
		err = c.computerJSON(ctx, http.MethodPost, path, request, &result, Credentials{}, key)
	}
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
