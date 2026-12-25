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
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	compozydaemon "github.com/compozy/compozy/internal/daemon"
	"github.com/compozy/compozy/internal/diagnosticcontract"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/version"
	"github.com/spf13/cobra"
)

func TestMachineLocalComputerFlag(t *testing.T) {
	t.Parallel()
	// Machine-local commands reject the target before they contact or change an installation.
	for _, item := range []struct {
		command string
		args    []string
	}{
		{command: "daemon start"},
		{command: "account status"},
		{command: "computer list"},
		{command: "remote status"},
		{command: "install"},
		{command: "uninstall"},
		{command: "update"},
		{command: "config set", args: []string{"defaults.agent", "general"}},
		{command: "config unset", args: []string{"defaults.agent"}},
		{command: "config get", args: []string{"defaults.agent"}},
		{command: "config show"},
		{command: "config validate"},
		{command: "whoami"},
		{command: "version"},
		{command: "open"},
		{command: "completion bash"},
		{command: "vault key migrate"},
		{command: "skill create", args: []string{"api-review"}},
		{command: "provider auth login", args: []string{"claude"}},
		{command: "extension build"},
	} {
		t.Run("Should refuse targeting from "+item.command, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			args := slices.Concat(strings.Fields(item.command), item.args, []string{"--computer=somewhere", "--json"})
			code := ExecuteContextInHome(t.Context(), t.TempDir(), args, &stdout, &stderr)
			var failure contract.ErrorPayload
			if code != 2 || json.Unmarshal(stderr.Bytes(), &failure) != nil ||
				failure.Code != "flag_not_applicable" || !strings.Contains(failure.Error, item.command) {
				t.Fatalf(
					"machine-local computer flag exit %d, stdout %s, stderr %s",
					code,
					stdout.Bytes(),
					stderr.Bytes(),
				)
			}
		})
	}

	t.Run("Should accept the name of this computer", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		args := []string{"version", "--computer", localComputer}
		if code := ExecuteContextInHome(t.Context(), t.TempDir(), args, &stdout, &stderr); code != 0 {
			t.Fatalf("version --computer local exit %d, stderr %s", code, stderr.Bytes())
		}
	})

	t.Run("Should state for each command which computer it uses", func(t *testing.T) {
		t.Parallel()
		root := NewRootCommand()
		root.InitDefaultHelpCmd()
		root.InitDefaultCompletionCmd()
		known := make(map[string]bool)
		var visit func(*cobra.Command)
		visit = func(cmd *cobra.Command) {
			verb := commandVerb(cmd)
			known[verb] = true
			// A command without flag parsing never receives the flag.
			ignored := cmd.HasSubCommands() || cmd.DisableFlagParsing
			if !ignored && commandComputerScope(verb) == unknownComputerScope {
				t.Errorf("compozy %s has no line in computer_commands.go", verb)
			}
			for _, child := range cmd.Commands() {
				visit(child)
			}
		}
		visit(root)
		for line := range strings.Lines(selectedComputerCommands + thisComputerCommands) {
			if verb := strings.TrimSpace(line); verb != "" && !known[verb] {
				t.Errorf("computer_commands.go names the unknown command %q", verb)
			}
		}
	})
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

