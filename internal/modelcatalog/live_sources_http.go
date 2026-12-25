package modelcatalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"

	"net/http"
	"net/url"

	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/providerenv"
	"github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/vault"
)

// Express keys may only go to a destination chosen for this credential, never a direct Gemini endpoint.
func (s *LiveProviderSource) discoveryEndpoint(provider compozyconfig.ProviderConfig) (string, error) {
	if !s.isGeminiVertexAPIKey(provider) {
		return strings.TrimSpace(provider.Models.Discovery.Endpoint), nil
	}
	if err := provider.Vertex.ValidateExpressDiscoveryEndpoint(); err != nil {
		return "", err
	}
	return strings.TrimSpace(provider.Vertex.ExpressDiscoveryEndpoint), nil
}

func defaultEndpointPath(endpoint string) string {
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Path == "" {
		return ""
	}
	if parsed.RawQuery != "" {
		return parsed.Path + "?" + parsed.RawQuery
	}
	return parsed.Path
}

func (s *LiveProviderSource) discoveryEnv(
	ctx context.Context,
	provider compozyconfig.ProviderConfig,
	profileID, cwd string,
	register ...func(string),
) ([]string, error) {
	env := slices.Clone(s.baseEnv)
	switch provider.EffectiveEnvPolicy() {
	case compozyconfig.ProviderEnvPolicyIsolated:
		env = procutil.IsolatedDaemonEnv(env)
	default:
		env = procutil.FilteredDaemonEnv(env)
	}
	env = providerenv.SetEnvValue(env, "COMPOZY_PROVIDER", s.providerID)
	env = providerenv.SetEnvValue(env, "COMPOZY_PROVIDER_AUTH_MODE", string(provider.EffectiveAuthMode()))
	env = providerenv.SetEnvValue(env, "COMPOZY_PROVIDER_ENV_POLICY", string(provider.EffectiveEnvPolicy()))
	env = providerenv.SetEnvValue(env, "COMPOZY_PROVIDER_HOME_POLICY", string(provider.EffectiveHomePolicy()))

	var err error
	env, err = providerenv.ApplyHomePolicy(s.homePaths, s.providerID, provider.EffectiveHomePolicy(), env)
	if err != nil {
		return nil, fmt.Errorf("model catalog: apply provider home policy for %q: %w", s.providerID, err)
	}
	if provider.EffectiveHarness() == compozyconfig.ProviderHarnessPiACP &&
		provider.EffectiveAuthMode() == compozyconfig.ProviderAuthModeNativeCLI {
		env, err = providerenv.ApplyPiAgentDirPolicy(s.homePaths, s.providerID, provider.EffectiveHomePolicy(), env)
		if err != nil {
			return nil, fmt.Errorf("model catalog: apply pi discovery home policy for %q: %w", s.providerID, err)
		}
	}
	if provider.VertexEnabled() {
		env, err = s.vertexDiscoveryEnv(ctx, provider, profileID, cwd, env, register...)
		if err != nil {
			return nil, err
		}
	} else if provider.EffectiveAuthMode() != compozyconfig.ProviderAuthModeBoundSecret {
		return env, nil
	}
	slots, err := s.profileCredentialSlots(ctx, provider, profileID)
	if err != nil {
		return nil, err
	}
	for _, slot := range slots {
		env, err = s.injectProviderSecret(ctx, env, slot, register...)
		if err != nil {
			return nil, err
		}
	}
	return env, nil
}

func (s *LiveProviderSource) vertexDiscoveryEnv(
	ctx context.Context,
	provider compozyconfig.ProviderConfig,
	profileID, cwd string,
	env []string,
	register ...func(string),
) ([]string, error) {
	env = providerenv.ApplyVertexEnv(s.providerID, provider, env)
	if declarations := provider.VertexADCDeclarations(); len(declarations) > 0 {
		var err error
		profile := ""
		for _, binding := range declarations {
			if strings.HasPrefix(vault.NormalizeRef(binding.Ref), vault.ProfileSecretRefPrefix) {
				if s.profileNames == nil || profileID == "" {
					return nil, errors.New("model catalog: profile required for Vertex credential directory")
				}
				profile, err = s.profileNames.ProfileName(ctx, profileID)
				if err != nil {
					return nil, fmt.Errorf("model catalog: resolve Vertex directory profile: %w", err)
				}
				break
			}
		}
		values, err := providers.ResolveSessionEnv(ctx, declarations, profile, s.secretResolver)
		if err != nil {
			return nil, fmt.Errorf("model catalog: resolve Vertex ADC directories: %w", err)
		}
		for _, value := range values {
			for _, registerValue := range register {
				registerValue(value)
			}
		}
		env = providerenv.ProjectVertexADCSelectors(env, declarations, values)
	}
	env = providerenv.ApplyVertexADCEnv(ctx, provider, env, s.baseEnv, cwd)
	if provider.Vertex.EffectiveAuth() == compozyconfig.ProviderVertexAuthADC {
		if path := firstEnvValue(env, "GOOGLE_APPLICATION_CREDENTIALS"); path != "" {
			for _, registerValue := range register {
				registerValue(path)
			}
		}
	}
	return env, nil
}

