package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
)

func TestProviderModelClientRoutesGlobalActions(t *testing.T) {
	t.Parallel()

	t.Run("Should route refresh without a provider to the global endpoint", func(t *testing.T) {
		t.Parallel()

		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodPost || req.URL.Path != "/api/model-catalog/models/refresh" {
					return nil, fmt.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
				}
				return newHTTPResponse(http.StatusOK, `{"sources":[]}`), nil
			})},
		}
		if _, err := client.RefreshProviderModels(
			t.Context(),
			"  ",
			ProviderModelRefreshRequest{},
		); err != nil {
			t.Fatalf("RefreshProviderModels(blank provider) error = %v", err)
		}
	})

	t.Run("Should preserve classified refresh failure diagnostics", func(t *testing.T) {
		t.Parallel()
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
				return newHTTPResponse(
					http.StatusServiceUnavailable,
					`{"error":"discovery command failed: exit status 1","sources":[{"source_id":"provider_live:cursor","source_kind":"provider_live","provider_id":"cursor","refresh_state":"failed","failure_reason":"auth_required","last_error":"Authentication required api_key=sk-cursor-secret"}]}`,
				), nil
			})},
		}
		_, err := client.RefreshProviderModels(t.Context(), "cursor", ProviderModelRefreshRequest{})
		failure, ok := errors.AsType[*providerModelRefreshAPIError](err)
		if !ok || !strings.Contains(err.Error(), "cursor (auth_required): Sign in") ||
			strings.Contains(err.Error(), "exit status") {
			t.Fatalf("refresh error = %v, want classified human guidance", err)
		}
		if failure.cliExitCode() != apiStatusExitCode(http.StatusServiceUnavailable) {
			t.Fatal("refresh failure changed exit code")
		}
		encoded, ok := marshalStructuredExecutionError(
			[]string{"provider", "models", "refresh", "cursor", "-o", "json"},
			err,
		)
		if !ok || !strings.Contains(string(encoded), "auth_required") ||
			!strings.Contains(string(encoded), "exit status 1") ||
			strings.Contains(string(encoded), "sk-cursor-secret") {
			t.Fatalf("structured error = %s, want classified redacted diagnostics", encoded)
		}
	})

	t.Run("Should route status without a provider to the global endpoint", func(t *testing.T) {
		t.Parallel()

		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodGet || req.URL.Path != "/api/model-catalog/sources/status" {
					return nil, fmt.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
				}
				return newHTTPResponse(http.StatusOK, `{"sources":[]}`), nil
			})},
		}
		if _, err := client.ProviderModelStatus(t.Context(), " "); err != nil {
			t.Fatalf("ProviderModelStatus(blank provider) error = %v", err)
		}
	})
}

func TestProviderModelClientRequiresProviderIDForCuration(t *testing.T) {
	t.Parallel()

	client := &daemonClient{}

	t.Run("Should reject blank provider IDs for curation", func(t *testing.T) {
		t.Parallel()

		_, err := client.CurateProviderModel(t.Context(), " ", ProviderModelCurationRequest{})
		if err == nil {
			t.Fatal("CurateProviderModel(blank provider) error = nil, want validation error")
		}
		if !strings.Contains(err.Error(), "provider_id is required") {
			t.Fatalf("CurateProviderModel(blank provider) error = %v, want provider_id validation", err)
		}
	})

	t.Run("Should POST curation request and decode response", func(t *testing.T) {
		t.Parallel()

		hidden := false
		featured := true
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodPost ||
					req.URL.Path != "/api/model-catalog/providers/codex/models/curate" {
					return nil, fmt.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
				}
				body, err := io.ReadAll(req.Body)
				if err != nil {
					return nil, fmt.Errorf("read curation body: %w", err)
				}
				var payload ProviderModelCurationRequest
				if err := json.Unmarshal(body, &payload); err != nil {
					return nil, fmt.Errorf("decode curation body: %w", err)
				}
				if payload.ModelID != "gpt-5.6-sol" ||
					payload.Hidden == nil || *payload.Hidden ||
					payload.Featured == nil || !*payload.Featured {
					return nil, fmt.Errorf("unexpected curation payload: %#v", payload)
				}
				return newHTTPResponse(http.StatusOK, `{
					"model":{
						"provider_id":"codex",
						"model_id":"gpt-5.6-sol",
						"available":true,
						"availability_state":"available",
						"stale":false,
						"sources":[],
						"curated":true,
						"deprecated":false,
						"hidden":false,
						"featured":true
					},
					"apply":{
						"applied":true,
						"lifecycle":"live",
						"apply_record_id":"apply-1",
						"active_generation":1,
						"active_config_hash":"hash-1",
						"next_action":"none"
					}
				}`), nil
			})},
		}
		record, err := client.CurateProviderModel(
			t.Context(),
			"codex",
			ProviderModelCurationRequest{
				ModelID:  "gpt-5.6-sol",
				Hidden:   &hidden,
				Featured: &featured,
			},
		)
		if err != nil {
			t.Fatalf("CurateProviderModel() error = %v", err)
		}
		if record.Model.ProviderID != "codex" ||
			record.Model.ModelID != "gpt-5.6-sol" ||
			!record.Model.Curated ||
			!record.Model.Featured ||
			!record.Apply.Applied {
			t.Fatalf("CurateProviderModel() record = %#v, want curated featured applied model", record)
		}
		if record.Apply.Lifecycle != contract.SettingsApplyLifecycleLive {
			t.Fatalf("apply lifecycle = %q, want live", record.Apply.Lifecycle)
		}
	})
}

