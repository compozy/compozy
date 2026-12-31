package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	acpsdk "github.com/coder/acp-go-sdk"
	diagcontract "github.com/compozy/compozy/internal/diagnosticcontract"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/providerenv"
	"github.com/compozy/compozy/internal/store"
)

// CodeProviderProxyAgentUnsupported identifies an ACP adapter that lacks or refuses providers/set.
const CodeProviderProxyAgentUnsupported = diagcontract.CodeProviderProxyAgentUnsupported

const defaultProviderLabel = "provider"

// ErrProviderProxyAgentUnsupported reports that an ACP adapter cannot accept provider proxy routing.
var ErrProviderProxyAgentUnsupported = errors.New("acp: provider adapter cannot use a provider proxy")

// StartProviderRouting carries optional provider proxy routing and model ownership metadata for one launch.
type StartProviderRouting struct {
	Route               ProviderRoute
	ModelOwners         map[string]string
	ModelFilterProvider string
}

func (o StartOpts) ProviderRouteValue() ProviderRoute {
	if o.ProviderRouting == nil {
		return nil
	}
	return o.ProviderRouting.Route
}

func (o StartOpts) ModelOwnersValue() map[string]string {
	if o.ProviderRouting == nil {
		return nil
	}
	return maps.Clone(o.ProviderRouting.ModelOwners)
}

func (o StartOpts) ModelFilterProviderValue() string {
	if o.ProviderRouting == nil {
		return ""
	}
	return o.ProviderRouting.ModelFilterProvider
}

// SetProviderRouting assigns or clears provider proxy routing metadata with an owned copy of modelOwners.
func (o *StartOpts) SetProviderRouting(
	route ProviderRoute,
	modelOwners map[string]string,
	filterProvider string,
) {
	trimmedFilter := strings.TrimSpace(filterProvider)
	if route == nil && len(modelOwners) == 0 && trimmedFilter == "" {
		o.ProviderRouting = nil
		return
	}
	o.ProviderRouting = &StartProviderRouting{
		Route:               route,
		ModelOwners:         maps.Clone(modelOwners),
		ModelFilterProvider: trimmedFilter,
	}
}

// SetProviderRoute updates route and model ownership while preserving any configured filter provider.
func (o *StartOpts) SetProviderRoute(route ProviderRoute, modelOwners map[string]string) {
	o.SetProviderRouting(route, modelOwners, o.ModelFilterProviderValue())
}

func cloneStartProviderRouting(routing *StartProviderRouting) *StartProviderRouting {
	if routing == nil {
		return nil
	}
	cloned := *routing
	cloned.ModelOwners = maps.Clone(routing.ModelOwners)
	return &cloned
}

// ProviderRoute carries one resolved provider proxy route without exposing secret headers in logs.
type ProviderRoute interface {
	Identity() string
	SetRequest() acpsdk.UnstableSetProviderRequest
}

// LaunchRoutePreparation holds launch-time subprocess arguments, environment, secrets, and cleanup
// returned by a LaunchProviderRoute before starting a subprocess.
type LaunchRoutePreparation struct {
	Args    []string
	Env     []string
	Secrets []string
	Release func()
}

// LaunchProviderRoute is an optional ProviderRoute implemented by providers routed through a
// launch-time bridge (such as native Antigravity) instead of the ACP providers/set request.
type LaunchProviderRoute interface {
	ProviderRoute
	PrepareLaunch(ctx context.Context, command string, args []string, env []string) (LaunchRoutePreparation, error)
}

// PreparedProviderRoute carries a bound providers/set request, its per-process secrets, and the
// release callback that revokes the local bridge token on process exit or failed startup.
type PreparedProviderRoute struct {
	Request acpsdk.UnstableSetProviderRequest
	Secrets []string
	Release func()
}

// BoundProviderRoute is an optional ProviderRoute implemented by providers that bind an ephemeral
// per-process local loopback bridge route (such as Claude Code or Codex) before providers/set.
type BoundProviderRoute interface {
	ProviderRoute
	Bind(ctx context.Context) (PreparedProviderRoute, error)
}

func usesLocalProviderBridge(route ProviderRoute) bool {
	if route == nil {
		return false
	}
	if _, ok := route.(BoundProviderRoute); ok {
		return true
	}
	_, ok := route.(LaunchProviderRoute)
	return ok
}

var loopbackNoProxyHosts = []string{"127.0.0.1", "localhost", "::1"}

