// Suite: CLI execution error rendering
// Invariant: human diagnostics preserve the actionable message and suggested command carried by structured output.
// Boundary IN: root command execution error renderer.
// Boundary OUT: diagnostic authoring, owned by the originating domain packages.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/diagnosticcontract"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/version"
	"github.com/spf13/cobra"
)

func TestMachineLocalComputerFlag(t *testing.T) {
	t.Parallel()
	// Machine-local commands reject the target before they contact or change an installation.
	for _, args := range [][]string{
		{"daemon", "start"}, {"account", "status"}, {"computer", "list"}, {"remote", "status"},
		{"install"}, {"uninstall"}, {"update"},
	} {
		t.Run("Should refuse targeting from "+strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			code := ExecuteContext(t.Context(), append(args, "--computer=somewhere", "--json"), &stdout, &stderr)
			var failure contract.ErrorPayload
			if code != 2 || json.Unmarshal(stderr.Bytes(), &failure) != nil ||
				failure.Code != "flag_not_applicable" || !strings.Contains(failure.Error, strings.Join(args, " ")) {
				t.Fatalf(
					"machine-local computer flag exit %d, stdout %s, stderr %s",
					code,
					stdout.Bytes(),
					stderr.Bytes(),
				)
			}
		})
	}
}

func TestRenderHumanExecutionError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		err      error
		contains []string
	}{
		{
			name: "Should render policy remediation and configuration command",
			err: extensionpkg.ValidateUnverifiedSideLoad(
				"acme/blocked",
				"local_path",
				false,
				true,
			),
			contains: []string{
				"error: Unverified extension install is blocked",
				"This side-load is disabled by extensions marketplace policy.",
				"try: compozy config set extensions.trust.allow_unverified true",
			},
		},
		{
			name: "Should render daemon remediation command",
			err: newDaemonUnavailableError(
				"/tmp/compozy.sock",
				"GET",
				"/api/extensions",
				errors.New("connection refused"),
			),
			contains: []string{
				"error: Daemon unavailable",
				"CompozyOS daemon is not reachable at /tmp/compozy.sock",
				"try: compozy daemon start",
			},
		},
		{
			name: "Should explain how to correct the clock when sign-in proof fails",
			err:  accountLoginFailure("dpop_invalid"),
			contains: []string{
				"Couldn't verify this computer. Set its date and time automatically, then try signing in again.",
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var stderr bytes.Buffer
			if exitCode := writeExecutionError(&stderr, nil, test.err); exitCode == 0 {
				t.Fatal("writeExecutionError() exit code = 0, want failure")
			}
			for _, want := range test.contains {
				if !strings.Contains(stderr.String(), want) {
					t.Fatalf("writeExecutionError() = %q, want %q", stderr.String(), want)
				}
			}
		})
	}
}

func TestRenderWorkspaceConfigExecutionError(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve config rejection details and exit with config invalid", func(t *testing.T) {
		t.Parallel()
		payload := contract.ErrorPayload{
			Error:       `Unknown keys in "/project/.compozy/config.toml": defaults.ide. Remove the unknown keys.`,
			Code:        "workspace_config_invalid",
			ConfigPath:  "/project/.compozy/config.toml",
			UnknownKeys: []string{"defaults.ide"},
		}
		body, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		apiErr := readAPIErrorBody(http.StatusUnprocessableEntity, "422 Unprocessable Entity", body)
		var human bytes.Buffer
		if code := writeExecutionError(&human, []string{"workspace", "add", "/project"}, apiErr); code != 78 {
			t.Fatalf("exit = %d, want 78", code)
		}
		if !strings.Contains(human.String(), payload.Error) {
			t.Fatalf("human error = %q", human.String())
		}
		var structured bytes.Buffer
		if code := writeExecutionError(
			&structured,
			[]string{"workspace", "add", "/project", "-o", "json"},
			apiErr,
		); code != 78 {
			t.Fatalf("JSON exit = %d, want 78", code)
		}
		var actual contract.ErrorPayload
		if err := json.Unmarshal(structured.Bytes(), &actual); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(actual, payload) {
			t.Fatalf("JSON error = %#v, want %#v", actual, payload)
		}
	})
}