func TestProviderModelListValues(t *testing.T) {
	t.Parallel()

	t.Run("Should encode view filter into query values", func(t *testing.T) {
		t.Parallel()

		values := providerModelListValues(ProviderModelListQuery{View: providerModelViewAll})
		if got, want := values.Get("view"), providerModelViewAll; got != want {
			t.Fatalf("view query = %q, want %q", got, want)
		}
	})
}

// UT-043: the CLI sends the selected profile and explicit intent at the I/O boundary.
func TestProviderUsageCLIRequest(t *testing.T) {
	t.Run("Should filter refresh output to the requested provider in every output format", func(t *testing.T) {
		t.Parallel()
		for _, format := range []string{"json", "human"} {
			t.Run("Should filter "+format+" output", func(t *testing.T) {
				t.Parallel()
				client := &daemonClient{
					target: LocalClientTarget("/tmp/compozy.sock"),
					httpClient: &http.Client{
						Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
							var body contract.ProviderUsageRefreshRequest
							if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
								t.Fatal(err)
							}
							if len(body.ProviderIDs) != 1 || body.ProviderIDs[0] != "claude" {
								t.Fatalf("unexpected providers: %v", body.ProviderIDs)
							}
							return newHTTPResponse(
								http.StatusOK,
								`{"profile_id":"default","enabled":true,"tray":{"provider_id":"codex"},"targets":[{"provider_id":"codex","provider_name":"Codex","status":"ok"},{"provider_id":"claude","provider_name":"Claude","status":"signed_out"}]}`,
							), nil
						}),
					},
				}
				args := []string{"provider", "usage", "refresh", "claude"}
				if format == "json" {
					args = append(args, "-o", format)
				}
				stdout, _, err := executeRootCommand(t, newTestDeps(t, client), args...)
				if err != nil {
					t.Fatal(err)
				}
				if format == "json" {
					var env contract.ProviderUsageEnvelope
					if err := json.Unmarshal([]byte(stdout), &env); err != nil {
						t.Fatal(err)
					}
					if len(env.Targets) != 1 || env.Targets[0].ProviderID != "claude" || env.Tray != nil {
						t.Fatalf("unexpected filtered envelope: %+v", env)
					}
				} else if !strings.Contains(stdout, "Claude") || strings.Contains(stdout, "Codex") {
					t.Fatalf("unexpected filtered table: %s", stdout)
				}
			})
		}
	})

	t.Run("Should send selected profile and explicit intent on refresh", func(t *testing.T) {
		t.Parallel()
		var called bool
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				called = true
				var body contract.ProviderUsageRefreshRequest
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if req.Method != http.MethodPost || req.URL.Path != "/api/provider-usage/refresh" ||
					body.Profile != "work" ||
					body.Intent != "explicit" ||
					body.WaitMS == nil ||
					*body.WaitMS != 15000 {
					t.Fatalf("request: %+v", body)
				}
				return newHTTPResponse(http.StatusOK, `{"profile_id":"work","enabled":false,"targets":[]}`), nil
			})},
		}
		ctx := context.WithValue(t.Context(), profileReadSelectionContextKey{}, profileReadSelection{Profile: "work"})
		wait := (15 * time.Second).Milliseconds()
		if _, err := client.RefreshProviderUsage(
			ctx,
			contract.ProviderUsageRefreshRequest{Intent: "explicit", WaitMS: &wait},
		); err != nil {
			t.Fatal(err)
		}
		if !called {
			t.Fatal("request was not sent")
		}
	})
	t.Run(
		"Should list single-provider usage JSON and fail with exit code one on provider_not_found",
		func(t *testing.T) {
			t.Parallel()
			client := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{
					Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
						if req.Method != http.MethodGet {
							t.Fatalf("method = %s, want GET", req.Method)
						}
						switch req.URL.Path {
						case "/api/provider-usage/providers/codex":
							return newHTTPResponse(
								http.StatusOK,
								`{"profile_id":"default","enabled":true,"tray":null,"targets":[{"provider_id":"codex","provider_name":"Codex","status":"ok","windows":[{"label":"Session","used_percent":23},{"label":"Weekly","used_percent":72}]}]}`,
							), nil
						case "/api/provider-usage/providers/nope":
							return newHTTPResponse(
								http.StatusNotFound,
								`{"error":"provider \"nope\" not found","code":"provider_not_found"}`,
							), nil
						default:
							t.Fatalf("unexpected path %q", req.URL.Path)
							return nil, nil
						}
					}),
				},
			}
			stdout, _, err := executeRootCommand(
				t,
				newTestDeps(t, client),
				"provider",
				"usage",
				"list",
				"codex",
				"-o",
				"json",
			)
			if err != nil {
				t.Fatalf("provider usage list codex error = %v", err)
			}
			var env contract.ProviderUsageEnvelope
			if err := json.Unmarshal([]byte(stdout), &env); err != nil {
				t.Fatal(err)
			}
			if len(env.Targets) != 1 || env.Targets[0].ProviderID != "codex" || env.Tray != nil {
				t.Fatalf("unexpected list envelope: %+v", env)
			}
			if len(env.Targets[0].Windows) < 2 || env.Targets[0].Windows[1].UsedPercent == nil ||
				*env.Targets[0].Windows[1].UsedPercent != 72 {
				t.Fatalf("unexpected windows: %+v", env.Targets[0].Windows)
			}

			_, _, missingErr := executeRootCommand(t, newTestDeps(t, client), "provider", "usage", "list", "nope")
			if missingErr == nil {
				t.Fatal("expected provider_not_found error")
			}
			exit, ok := errors.AsType[interface {
				error
				cliExitCode() int
			}](missingErr)
			if !ok || exit.cliExitCode() != 1 || !strings.Contains(missingErr.Error(), "provider_not_found") {
				t.Fatalf("missing provider error = %v, want exit 1 containing provider_not_found", missingErr)
			}
		},
	)
	t.Run("Should map provider and profile not found errors to exit code one", func(t *testing.T) {
		t.Parallel()
		for _, body := range []string{`{"error":"provider \"nope\" not found","code":"provider_not_found"}`, `{"error":{"code":"profile_not_found","message":"profile not found","action":"choose profile"}}`} {
			err := providerUsageCLIError(readAPIErrorBody(http.StatusNotFound, "Not Found", []byte(body)))
			exit, ok := errors.AsType[interface {
				error
				cliExitCode() int
			}](err)
			if !ok || exit.cliExitCode() != 1 {
				t.Fatalf("exit contract: %v", err)
			}
		}
	})
	// UT-031: --accounts and --show-accounts wire account_names query and table output.
	t.Run("Should pass account_names=full only with --show-accounts and render account rows", func(t *testing.T) {
		t.Parallel()
		var queries []string
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				queries = append(queries, req.URL.RawQuery)
				label := "pe***@***.com"
				if req.URL.Query().Get("account_names") == "full" {
					label = "pedro@example.com"
				}
				body := fmt.Sprintf(
					`{"profile_id":"default","enabled":true,"targets":[{"provider_id":"claude","provider_name":"Claude Code","status":"ok","pool":{"state":"open","accounts_total":1,"accounts_available":1},"windows":[{"id":"pool","label":"1 of 1 available","kind":"other","used_percent":0}],"accounts":[{"id":"a1","label":%q,"plan":"max_20x","state":"available","windows":[{"id":"session","label":"Session","kind":"session","used_percent":25}]}]}]}`,
					label,
				)
				return newHTTPResponse(http.StatusOK, body), nil
			})},
		}
		maskedOut, _, err := executeRootCommand(t, newTestDeps(t, client), "provider", "usage", "list", "--accounts")
		if err != nil {
			t.Fatalf("usage list --accounts error = %v", err)
		}
		if !strings.Contains(maskedOut, "pe***@***.com") ||
			!strings.Contains(maskedOut, "Names are hidden. Use --show-accounts to show them.") {
			t.Fatalf("masked output = %s", maskedOut)
		}
		fullOut, _, err := executeRootCommand(
			t, newTestDeps(t, client), "provider", "usage", "list", "--accounts", "--show-accounts",
		)
		if err != nil {
			t.Fatalf("usage list --accounts --show-accounts error = %v", err)
		}
		if !strings.Contains(fullOut, "pedro@example.com") || strings.Contains(fullOut, "Names are hidden.") {
			t.Fatalf("full output = %s", fullOut)
		}
		jsonOut, _, err := executeRootCommand(
			t, newTestDeps(t, client), "provider", "usage", "list", "--show-accounts", "-o", "json",
		)
		if err != nil {
			t.Fatalf("usage list --show-accounts -o json error = %v", err)
		}
		if !strings.Contains(jsonOut, `"pedro@example.com"`) {
			t.Fatalf("full json output = %s", jsonOut)
		}
		if !slices.Equal(queries, []string{"", "account_names=full", "account_names=full"}) {
			t.Fatalf("queries = %v, want ['', 'account_names=full', 'account_names=full']", queries)
		}
	})
}

