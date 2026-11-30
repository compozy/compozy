package cloudclient

import (
	"context"
	"crypto/ed25519"
	"net/http"

	"github.com/compozy/compozy/internal/remoteproto"
)

func (c *Client) RenameComputer(
	ctx context.Context,
	creds Credentials,
	id remoteproto.ComputerID,
	name string,
) (remoteproto.AccountComputer, error) {
	var result remoteproto.AccountComputer
	err := c.deviceJSON(ctx, creds, http.MethodPatch, computerPath(id), struct {
		Name string `json:"name"`
	}{name}, &result)
	return result, err
}

func (c *Client) RenameComputerWithKey(
	ctx context.Context,
	id remoteproto.ComputerID,
	key ed25519.PrivateKey,
	name string,
) (remoteproto.AccountComputer, error) {
	var result remoteproto.AccountComputer
	err := c.computerJSON(ctx, http.MethodPatch, computerPath(id), struct {
		Name string `json:"name"`
	}{name}, &result, Credentials{}, key)
	return result, err
}
