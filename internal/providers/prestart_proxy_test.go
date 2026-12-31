package providers

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	diagcontract "github.com/compozy/compozy/internal/diagnosticcontract"
	"github.com/compozy/compozy/internal/testutil"
)

type stubProviderProxyChecker struct {
	check ProviderProxyCheck
	calls int
}

func (s *stubProviderProxyChecker) CheckProviderProxy(_ context.Context, _ string) ProviderProxyCheck {
	s.calls++
	return s.check
}

func TestPreStarterProviderProxyReadiness(t *testing.T) {
	t.Parallel()

	baseProvider := compozyconfig.ProviderConfig{
		Command:       "codex-acp",
		AuthMode:      compozyconfig.ProviderAuthModeNativeCLI,
		AuthStatusCmd: "codex login status",
		AuthLoginCmd:  "codex login",
	}

	t.Run("Should keep installed CLI check when provider is routed", func(t *testing.T) {
		t.Parallel()
		starter := NewPreStarter(WithProviderProxy(&stubProviderProxyChecker{
			check: ProviderProxyCheck{Routed: true},
		}))
		authCalls := 0
		report := starter.PreStart(testutil.Context(t), baseProvider, &ProbeEnv{
			ProviderName: "codex",
			LookPath:     func(string) (string, error) { return "", exec.ErrNotFound },
			RunCommand: func(context.Context, ProviderAuthCommandSpec) (ProviderAuthCommandResult, error) {
				authCalls++
				return ProviderAuthCommandResult{}, nil
			},
		})
		if report.Item == nil {
			t.Fatalf("report.Item = nil, want %s", diagcontract.CodeProviderCLIMissing)
		}
		if report.Item.Code != diagcontract.CodeProviderCLIMissing {
			t.Fatalf("report.Item.Code = %q, want %q", report.Item.Code, diagcontract.CodeProviderCLIMissing)
		}
		if authCalls != 0 {
			t.Fatalf("local auth probe ran %d times, want 0", authCalls)
		}
	})

	t.Run("Should skip local sign-in probe and allow open waiting and unknown pools", func(t *testing.T) {
		t.Parallel()
		starter := NewPreStarter(WithProviderProxy(&stubProviderProxyChecker{
			check: ProviderProxyCheck{Routed: true},
		}))
		authCalls := 0
		report := starter.PreStart(testutil.Context(t), baseProvider, &ProbeEnv{
			ProviderName: "codex",
			LookPath:     func(string) (string, error) { return "/usr/local/bin/codex-acp", nil },
			RunCommand: func(context.Context, ProviderAuthCommandSpec) (ProviderAuthCommandResult, error) {
				authCalls++
				return ProviderAuthCommandResult{ExitCode: 1, Stderr: "not logged in"}, nil
			},
		})
		if report.Item != nil {
			t.Fatalf("PreStart(routed ready).Item.Code = %q, want nil item", report.Item.Code)
		}
		if report.Cause != nil {
			t.Fatalf("PreStart(routed ready).Cause = %v, want nil", report.Cause)
		}
		if authCalls != 0 {
			t.Fatalf("local auth probe ran %d times, want 0", authCalls)
		}
	})

	t.Run("Should fail with provider_proxy_no_account without redirecting to direct login", func(t *testing.T) {
		t.Parallel()
		starter := NewPreStarter(WithProviderProxy(&stubProviderProxyChecker{
			check: ProviderProxyCheck{Routed: true, NoAccount: true},
		}))
		authCalls := 0
		report := starter.PreStart(testutil.Context(t), baseProvider, &ProbeEnv{
			ProviderName: "codex",
			LookPath:     func(string) (string, error) { return "/usr/local/bin/codex-acp", nil },
			RunCommand: func(context.Context, ProviderAuthCommandSpec) (ProviderAuthCommandResult, error) {
				authCalls++
				return ProviderAuthCommandResult{}, nil
			},
		})
		if report.Item == nil {
			t.Fatal("PreStart(no_account).Item = nil, want failure item")
		}
		if report.Item.Code != diagcontract.CodeProviderProxyNoAccount {
			t.Fatalf("Code = %q, want %q", report.Item.Code, diagcontract.CodeProviderProxyNoAccount)
		}
		if report.Item.Message != "No codex account in the proxy is signed in." {
			t.Fatalf("Message = %q", report.Item.Message)
		}
		if report.Item.SuggestedCommand != "Sign in again in CLIProxyAPI." {
			t.Fatalf("SuggestedCommand = %q", report.Item.SuggestedCommand)
		}
		if report.Item.Evidence["action"] == string(ProviderFailureActionLogin) {
			t.Fatalf("Evidence action = %v, must not redirect to direct login", report.Item.Evidence["action"])
		}
		if strings.Contains(strings.ToLower(report.Item.SuggestedCommand), "auth login") {
			t.Fatalf("SuggestedCommand redirected to direct login: %q", report.Item.SuggestedCommand)
		}
		if authCalls != 0 {
			t.Fatalf("local auth probe ran %d times, want 0", authCalls)
		}
	})

	t.Run("Should report proxy route failure without redirecting to direct sign-in", func(t *testing.T) {
		t.Parallel()
		starter := NewPreStarter(WithProviderProxy(&stubProviderProxyChecker{
			check: ProviderProxyCheck{
				Routed:       true,
				ErrorCode:    diagcontract.CodeProviderProxyUnreachable,
				ErrorMessage: "The provider proxy at http://127.0.0.1:8317 does not answer.",
				ErrorAction:  "Start the proxy, or run compozy provider proxy off.",
				Err:          errors.New("unreachable"),
			},
		}))
		report := starter.PreStart(testutil.Context(t), baseProvider, &ProbeEnv{
			ProviderName: "claude",
			LookPath:     func(string) (string, error) { return "/usr/local/bin/codex-acp", nil },
		})
		if report.Item == nil {
			t.Fatal("PreStart(proxy err).Item = nil, want failure item")
		}
		if report.Item.Code != diagcontract.CodeProviderProxyUnreachable {
			t.Fatalf("Code = %q, want %q", report.Item.Code, diagcontract.CodeProviderProxyUnreachable)
		}
		if report.Item.Evidence["action"] == string(ProviderFailureActionLogin) {
			t.Fatalf("proxy failure redirected to direct login")
		}
	})

	t.Run("Should bypass proxy readiness for bound_secret and none auth modes", func(t *testing.T) {
		t.Parallel()
		for _, mode := range []compozyconfig.ProviderAuthMode{
			compozyconfig.ProviderAuthModeBoundSecret,
			compozyconfig.ProviderAuthModeNone,
		} {
			t.Run("Should bypass proxy readiness for "+string(mode)+" auth mode", func(t *testing.T) {
				t.Parallel()
				checker := &stubProviderProxyChecker{
					check: ProviderProxyCheck{Routed: true, NoAccount: true},
				}
				starter := NewPreStarter(WithProviderProxy(checker))
				provider := baseProvider
				provider.AuthMode = mode
				provider.AuthStatusCmd = ""
				provider.AuthLoginCmd = ""
				if mode == compozyconfig.ProviderAuthModeBoundSecret {
					provider.CredentialSlots = []compozyconfig.ProviderCredentialSlot{{
						Name:      "api_key",
						TargetEnv: "TEST_API_KEY",
						SecretRef: "env:TEST_API_KEY",
						Required:  true,
					}}
				}
				matchedLookups := 0
				report := starter.PreStart(testutil.Context(t), provider, &ProbeEnv{
					ProviderName: "codex",
					LookPath:     func(string) (string, error) { return "/usr/local/bin/codex-acp", nil },
					LookupEnv: func(key string) (string, bool) {
						if key == "TEST_API_KEY" {
							matchedLookups++
							return "test-bound-key-value", true
						}
						return "", false
					},
					RunCommand: func(context.Context, ProviderAuthCommandSpec) (ProviderAuthCommandResult, error) {
						t.Fatalf("mode %s: unexpected auth status command execution", mode)
						return ProviderAuthCommandResult{}, nil
					},
				})
				if report.Item != nil {
					t.Fatalf("mode %s: PreStart().Item.Code = %q, want nil item", mode, report.Item.Code)
				}
				if report.Cause != nil {
					t.Fatalf("mode %s: PreStart().Cause = %v, want nil", mode, report.Cause)
				}
				if checker.calls != 0 {
					t.Fatalf("mode %s: CheckProviderProxy calls = %d, want 0", mode, checker.calls)
				}
				wantLookups := 0
				if mode == compozyconfig.ProviderAuthModeBoundSecret {
					wantLookups = 1
				}
				if matchedLookups != wantLookups {
					t.Fatalf("mode %s: TEST_API_KEY lookups = %d, want %d", mode, matchedLookups, wantLookups)
				}
			})
		}
	})
}