func TestProviderAdapterCLI(t *testing.T) {
	const adapter = `{"package":"pi-acp","state":"update_available","installed_version":"1.0.0",` +
		`"available_version":"1.1.0","baseline_version":"1.0.0","auto_update":true,"held":false,` +
		`"can_update":true,"can_roll_back":false}`
	run := func(t *testing.T, body string, args ...string) (requests []string, stdout string, err error) {
		t.Helper()
		client := struct {
			*profileAwareStubClient
			ProviderAdapterClient
		}{newDefaultProfileTestClient(&stubClient{}), &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				requests = append(requests, req.Method+" "+req.URL.EscapedPath())
				return newHTTPResponse(http.StatusOK, body), nil
			})},
		}}
		stdout, _, err = executeRootCommand(
			t,
			newTestDeps(t, client),
			append([]string{"provider", "adapter"}, args...)...)
		return requests, stdout, err
	}

	t.Run("Should route each action and print the same machine shape", func(t *testing.T) {
		t.Parallel()
		action := `{"provider":"pi","adapter":` + adapter + `}`
		for name, tc := range map[string]struct{ body, request string }{
			"status":   {`{"name":"pi","adapter":` + adapter + `}`, "GET /api/providers/pi"},
			"check":    {action, "POST /api/providers/pi/adapter/check"},
			"update":   {action, "POST /api/providers/pi/adapter/update"},
			"rollback": {action, "POST /api/providers/pi/adapter/rollback"},
		} {
			requests, stdout, err := run(t, tc.body, name, "pi", "-o", "json")
			if err != nil {
				t.Fatalf("%s error = %v", name, err)
			}
			if !slices.Equal(requests, []string{tc.request}) {
				t.Errorf("%s requests = %v, want %q", name, requests, tc.request)
			}
			var record contract.ProviderAdapterResponse
			if err := json.Unmarshal([]byte(stdout), &record); err != nil {
				t.Fatalf("%s output = %q: %v", name, stdout, err)
			}
			if record.Provider != "pi" || record.Adapter.AvailableVersion != "1.1.0" {
				t.Errorf("%s output = %+v, want the adapter of pi", name, record)
			}
		}
	})

	t.Run("Should reject a provider without a managed adapter", func(t *testing.T) {
		t.Parallel()
		_, _, err := run(t, `{"name":"custom"}`, "status", "custom")
		if err == nil || !strings.Contains(err.Error(), "does not manage the adapter") {
			t.Fatalf("status error = %v, want an unmanaged adapter", err)
		}
	})

	t.Run("Should translate the labels and the state only", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, stdout, err := run(t, `{"name":"pi","adapter":`+adapter+`}`, "status", "pi")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"Versão disponível", "atualização disponível", "1.1.0", "pi-acp"} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("status = %q, want %q", stdout, want)
			}
		}
	})
}
