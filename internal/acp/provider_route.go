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
	"github.com/compozy/compozy/internal/store"
)

// CodeProviderProxyAgentUnsupported identifies an ACP adapter that lacks or refuses providers/set.
const CodeProviderProxyAgentUnsupported = diagcontract.CodeProviderProxyAgentUnsupported

// ErrProviderProxyAgentUnsupported reports that an ACP adapter cannot accept provider proxy routing.
var ErrProviderProxyAgentUnsupported = errors.New("acp: provider adapter cannot use a provider proxy")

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
	if normalized.ProviderRoute == nil {
		return nil
	}
	if _, ok := normalized.ProviderRoute.(LaunchProviderRoute); ok {
		process.setProviderRouteIdentity(normalized.ProviderRoute.Identity())
		return nil
	}
	providerName := providerRouteName(normalized)
	if !process.CapsSnapshot().SupportsProviders {
		return providerProxyAgentUnsupportedError(providerName, ErrProviderProxyAgentUnsupported)
	}
	req := normalized.ProviderRoute.SetRequest()
	secrets := providerRouteHeaderSecrets(req.Headers)
	process.setProviderRouteSecrets(secrets)

	_, err := process.sendControlRequest[acpsdk.UnstableSetProviderResponse](
		ctx,
		acpsdk.AgentMethodProvidersSet,
		req,
	)
	if err != nil {
		scrubbed := scrubProviderRouteError(err, secrets)
		return providerProxyAgentUnsupportedError(providerName, errors.Join(ErrProviderProxyAgentUnsupported, scrubbed))
	}
	process.setProviderRouteIdentity(normalized.ProviderRoute.Identity())
	return nil
}

func providerRouteName(opts StartOpts) string {
	for _, candidate := range []string{
		opts.ProviderName,
		opts.ModelFilterProvider,
		opts.AgentName,
	} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return trimmed
		}
	}
	return "provider"
}

func providerProxyAgentUnsupportedError(providerName string, cause error) error {
	name := strings.TrimSpace(providerName)
	if name == "" {
		name = "provider"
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
	slices.SortFunc(secrets, func(a, b string) int { return len(b) - len(a) })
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
