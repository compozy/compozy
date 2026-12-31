package daemon

import (
	"context"
	"fmt"

	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/compozy/compozy/internal/providerproxy"
	"github.com/compozy/compozy/internal/providerusage"
)

type providerUsageProxyAdapter struct {
	service *providerproxy.Service
}

var (
	_ providerusage.ProxySource          = (*providerUsageProxyAdapter)(nil)
	_ providerusage.ProxyAgyModelsSource = (*providerUsageProxyAdapter)(nil)
)

func newProviderUsageProxyAdapter(service *providerproxy.Service) providerusage.ProxySource {
	if service == nil {
		return nil
	}
	return &providerUsageProxyAdapter{service: service}
}

func (a *providerUsageProxyAdapter) Status() providerusage.ProxyStatus {
	s := a.service.Status()
	result := providerusage.ProxyStatus{
		Enabled:          s.Enabled,
		BaseURL:          s.BaseURL,
		State:            s.State,
		HasManagementKey: s.HasManagementKey,
	}
	if s.Error != nil {
		result.ErrorCode = s.Error.Code
		result.ErrorMessage = s.Error.Message
		result.ErrorAction = s.Error.Action
	}
	return result
}

func (a *providerUsageProxyAdapter) Pool(providerID, model string) (providerusage.ProxyPool, bool) {
	pool, routed := a.service.Pool(providerID, model)
	return providerusage.ProxyPool{
		State:     providerusage.PoolState(pool.Status),
		Total:     pool.Total,
		Available: pool.Available,
		ReopensAt: pool.ReopensAt,
	}, routed
}

func proxyAccountBlocks(raw []providerproxy.Block) []providerusage.ProxyAccountBlock {
	blocks := make([]providerusage.ProxyAccountBlock, 0, len(raw))
	for _, b := range raw {
		blocks = append(blocks, providerusage.ProxyAccountBlock{
			Model:   b.Model,
			Quota:   b.Quota,
			RetryAt: b.RetryAt,
		})
	}
	return blocks
}

func (a *providerUsageProxyAdapter) Accounts(providerID string) []providerusage.ProxyAccount {
	raw := a.service.Accounts(providerID)
	accounts := make([]providerusage.ProxyAccount, 0, len(raw))
	for _, acc := range raw {
		accounts = append(accounts, providerusage.ProxyAccount{
			ID:          acc.ID,
			Family:      acc.Family,
			Label:       acc.Label,
			Plan:        acc.Plan,
			State:       providerusage.PoolAccountState(acc.State),
			Blocks:      proxyAccountBlocks(acc.Blocks),
			AvailableAt: acc.AvailableAt,
		})
	}
	return accounts
}

func (a *providerUsageProxyAdapter) ReadUsage(
	ctx context.Context, account providerusage.ProxyAccount,
) (providerusage.ProxyUpstreamResponse, error) {
	resp, err := a.service.ReadUsage(ctx, providerproxy.Account{
		ID:     account.ID,
		Family: account.Family,
	})
	if err != nil {
		return providerusage.ProxyUpstreamResponse{}, fmt.Errorf("provider usage proxy read usage: %w", err)
	}
	return providerusage.ProxyUpstreamResponse{
		StatusCode: resp.StatusCode,
		Body:       []byte(resp.Body),
		RetryAfter: resp.RetryAfter,
	}, nil
}

func (a *providerUsageProxyAdapter) ReadAgyModels(
	ctx context.Context, account providerusage.ProxyAccount,
) (providerusage.ProxyUpstreamResponse, error) {
	resp, err := a.service.ReadAgyModels(ctx, providerproxy.Account{
		ID:     account.ID,
		Family: account.Family,
	})
	if err != nil {
		return providerusage.ProxyUpstreamResponse{}, fmt.Errorf("provider usage proxy read agy models: %w", err)
	}
	return providerusage.ProxyUpstreamResponse{
		StatusCode: resp.StatusCode,
		Body:       []byte(resp.Body),
		RetryAfter: resp.RetryAfter,
	}, nil
}

func providerUsageProxyRouteFingerprint(service *providerproxy.Service, providerID string) string {
	status := service.Status()
	return modelcatalog.CatalogExecutionFingerprint(
		providerusage.ProviderProxyCollectorID,
		providerID,
		status.BaseURL,
		fmt.Sprint(status.HasManagementKey),
	)
}
