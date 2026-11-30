package daemon

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type nativeRenameRequest struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type nativeComputerRenameResult struct {
	ID    remoteproto.ComputerID `json:"id"`
	Name  string                 `json:"name"`
	Local bool                   `json:"local"`
}

func decodeNativeRename(req toolspkg.CallRequest) (nativeRenameRequest, error) {
	var input nativeRenameRequest
	if err := json.Unmarshal(req.Input, &input); err != nil {
		return input, err
	}
	input.ID = strings.TrimSpace(input.ID)
	name, ok := remoteproto.NormalizeName(input.Name)
	if input.ID == "" || !ok {
		return input, nativeComputerToolError(req.ToolID, toolspkg.ErrorCodeInvalidInput,
			"Provide an id and a name of 1 to 128 bytes without control characters.", http.StatusBadRequest, nil)
	}
	input.Name = name
	return input, nil
}

func (n *daemonNativeTools) computerRename(
	ctx context.Context, _ toolspkg.Scope, req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	input, err := decodeNativeRename(req)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if input.ID == string(computers.LocalID) {
		if n.deps.Remote == nil {
			return toolspkg.ToolResult{}, nativeComputerToolError(req.ToolID, toolspkg.ErrorCodeUnavailable,
				"Remote access is unavailable on this computer.", http.StatusServiceUnavailable, nil)
		}
		status, err := n.deps.Remote.Patch(ctx, remotehost.Patch{Name: &input.Name})
		if err != nil {
			return toolspkg.ToolResult{}, err
		}
		return structuredResult(nativeComputerRenameResult{ID: status.ComputerID, Name: status.Name, Local: true},
			"Renamed this computer")
	}
	service := n.computersService()
	view, err := computers.ResolveReference(ctx, service.List, input.ID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	updated, err := service.Update(ctx, view.ID, store.ComputerPatch{Name: &input.Name})
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	return structuredResult(nativeComputerRenameResult{ID: updated.ID, Name: updated.Name}, "Renamed computer")
}

func (n *daemonNativeTools) accountDeviceList(
	ctx context.Context, _ toolspkg.Scope, _ toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	devices, err := n.deps.Account.Devices(ctx)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if devices == nil {
		devices = []remoteproto.AccountDevice{}
	}
	return structuredResult(contract.AccountDevicesResponse{Devices: devices}, "Listed account devices")
}

func (n *daemonNativeTools) accountDeviceRename(
	ctx context.Context, _ toolspkg.Scope, req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	input, err := decodeNativeRename(req)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	device, err := n.deps.Account.PatchDevice(ctx, input.ID, remoteproto.AccountDevicePatch{Name: &input.Name})
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	return structuredResult(device, "Renamed account device")
}