func TestRenderExtensionOperationExecutionError(t *testing.T) {
	t.Parallel()
	t.Run("Should report required input ids and recovery flags with exit two", func(t *testing.T) {
		t.Parallel()
		body := []byte(
			`{"error":"extension: inputs required","code":"extension_inputs_required","inputs":["token","workspace"]}`,
		)
		err := readAPIErrorBody(http.StatusUnprocessableEntity, "422 Unprocessable Entity", body)
		var stderr bytes.Buffer
		if code := writeExecutionError(&stderr, []string{"extension", "install", "compozy/sentry"}, err); code != 2 {
			t.Fatalf("missing inputs exit code = %d, want 2", code)
		}
		for _, want := range []string{"token", "workspace", "--input", "--input-file", "extension_inputs_required"} {
			if !strings.Contains(stderr.String(), want) {
				t.Fatalf("error output omitted %q: %s", want, stderr.String())
			}
		}
	})

	payload := contract.ExtensionOperationErrorPayload{
		Error: "extension already installed",
		Code:  "extension_exists",
		Diagnostic: &contract.DiagnosticItem{
			ID:               "extension.exists",
			Code:             "extension_exists",
			Category:         "extension",
			Title:            "Extension is already installed",
			Message:          "Remove the existing copy before restoring the built-in.",
			Severity:         "error",
			DataFreshness:    "live",
			SuggestedCommand: "compozy extension remove alpha",
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("json.Marshal(payload) error = %v", err)
	}
	operationErr := readAPIErrorBody(http.StatusConflict, "409 Conflict", body)

	t.Run("Should keep portable package failures on the documented exit code", func(t *testing.T) {
		t.Parallel()

		portablePayloads := []struct {
			name    string
			payload any
		}{

			{
				name: "Should use exit one and preserve issues for an invalid manifest",
				payload: contract.ExtensionValidationErrorPayload{
					Error: "invalid portable manifest",
					Diagnostic: &contract.DiagnosticItem{
						ID:            "extension.agent_plugin.manifest_invalid",
						Code:          diagnosticcontract.CodeExtensionAgentPluginManifestInvalid,
						Category:      diagnosticcontract.CategoryExtension,
						Severity:      diagnosticcontract.SeverityError,
						DataFreshness: diagnosticcontract.FreshnessLive,
					},
					Issues: []contract.ValidationIssue{{Field: "name", Message: "name is invalid"}},
				},
			},
		}
		for _, test := range portablePayloads {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()

				portableBody, err := json.Marshal(test.payload)
				if err != nil {
					t.Fatalf("json.Marshal(portable error) error = %v", err)
				}
				portableErr := readAPIErrorBody(
					http.StatusUnprocessableEntity,
					"422 Unprocessable Entity",
					portableBody,
				)
				if exitCode := cliExitCodeForError(portableErr); exitCode != 1 {
					t.Fatalf("cliExitCodeForError(portable error) = %d, want 1", exitCode)
				}
				if _, ok := test.payload.(contract.ExtensionValidationErrorPayload); ok {
					var stderr bytes.Buffer
					if exitCode := writeExecutionError(
						&stderr,
						[]string{"extension", "install", "./plugin", "-o", "json"},
						portableErr,
					); exitCode != 1 {
						t.Fatalf("writeExecutionError() exit code = %d, want 1", exitCode)
					}
					var rendered contract.ExtensionValidationErrorPayload
					if err := json.Unmarshal(stderr.Bytes(), &rendered); err != nil {
						t.Fatalf("json.Unmarshal(rendered validation error) error = %v", err)
					}
					if len(rendered.Issues) != 1 || rendered.Issues[0].Field != "name" {
						t.Fatalf("rendered validation issues = %#v, want name issue", rendered.Issues)
					}
				}
			})
		}
	})

	t.Run("Should render the diagnostic and retry command for humans", func(t *testing.T) {
		t.Parallel()

		var stderr bytes.Buffer
		if exitCode := writeExecutionError(&stderr, nil, operationErr); exitCode == 0 {
			t.Fatal("writeExecutionError() exit code = 0, want failure")
		}
		for _, want := range []string{
			"Extension is already installed",
			"Remove the existing copy before restoring the built-in.",
			"compozy extension remove alpha",
		} {
			if !strings.Contains(stderr.String(), want) {
				t.Fatalf("human error = %q, want %q", stderr.String(), want)
			}
		}
	})

	t.Run("Should preserve extension fields in structured output", func(t *testing.T) {
		t.Parallel()

		for _, format := range []string{"json", "jsonl", "toon"} {
			t.Run("Should preserve the exact error shape in "+format+" output", func(t *testing.T) {
				t.Parallel()

				var stderr bytes.Buffer
				args := []string{"extension", "enable", "alpha", "-o", format}
				if exitCode := writeExecutionError(&stderr, args, operationErr); exitCode == 0 {
					t.Fatal("writeExecutionError() exit code = 0, want failure")
				}
				switch format {
				case "json":
					var decoded contract.ExtensionOperationErrorPayload
					if err := json.Unmarshal(stderr.Bytes(), &decoded); err != nil {
						t.Fatalf("json.Unmarshal(json error) error = %v; output=%q", err, stderr.String())
					}
					if !reflect.DeepEqual(decoded, payload) {
						t.Fatalf("json error = %#v, want %#v", decoded, payload)
					}
				case "jsonl":
					var decoded struct {
						Type  string                                  `json:"type"`
						Error contract.ExtensionOperationErrorPayload `json:"error"`
					}
					if err := json.Unmarshal(stderr.Bytes(), &decoded); err != nil {
						t.Fatalf("json.Unmarshal(jsonl error) error = %v; output=%q", err, stderr.String())
					}
					if decoded.Type != clientErrorKey || !reflect.DeepEqual(decoded.Error, payload) {
						t.Fatalf("jsonl error = %#v, want type=%q payload=%#v", decoded, clientErrorKey, payload)
					}
				case "toon":
					want := "error{code,agents,env_name,declared_env,message}:\n" +
						"  extension_exists,\"\",\"\",\"\"," +
						"extension already installed"
					if strings.TrimSpace(stderr.String()) != want {
						t.Fatalf("TOON error = %q, want exact named fields %q", stderr.String(), want)
					}
				default:
					t.Fatalf("unexpected structured format %q", format)
				}
			})
		}
	})
}

