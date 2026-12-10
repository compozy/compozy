package cli

import (
	"context"
	"net/http"
	"net/url"

	"github.com/compozy/compozy/internal/api/contract"
)

const extensionComponentsPath = "/api/extensions/components"

func (c *daemonClient) ListExtensionComponents(
	ctx context.Context, extension, workspace string,
) (contract.ExtensionComponentsResponse, error) {
	var response contract.ExtensionComponentsResponse
	query := url.Values{}
	if extension != "" {
		query.Set(extensionExtensionKey, extension)
	}
	if workspace != "" {
		query.Set(extensionWorkspaceQueryKey, workspace)
	}
	err := c.doJSON(ctx, http.MethodGet, extensionComponentsPath, query, nil, &response)
	return response, err
}

func (c *daemonClient) RenderExtensionComponent(
	ctx context.Context, req contract.RenderExtensionComponentRequest,
) (contract.RenderExtensionComponentResponse, error) {
	var response contract.RenderExtensionComponentResponse
	err := c.doJSON(ctx, http.MethodPost, extensionComponentsPath+"/render", nil, req, &response)
	return response, err
}
