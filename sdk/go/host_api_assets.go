package compozysdk

import (
	"context"

	"github.com/compozy/compozy/sdk/go/contracts"
)

// HostAPIMethodAssetsRegister registers a scoped image asset.
const HostAPIMethodAssetsRegister = HostAPIMethod(contracts.HostAPIMethodAssetsRegister)

// RegisterAsset moves an image and optional thumbnail into the extension's scoped asset store.
func (h *HostAPI) RegisterAsset(
	ctx context.Context, params contracts.AssetsRegisterParams,
) (contracts.AssetsRegisterResult, error) {
	var result contracts.AssetsRegisterResult
	err := h.Request(ctx, HostAPIMethodAssetsRegister, params, &result)
	return result, err
}