func TestRootUnknownCommand(t *testing.T) {
	t.Parallel()
	t.Run("Should reject an unregistered root command", func(t *testing.T) {
		t.Parallel()
		_, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, &stubClient{}), "memory", "list")
		if err == nil || err.Error() != `unknown command "memory" for "compozy"` {
			t.Fatalf("root error = %v, want unknown memory command", err)
		}
	})
}

func TestRootAccountGate(t *testing.T) {
	t.Parallel()

	t.Run("Should report an unavailable daemon as a transport error", func(t *testing.T) {
		// RC-13: The gate requires a known account state before issuing sign-in guidance.
		t.Parallel()
		const socket = "/tmp/compozy-gate-fixture.sock"
		deps := newTestDeps(t, &daemonClient{
			target: LocalClientTarget(socket),
			httpClient: &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
				return nil, os.ErrNotExist
			})},
		})
		local := &cobra.Command{Use: "list"}
		root := &cobra.Command{Use: "compozy"}
		root.AddCommand(local)
		local.SetContext(t.Context())
		assertDaemonUnavailableDiagnostic(t, checkAccountGate(local, deps), socket)
	})

	for _, tc := range []struct {
		name        string
		readAccount roundTripperFunc
	}{
		{
			name: "Should admit uninstall while signed out",
			readAccount: func(*http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(`{"state":"signed_out","gate":"enforced","signed_in":false}`)),
				}, nil
			},
		},
		{
			name: "Should admit uninstall while the daemon is stopped",
			readAccount: func(*http.Request) (*http.Response, error) {
				return nil, os.ErrNotExist
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			deps := newTestDeps(t, &daemonClient{
				target:     LocalClientTarget("/tmp/compozy-gate-fixture.sock"),
				httpClient: &http.Client{Transport: tc.readAccount},
			})
			root := &cobra.Command{Use: "compozy"}
			uninstall := newUninstallCommand(deps)
			root.AddCommand(uninstall)
			uninstall.SetContext(t.Context())
			if err := checkAccountGate(uninstall, deps); err != nil {
				t.Fatalf("uninstall gate = %v, want admission", err)
			}
		})
	}
}