// profileCredentialSlots gives the credentials that the profile uses. A failure parks the source
// until a preflight gives another result, so a removed profile causes no periodic discovery.
func (s *LiveProviderSource) profileCredentialSlots(
	ctx context.Context,
	provider compozyconfig.ProviderConfig,
	profileID string,
) ([]compozyconfig.ProviderCredentialSlot, error) {
	if provider.VertexEnabled() {
		return provider.EffectiveLaunchCredentialSlots(), nil
	}
	slots := provider.EffectiveCredentialSlots()
	if s.credentialSlots == nil || len(slots) == 0 {
		return slots, nil
	}
	resolved, err := s.credentialSlots.ResolveCredentialSlots(ctx, s.providerID, strings.TrimSpace(profileID), slots)
	if err != nil {
		return nil, permanentSourceFailure(
			fmt.Errorf("model catalog: resolve profile credentials for %q: %w", s.providerID, err),
		)
	}
	return resolved, nil
}

func (s *LiveProviderSource) injectProviderSecret(
	ctx context.Context,
	env []string,
	slot compozyconfig.ProviderCredentialSlot,
	register ...func(string),
) ([]string, error) {
	targetEnv := strings.TrimSpace(slot.TargetEnv)
	secretRef := vault.NormalizeRef(slot.SecretRef)
	if targetEnv == "" || secretRef == "" {
		return env, nil
	}
	value, err := s.secretResolver.ResolveRef(ctx, secretRef)
	if err != nil {
		if !slot.Required && (errors.Is(err, vault.ErrMissingSecret) || errors.Is(err, vault.ErrSecretNotFound)) {
			return env, nil
		}
		if errors.Is(err, vault.ErrMissingSecret) || errors.Is(err, vault.ErrSecretNotFound) {
			return nil, fmt.Errorf(
				"model catalog: authentication required: resolve provider credential %q for %q: %w",
				slot.Name,
				s.providerID,
				err,
			)
		}
		return nil, fmt.Errorf("model catalog: resolve provider credential %q for %q: %w", slot.Name, s.providerID, err)
	}
	for _, registerValue := range register {
		registerValue(value)
	}
	return providerenv.SetEnvValue(env, targetEnv, value), nil
}

func (s *LiveProviderSource) fetchHTTPPage(
	ctx context.Context,
	provider compozyconfig.ProviderConfig,
	endpoint string,
	env []string,
	timeout time.Duration,
) (payload []byte, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("model catalog: create live discovery request for %q: %w", s.providerID, err)
	}
	for key, value := range s.adapter.headers {
		req.Header.Set(key, value)
	}
	if err := s.applyRequestAuth(req, provider, env); err != nil {
		return nil, err
	}
	client := s.httpClient
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	if provider.VertexEnabled() {
		clientCopy := *client
		checkRedirect := client.CheckRedirect
		clientCopy.CheckRedirect = func(next *http.Request, via []*http.Request) error {
			if next.URL.Scheme != req.URL.Scheme || next.URL.Host != req.URL.Host {
				return errors.New("model catalog: refusing cross-origin Vertex discovery redirect")
			}
			if checkRedirect != nil {
				return checkRedirect(next, via)
			}
			if len(via) >= 10 {
				return errors.New("model catalog: too many Vertex discovery redirects")
			}
			return nil
		}
		client = &clientCopy
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf(
				"model catalog: live discovery for %q timed out after %s: %w",
				s.providerID,
				timeout,
				ctx.Err(),
			)
		}
		return nil, fmt.Errorf("model catalog: fetch live models for %q: %w", s.providerID, err)
	}
	defer func() {
		if _, copyErr := io.Copy(io.Discard, resp.Body); copyErr != nil && err == nil {
			err = fmt.Errorf("model catalog: drain live discovery response for %q: %w", s.providerID, copyErr)
		}
		if closeErr := resp.Body.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("model catalog: close live discovery response for %q: %w", s.providerID, closeErr)
		}
	}()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("model catalog: live discovery for %q returned HTTP %d", s.providerID, resp.StatusCode)
	}
	payload, err = io.ReadAll(io.LimitReader(resp.Body, maxLiveDiscoveryPayloadSize+1))
	if err != nil {
		return nil, fmt.Errorf("model catalog: read live discovery response for %q: %w", s.providerID, err)
	}
	if len(payload) > maxLiveDiscoveryPayloadSize {
		return nil, errors.New("model catalog: live discovery response exceeds size limit")
	}
	return payload, nil
}

