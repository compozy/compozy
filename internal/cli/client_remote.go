package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
)

type remoteCommandClient interface {
	accountCommandClient
	RemoteStatus(context.Context) (contract.RemoteStatusResponse, error)
	PatchRemoteStatus(context.Context, contract.RemotePatchRequest) (contract.RemoteStatusResponse, error)
	LinkRemote(context.Context, contract.RemoteLinkRequest) (contract.RemoteLinkResponse, error)
	UnlinkRemote(context.Context) error
	RemoteDevices(context.Context) (contract.RemoteDevicesResponse, error)
	PatchRemoteDevice(context.Context, string, contract.RemoteDevicePatchRequest) (contract.RemoteDeviceResponse, error)
	RevokeRemoteDevice(context.Context, string) error
	SendRemoteTestPush(context.Context, contract.RemotePushTestRequest) (contract.RemotePushTestResponse, error)
}

var _ remoteCommandClient = (*daemonClient)(nil)

func remoteClientFromDeps(deps commandDeps) (remoteCommandClient, error) {
	client, err := accountClientFromDeps(deps)
	if err != nil {
		return nil, err
	}
	remote, ok := client.(remoteCommandClient)
	if !ok {
		return nil, cliErrorf("daemon client does not support remote commands")
	}
	return remote, nil
}

func (c *daemonClient) RemoteStatus(ctx context.Context) (result contract.RemoteStatusResponse, err error) {
	err = c.doJSON(ctx, http.MethodGet, contract.RemotePath, nil, nil, &result)
	return result, err
}

func (c *daemonClient) PatchRemoteStatus(
	ctx context.Context, input contract.RemotePatchRequest,
) (result contract.RemoteStatusResponse, err error) {
	err = c.doJSON(ctx, http.MethodPatch, contract.RemotePath, nil, input, &result)
	return result, err
}

func (c *daemonClient) LinkRemote(
	ctx context.Context, input contract.RemoteLinkRequest,
) (result contract.RemoteLinkResponse, err error) {
	err = c.doJSON(ctx, http.MethodPost, contract.RemoteLinkPath, nil, input, &result)
	return result, err
}

func (c *daemonClient) UnlinkRemote(ctx context.Context) error {
	return c.doJSON(ctx, http.MethodDelete, contract.RemoteLinkPath, nil, nil, nil)
}

func (c *daemonClient) RemoteDevices(ctx context.Context) (result contract.RemoteDevicesResponse, err error) {
	err = c.doJSON(ctx, http.MethodGet, contract.RemoteDevicesPath, nil, nil, &result)
	return result, err
}

func (c *daemonClient) PatchRemoteDevice(
	ctx context.Context, id string, input contract.RemoteDevicePatchRequest,
) (result contract.RemoteDeviceResponse, err error) {
	err = c.doJSON(ctx, http.MethodPatch, contract.RemoteDevicesPath+"/"+url.PathEscape(id), nil, input, &result)
	return result, err
}

func (c *daemonClient) RevokeRemoteDevice(ctx context.Context, id string) error {
	return c.doJSON(ctx, http.MethodDelete, contract.RemoteDevicesPath+"/"+url.PathEscape(id), nil, nil, nil)
}

// SendRemoteTestPush waits for the daemon, which polls the push services for up to 10 seconds.
func (c *daemonClient) SendRemoteTestPush(
	ctx context.Context, input contract.RemotePushTestRequest,
) (result contract.RemotePushTestResponse, err error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	err = c.doJSONWithClient(
		ctx,
		http.MethodPost,
		contract.RemotePushTestPath,
		nil,
		input,
		&result,
		c.streamHTTPClient(),
	)
	if failure, ok := errors.AsType[*daemonAPIError](err); ok && pushTestCodes[failure.payload.Code] {
		return result, fmt.Errorf("%w (%s)", err, failure.payload.Code)
	}
	return result, err
}

// pushTestCodes are the errors that a test push prints with their code.
var pushTestCodes = map[string]bool{
	"push_no_recipients": true, "push_disabled": true, "push_route_off": true,
	"access_unconfirmed": true, "device_not_found": true, "cloud_unreachable": true,
}