// UT-111. Root dispatch owns the one-release tombstones and their precedence over sign-in.
func TestRemovedGatewayCommands(t *testing.T) {
	previous := version.SignInRequired
	version.SignInRequired = "true"
	t.Cleanup(func() { version.SignInRequired = previous })

	for _, test := range []struct {
		args []string
		name string
	}{
		{[]string{"connect", "list"}, "compozy connect"},
		{[]string{"gateway", "status"}, "compozy gateway"},
		{[]string{"pair", "redeem", "--address", "https://example.test"}, "compozy pair"},
		{[]string{"device", "revoke", "device-1"}, "compozy device"},
		{[]string{"extension", "install", "kit", "--confirm-gateway-requirement=abc"}, "--confirm-gateway-requirement"},
	} {
		t.Run("Should return a tombstone for "+strings.Join(test.args, " "), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := ExecuteContext(t.Context(), test.args, &stdout, &stderr)
			want := test.name + " was removed in 0.8.0; use compozy computer — see https://compozy.com/docs/computers"
			if code != 2 || stdout.Len() != 0 || strings.TrimSpace(stderr.String()) != want {
				t.Fatalf("removed command = exit %d, stdout %q, stderr %q", code, &stdout, &stderr)
			}
		})
	}
}

func TestExtensionOperationLanguage(t *testing.T) {
	t.Run("Should keep dependency names, recovery flags and machine details", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		err := &extensionOperationAPIError{enabling: true, payload: contract.ExtensionOperationErrorPayload{
			Code:  diagnosticcontract.CodeExtensionDependenciesRequired,
			Error: "extension: dependencies required",
			Dependencies: []contract.ExtensionDependencyPayload{
				{Name: "active", State: "disabled"}, {Name: "waiting", State: "missing"},
			},
		}}
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "active (desativada), waiting (ausente)") ||
			!strings.Contains(got, "Ative primeiro: compozy extension enable active.") ||
			!strings.Contains(got, "Instale waiting primeiro") || !strings.Contains(got, "--with-dependencies") {
			t.Fatalf("human refusal = %q", got)
		}
		if !strings.Contains(err.Error(), "active (disabled), waiting (missing)") || cliExitCodeForError(err) != 2 {
			t.Fatalf("original refusal = %v", err)
		}
	})
	t.Run("Should preserve input IDs and recovery syntax in a required input response", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		err := &extensionOperationAPIError{payload: contract.ExtensionOperationErrorPayload{
			Code:   diagnosticcontract.CodeExtensionInputsRequired,
			Inputs: []string{"active", "waiting"},
		}}
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "Entradas obrigatórias da extensão: active, waiting") ||
			!strings.Contains(got, "--input id=value") || !strings.Contains(got, "(extension_inputs_required)") {
			t.Fatalf("human refusal = %q", got)
		}
		if !strings.HasPrefix(err.Error(), "extension inputs required: active, waiting.") {
			t.Fatalf("original refusal = %v", err)
		}
	})
}

func TestRemovedGatewayLanguage(t *testing.T) {
	t.Run("Should keep the replacement, URL and exit code", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		code, out, message := executeRootCommandWithExit(t, newTestDeps(t, &stubClient{}), "gateway", "status")
		if code != 2 || out != "" || !strings.Contains(message, "A versão 0.8.0 removeu compozy gateway") ||
			!strings.Contains(message, "Use compozy computer") ||
			!strings.Contains(message, "https://compozy.com/docs/computers") {
			t.Fatalf("gateway = %d, stdout = %q, stderr = %q", code, out, message)
		}
	})
}