func (s *LiveProviderSource) listHTTP(
	ctx context.Context,
	provider compozyconfig.ProviderConfig,
	endpoint string,
	env []string,
	timeout time.Duration,
	now time.Time,
) ([]ModelRow, error) {
	target, err := url.Parse(endpoint)
	if err != nil {
		return nil, fmt.Errorf("model catalog: parse discovery endpoint: %w", err)
	}
	var rows []ModelRow
	totalBytes := 0
	seen := make(map[string]bool)
	models := make(map[string]bool)
	for {
		payload, err := s.fetchHTTPPage(ctx, provider, target.String(), env, timeout)
		if err != nil {
			return nil, err
		}
		totalBytes += len(payload)
		if totalBytes > maxLiveDiscoveryPayloadSize {
			return nil, errors.New("model catalog: paginated discovery exceeds size limit")
		}
		page, err := parseDiscoveryPage(s.providerID, provider.VertexEnabled(), payload, now)
		if err != nil {
			return nil, err
		}
		if !provider.VertexEnabled() {
			return page, nil
		}
		for _, row := range page {
			if !models[row.ModelID] {
				models[row.ModelID] = true
				rows = append(rows, row)
			}
		}
		var pagination struct {
			NextPageToken string `json:"nextPageToken"`
		}
		if strings.HasPrefix(strings.TrimSpace(string(payload)), "{") {
			if err := json.Unmarshal(payload, &pagination); err != nil {
				return nil, fmt.Errorf("model catalog: decode discovery pagination: %w", err)
			}
		}
		token := pagination.NextPageToken
		if token == "" {
			sortModelRowsByID(rows)
			return rows, nil
		}
		if seen[token] {
			return nil, errors.New("model catalog: repeated discovery page token")
		}
		seen[token] = true
		query := target.Query()
		query.Set("pageToken", token)
		target.RawQuery = query.Encode()
	}
}

// Proto3 may omit the empty repeated field on an intermediate or terminal publisher page.
func parseDiscoveryPage(provider string, vertex bool, payload []byte, now time.Time) ([]ModelRow, error) {
	if vertex {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(payload, &fields); err == nil && fields != nil {
			if len(fields) == 0 || (len(fields) == 1 && fields["nextPageToken"] != nil) {
				return nil, nil
			}
			if value, ok := fields["publisherModels"]; ok && !strings.HasPrefix(strings.TrimSpace(string(value)), "[") {
				return nil, errors.New("model catalog: invalid publisherModels list")
			}
		}
	}
	return parseLiveModelPayload(provider, payload, now)
}

// requireRequestCredential fails permanently when an auth-required endpoint has no credential.
func (s *LiveProviderSource) requireRequestCredential(provider compozyconfig.ProviderConfig, env []string) error {
	if s.adapter.authRequired && firstEnvValue(env, s.credentialEnvKeys(provider)...) == "" {
		return permanentSourceFailure(fmt.Errorf(
			"model catalog: provider %q live discovery requires a bound_secret credential",
			s.providerID,
		))
	}
	return nil
}

func (s *LiveProviderSource) applyRequestAuth(
	req *http.Request,
	provider compozyconfig.ProviderConfig,
	env []string,
) error {
	if err := s.requireRequestCredential(provider, env); err != nil {
		return err
	}
	credential := firstEnvValue(env, s.credentialEnvKeys(provider)...)
	if credential == "" {
		return nil
	}
	if provider.VertexEnabled() && s.adapter.authScheme != liveAuthNone && req.URL.Scheme != "https" {
		return errors.New("model catalog: Vertex credentials require HTTPS")
	}
	if s.isGeminiVertexAPIKey(provider) {
		approved, err := s.discoveryEndpoint(provider)
		if err != nil {
			return err
		}
		destination := *req.URL
		destination.RawQuery = ""
		if approved == "" || destination.String() != approved {
			return errors.New("model catalog: unapproved Vertex Express discovery endpoint")
		}
	}
	switch s.adapter.authScheme {
	case liveAuthBearer:
		req.Header.Set("Authorization", "Bearer "+credential)
	case liveAuthAnthropic:
		req.Header.Set("x-api-key", credential)
	case liveAuthGemini:
		req.Header.Set("x-goog-api-key", credential)
	case liveAuthNone:
		return nil
	default:
		return fmt.Errorf("model catalog: unsupported live discovery auth scheme %q", s.adapter.authScheme)
	}
	return nil
}