func TestUnknownSubcommand(t *testing.T) {
	t.Parallel()
	run := func(t *testing.T, args ...string) (int, string, string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := executeContextWithDeps(t.Context(), newWorkspaceTestDeps(t, &stubClient{}), args, &stdout, &stderr)
		return code, stdout.String(), stderr.String()
	}
	t.Run("Should refuse a word that is not a command of the group", func(t *testing.T) {
		t.Parallel()
		code, stdout, stderr := run(t, "daemon", "stats")
		if code != 2 || stdout != "" {
			t.Fatalf("daemon stats = exit %d, stdout %q", code, stdout)
		}
		for _, want := range []string{
			`error: unknown command "stats" for "compozy daemon"`, "\n\tstatus", "Run 'compozy daemon --help' for usage.",
		} {
			if !strings.Contains(stderr, want) {
				t.Errorf("daemon stats stderr = %q, want %q", stderr, want)
			}
		}
	})
	t.Run("Should give a script the usage error of the group", func(t *testing.T) {
		t.Parallel()
		code, stdout, stderr := run(t, "service", "restart", "-o", "json")
		var failure contract.ErrorPayload
		if err := json.Unmarshal([]byte(stderr), &failure); err != nil {
			t.Fatalf("service restart stderr = %q: %v", stderr, err)
		}
		if code != 2 || stdout != "" || failure.Code != "usage_error" {
			t.Fatalf("service restart = exit %d, stdout %q, error %#v", code, stdout, failure)
		}
	})
	for _, args := range [][]string{{"daemon"}, {"daemon", "--help"}, {"daemon", "help"}, {"daemon", "-o", "json"}} {
		t.Run("Should show the help of the group for "+strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			code, stdout, stderr := run(t, args...)
			if code != 0 || stderr != "" || !strings.Contains(stdout, "compozy daemon [command]") {
				t.Fatalf("%v = exit %d, stdout %q, stderr %q", args, code, stdout, stderr)
			}
		})
	}
}

func TestExtraArguments(t *testing.T) {
	t.Parallel()
	t.Run("Should make each command decide about its arguments", func(t *testing.T) {
		t.Parallel()
		var visit func(*cobra.Command)
		visit = func(cmd *cobra.Command) {
			// Cobra checks the words of the root command itself.
			if cmd.HasParent() && cmd.Runnable() && cmd.Args == nil {
				t.Errorf("%s ignores extra arguments: set Args", cmd.CommandPath())
			}
			for _, child := range cmd.Commands() {
				visit(child)
			}
		}
		visit(newRootCommand(commandDeps{}))
	})
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"Should not drop the name of an agent", []string{"session", "new", "reviewer"}, `use --agent "reviewer"`},
		{
			"Should not drop the name of a worktree",
			[]string{"session", "new", "--new-worktree", "feature-api"},
			`use --new-worktree="feature-api"`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			client := &stubClient{createSessionFn: func(context.Context, CreateSessionRequest) (SessionRecord, error) {
				t.Error("session new created a session with the defaults")
				return SessionRecord{}, nil
			}}
			code, _, stderr := executeRootCommandWithExit(t, newWorkspaceTestDeps(t, client), tc.args...)
			if code != 2 || !strings.Contains(stderr, tc.want) {
				t.Fatalf("%v = exit %d, stderr %q, want %q", tc.args, code, stderr, tc.want)
			}
		})
	}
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

