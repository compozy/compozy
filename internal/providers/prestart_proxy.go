package providers

import (
	"context"
	"errors"
	"fmt"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	diagcontract "github.com/compozy/compozy/internal/diagnosticcontract"
	"github.com/compozy/compozy/internal/diagnostics"
)

// ProviderProxyCheck captures provider proxy readiness for one configured provider.
type ProviderProxyCheck struct {
	Routed       bool
	NoAccount    bool
	ErrorCode    string
	ErrorMessage string
	ErrorAction  string
	Err          error
}

// ProviderProxyChecker reports whether a provider routes through a provider proxy
// and whether its proxy route and account pool are ready for launch.
type ProviderProxyChecker interface {
	CheckProviderProxy(ctx context.Context, providerID string) ProviderProxyCheck
}

// WithProviderProxy configures provider proxy readiness checks on a PreStarter.
func WithProviderProxy(checker ProviderProxyChecker) PreStarterOption {
	return func(starter *PreStarter) {
		starter.providerProxy = checker
	}
}

// SetProviderProxy replaces the provider proxy readiness checker and drops cached verdicts.
func (s *PreStarter) SetProviderProxy(checker ProviderProxyChecker) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.providerProxy = checker
	s.clearLocked()
	s.mu.Unlock()
}

func (s *PreStarter) providerProxyChecker() ProviderProxyChecker {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.providerProxy
}

func runRoutedPreStart(
	ctx context.Context,
	provider compozyconfig.ProviderConfig,
	env *ProbeEnv,
	check ProviderProxyCheck,
) PreStartReport {
	normalized := env.Normalize()
	if ctx == nil {
		return preStartErrorReport(&normalized, errors.New("providers: pre-start context is required"))
	}
	if err := ctx.Err(); err != nil {
		return preStartErrorReport(&normalized, err)
	}
	if mode := provider.EffectiveAuthMode(); mode == compozyconfig.ProviderAuthModeNone ||
		mode == compozyconfig.ProviderAuthModeBoundSecret {
		return PreStartReport{}
	}
	// Keep the installed CLI check even when credentials come from the provider proxy.
	launchCLI, err := LaunchCommandStatus(ctx, provider, &normalized)
	if err != nil {
		return preStartErrorReport(&normalized, err)
	}
	if launchCLI != nil && launchCLI.Command != "" && !launchCLI.Present {
		classification := Classification{
			State:   ProviderAuthStateMissingCLI,
			Code:    diagcontract.CodeProviderCLIMissing,
			Message: providerCLIMissingMessage,
			Kind:    ProviderFailureCLIMissing,
			Action:  ProviderFailureActionInstallCLI,
		}
		return PreStartReport{Item: new(DiagnosticItem(normalized.ProviderName, classification))}
	}
	name := strings.TrimSpace(normalized.ProviderName)
	if name == "" {
		name = "provider"
	}
	if check.Err != nil || strings.TrimSpace(check.ErrorCode) != "" {
		item := routedPreStartErrorItem(name, check)
		return PreStartReport{Item: &item, Cause: check.Err}
	}
	if check.NoAccount {
		item := routedPreStartNoAccountItem(name)
		return PreStartReport{Item: &item}
	}
	return PreStartReport{}
}

func routedPreStartErrorItem(name string, check ProviderProxyCheck) diagcontract.DiagnosticItem {
	code := strings.TrimSpace(check.ErrorCode)
	if !diagcontract.IsDiagnosticCode(code) {
		code = diagcontract.CodeProviderProxyUnreachable
	}
	message := strings.TrimSpace(check.ErrorMessage)
	if message == "" && check.Err != nil {
		message = strings.TrimSpace(check.Err.Error())
	}
	if message == "" {
		message = "The provider proxy does not answer."
	}
	options := []diagnostics.ItemOption{
		diagnostics.WithEvidence(map[string]any{
			diagnosticEvidenceProvider: name,
			"route":                    "proxy",
			diagnosticEvidenceAction:   string(ProviderFailureActionInspect),
		}),
	}
	if action := strings.TrimSpace(check.ErrorAction); action != "" {
		options = append(options, diagnostics.WithSuggestedCommand(action))
	}
	return diagnostics.NewItem(diagnostics.ItemSpec{
		ID:            "provider." + name + ".proxy",
		Code:          code,
		Category:      diagcontract.CategoryProvider,
		Title:         fmt.Sprintf("Provider %q proxy status", name),
		Message:       message,
		Severity:      diagcontract.SeverityError,
		DataFreshness: diagcontract.FreshnessLive,
	}, options...)
}

func routedPreStartNoAccountItem(name string) diagcontract.DiagnosticItem {
	return diagnostics.NewItem(diagnostics.ItemSpec{
		ID:            "provider." + name + ".proxy.no_account",
		Code:          diagcontract.CodeProviderProxyNoAccount,
		Category:      diagcontract.CategoryProvider,
		Title:         fmt.Sprintf("Provider %q proxy account required", name),
		Message:       fmt.Sprintf("No %s account in the proxy is signed in.", name),
		Severity:      diagcontract.SeverityWarn,
		DataFreshness: diagcontract.FreshnessLive,
	},
		diagnostics.WithSuggestedCommand("Sign in again in CLIProxyAPI."),
		diagnostics.WithEvidence(map[string]any{
			diagnosticEvidenceProvider: name,
			"state":                    string(ProviderAuthStateNeedsLogin),
			diagnosticEvidenceAction:   string(ProviderFailureActionInspect),
			"route":                    "proxy",
			"error_kind":               "provider_auth_required",
		}),
	)
}
