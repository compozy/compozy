package modelcatalog

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerexec"
	authproviders "github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/subprocess"
	"github.com/compozy/compozy/internal/vault"
)

// permanentSourceError marks an I/O-boundary failure that retrying cannot fix.
type permanentSourceError struct {
	err error
}

func (e *permanentSourceError) Error() string {
	if e == nil || e.err == nil {
		return "model catalog: source unavailable"
	}
	return e.err.Error()
}

func (e *permanentSourceError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.err
}

// permanentSourceFailure marks err as permanent without changing its diagnostic text.
func permanentSourceFailure(err error) error {
	if err == nil {
		return nil
	}
	return &permanentSourceError{err: err}
}

// IsPermanentSourceFailure identifies failures requiring a config, credential, binary, or login change.
func IsPermanentSourceFailure(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if _, ok := errors.AsType[*permanentSourceError](err); ok {
		return true
	}
	if errors.Is(err, vault.ErrMissingSecret) || errors.Is(err, vault.ErrSecretNotFound) ||
		errors.Is(err, exec.ErrNotFound) || isMissingExecutableStart(err) {
		return true
	}
	return requiresLoginText(err.Error())
}

// requiresLoginText parks explicit login failures; generic permission denials remain transient.
func requiresLoginText(text string) bool {
	classification, ok := authproviders.ClassifyErrorText(text)
	return ok && classification.State == authproviders.ProviderAuthStateNeedsLogin
}

func isMissingExecutableStart(err error) bool {
	pathErr, ok := errors.AsType[*fs.PathError](err)
	if !ok || pathErr.Op != "fork/exec" || !errors.Is(pathErr.Err, fs.ErrNotExist) {
		return false
	}
	// An existing script can fail ENOENT when its interpreter is absent; preflight cannot observe that.
	_, statErr := os.Stat(pathErr.Path)
	return errors.Is(statErr, fs.ErrNotExist)
}

// PermanentFailureHeld identifies failed TTL sources parked without a scheduled refresh.
func (s SourceStatus) PermanentFailureHeld() bool {
	return s.RefreshState == RefreshStateFailed &&
		!s.LastRefresh.IsZero() &&
		s.NextRefresh.IsZero() &&
		strings.TrimSpace(s.LastError) != ""
}

// HeldCauseUnchanged compares cold-start preflight with the persisted reason; login needs an explicit refresh.
func (s SourceStatus) HeldCauseUnchanged(preflightErr error) bool {
	if preflightErr == nil {
		return requiresLoginText(s.LastError)
	}
	return strings.Contains(s.LastError, RedactString(preflightErr.Error()))
}

// UsesProfileCredentials reports whether the discovery prerequisites depend on the profile.
func (s *LiveProviderSource) UsesProfileCredentials() bool {
	if s == nil || s.credentialSlots == nil {
		return false
	}
	provider := s.providerSnapshot()
	return provider.EffectiveAuthMode() == compozyconfig.ProviderAuthModeBoundSecret &&
		len(provider.EffectiveCredentialSlots()) > 0
}

// UsesProfileCredentialsForProfile reports whether profileID's effective provider configuration
// uses profile-scoped credentials, including profile config overlays.
func (s *LiveProviderSource) UsesProfileCredentialsForProfile(ctx context.Context, profileID string) bool {
	if s == nil || s.credentialSlots == nil {
		return false
	}
	provider := s.providerSnapshot()
	if strings.TrimSpace(profileID) != "" {
		resolved, err := s.resolveProfileProvider(ctx, profileID, provider)
		if err != nil {
			return false
		}
		provider = resolved
	}
	return provider.EffectiveAuthMode() == compozyconfig.ProviderAuthModeBoundSecret &&
		len(provider.EffectiveCredentialSlots()) > 0
}

// UsesProviderProxyForProfile reports whether profileID's effective provider configuration
// routes discovery through the provider proxy when one is active.
func (s *LiveProviderSource) UsesProviderProxyForProfile(ctx context.Context, profileID string) bool {
	if s == nil || s.providerRouteSource == nil {
		return false
	}
	provider := s.providerSnapshot()
	if strings.TrimSpace(profileID) != "" {
		resolved, err := s.resolveProfileProvider(ctx, profileID, provider)
		if err != nil {
			return false
		}
		provider = resolved
	}
	return providerAllowsProxy(provider)
}

// UsesProfileProviderConfig reports whether profile config overlays can change discovery prerequisites.
func (s *LiveProviderSource) UsesProfileProviderConfig() bool {
	return s != nil && s.profileProviders != nil
}

// DiscoveryPreflight checks the prerequisites of a discovery that does not depend on the profile.
func (s *LiveProviderSource) DiscoveryPreflight(ctx context.Context) error {
	return s.ProfileDiscoveryPreflight(ctx, "")
}

// ProfileDiscoveryPreflight checks the effective discovery prerequisites of one profile without
// starting it or writing state.
func (s *LiveProviderSource) ProfileDiscoveryPreflight(ctx context.Context, profileID string) error {
	if s == nil {
		return errors.New("model catalog: live provider source is required")
	}
	if ctx == nil {
		return errors.New("model catalog: live provider context is required")
	}
	provider, err := s.resolveProfileProvider(ctx, profileID, s.providerSnapshot())
	if err != nil {
		return err
	}
	target, err := s.discoveryTarget(provider)
	if err != nil {
		return err
	}
	env, err := s.discoveryEnv(ctx, provider, profileID)
	if err != nil {
		return err
	}
	switch target.kind {
	case liveDiscoveryHTTP:
		return s.requireRequestCredential(env)
	case liveDiscoveryCommand:
		if isAutomaticOpenCodeDiscovery(s.providerID, provider) {
			_, err := providerexec.ResolveOpenCodeCommand(provider, env, s.workingDir)
			return err
		}
		return s.resolveDiscoveryExecutable(target.command, env)
	case liveDiscoveryACP:
		provider.Command = target.command
		env, err := nativeCLIACPEnv(provider, env, strings.TrimSpace(s.workingDir))
		if err != nil {
			return err
		}
		// Native Codex discovery runs the resolved CLI directly and never starts the ACP launcher.
		if s.activeProviderRouteIdentityFor(provider) == "" && s.usesNativeCodexDiscovery(provider) {
			return nil
		}
		return s.resolveDiscoveryExecutable(target.command, env)
	}
	return nil
}

func (s *LiveProviderSource) resolveDiscoveryExecutable(command string, env []string) error {
	bin, _, err := parseDiscoveryCommand(command)
	if err != nil {
		return err
	}
	_, err = subprocess.ResolveExecutable(bin, env, s.workingDir)
	return err
}
