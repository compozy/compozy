package cli

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
)

// ProviderAdapterClient reads and changes the managed ACP adapter of a provider.
type ProviderAdapterClient interface {
	GetProvider(ctx context.Context, provider string) (contract.ProviderSummaryPayload, error)
	ChangeProviderAdapter(ctx context.Context, provider, action string) (contract.ProviderAdapterResponse, error)
}

func (c *daemonClient) GetProvider(ctx context.Context, provider string) (contract.ProviderSummaryPayload, error) {
	var response contract.ProviderSummaryPayload
	err := c.doJSON(ctx, http.MethodGet, providerPath(provider), nil, nil, &response)
	return response, err
}

func (c *daemonClient) ChangeProviderAdapter(
	ctx context.Context, provider, action string,
) (contract.ProviderAdapterResponse, error) {
	var response contract.ProviderAdapterResponse
	err := c.doJSON(ctx, http.MethodPost, providerPath(provider)+"/adapter/"+action, nil, nil, &response)
	return response, err
}

func providerPath(provider string) string {
	return "/api/providers/" + url.PathEscape(strings.TrimSpace(provider))
}