func TestAccountGateWithoutDaemon(t *testing.T) {
	t.Parallel()

	find := func(t *testing.T, args ...string) *cobra.Command {
		t.Helper()
		cmd, _, err := newRootCommand(newTestDeps(t, &stubClient{})).Find(args)
		if err != nil || cmd.CommandPath() != "compozy "+strings.Join(args, " ") {
			t.Fatalf("Find(%v) = %v, %v; want that command", args, cmd, err)
		}
		cmd.SetContext(t.Context())
		return cmd
	}
	account := func(t *testing.T, readAccount roundTripperFunc) commandDeps {
		t.Helper()
		return newTestDeps(t, &daemonClient{
			target:     LocalClientTarget("/tmp/compozy-gate-fixture.sock"),
			httpClient: &http.Client{Transport: readAccount},
		})
	}
	stopped := func(*http.Request) (*http.Response, error) { return nil, os.ErrNotExist }
	signedOut := func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"state":"signed_out","gate":"enforced","signed_in":false}`)),
		}, nil
	}

	// Invariant: a command that works on files runs when no daemon can say who is signed in.
	for _, args := range [][]string{
		{"config", "validate"}, {"config", "set"}, {"whoami"}, {"doctor"}, {"support", "bundle"}, {"skill", "create"},
		{"extension", "init"}, {"extension", "build"}, {"extension", "validate"}, {"extension", "list"},
		{"extension", "install"}, {"extension", "enable"}, {"extension", "disable"},
		{"provider", "auth", "login"}, {"mcp", "auth", "status"},
	} {
		t.Run("Should gate "+strings.Join(args, " ")+" only on a known account", func(t *testing.T) {
			t.Parallel()
			if err := checkAccountGate(find(t, args...), account(t, stopped)); err != nil {
				t.Fatalf("gate without a daemon = %v, want admission", err)
			}
			err := checkAccountGate(find(t, args...), account(t, signedOut))
			failure, ok := errors.AsType[*daemonAPIError](err)
			if !ok || failure.payload.Code != "sign_in_required" {
				t.Fatalf("gate while signed out = %v, want sign_in_required", err)
			}
		})
	}
	for _, args := range [][]string{
		{"session", "list"}, {"extension", "dev"}, {"config", "reload"}, {"config", "apply-history"},
	} {
		t.Run("Should report the stopped daemon for "+strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			err := checkAccountGate(find(t, args...), account(t, stopped))
			assertDaemonUnavailableDiagnostic(t, err, "/tmp/compozy-gate-fixture.sock")
		})
	}

	t.Run("Should print the version without a daemon request", func(t *testing.T) {
		t.Parallel()
		deps := account(t, func(*http.Request) (*http.Response, error) {
			t.Error("version asked the daemon for the account")
			return nil, os.ErrNotExist
		})
		if err := checkAccountGate(find(t, "version"), deps); err != nil {
			t.Fatalf("version gate = %v, want admission", err)
		}
	})

	t.Run("Should stop a daemon that does not answer", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			deps := account(t, func(request *http.Request) (*http.Response, error) {
				<-request.Context().Done()
				return nil, request.Context().Err()
			})
			started := time.Now()
			if err := checkAccountGate(find(t, "daemon", "stop"), deps); err != nil {
				t.Fatalf("daemon stop gate = %v, want admission", err)
			}
			if waited := time.Since(started); waited > accountAdvisoryTimeout {
				t.Fatalf("daemon stop waited %s for the account, want at most %s", waited, accountAdvisoryTimeout)
			}
		})
	})
}

// Invariant: a local command reaches the daemon that runs, not the daemon that the file describes.
func TestLocalClientTargetFollowsRunningDaemon(t *testing.T) {
	t.Parallel()

	const recorded = "/run/user/compozy-recorded.sock"
	newFixture := func(t *testing.T, owner compozydaemon.LockOwner) (commandDeps, *ClientTarget) {
		t.Helper()
		deps := newTestDeps(t, &stubClient{})
		deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
			return compozydaemon.Info{PID: 42, Socket: recorded, StartedAt: fixedTestNow}, nil
		}
		deps.processAlive = func(pid int) bool { return pid == 42 }
		deps.inspectDaemonLock = func(string) (compozydaemon.LockOwner, error) { return owner, nil }
		target := &ClientTarget{}
		deps.newClient = func(selected ClientTarget) (DaemonClient, error) {
			*target = selected
			return &stubClient{}, nil
		}
		return deps, target
	}

	for _, test := range []struct {
		name  string
		owner compozydaemon.LockOwner
		want  string
	}{
		{
			name:  "Should use the recorded socket after an edit of daemon.socket",
			owner: compozydaemon.LockOwner{PID: 42, Held: true}, want: recorded,
		},
		{
			name:  "Should ignore a record that this home does not own",
			owner: compozydaemon.LockOwner{PID: 42}, want: "/run/user/compozy-edited.sock",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			deps, target := newFixture(t, test.owner)
			deps.loadConfig = func() (compozyconfig.Config, error) {
				return compozyconfig.Config{
					Daemon: compozyconfig.DaemonConfig{Socket: "/run/user/compozy-edited.sock"},
				}, nil
			}
			if _, err := clientFromDeps(deps); err != nil {
				t.Fatalf("clientFromDeps() error = %v", err)
			}
			if *target != LocalClientTarget(test.want) {
				t.Fatalf("client target = %+v, want %q", *target, test.want)
			}
		})
	}

	rejected := errors.New("config: toml: line 2: expected value")
	t.Run("Should reach the running daemon while the configuration does not load", func(t *testing.T) {
		t.Parallel()
		deps, target := newFixture(t, compozydaemon.LockOwner{PID: 42, Held: true})
		deps.loadConfig = func() (compozyconfig.Config, error) { return compozyconfig.Config{}, rejected }
		var warnings []error
		deps.configLoadWarning = func(err error) { warnings = append(warnings, err) }
		if _, err := clientFromDeps(deps); err != nil {
			t.Fatalf("clientFromDeps() error = %v", err)
		}
		if *target != LocalClientTarget(recorded) || len(warnings) != 1 || !errors.Is(warnings[0], rejected) {
			t.Fatalf("client target = %+v, warnings = %v; want the running daemon and one warning", *target, warnings)
		}
	})

	t.Run("Should name the validation command when no daemon runs", func(t *testing.T) {
		t.Parallel()
		deps, _ := newFixture(t, compozydaemon.LockOwner{})
		deps.processAlive = func(int) bool { return false }
		deps.loadConfig = func() (compozyconfig.Config, error) { return compozyconfig.Config{}, rejected }
		_, err := clientFromDeps(deps)
		if !errors.Is(err, rejected) {
			t.Fatalf("clientFromDeps() error = %v, want the load failure", err)
		}
		assertErrorContains(t, err, "compozy config validate")
	})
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

func TestOpenCommandPrintsTheURL(t *testing.T) {
	t.Parallel()

	for _, item := range []struct {
		name string
		host string
		args []string
		want string
	}{
		{"Should print the URL that the browser gets", "127.0.0.1", nil, "http://127.0.0.1:2123\n"},
		{"Should bracket an IPv6 host", "::1", nil, "http://[::1]:2123\n"},
		{"Should give a script the URL", "localhost", []string{"-o", "jsonl"}, `{"url":"http://localhost:2123"}` + "\n"},
	} {
		t.Run(item.name, func(t *testing.T) {
			t.Parallel()
			deps := newTestDeps(t, &stubClient{daemonStatusFn: func(context.Context) (DaemonStatus, error) {
				return DaemonStatus{HTTPHost: item.host, HTTPPort: 2123}, nil
			}})
			opened := ""
			deps.openBrowser = func(_ context.Context, target string) error {
				opened = target
				return nil
			}
			stdout, _, err := executeRootCommand(t, deps, append([]string{openCommandKey}, item.args...)...)
			if err != nil || stdout != item.want {
				t.Fatalf("open = %q, %v; want %q", stdout, err, item.want)
			}
			if opened == "" || !strings.Contains(stdout, opened) {
				t.Fatalf("browser URL = %q, want the printed URL %q", opened, stdout)
			}
		})
	}
}

// Invariant: a person confirms each permanent deletion, and a script keeps it with a warning until --yes is required.
// Owner: the question of the root command tree; the commands own their own requests.
func TestPermanentDeletion(t *testing.T) {
	t.Parallel()

	for _, item := range []struct {
		name     string
		args     []string
		question string
		routes   map[string]string
	}{
		{
			name: "workspace", args: []string{"workspace", "remove", "alpha"},
			question: "To keep the data, answer no and run: compozy workspace archive ws_alpha\n",
		},
		{name: "session", args: []string{"session", "remove", "sess_1"}, question: "sess_1 (Release notes)"},
		{
			name: "session tree", args: []string{"session", "remove", "sess_1", "--with-children"},
			question: "its child sessions",
		},
		{
			name: "vault secret", args: []string{"vault", "delete", "vault:sessions/sess_1/token"},
			question: "vault:sessions/sess_1/token",
		},
		{
			name: "Loop", args: []string{"loop", "delete", "--workspace", "alpha", "--name", "release"},
			question: "the Loop release",
		},
		{
			name: "automation job", args: []string{"automation", "jobs", "delete", "job_1"},
			question: "Nightly report (job_1)",
		},
		{
			name: "automation trigger", args: []string{"automation", "triggers", "delete", "trg_1"},
			question: "On push (trg_1)",
		},
		{
			name: "built-in extension", args: []string{"extension", "remove", "spec-cycle", "--permanent"},
			question: "spec-cycle stays removed",
		},
		{
			name: "computer", args: []string{"computer", "remove", "Build box", "--unlink"},
			question: "This also unlinks Build box from your account.\n",
			routes: map[string]string{
				"GET /api/computers":            `{"computers":[{"id":"cmp_one","name":"Build box"}]}`,
				"DELETE /api/computers/cmp_one": `{"removed":true}`,
			},
		},
		{
			name: "remote link", args: []string{"remote", "unlink"},
			question: "lose access to this computer",
			routes:   map[string]string{"DELETE " + contract.RemoteLinkPath: `{}`},
		},
		{
			name: "remote device", args: []string{"remote", "devices", "revoke", "dev_phone"},
			question: "The device dev_phone loses access",
			routes:   map[string]string{"DELETE " + contract.RemoteDevicesPath + "/dev_phone": `{}`},
		},
	} {
		t.Run("Should ask a person before it deletes a "+item.name, func(t *testing.T) {
			t.Parallel()
			deps, deletions := newDeletionTestDeps(t, item.routes)
			deps.inputIsTerminal = func(io.Reader) bool { return true }
			_, stderr, err := executeRootCommandWithInput(t, deps, "n\n", item.args...)
			assertErrorContains(t, err, "not confirmed; nothing was changed")
			if !strings.Contains(stderr, item.question) || !strings.HasSuffix(stderr, " [y/N] ") || deletions() != 0 {
				t.Fatalf("question = %q, deletions = %d, want %q and none", stderr, deletions(), item.question)
			}
		})

		t.Run("Should warn a script that deletes a "+item.name, func(t *testing.T) {
			t.Parallel()
			deps, deletions := newDeletionTestDeps(t, item.routes)
			_, stderr, err := executeRootCommand(t, deps, append(slices.Clone(item.args), "--json")...)
			if err != nil || deletions() != 1 || !strings.Contains(stderr, "Add --yes") {
				t.Fatalf("deletions = %d, warning = %q, error = %v", deletions(), stderr, err)
			}
		})

		t.Run("Should delete a confirmed "+item.name+" without a message", func(t *testing.T) {
			t.Parallel()
			deps, deletions := newDeletionTestDeps(t, item.routes)
			_, stderr, err := executeRootCommand(t, deps, append(slices.Clone(item.args), "--yes", "--json")...)
			if err != nil || deletions() != 1 || stderr != "" {
				t.Fatalf("deletions = %d, stderr = %q, error = %v", deletions(), stderr, err)
			}
		})
	}

	t.Run("Should delete after the answer yes", func(t *testing.T) {
		t.Parallel()
		deps, deletions := newDeletionTestDeps(t, nil)
		deps.inputIsTerminal = func(io.Reader) bool { return true }
		_, stderr, err := executeRootCommandWithInput(
			t, deps, "Y\n", "vault", "delete", "vault:sessions/sess_1/token",
		)
		if err != nil || deletions() != 1 || strings.Contains(stderr, "--yes") {
			t.Fatalf("deletions = %d, stderr = %q, error = %v", deletions(), stderr, err)
		}
	})

	t.Run("Should write only the error of a failed deletion", func(t *testing.T) {
		t.Parallel()
		cause := errors.New("vault is locked")
		deps := newTestDeps(t, &stubClient{
			deleteVaultSecretFn: func(context.Context, string) error { return cause },
		})
		_, stderr, err := executeRootCommand(t, deps, "vault", "delete", "vault:sessions/sess_1/token", "--json")
		if !errors.Is(err, cause) || stderr != "" {
			t.Fatalf("stderr = %q, error = %v, want only the failure", stderr, err)
		}
	})
}

// newDeletionTestDeps counts the deletions that reach the daemon. Routes select the HTTP client.
func newDeletionTestDeps(t *testing.T, routes map[string]string) (commandDeps, func() int) {
	t.Helper()
	if routes != nil {
		client, calls := newRenameDaemonClient(t, routes)
		return newTestDeps(t, client), func() int {
			count := 0
			for _, call := range calls() {
				if call.method == http.MethodDelete {
					count++
				}
			}
			return count
		}
	}
	var count atomic.Int32
	deleted := func() error { count.Add(1); return nil }
	deps := newWorkspaceTestDeps(t, &stubClient{
		getWorkspaceFn: func(context.Context, string) (WorkspaceDetailRecord, error) {
			return WorkspaceDetailRecord{
				Workspace: WorkspaceRecord{ID: "ws_alpha", Name: "alpha", RootDir: "/workspace/alpha"},
			}, nil
		},
		getSessionFn: func(context.Context, string) (SessionRecord, error) {
			return SessionRecord{ID: "sess_1", Name: "Release notes"}, nil
		},
		getAutomationJobFn: func(context.Context, string) (JobRecord, error) {
			return JobRecord{ID: "job_1", Name: "Nightly report"}, nil
		},
		getAutomationTriggerFn: func(context.Context, string) (TriggerRecord, error) {
			return TriggerRecord{ID: "trg_1", Name: "On push"}, nil
		},
		deleteWorkspaceFn: func(context.Context, string) error { return deleted() },
		deleteSessionFn: func(context.Context, string, bool, contract.SessionProcessPolicy) error {
			return deleted()
		},
		deleteVaultSecretFn: func(context.Context, string) error { return deleted() },
		deleteLoopFn: func(context.Context, string, string, agentidentity.Credentials) error {
			return deleted()
		},
		deleteAutomationJobFn:     func(context.Context, string) error { return deleted() },
		deleteAutomationTriggerFn: func(context.Context, string) error { return deleted() },
		removePermanentExtensionFn: func(_ context.Context, name string) (ManagedExtensionRemoveRecord, error) {
			return ManagedExtensionRemoveRecord{Name: name, Permanent: true}, deleted()
		},
	})
	markExtensionDaemonRunning(&deps)
	return deps, func() int { return int(count.Load()) }
}

// Invariant: Ctrl-C ends a command that waits for an answer, and the command changes nothing.
// Owner: the prompt reads of the root command tree.
func TestCancelAtAQuestion(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		{"session", "remove", "sess_1"},
		{"agent", "delete", "coder"},
	} {
		t.Run("Should end "+strings.Join(args[:2], " "), func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			input := &blockedInput{started: cancel, release: make(chan struct{})}
			t.Cleanup(func() { close(input.release) })
			deps, deletions := newDeletionTestDeps(t, nil)
			deps.inputIsTerminal = func(io.Reader) bool { return true }
			cmd := newRootCommand(deps)
			var stderr bytes.Buffer
			cmd.SetIn(input)
			cmd.SetOut(io.Discard)
			cmd.SetErr(&stderr)
			cmd.SetArgs(args)
			err := cmd.ExecuteContext(ctx)
			if !errors.Is(err, context.Canceled) || err.Error() != "cli: stopped by the user" {
				t.Fatalf("%q error = %v, want the end by the user", args, err)
			}
			if deletions() != 0 || !strings.HasSuffix(stderr.String(), "[y/N] \n") {
				t.Fatalf("%q deletions = %d, stderr = %q", args, deletions(), stderr.String())
			}
		})
	}
}

// blockedInput is a terminal where the user types nothing.
type blockedInput struct {
	started func()
	release chan struct{}
}

func (r *blockedInput) Read([]byte) (int, error) {
	r.started()
	<-r.release
	return 0, io.EOF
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