// applyLoopbackNoProxy ensures HTTP_PROXY/HTTPS_PROXY/ALL_PROXY never intercept loopback bridge
// calls while preserving any existing NO_PROXY or no_proxy entries.
func applyLoopbackNoProxy(env []string) []string {
	entries := make([]string, 0, len(loopbackNoProxyHosts)+4)
	seen := make(map[string]struct{}, len(loopbackNoProxyHosts)+4)
	wildcard := false
	for _, kv := range env {
		key, val, ok := strings.Cut(kv, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(key), "NO_PROXY") {
			continue
		}
		for item := range strings.SplitSeq(val, ",") {
			trimmed := strings.TrimSpace(item)
			if trimmed == "" {
				continue
			}
			if trimmed == "*" {
				wildcard = true
			}
			lower := strings.ToLower(trimmed)
			if _, exists := seen[lower]; exists {
				continue
			}
			seen[lower] = struct{}{}
			entries = append(entries, trimmed)
		}
	}
	if !wildcard {
		for _, host := range loopbackNoProxyHosts {
			if _, exists := seen[host]; !exists {
				seen[host] = struct{}{}
				entries = append(entries, host)
			}
		}
	}
	merged := strings.Join(entries, ",")
	env = providerenv.SetEnvValue(env, "NO_PROXY", merged)
	env = providerenv.SetEnvValue(env, "no_proxy", merged)
	return env
}

// ProviderRouteSource resolves active provider proxy routes and upstream model ownership metadata.
type ProviderRouteSource interface {
	Route(ctx context.Context, providerID string) (ProviderRoute, error)
	ModelOwners() map[string]string
}

type staticProviderRoute struct {
	id            string
	acpProviderID string
	apiType       string
	baseURL       string
	headers       map[string]string
}

// NewProviderRoute builds a redacted ProviderRoute from resolved provider proxy parameters.
func NewProviderRoute(
	id string,
	acpProviderID string,
	apiType string,
	baseURL string,
	headers map[string]string,
) ProviderRoute {
	return &staticProviderRoute{
		id:            strings.TrimSpace(id),
		acpProviderID: strings.TrimSpace(acpProviderID),
		apiType:       strings.TrimSpace(apiType),
		baseURL:       strings.TrimSpace(baseURL),
		headers:       maps.Clone(headers),
	}
}

func (r *staticProviderRoute) Identity() string {
	if r == nil {
		return ""
	}
	return r.id
}

func (r *staticProviderRoute) SetRequest() acpsdk.UnstableSetProviderRequest {
	if r == nil {
		return acpsdk.UnstableSetProviderRequest{}
	}
	return acpsdk.UnstableSetProviderRequest{
		ProviderId: acpsdk.UnstableProviderId(r.acpProviderID),
		ApiType:    acpsdk.UnstableLlmProtocol(r.apiType),
		BaseUrl:    r.baseURL,
		Headers:    maps.Clone(r.headers),
	}
}

func (r *staticProviderRoute) Format(w fmt.State, _ rune) {
	if r == nil {
		// fmt.Formatter.Format cannot return a write error.
		_, _ = fmt.Fprint(w, "<nil>")
		return
	}
	// fmt.Formatter.Format cannot return a write error.
	_, _ = fmt.Fprint(w, r.id)
}

func (r *staticProviderRoute) LogValue() slog.Value {
	if r == nil {
		return slog.StringValue("")
	}
	return slog.StringValue(r.id)
}

func (r *staticProviderRoute) MarshalJSON() ([]byte, error) {
	if r == nil {
		return []byte("null"), nil
	}
	return json.Marshal(struct {
		ID            string `json:"id"`
		ACPProviderID string `json:"acp_provider_id"`
		APIType       string `json:"api_type"`
		BaseURL       string `json:"base_url"`
	}{
		ID:            r.id,
		ACPProviderID: r.acpProviderID,
		APIType:       r.apiType,
		BaseURL:       r.baseURL,
	})
}

func (d *Driver) applyProviderRoute(
	ctx context.Context,
	process *AgentProcess,
	normalized StartOpts,
) error {
	route := normalized.ProviderRouteValue()
	if route == nil {
		return nil
	}
	if _, ok := route.(LaunchProviderRoute); ok {
		process.setProviderRouteIdentity(route.Identity())
		return nil
	}
	providerName := providerRouteName(normalized)
	if !process.CapsSnapshot().SupportsProviders {
		return providerProxyAgentUnsupportedError(providerName, ErrProviderProxyAgentUnsupported)
	}
	req, secrets, err := resolveProviderRouteRequest(ctx, process, providerName, route)
	if err != nil {
		return err
	}

	_, err = process.sendControlRequest[acpsdk.UnstableSetProviderResponse](
		ctx,
		acpsdk.AgentMethodProvidersSet,
		req,
	)
	if err != nil {
		process.releaseProviderRoute()
		scrubbed := scrubProviderRouteError(err, secrets)
		return providerProxyAgentUnsupportedError(providerName, errors.Join(ErrProviderProxyAgentUnsupported, scrubbed))
	}
	process.setProviderRouteIdentity(route.Identity())
	return nil
}

