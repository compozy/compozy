package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/testutil/acpmock"
)

type mockProviderRoute struct {
	providerID string
	apiType    string
	baseURL    string
	headers    map[string]string
}

func (a *mockAgent) providersCapabilities() *acpsdk.ProvidersCapabilities {
	if !a.agent.ProvidersCapability {
		return nil
	}
	return &acpsdk.ProvidersCapabilities{}
}

func (a *mockAgent) UnstableSetProvider(
	_ context.Context,
	params acpsdk.UnstableSetProviderRequest,
) (acpsdk.UnstableSetProviderResponse, error) {
	headerNames := make([]string, 0, len(params.Headers))
	for name := range params.Headers {
		headerNames = append(headerNames, name)
	}
	slices.Sort(headerNames)
	// Record only metadata and header names; header values stay strictly in memory.
	if err := a.writeDiagnostics(acpmock.DiagnosticsRecord{
		AgentName:         a.agent.Name,
		ProtocolMethod:    acpsdk.AgentMethodProvidersSet,
		ProviderRouteID:   string(params.ProviderId),
		ProviderRouteType: string(params.ApiType),
		ProviderRouteURL:  params.BaseUrl,
		ProviderHeaders:   headerNames,
	}); err != nil {
		return acpsdk.UnstableSetProviderResponse{}, err
	}
	if rejection := strings.TrimSpace(a.agent.RejectProvidersSet); rejection != "" {
		return acpsdk.UnstableSetProviderResponse{}, acpsdk.NewRequestError(-32602, rejection, nil)
	}
	a.mu.Lock()
	a.providerRoute = &mockProviderRoute{
		providerID: string(params.ProviderId),
		apiType:    string(params.ApiType),
		baseURL:    strings.TrimSpace(params.BaseUrl),
		headers:    maps.Clone(params.Headers),
	}
	a.mu.Unlock()
	return acpsdk.UnstableSetProviderResponse{}, nil
}

func (a *mockAgent) verifyProviderRoute(ctx context.Context) error {
	path := strings.TrimSpace(a.agent.ProxyVerifyPath)
	if path == "" {
		return nil
	}
	a.mu.Lock()
	var route *mockProviderRoute
	if a.providerRoute != nil {
		copied := *a.providerRoute
		copied.headers = maps.Clone(a.providerRoute.headers)
		route = &copied
	}
	a.mu.Unlock()
	if route == nil || route.baseURL == "" {
		return errors.New("acpmock-driver: provider proxy route was not configured via providers/set")
	}
	target := strings.TrimRight(route.baseURL, "/") + "/" + strings.TrimLeft(path, "/")
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, target, http.NoBody)
	if err != nil {
		return errors.New("acpmock-driver: invalid provider proxy verify url")
	}
	for name, value := range route.headers {
		req.Header.Set(name, value)
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return errors.New("acpmock-driver: provider proxy upstream unreachable")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("acpmock-driver: provider proxy upstream returned status %d", resp.StatusCode)
	}
	return nil
}
