package modelcatalog

import (
	"context"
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
	"github.com/compozy/compozy/internal/vault"
)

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
	profileID string,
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
	if provider.EffectiveAuthMode() != compozyconfig.ProviderAuthModeBoundSecret {
		return env, nil
	}
	slots, err := s.profileCredentialSlots(ctx, provider, profileID)
	if err != nil {
		return nil, err
	}
	for _, slot := range slots {
		next, err := s.injectProviderSecret(ctx, env, slot)
		if err != nil {
			return nil, err
		}
		env = next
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
		return nil, fmt.Errorf("model catalog: resolve provider credential %q for %q: %w", slot.Name, s.providerID, err)
	}
	return providerenv.SetEnvValue(env, targetEnv, value), nil
}

func (s *LiveProviderSource) listHTTP(
	ctx context.Context,
	endpoint string,
	env []string,
	timeout time.Duration,
	now time.Time,
) (rows []ModelRow, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("model catalog: create live discovery request for %q: %w", s.providerID, err)
	}
	for key, value := range s.adapter.headers {
		req.Header.Set(key, value)
	}
	if err := s.applyRequestAuth(req, env); err != nil {
		return nil, err
	}
	client := s.httpClient
	if client == nil {
		client = &http.Client{Timeout: timeout}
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
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxLiveDiscoveryPayloadSize))
	if err != nil {
		return nil, fmt.Errorf("model catalog: read live discovery response for %q: %w", s.providerID, err)
	}
	rows, err = parseLiveModelPayload(s.providerID, payload, now)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// requireRequestCredential fails permanently when an auth-required endpoint has no credential.
func (s *LiveProviderSource) requireRequestCredential(env []string) error {
	if s.adapter.authRequired && firstEnvValue(env, s.adapter.credentialEnvKeys...) == "" {
		return permanentSourceFailure(fmt.Errorf(
			"model catalog: provider %q live discovery requires a bound_secret credential",
			s.providerID,
		))
	}
	return nil
}

func (s *LiveProviderSource) applyRequestAuth(req *http.Request, env []string) error {
	if err := s.requireRequestCredential(env); err != nil {
		return err
	}
	credential := firstEnvValue(env, s.adapter.credentialEnvKeys...)
	if credential == "" {
		return nil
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
