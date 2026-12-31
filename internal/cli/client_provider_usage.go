package cli

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
)

type ProviderUsageListOptions struct {
	ShowAccounts bool
}

type ProviderUsageClient interface {
	ListProviderUsage(context.Context, string, ProviderUsageListOptions) (contract.ProviderUsageEnvelope, error)
	RefreshProviderUsage(context.Context, contract.ProviderUsageRefreshRequest) (contract.ProviderUsageEnvelope, error)
}

func (c *daemonClient) ListProviderUsage(
	ctx context.Context, provider string, options ProviderUsageListOptions,
) (contract.ProviderUsageEnvelope, error) {
	path := "/api/provider-usage"
	if provider != "" {
		path += "/providers/" + url.PathEscape(provider)
	}
	var query url.Values
	if options.ShowAccounts {
		query = url.Values{"account_names": {"full"}}
	}
	var result contract.ProviderUsageEnvelope
	err := c.doJSON(ctx, http.MethodGet, path, query, nil, &result)
	return result, err
}

func (c *daemonClient) RefreshProviderUsage(
	ctx context.Context, request contract.ProviderUsageRefreshRequest,
) (contract.ProviderUsageEnvelope, error) {
	if request.Profile == "" {
		request.Profile = profileQueryValues(ctx, nil).Get("profile")
	}
	var wait time.Duration
	if request.WaitMS != nil {
		wait = time.Duration(*request.WaitMS) * time.Millisecond
	}
	var result contract.ProviderUsageEnvelope
	err := c.doJSONWithWait(ctx, wait, http.MethodPost, "/api/provider-usage/refresh", nil, request, &result)
	return result, err
}
