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

const defaultProxyVerifyTimeout = 5 * time.Second

func (a *mockAgent) proxyVerifyTimeout() time.Duration {
	if a.agent.ProxyVerifyTimeoutMS > 0 {
		return time.Duration(a.agent.ProxyVerifyTimeoutMS) * time.Millisecond
	}
	return defaultProxyVerifyTimeout
}

func scrubProxyVerifyError(ctx context.Context, err error, headers map[string]string) error {
	if err == nil || len(headers) == 0 {
		return err
	}
	msg := err.Error()
	redacted := msg
	for _, raw := range headers {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		redacted = strings.ReplaceAll(redacted, trimmed, "[redacted]")
		if token := strings.TrimSpace(strings.TrimPrefix(trimmed, "Bearer ")); token != "" && token != trimmed {
			redacted = strings.ReplaceAll(redacted, token, "[redacted]")
		}
	}
	if redacted == msg {
		return err
	}
	return errors.Join(errors.New(redacted), ctx.Err())
}

func proxyVerifyMethod(path string) string {
	switch "/" + strings.TrimLeft(strings.TrimSpace(path), "/") {
	case "/v1/messages", "/v1/messages/count_tokens", "/v1/responses", "/v1/responses/compact":
		return http.MethodPost
	default:
		return http.MethodGet
	}
}

func (a *mockAgent) verifyProviderRoute(ctx context.Context) (retErr error) {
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
	timeout := a.proxyVerifyTimeout()
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, proxyVerifyMethod(path), target, http.NoBody)
	if err != nil {
		return fmt.Errorf(
			"acpmock-driver: invalid provider proxy verify url: %w",
			scrubProxyVerifyError(reqCtx, err, route.headers),
		)
	}
	for name, value := range route.headers {
		req.Header.Set(name, value)
	}
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return fmt.Errorf(
			"acpmock-driver: provider proxy upstream unreachable: %w",
			scrubProxyVerifyError(reqCtx, err, route.headers),
		)
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			retErr = errors.Join(
				retErr,
				fmt.Errorf("acpmock-driver: close provider proxy verify response: %w", closeErr),
			)
		}
	}()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("acpmock-driver: provider proxy upstream returned status %d", resp.StatusCode)
	}
	return nil
}