func TestDaemonUnavailableLanguage(t *testing.T) {
	t.Run("Should preserve the socket, request and recovery command", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		err := newDaemonUnavailableError("/tmp/active.sock", http.MethodGet, "/api/extensions", os.ErrNotExist)
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "Daemon indisponível") ||
			!strings.Contains(got, "em /tmp/active.sock durante a solicitação GET /api/extensions.") ||
			!strings.Contains(got, "compozy daemon start") {
			t.Fatalf("daemon diagnostic = %q", got)
		}
		data, ok := marshalStructuredExecutionError([]string{"extension", "list", "-o", "json"}, err)
		var payload contract.ErrorPayload
		if !ok || json.Unmarshal(data, &payload) != nil || payload.Diagnostic == nil ||
			payload.Diagnostic.Title != "Daemon unavailable" ||
			payload.Diagnostic.Code != contract.CodeDaemonUnavailable {
			t.Fatalf("daemon diagnostic JSON = %s", data)
		}
	})
}

func TestOpenCommandLanguage(t *testing.T) {
	for _, item := range []struct {
		name  string
		cause error
		want  string
	}{
		{"Should retain the connection error", errors.New("offline"), "open: o daemon não está em execução: offline"},
		{"Should explain an incomplete address", nil, "open: o daemon não informou um endereço HTTP válido"},
	} {
		t.Run(item.name, func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", cliPortuguese)
			deps := newTestDeps(t, &stubClient{daemonStatusFn: func(context.Context) (DaemonStatus, error) {
				return DaemonStatus{}, item.cause
			}})
			deps.openBrowser = func(context.Context, string) error {
				t.Fatal("unexpected browser launch")
				return nil
			}
			var stderr bytes.Buffer
			code := executeContextWithDeps(t.Context(), deps, []string{openCommandKey}, io.Discard, &stderr)
			if code == 0 || !strings.Contains(stderr.String(), item.want) {
				t.Fatalf("open error = %q, exit = %d", stderr.String(), code)
			}
		})
	}
}

func TestAccountGateLanguage(t *testing.T) {
	t.Setenv("COMPOZY_LANG", cliPortuguese)
	for _, item := range []struct {
		name string
		mode OutputFormat
		want string
	}{
		{"Should localize the local deadline", OutputHuman, "sem entrar até 03/04 às 12:00. Para entrar, use "},
		{"Should preserve the machine mode notice", OutputJSON, "without sign-in until Apr 3, 12:00. Sign in: "},
	} {
		t.Run(item.name, func(t *testing.T) {
			until := time.Date(2026, time.April, 3, 12, 0, 0, 0, time.Local)
			payload, err := json.Marshal(contract.AccountStatusResponse{
				Gate: "grace", Grace: &contract.AccountGrace{Until: until},
			})
			if err != nil {
				t.Fatal(err)
			}
			client, _ := newRenameDaemonClient(t, map[string]string{"GET " + contract.AccountPath: string(payload)})
			deps := newTestDeps(t, client)
			var stderr bytes.Buffer
			root := &cobra.Command{Use: rootCompozyKey}
			configureRootFlags(root)
			cmd := &cobra.Command{Use: "list"}
			root.AddCommand(cmd)
			cmd.SetContext(t.Context())
			cmd.SetErr(&stderr)
			if err := cmd.ParseFlags([]string{"-o", string(item.mode)}); err != nil {
				t.Fatal(err)
			}
			err = checkAccountGate(cmd, deps)
			if err != nil || !strings.Contains(stderr.String(), item.want+"compozy account login\n") {
				t.Fatalf("gate notice = %q, error = %v", stderr.String(), err)
			}
		})
	}
	t.Run("Should explain the local token restriction without changing its code", func(t *testing.T) {
		client, _ := newRenameDaemonClient(t, map[string]string{
			"GET " + contract.AccountPath: `{"gate":"enforced","signed_in":true,"source":"token"}`,
		})
		root := &cobra.Command{Use: rootCompozyKey}
		cmd := &cobra.Command{Use: computerFlagName}
		root.AddCommand(cmd)
		cmd.SetContext(t.Context())
		err := checkAccountGate(cmd, newTestDeps(t, client))
		failure, ok := errors.AsType[*daemonAPIError](err)
		if !ok || failure.payload.Code != "account_token_local_only" {
			t.Fatalf("token gate error = %v", err)
		}
		if text, ok := renderHumanExecutionError(err); !ok || !strings.Contains(text, "só permitem o uso local") {
			t.Fatalf("token notice = %q", text)
		}
	})
}