func resolveProviderRouteRequest(
	ctx context.Context,
	process *AgentProcess,
	providerName string,
	route ProviderRoute,
) (acpsdk.UnstableSetProviderRequest, []string, error) {
	boundRoute, ok := route.(BoundProviderRoute)
	if !ok {
		req := route.SetRequest()
		secrets := providerRouteHeaderSecrets(req.Headers)
		process.setProviderRouteSecrets(secrets)
		return req, secrets, nil
	}
	bound, err := boundRoute.Bind(ctx)
	if err != nil {
		return acpsdk.UnstableSetProviderRequest{}, nil, WrapFailure(
			store.FailureHandshake,
			"Provider proxy bridge binding failed",
			fmt.Errorf("acp: bind provider route for %q: %w", providerName, err),
		)
	}
	secrets := providerRouteHeaderSecrets(bound.Request.Headers)
	if len(bound.Secrets) > 0 {
		secrets = compactProviderRouteSecrets(append(secrets, bound.Secrets...))
	}
	process.setProviderRouteSecrets(secrets)
	if bound.Release != nil && !process.setProviderRouteRelease(bound.Release) {
		return acpsdk.UnstableSetProviderRequest{}, nil, WrapFailure(
			store.FailureProcess,
			"Agent subprocess exited before provider proxy route could be attached",
			fmt.Errorf("acp: agent process exited while binding provider route for %q", providerName),
		)
	}
	return bound.Request, secrets, nil
}

func providerRouteName(opts StartOpts) string {
	for _, candidate := range []string{
		opts.ProviderName,
		opts.ModelFilterProviderValue(),
		opts.AgentName,
	} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return trimmed
		}
	}
	return defaultProviderLabel
}

func providerProxyAgentUnsupportedError(providerName string, cause error) error {
	name := strings.TrimSpace(providerName)
	if name == "" {
		name = defaultProviderLabel
	}
	message := fmt.Sprintf("This %s adapter cannot use a provider proxy.", name)
	item := diagnostics.NewItem(
		diagnostics.ItemSpec{
			ID:            "provider.proxy.agent_unsupported." + name,
			Code:          CodeProviderProxyAgentUnsupported,
			Category:      diagcontract.CategoryProvider,
			Title:         "Provider adapter cannot use provider proxy",
			Message:       message,
			Severity:      diagcontract.SeverityError,
			DataFreshness: diagcontract.FreshnessLive,
		},
		diagnostics.WithSuggestedCommand("compozy provider adapter update "+name),
	)
	return WrapFailure(
		store.FailureHandshake,
		message,
		diagnostics.NewStructuredError(item, cause),
	)
}

func providerRouteHeaderSecrets(headers map[string]string) []string {
	if len(headers) == 0 {
		return nil
	}
	secrets := make([]string, 0, len(headers)*2)
	for _, raw := range headers {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		secrets = append(secrets, trimmed)
		if token := strings.TrimSpace(strings.TrimPrefix(trimmed, "Bearer ")); token != "" && token != trimmed {
			secrets = append(secrets, token)
		}
	}
	return compactProviderRouteSecrets(secrets)
}

func compactProviderRouteSecrets(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	secrets := make([]string, 0, len(raw))
	for _, secret := range raw {
		if trimmed := strings.TrimSpace(secret); trimmed != "" {
			secrets = append(secrets, trimmed)
		}
	}
	slices.SortFunc(secrets, func(a, b string) int {
		if len(a) != len(b) {
			return len(b) - len(a)
		}
		return strings.Compare(a, b)
	})
	return slices.Compact(secrets)
}

func scrubProviderRouteText(text string, secrets []string) string {
	if text == "" || len(secrets) == 0 {
		return text
	}
	redacted := text
	for _, secret := range secrets {
		if secret != "" {
			redacted = strings.ReplaceAll(redacted, secret, "[redacted]")
		}
	}
	return redacted
}

func scrubProviderRouteError(err error, secrets []string) error {
	if err == nil {
		return nil
	}
	cleaned := scrubProviderRouteText(err.Error(), secrets)
	if cleaned == err.Error() {
		return err
	}
	return errors.New(cleaned)
}

// filterRoutedCodexConfigOptions drops non-OpenAI models from Codex when routed through a
// multi-provider proxy, while keeping unknown-owner entries and the active selection.
func filterRoutedCodexConfigOptions(
	options []SessionConfigOption,
	provider string,
	owners map[string]string,
) []SessionConfigOption {
	if !strings.EqualFold(strings.TrimSpace(provider), "codex") || len(options) == 0 || len(owners) == 0 {
		return options
	}
	filtered := CloneSessionConfigOptions(options)
	for index := range filtered {
		option := &filtered[index]
		if !isModelConfigOption(*option) || len(option.Values) == 0 {
			continue
		}
		kept := make([]SessionConfigOptionValue, 0, len(option.Values))
		for _, value := range option.Values {
			if keepRoutedCodexModel(value.Value, option.CurrentValueID, owners) {
				kept = append(kept, value)
			}
		}
		option.Values = kept
	}
	return filtered
}

func keepRoutedCodexModel(modelID, currentValueID string, owners map[string]string) bool {
	trimmedID := strings.TrimSpace(modelID)
	if trimmedID == "" {
		return false
	}
	if trimmedID == strings.TrimSpace(currentValueID) {
		return true
	}
	owner := strings.TrimSpace(owners[trimmedID])
	if owner == "" {
		return true
	}
	return strings.EqualFold(owner, "openai")
}

func isModelConfigOption(option SessionConfigOption) bool {
	return strings.EqualFold(strings.TrimSpace(option.Category), "model") ||
		strings.EqualFold(strings.TrimSpace(option.ID), "model")
}
