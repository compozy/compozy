package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	compozydaemon "github.com/compozy/compozy/internal/daemon"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/extensionenv"
	"github.com/compozy/compozy/internal/extensioninput"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/vault"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type extensionFixtureOptions struct {
	capabilities []string
	permissions  []string
	requiresEnv  []string
}

type extensionSecretTestWriter struct {
	writes    int
	failAfter int
	err       error
}

type extensionSecretsProfileTestClient struct {
	*stubClient
	profilesByOperation map[string]string
}

func (c *extensionSecretsProfileTestClient) recordProfile(ctx context.Context, operation string) {
	c.profilesByOperation[operation] = profileQueryValues(ctx, nil).Get(profileFlagName)
}

func (c *extensionSecretsProfileTestClient) ListExtensionSecrets(
	ctx context.Context,
	_ string,
	_ string,
) (ExtensionSecretsRecord, error) {
	c.recordProfile(ctx, "list")
	return ExtensionSecretsRecord{DeclaredEnv: []string{"API_KEY"}}, nil
}

func (c *extensionSecretsProfileTestClient) SetExtensionSecrets(
	ctx context.Context,
	_ string,
	_ string,
	request SetExtensionSecretsRequest,
) (ExtensionSecretsRecord, error) {
	operation := "bind"
	if len(request.Bindings) == 1 && request.Bindings[0].Value != nil {
		operation = "set"
	}
	c.recordProfile(ctx, operation)
	return ExtensionSecretsRecord{DeclaredEnv: []string{"API_KEY"}}, nil
}

func (c *extensionSecretsProfileTestClient) DeleteExtensionSecret(
	ctx context.Context,
	_ string,
	_ string,
	_ string,
) error {
	c.recordProfile(ctx, "unset")
	return nil
}

func TestParseExtensionRemoteHeader(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name       string
		input      string
		wantServer string
		wantHeader string
		wantError  string
	}{
		{name: "Should leave an omitted mapping empty", input: ""},
		{
			name: "Should parse and trim one mapping", input: " deployment-api : X-Deployment-Key ",
			wantServer: "deployment-api", wantHeader: "X-Deployment-Key",
		},
		{
			name: "Should allow operator-owned authorization without OAuth", input: "deployment-api:Authorization",
			wantServer: "deployment-api", wantHeader: "Authorization",
		},
		{name: "Should reject a missing separator", input: "deployment-api", wantError: "<server>:<header>"},
		{name: "Should reject an empty server", input: ":X-Key", wantError: "server is required"},
		{name: "Should reject an empty header", input: "deployment-api:", wantError: "header is required"},
		{name: "Should reject an invalid server name", input: "bad/server:X-Key", wantError: "--remote-header server"},
		{
			name: "Should reject an invalid header name", input: "deployment-api:Bad Header",
			wantError: "--remote-header header",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			server, header, err := parseExtensionRemoteHeader(testCase.input)
			if testCase.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), testCase.wantError) {
					t.Fatalf(
						"parseExtensionRemoteHeader(%q) error = %v, want %q",
						testCase.input,
						err,
						testCase.wantError,
					)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseExtensionRemoteHeader(%q) error = %v", testCase.input, err)
			}
			if server != testCase.wantServer || header != testCase.wantHeader {
				t.Fatalf(
					"parseExtensionRemoteHeader(%q) = %q/%q, want %q/%q",
					testCase.input,
					server,
					header,
					testCase.wantServer,
					testCase.wantHeader,
				)
			}
		})
	}
}

func TestExtensionSecretsCommands(t *testing.T) {
	t.Parallel()
	t.Run("Should carry the selected profile through every binding operation", func(t *testing.T) {
		t.Parallel()

		client := &extensionSecretsProfileTestClient{
			stubClient: &stubClient{
				getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
					return WorkspaceDetailRecord{}, &workspacePathNotRegisteredError{path: ref}
				},
				listProfilesFn: func(context.Context) ([]contract.Profile, error) {
					return []contract.Profile{{ID: "profile-marketing", Name: "marketing", State: "active"}}, nil
				},
			},
			profilesByOperation: make(map[string]string),
		}
		deps, _ := newExtensionLocalDeps(t, client)
		deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
			return compozydaemon.Info{PID: 999, StartedAt: fixedTestNow}, nil
		}
		deps.processAlive = func(int) bool { return true }

		commands := []struct {
			name  string
			stdin string
			args  []string
		}{
			{
				name:  "set",
				stdin: "secret-value",
				args: []string{
					"extension", "secrets", "set", "kit", "--env", "API_KEY", "--value-stdin",
					"--profile", "marketing", "-o", "json",
				},
			},
			{
				name: "bind",
				args: []string{
					"extension", "secrets", "bind", "kit", "--env", "API_KEY",
					"--vault-ref", "vault:extensions/global/kit/profiles/profile-marketing/env/API_KEY",
					"--profile", "marketing", "-o", "json",
				},
			},
			{
				name: "list",
				args: []string{
					"extension", "secrets", "list", "kit", "--profile", "marketing", "-o", "json",
				},
			},
			{
				name: "unset",
				args: []string{
					"extension", "secrets", "unset", "kit", "--env", "API_KEY",
					"--profile", "marketing", "-o", "json",
				},
			},
		}
		for _, testCase := range commands {
			if _, _, err := executeRootCommandWithInput(t, deps, testCase.stdin, testCase.args...); err != nil {
				t.Fatalf("extension secrets %s error = %v", testCase.name, err)
			}
			if got := client.profilesByOperation[testCase.name]; got != "marketing" {
				t.Fatalf("extension secrets %s profile query = %q, want marketing", testCase.name, got)
			}
		}
	})
}

// Invariant: every embedded extension scaffold is discoverable from `extension init --help`.
// Owning layer: CLI extension authoring command.
// Canonical suite: no existing extension-init help suite owns this product contract.
func TestExtensionInitHelpListsEveryScaffoldTemplate(t *testing.T) {
	t.Parallel()

	stdout, _, err := executeRootCommand(t, commandDeps{}, "extension", "init", "--help")
	if err != nil {
		t.Fatalf("executeRootCommand(extension init --help) error = %v", err)
	}
	for _, template := range extensionpkg.ScaffoldTemplates() {
		if !strings.Contains(stdout, string(template)) {
			t.Fatalf("extension init --help omitted template %q", template)
		}
	}
}

func TestExtensionValidatePortableExitContract(t *testing.T) {
	t.Parallel()

	t.Run("Should show derived inputs and informational diagnostic codes", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, ".cursor-plugin"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(root, ".cursor-plugin", "plugin.json"),
			[]byte(
				`{"$schema":"https://agent-plugins.org/schemas/1.0.0/plugin.schema.json","name":"client","version":"1.0.0"}`,
			),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(root, "mcp.json"),
			[]byte(
				`{"mcpServers":{"remote":{"url":"https://${HOST}/mcp","headers":{"Authorization":"Bearer ${API_KEY}"}}}}`,
			),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		stdout, _, err := executeRootCommand(t, commandDeps{}, "extension", "validate", root)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"Inputs", "API_KEY", "secret", "HOST", "INFO", "client_mcp_discovered"} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("missing %q in %s", want, stdout)
			}
		}
		stdout, _, err = executeRootCommand(t, commandDeps{}, "extension", "validate", root, "-o", "json")
		if err != nil {
			t.Fatal(err)
		}
		var report contract.ExtensionValidatePayload
		if err := json.Unmarshal([]byte(stdout), &report); err != nil {
			t.Fatal(err)
		}
		if len(report.Inputs) != 2 || len(report.Issues) != 1 || report.Issues[0].Code != "client_mcp_discovered" ||
			report.Issues[0].Severity != contract.IssueSeverityInfo {
			t.Fatalf("report = %+v", report)
		}
	})

	t.Run("Should keep warn-only portable validation successful and daemonless", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join("..", "extension", "testdata", "agent-plugin-conformant")
		stdout, _, err := executeRootCommand(t, commandDeps{}, "extension", "validate", path)
		if err != nil {
			t.Fatalf("executeRootCommand(extension validate portable) error = %v", err)
		}
		for _, want := range []string{"Status:", "valid", "Format:", "agent plugin", "WARN"} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("portable validate output = %q, want %q", stdout, want)
			}
		}
	})

	t.Run("Should print a fatal portable report before returning exit failure", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		manifest := `{"$schema":"https://agent-plugins.org/schemas/1.0.0/plugin.schema.json","name":"Bad--Name"}`
		if err := os.WriteFile(filepath.Join(root, "plugin.json"), []byte(manifest), 0o600); err != nil {
			t.Fatalf("os.WriteFile(plugin.json) error = %v", err)
		}
		stdout, _, err := executeRootCommand(t, commandDeps{}, "extension", "validate", root)
		if err == nil || !strings.Contains(err.Error(), "extension bundle validation failed") {
			t.Fatalf("executeRootCommand(extension validate fatal) error = %v, want validation failure", err)
		}
		for _, want := range []string{"Status:", "invalid", "Format:", "agent plugin", "ERROR plugin.json"} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("fatal portable validate output = %q, want %q", stdout, want)
			}
		}
	})

	t.Run("Should preserve native human validation output", func(t *testing.T) {
		t.Parallel()

		path := writeExtensionFixture(t, "native-validation", extensionFixtureOptions{})
		stdout, _, err := executeRootCommand(t, commandDeps{}, "extension", "validate", path)
		if err != nil {
			t.Fatalf("executeRootCommand(extension validate native) error = %v", err)
		}
		if !strings.Contains(stdout, "Extension bundle validation") || !strings.Contains(stdout, "Consent:") ||
			strings.Contains(stdout, "Format:") || strings.Contains(stdout, "Would ingest") {
			t.Fatalf("native validate output changed shape: %q", stdout)
		}
	})
}

func TestExtensionLogsCursorRequiresItsStreamEpoch(t *testing.T) {
	t.Parallel()
	t.Run("Should reject a sequence cursor without its ring identity", func(t *testing.T) {
		t.Parallel()

		_, _, err := executeRootCommand(
			t,
			commandDeps{},
			"extension",
			"logs",
			"alpha",
			"--global",
			"--after",
			"12",
		)
		if err == nil || !strings.Contains(err.Error(), "--stream-epoch is required with --after") {
			t.Fatalf("extension logs cursor error = %v, want paired stream epoch refusal", err)
		}
	})
}

func TestExtensionLogsForwardsThePairedCursor(t *testing.T) {
	t.Parallel()
	t.Run("Should forward the paired cursor to the daemon client", func(t *testing.T) {
		t.Parallel()

		called := false
		client := &stubClient{
			extensionLogsFn: func(
				_ context.Context,
				workspaceRef string,
				name string,
				after int64,
				streamEpoch string,
			) (ExtensionLogsRecord, error) {
				called = true
				if workspaceRef != "" || name != "alpha" || after != 12 || streamEpoch != "epoch-alpha" {
					t.Fatalf(
						"ExtensionLogs() = workspace %q, name %q, after %d, epoch %q",
						workspaceRef,
						name,
						after,
						streamEpoch,
					)
				}
				return ExtensionLogsRecord{Logs: []ExtensionLogRecord{}, StreamEpoch: "epoch-alpha"}, nil
			},
		}
		deps, _ := newExtensionLocalDeps(t, client)
		deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
			return compozydaemon.Info{PID: 101, StartedAt: fixedTestNow}, nil
		}
		deps.processAlive = func(int) bool { return true }
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"extension",
			"logs",
			"alpha",
			"--global",
			"--after",
			"12",
			"--stream-epoch",
			"epoch-alpha",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("extension logs paired cursor error = %v", err)
		}
		if !called {
			t.Fatal("ExtensionLogs() was not called")
		}
		var output ExtensionLogsRecord
		if err := json.Unmarshal([]byte(stdout), &output); err != nil {
			t.Fatalf("json.Unmarshal(extension logs output) error = %v", err)
		}
		if output.StreamEpoch != "epoch-alpha" {
			t.Fatalf("extension logs output epoch = %q, want epoch-alpha", output.StreamEpoch)
		}
	})
}

func TestExtensionLogsFollowEmitsAnEmptyResetRecord(t *testing.T) {
	t.Parallel()
	t.Run("Should emit an identified empty reset record while following", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			streamExtensionLogsFn: func(
				_ context.Context,
				workspaceRef string,
				name string,
				after int64,
				streamEpoch string,
				handler SSEHandler,
			) error {
				if workspaceRef != "" || name != "alpha" || after != 4 || streamEpoch != "epoch-old" {
					t.Fatalf(
						"StreamExtensionLogs() = workspace %q, name %q, after %d, epoch %q",
						workspaceRef,
						name,
						after,
						streamEpoch,
					)
				}
				return endStream(handler(SSEEvent{
					Event: "extension_log_reset",
					Data: mustJSON(t, ExtensionLogsRecord{
						Logs: []ExtensionLogRecord{}, StreamEpoch: "epoch-new",
					}),
				}))
			},
		}
		deps, _ := newExtensionLocalDeps(t, client)
		deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
			return compozydaemon.Info{PID: 101, StartedAt: fixedTestNow}, nil
		}
		deps.processAlive = func(int) bool { return true }
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"extension",
			"logs",
			"alpha",
			"--global",
			"--follow",
			"--after",
			"4",
			"--stream-epoch",
			"epoch-old",
			"-o",
			"jsonl",
		)
		if err != nil {
			t.Fatalf("extension logs --follow error = %v", err)
		}
		var reset extensionLogResetRecord
		if err := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &reset); err != nil {
			t.Fatalf("json.Unmarshal(extension log reset) error = %v", err)
		}
		if reset.Event != "extension_log_reset" ||
			reset.StreamEpoch != "epoch-new" ||
			len(reset.Logs) != 0 {
			t.Fatalf("extension log reset = %#v, want identified empty reset", reset)
		}
	})
}

func (w *extensionSecretTestWriter) Write(data []byte) (int, error) {
	w.writes++
	if w.writes > w.failAfter {
		return 0, w.err
	}
	return len(data), nil
}

func TestExtensionSecretReaderReadsHiddenInput(t *testing.T) {
	t.Parallel()

	t.Run("Should return a trimmed hidden value", func(t *testing.T) {
		t.Parallel()

		input := openExtensionSecretTestInput(t)
		var output bytes.Buffer
		reader := newExtensionSecretReader(input, &output, func(io.Reader) bool { return true })
		reader.readPassword = func(int) ([]byte, error) { return []byte(" secret-value\r\n"), nil }

		value, err := reader.Read(t.Context(), "API_KEY")
		if err != nil {
			t.Fatalf("Read() error = %v", err)
		}
		if value != " secret-value" || output.String() != "API_KEY: \n" {
			t.Fatalf("Read() value=%q output=%q, want trimmed hidden value and prompt", value, output.String())
		}
	})

	t.Run("Should return a password read error", func(t *testing.T) {
		t.Parallel()

		input := openExtensionSecretTestInput(t)
		readErr := errors.New("password read failed")
		reader := newExtensionSecretReader(input, io.Discard, func(io.Reader) bool { return true })
		reader.readPassword = func(int) ([]byte, error) { return nil, readErr }

		_, err := reader.Read(t.Context(), "API_KEY")
		if !errors.Is(err, readErr) {
			t.Fatalf("Read() error = %v, want password read failure", err)
		}
	})

	t.Run("Should stop a hidden read that the user cancels", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		release := make(chan struct{})
		t.Cleanup(func() { close(release) })
		var output bytes.Buffer
		reader := newExtensionSecretReader(
			openExtensionSecretTestInput(t), &output, func(io.Reader) bool { return true },
		)
		reader.readPassword = func(int) ([]byte, error) {
			cancel()
			<-release
			return nil, io.EOF
		}

		_, err := reader.Read(ctx, "API_KEY")
		if !errors.Is(err, context.Canceled) || err.Error() != "cli: stopped by the user" ||
			output.String() != "API_KEY: \n" {
			t.Fatalf("Read() error = %v, output = %q, want the end by the user", err, output.String())
		}
	})

	t.Run("Should join password and newline write errors", func(t *testing.T) {
		t.Parallel()

		input := openExtensionSecretTestInput(t)
		readErr := errors.New("password read failed")
		newlineErr := errors.New("newline write failed")
		output := &extensionSecretTestWriter{failAfter: 1, err: newlineErr}
		reader := newExtensionSecretReader(input, output, func(io.Reader) bool { return true })
		reader.readPassword = func(int) ([]byte, error) { return nil, readErr }

		_, err := reader.Read(t.Context(), "API_KEY")
		if !errors.Is(err, readErr) || !errors.Is(err, newlineErr) {
			t.Fatalf("Read() error = %v, want joined read and newline failures", err)
		}
	})
}

func TestExtensionSecretLanguage(t *testing.T) {
	t.Run("Should localize hidden input failures while retaining the variable and cause", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		input := openExtensionSecretTestInput(t)
		var output bytes.Buffer
		reader := newExtensionSecretReader(input, &output, func(io.Reader) bool { return true })
		readErr := errors.New("active")
		reader.readPassword = func(int) ([]byte, error) { return nil, readErr }
		value, err := reader.Read(t.Context(), "API_KEY")
		if !errors.Is(err, readErr) || value != "" || output.String() != "API_KEY: \n" {
			t.Fatalf("hidden prompt = %q, %v", output.String(), err)
		}
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "segredo oculto \"API_KEY\" da extensão: active") {
			t.Fatalf("human error = %q", got)
		}
	})
	t.Run("Should preserve remote header identifiers and policy codes", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		bundle := extensionSecretsBundle(ExtensionSecretsRecord{
			Bindings: []contract.ExtensionSecretBindingPayload{
				{EnvName: "KEY", MCPServer: "active", HeaderName: "X-Key"},
			},
		})
		if got, err := bundle.human(); err != nil || !strings.Contains(got, "KEY (cabeçalho remoto active:X-Key)") {
			t.Fatalf("human binding = %q, %v", got, err)
		}
		_, _, err := parseExtensionRemoteHeader("active:Content-Type")
		assertErrorContains(t, err, "mcp header policy:")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "política de cabeçalhos MCP:") || !strings.HasSuffix(got, ": content-type") {
			t.Fatalf("human policy failure = %q", got)
		}
	})
}

func TestExtensionInputLanguage(t *testing.T) {
	t.Run("Should accept localized answers only in boolean prompts and keep extension text intact", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		var output bytes.Buffer
		prompter := extensionInputPrompter{
			output: &output, reader: bufio.NewReader(strings.NewReader("maybe\nsim\nnão\nsim\n")),
		}
		values, err := prompter.promptAll(t.Context(), []extensionPromptInput{
			{ID: "first", Prompt: "Extension", Type: extensionInputTypeBoolean, Required: true},
			{ID: "second", Prompt: "Use cache", Type: extensionInputTypeBoolean, Required: true},
			{ID: "text", Type: "string", Required: true},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(output.String(), "Extension [s/N]") ||
			!strings.Contains(output.String(), "Responda s ou n.") {
			t.Fatalf("localized prompt = %q", output.String())
		}
		if string(values["first"].Value) != toolBoolTrue || string(values["second"].Value) != toolBoolFalse ||
			string(values["text"].Value) != "\"sim\"" {
			t.Fatal("localized prompts changed a typed value")
		}
	})
}

func TestExtensionInputPrompterReadReportsOutputFailures(t *testing.T) {
	t.Parallel()

	t.Run("Should fail a hidden read whose trailing newline cannot be written", func(t *testing.T) {
		t.Parallel()

		input := openExtensionSecretTestInput(t)
		writeErr := errors.New("newline write failed")
		prompter := &extensionInputPrompter{
			input:        input,
			output:       &extensionSecretTestWriter{failAfter: 0, err: writeErr},
			reader:       bufio.NewReader(input),
			readPassword: func(int) ([]byte, error) { return []byte("secret-value"), nil },
		}

		value, err := prompter.read(t.Context(), true)
		if !errors.Is(err, writeErr) || value != "" {
			t.Fatalf("read() value=%q err=%v, want newline write failure and no value", value, err)
		}
	})

	t.Run("Should not start a hidden terminal read once the prompt is canceled", func(t *testing.T) {
		t.Parallel()

		input := openExtensionSecretTestInput(t)
		var started atomic.Bool
		prompter := &extensionInputPrompter{
			input:  input,
			output: io.Discard,
			reader: bufio.NewReader(input),
			readPassword: func(int) ([]byte, error) {
				started.Store(true)
				return []byte("secret-value"), nil
			},
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		value, err := prompter.read(ctx, true)
		if !errors.Is(err, errExtensionInputPromptAborted) || value != "" || started.Load() {
			t.Fatalf(
				"read() value=%q err=%v started=%v, want abort without a terminal read",
				value,
				err,
				started.Load(),
			)
		}
	})

	t.Run("Should join the abort with a cancellation newline write failure", func(t *testing.T) {
		t.Parallel()

		reader, writer := io.Pipe()
		t.Cleanup(func() {
			if err := writer.Close(); err != nil {
				t.Errorf("close prompt pipe: %v", err)
			}
		})
		writeErr := errors.New("newline write failed")
		prompter := &extensionInputPrompter{
			input:  reader,
			output: &extensionSecretTestWriter{failAfter: 0, err: writeErr},
			reader: bufio.NewReader(reader),
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		_, err := prompter.read(ctx, false)
		if !errors.Is(err, errExtensionInputPromptAborted) || !errors.Is(err, writeErr) {
			t.Fatalf("read() error = %v, want abort joined with newline write failure", err)
		}
	})
}

func openExtensionSecretTestInput(t *testing.T) *os.File {
	t.Helper()

	file, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatalf("os.Open(os.DevNull) error = %v", err)
	}
	t.Cleanup(func() {
		if err := file.Close(); err != nil {
			t.Fatalf("close extension secret test input: %v", err)
		}
	})
	return file
}

func TestExtensionInstallOfflinePersistsExtension(t *testing.T) {
	t.Parallel()

	// Invariant: a stale reachability probe cannot start an offline writer while
	// the daemon owns the home. Owner: CLI fallback; canonical suite: offline install.
	t.Run("Should refuse the offline fallback while the daemon singleton is held", func(t *testing.T) {
		t.Parallel()
		deps, homePaths := newExtensionLocalDeps(t, &stubClient{})
		lock, err := compozydaemon.AcquireLock(homePaths.DaemonLock, os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := lock.Release(); err != nil {
				t.Error(err)
			}
		}()
		_, err = withLocalExtensionRegistry(
			t.Context(),
			deps,
			func(*runtimeContext, localExtensionRegistry) (bool, error) {
				t.Error("offline registry opened while daemon singleton was held")
				return true, nil
			},
		)
		if !errors.Is(err, compozydaemon.ErrAlreadyRunning) {
			t.Fatalf("offline writer = %v", err)
		}
	})

	deps, homePaths := newExtensionLocalDeps(t, &stubClient{})
	dir := writeExtensionFixture(t, "alpha-ext", extensionFixtureOptions{})

	stdout, _, err := executeRootCommand(
		t,
		deps,
		"extension",
		"install",
		dir,
		"--allow-unverified",
		"--yes",
		"-o",
		"json",
	)
	if err != nil {
		t.Fatalf("extension install error = %v", err)
	}

	var item ExtensionRecord
	if err := json.Unmarshal([]byte(stdout), &item); err != nil {
		t.Fatalf("json.Unmarshal(install) error = %v", err)
	}
	if item.Name != "alpha-ext" || item.DaemonRunning {
		t.Fatalf("install payload = %#v, want local installed extension", item)
	}

	info := getInstalledExtension(t, homePaths, "alpha-ext")
	if !info.Enabled {
		t.Fatal("installed extension enabled = false, want default-on install")
	}
	if !info.Provenance.AllowUnverified {
		t.Fatalf("installed provenance allow_unverified = false, want true")
	}
}

func TestExtensionInstallOfflineRequiresSideLoadPolicy(t *testing.T) {
	t.Parallel()
	t.Run("Should reject an offline side-load when live policy is disabled", func(t *testing.T) {
		t.Parallel()

		deps, homePaths := newExtensionLocalDeps(t, &stubClient{})
		deps.loadConfig = func() (compozyconfig.Config, error) {
			cfg := compozyconfig.DefaultWithHome(homePaths)
			cfg.Extensions.Trust.AllowUnverified = false
			return cfg, nil
		}
		dir := writeExtensionFixture(t, "blocked-offline-ext", extensionFixtureOptions{})

		_, _, err := executeRootCommand(
			t,
			deps,
			"extension",
			"install",
			dir,
			"--allow-unverified",
			"--yes",
			"-o",
			"json",
		)
		if !errors.Is(err, extensionpkg.ErrExtensionUnverifiedPolicyBlocked) {
			t.Fatalf("extension install policy error = %v, want ErrExtensionUnverifiedPolicyBlocked", err)
		}
	})
}

func TestPrepareExtensionInstallMissingDirectory(t *testing.T) {
	t.Parallel()

	_, err := prepareExtensionInstall(filepath.Join(t.TempDir(), "missing"))
	if err == nil || !strings.Contains(err.Error(), "stat install path") {
		t.Fatalf("prepareExtensionInstall(missing) error = %v, want stat install path", err)
	}
}

func TestExtensionInstallOfflineInvalidManifest(t *testing.T) {
	t.Parallel()

	deps, _ := newExtensionLocalDeps(t, &stubClient{})
	dir := t.TempDir()
	writeExtensionManifest(t, filepath.Join(dir, "extension.toml"), `[extension]
version = "0.1.0"
description = "broken"
min_compozy_version = "0.5.0"

[resources]
`)

	_, _, err := executeRootCommand(t, deps, "extension", "install", dir, "-o", "json")
	if err == nil || !errors.Is(err, extensionpkg.ErrManifestInvalid) {
		t.Fatalf("extension install invalid manifest error = %v, want ErrManifestInvalid", err)
	}
}

func TestInstallPreparedExtensionDetectsChecksumMismatch(t *testing.T) {
	t.Parallel()

	_, homePaths := newExtensionLocalDeps(t, &stubClient{})
	dir := writeExtensionFixture(t, "checksum-ext", extensionFixtureOptions{})
	prepared, err := prepareExtensionInstall(dir)
	if err != nil {
		t.Fatalf("prepareExtensionInstall() error = %v", err)
	}

	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("changed"), 0o644); err != nil {
		t.Fatalf("os.WriteFile(README.md) error = %v", err)
	}

	registry, cleanup := openExtensionRegistry(t, homePaths)
	defer cleanup()

	if err := installPreparedExtension(
		homePaths,
		registry,
		prepared,
		fixedTestNow,
		true,
		false,
	); err == nil ||
		!errors.Is(err, extensionpkg.ErrExtensionChecksumMismatch) {
		t.Fatalf("installPreparedExtension(checksum mismatch) error = %v, want ErrExtensionChecksumMismatch", err)
	}
}

func TestExtensionInstallAndRemoveOfflinePreservesSourceDirectory(t *testing.T) {
	t.Parallel()

	deps, homePaths := newExtensionLocalDeps(t, &stubClient{})
	sourceDir := writeExtensionFixture(t, "local-remove-ext", extensionFixtureOptions{})

	if _, _, err := executeRootCommand(
		t,
		deps,
		"extension",
		"install",
		sourceDir,
		"--allow-unverified",
		"--yes",
		"-o",
		"json",
	); err != nil {
		t.Fatalf("extension install error = %v", err)
	}

	info := getInstalledExtension(t, homePaths, "local-remove-ext")
	wantManifestPath := filepath.Join(extensionpkg.ManagedInstallPath(homePaths, "local-remove-ext"), "extension.toml")
	if info.ManifestPath != wantManifestPath {
		t.Fatalf("installed manifest path = %q, want %q", info.ManifestPath, wantManifestPath)
	}
	if _, err := os.Stat(filepath.Join(sourceDir, "extension.toml")); err != nil {
		t.Fatalf("source manifest stat after install error = %v", err)
	}

	if _, _, err := executeRootCommand(t, deps, "extension", "remove", "local-remove-ext", "-o", "json"); err == nil ||
		!strings.Contains(err.Error(), "running daemon") {
		t.Fatalf("extension remove offline error = %v, want running daemon requirement", err)
	}

	if _, err := os.Stat(filepath.Join(sourceDir, "extension.toml")); err != nil {
		t.Fatalf("source manifest stat after offline remove rejection error = %v", err)
	}
	if _, err := os.Stat(
		extensionpkg.ManagedInstallPath(homePaths, "local-remove-ext"),
	); err != nil {
		t.Fatalf("managed install dir stat after offline remove rejection error = %v", err)
	}
}

// The offline CLI must distinguish saved inputs from shell-only names in each profile.
func TestExtensionListOfflineInputBindings(t *testing.T) {
	t.Parallel()

	deps, homePaths := newExtensionLocalDeps(t, &stubClient{})
	opts := extensionFixtureOptions{requiresEnv: []string{"REGION", "ZONE", "UNBOUND_TOKEN", "BARE_TOKEN"}}
	deps.getenv = func(key string) string {
		if slices.Contains(opts.requiresEnv, key) {
			return "shell-private-value"
		}
		return ""
	}
	const name = "input-ext"
	dir := writeExtensionFixture(t, name, opts)
	writeExtensionManifest(t, filepath.Join(dir, "extension.toml"), extensionFixtureManifest(name, opts)+`
[[inputs]]
id = "region"
prompt = "Region"
type = "string"
required = true
binding = { type = "env", name = "REGION" }

[[inputs]]
id = "zone"
prompt = "Zone"
type = "string"
required = true
binding = { type = "env", name = "ZONE" }

[resources.mcp_servers.geo]
command = "geo"
env = { REGION = "region", ZONE = "zone" }
`)
	installExtensionFixture(t, homePaths, dir)
	seedOfflineExtensionInputs(t, deps, name)
	workspaceDir := writeExtensionFixture(t, "workspace-ext", extensionFixtureOptions{})
	installExtensionFixture(
		t,
		homePaths,
		workspaceDir,
		extensionpkg.WithInstallScope(extensionpkg.InstallationScope{WorkspaceID: "ws-1"}),
	)

	for _, tc := range []struct {
		profile string
		flags   []string
		want    []string
	}{
		{"default", nil, []string{"UNBOUND_TOKEN"}},
		{"work", []string{"--profile", "work"}, []string{"REGION", "UNBOUND_TOKEN", "ZONE"}},
	} {
		t.Run("Should list daemon-only names for the "+tc.profile+" profile", func(t *testing.T) {
			// The profiles share one offline registry and its exclusive home lock.
			args := append([]string{"extension", "list", "-o", "json"}, tc.flags...)
			stdout, stderr, err := executeRootCommand(t, deps, args...)
			if err != nil {
				t.Fatalf("list for %s failed: %v", tc.profile, err)
			}
			for _, private := range []string{"shell-private-value", "stored-private-value", "vault:"} {
				if strings.Contains(stdout+stderr, private) {
					t.Fatal("extension list exposed an input value or Vault reference")
				}
			}
			var items []ExtensionRecord
			if err := json.Unmarshal([]byte(stdout), &items); err != nil {
				t.Fatalf("decode extension list: %v", err)
			}
			if len(items) != 1 || items[0].Name != name || items[0].Profile != tc.profile ||
				items[0].Enabled != (tc.profile == "default") {
				t.Fatalf("expected one extension with the selected profile and enablement for %s", tc.profile)
			}
			if got := items[0]; !slices.Equal(got.DaemonEnv, tc.want) || len(got.MissingEnv) != 0 {
				t.Fatalf(
					"%s daemon_env = %q, want %q, missing_env = %q, want none",
					tc.profile,
					got.DaemonEnv,
					tc.want,
					got.MissingEnv,
				)
			}
		})
	}
}

func seedOfflineExtensionInputs(t *testing.T, deps commandDeps, name string) {
	t.Helper()
	ctx := t.Context()
	_, err := withLocalExtensionRegistry(
		ctx,
		deps,
		func(runtime *runtimeContext, registry localExtensionRegistry) (bool, error) {
			db := registry.db
			if err := db.InsertWorkspace(ctx, workspacepkg.Workspace{
				ID:        "ws-1",
				RootDir:   t.TempDir(),
				Name:      "test-workspace",
				CreatedAt: fixedTestNow,
				UpdatedAt: fixedTestNow,
			}); err != nil {
				return false, err
			}
			profiles, err := profile.NewManager(profile.WithStore(db), profile.WithHomePaths(runtime.HomePaths))
			if err != nil {
				return false, err
			}
			work, err := profiles.Create(ctx, profile.CreateInput{Name: "work"})
			if err != nil {
				return false, err
			}
			if err := registry.SetEnabledForProfile(name, work.ID, false); err != nil {
				return false, err
			}
			for _, binding := range []extensionenv.Binding{
				{
					ExtensionName: name, ProfileID: store.DefaultProfileID, EnvName: "REGION", InputID: "region",
					SecretRef: vault.ExtensionProfileSecretRef(name, store.DefaultProfileID, "", "REGION"), Kind: extensionenv.BindingKind,
				},
				{
					ExtensionName: name, EnvName: "BARE_TOKEN",
					SecretRef: vault.ExtensionSecretRef(name, "", "BARE_TOKEN"), Kind: extensionenv.BindingKind,
				},
				{
					ExtensionName: name, ProfileID: store.DefaultProfileID, EnvName: "UNBOUND_TOKEN", Inactive: true,
					SecretRef: vault.ExtensionProfileSecretRef(name, store.DefaultProfileID, "", "UNBOUND_TOKEN"), Kind: extensionenv.BindingKind,
				},
				{
					ExtensionName: name, WorkspaceID: "ws-1", EnvName: "UNBOUND_TOKEN",
					SecretRef: vault.ExtensionSecretRef(name, "ws-1", "UNBOUND_TOKEN"), Kind: extensionenv.BindingKind,
				},
			} {
				if err := db.PutEnvBinding(ctx, binding); err != nil {
					return false, err
				}
			}
			instance := extensioninput.Instance{Extension: name, ProfileID: store.DefaultProfileID}
			return true, db.ExtensionInputs.Apply(ctx, instance, []extensioninput.Mutation{
				{
					InputID: "zone",
					After: &extensioninput.Record{
						Type:      "string",
						Value:     json.RawMessage(`"stored-private-value"`),
						Active:    true,
						UpdatedAt: fixedTestNow,
					},
				},
			})
		},
	)
	if err != nil {
		t.Fatalf("seed offline extension inputs: %v", err)
	}
}

func TestExtensionListFormatsOffline(t *testing.T) {
	t.Parallel()

	t.Run("Should retain details and skill counts from installed string declarations", func(t *testing.T) {
		const name = "saved-ext"
		dir := t.TempDir()
		manifest := filepath.Join(dir, "extension.toml")
		body := extensionFixtureManifest(name, extensionFixtureOptions{requiresEnv: []string{"SAVED_TOKEN"}})
		writeExtensionManifest(t, manifest, body+`skills = ["skills"]`)
		skill := filepath.Join(dir, "skills", "saved")
		if err := os.MkdirAll(skill, 0o755); err != nil {
			t.Fatal(err)
		}
		content := []byte("---\nname: saved\ndescription: A saved skill\n---\nUse the saved skill.\n")
		if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), content, 0o644); err != nil {
			t.Fatal(err)
		}
		installed := &extensionpkg.ExtensionInfo{Name: name, Version: "0.1.0", ManifestPath: manifest}
		deps, _ := newExtensionLocalDeps(t, &stubClient{})
		item, err := withLocalExtensionRegistry(
			t.Context(),
			deps,
			func(_ *runtimeContext, registry localExtensionRegistry) (ExtensionRecord, error) {
				return registry.localExtensionRecord(
					t.Context(),
					installed,
					deps.now,
					func(string) string { return "" },
					extensionpkg.ProfileLens{ID: store.DefaultProfileID, Name: configDefaultKey},
				)
			},
		)
		if err != nil || item.Description != "CLI extension test fixture" ||
			item.Contents.Skills != 1 || !slices.Equal(item.MissingEnv, []string{"SAVED_TOKEN"}) ||
			!slices.Equal(item.RequiresEnv, []string{"SAVED_TOKEN"}) {
			t.Fatalf("saved extension = %+v, error = %v", item, err)
		}
	})

	deps, homePaths := newExtensionLocalDeps(t, &stubClient{})
	dir := writeExtensionFixture(t, "list-ext", extensionFixtureOptions{
		capabilities: []string{"tool.provider"},
	})
	installExtensionFixture(t, homePaths, dir)

	t.Run("Should human", func(t *testing.T) {
		stdout, _, err := executeRootCommand(t, deps, "extension", "list", "-o", "human")
		if err != nil {
			t.Fatalf("extension list human error = %v", err)
		}
		for _, token := range []string{
			"Extensions",
			"Name",
			"Version",
			"Update",
			"Type",
			"State",
			"Capabilities",
			"list-ext",
			"tool.provider",
		} {
			if !strings.Contains(stdout, token) {
				t.Fatalf("human output missing %q: %s", token, stdout)
			}
		}
	})

	t.Run("Should json", func(t *testing.T) {
		stdout, _, err := executeRootCommand(t, deps, "extension", "list", "-o", "json")
		if err != nil {
			t.Fatalf("extension list json error = %v", err)
		}
		var items []ExtensionRecord
		if err := json.Unmarshal([]byte(stdout), &items); err != nil {
			t.Fatalf("json.Unmarshal(list) error = %v", err)
		}
		if len(items) != 1 || items[0].Name != "list-ext" || items[0].Type != "subprocess" {
			t.Fatalf("list json = %#v, want one subprocess extension", items)
		}
	})

	t.Run("Should toon", func(t *testing.T) {
		stdout, _, err := executeRootCommand(t, deps, "extension", "list", "-o", "toon")
		if err != nil {
			t.Fatalf("extension list toon error = %v", err)
		}
		if !strings.Contains(
			stdout,
			"extensions[1]{name,version,update,type,state,source,missing_env,capabilities,unmet_dependencies}:",
		) {
			t.Fatalf("toon output = %q, want extensions TOON table", stdout)
		}
	})
}

func TestExtensionEnableDisableOffline(t *testing.T) {
	t.Parallel()

	deps, homePaths := newExtensionLocalDeps(t, &stubClient{})
	dir := writeExtensionFixture(t, "toggle-ext", extensionFixtureOptions{})
	installExtensionFixture(t, homePaths, dir)

	registry, cleanup := openExtensionRegistry(t, homePaths)
	if err := registry.Disable("toggle-ext"); err != nil {
		t.Fatalf("registry.Disable() error = %v", err)
	}
	cleanup()

	if _, _, err := executeRootCommand(t, deps, "extension", "enable", "toggle-ext", "-o", "json"); err == nil ||
		!strings.Contains(err.Error(), "running daemon") {
		t.Fatalf("extension enable offline error = %v, want running daemon requirement", err)
	}

	if _, _, err := executeRootCommand(t, deps, "extension", "disable", "toggle-ext", "-o", "json"); err == nil ||
		!strings.Contains(err.Error(), "running daemon") {
		t.Fatalf("extension disable offline error = %v, want running daemon requirement", err)
	}
}

func TestExtensionRemovalProfileSelection(t *testing.T) {
	t.Parallel()
	// Invariant: removal forwards the explicit profile before choosing global/workspace transport and refuses unknown profiles.
	// Owner: CLI profile-selection boundary. Canonical suite: extension_test.go.
	for _, test := range []struct {
		name, flag, env, want string
		invalid               bool
	}{
		{name: "Should carry a root profile selector through global removal", flag: "marketing", want: "marketing"},
		{name: "Should carry an environment profile through global removal", env: "marketing", want: "marketing"},
		{name: "Should prefer the explicit profile over the environment", flag: "work", env: "marketing", want: "work"},
		{name: "Should reject an unknown profile before removing anything", flag: "missing-profile", invalid: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			removed := ""
			removals := 0
			client := &stubClient{
				listProfilesFn: func(context.Context) ([]contract.Profile, error) {
					return []contract.Profile{
						{
							ID:    "profile-marketing",
							Name:  "marketing",
							State: "active",
						},
						{ID: "profile-work", Name: "work", State: "active"},
					}, nil
				},
				getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
					return WorkspaceDetailRecord{}, &workspacePathNotRegisteredError{path: ref}
				},
				removeExtensionFn: func(ctx context.Context, name string) (ManagedExtensionRemoveRecord, error) {
					removals++
					removed = profileQueryValues(ctx, nil).Get(profileFlagName)
					if name != "dev-cycle" {
						t.Fatalf("removed extension = %s", name)
					}
					return ManagedExtensionRemoveRecord{Name: name, Status: "removed"}, nil
				},
			}
			deps, _ := newExtensionLocalDeps(t, client)
			previousGetenv := deps.getenv
			deps.getenv = func(key string) string {
				if key == profileEnvName {
					return test.env
				}
				return previousGetenv(key)
			}
			deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
				return compozydaemon.Info{PID: 101, StartedAt: fixedTestNow}, nil
			}
			deps.processAlive = func(int) bool { return true }
			args := []string{"extension", "remove", "dev-cycle", "--global", "-o", "json"}
			if test.flag != "" {
				args = append([]string{"--profile", test.flag}, args...)
			}
			_, _, err := executeRootCommand(t, deps, args...)
			if test.invalid {
				typed, ok := errors.AsType[*profileCommandError](err)
				if !ok || typed.payload.Error.Code != "profile_not_found" {
					t.Fatalf("unknown profile error = %v", err)
				}
				if removals != 0 {
					t.Fatalf("invalid profile removed attachment in %s", removed)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if removals != 1 || removed != test.want {
				t.Fatalf("removal profile = %q, want %q", removed, test.want)
			}
		})
	}
}

func TestExtensionScopedReadsResolveStableWorkspaceID(t *testing.T) {
	t.Parallel()

	t.Run("Should carry the selected profile through unscoped list and status reads", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			listProfilesFn: func(context.Context) ([]contract.Profile, error) {
				return []contract.Profile{{ID: "profile-marketing", Name: "marketing", State: "active"}}, nil
			},
			getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
				return WorkspaceDetailRecord{}, &workspacePathNotRegisteredError{path: ref}
			},
			listExtensionsFn: func(ctx context.Context) ([]ExtensionRecord, error) {
				if got, want := profileQueryValues(ctx, nil).Get(profileFlagName), "marketing"; got != want {
					t.Fatalf("ListExtensions() profile query = %q, want %q", got, want)
				}
				return []ExtensionRecord{{Name: "kit", State: "active"}}, nil
			},
			extensionStatusFn: func(ctx context.Context, name string) (ExtensionRecord, error) {
				if got, want := profileQueryValues(ctx, nil).Get(profileFlagName), "marketing"; got != want {
					t.Fatalf("ExtensionStatus() profile query = %q, want %q", got, want)
				}
				return ExtensionRecord{Name: name, State: "active"}, nil
			},
		}
		deps, _ := newExtensionLocalDeps(t, client)
		deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
			return compozydaemon.Info{PID: 101, StartedAt: fixedTestNow}, nil
		}
		deps.processAlive = func(int) bool { return true }

		for _, args := range [][]string{
			{"extension", "list", "--profile", "marketing", "-o", "json"},
			{"extension", "status", "kit", "--profile", "marketing", "-o", "json"},
		} {
			if _, _, err := executeRootCommand(t, deps, args...); err != nil {
				t.Fatalf("executeRootCommand(%v) error = %v", args, err)
			}
		}
	})

	t.Run("Should list the resolved workspace extension overlay", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			listProfilesFn: func(context.Context) ([]contract.Profile, error) {
				return []contract.Profile{{ID: "profile-marketing", Name: "marketing", State: "active"}}, nil
			},
			getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
				if got, want := ref, "workspace-alias"; got != want {
					t.Fatalf("GetWorkspace() ref = %q, want %q", got, want)
				}
				return WorkspaceDetailRecord{Workspace: WorkspaceRecord{
					ID: "workspace-stable", Name: "workspace-alias", RootDir: t.TempDir(),
				}}, nil
			},
			listExtensionsScopedFn: func(ctx context.Context, workspaceRef string) ([]ExtensionRecord, error) {
				if got := profileQueryValues(ctx, nil).Get(profileFlagName); got != "marketing" {
					t.Fatalf("ListExtensionsScoped() profile query = %q, want marketing", got)
				}
				if got, want := workspaceRef, "workspace-stable"; got != want {
					t.Fatalf("ListExtensionsScoped() workspace = %q, want %q", got, want)
				}
				return []ExtensionRecord{{
					Name: "dev-extension", WorkspaceID: workspaceRef, Source: "workspace", Dev: true,
				}}, nil
			},
		}
		deps, _ := newExtensionLocalDeps(t, client)
		deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
			return compozydaemon.Info{PID: 101, StartedAt: fixedTestNow}, nil
		}
		deps.processAlive = func(int) bool { return true }

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"extension",
			"list",
			"--workspace",
			"workspace-alias",
			"--profile",
			"marketing",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("extension list --workspace error = %v", err)
		}
		var items []ExtensionRecord
		if err := json.Unmarshal([]byte(stdout), &items); err != nil {
			t.Fatalf("json.Unmarshal(scoped list) error = %v", err)
		}
		if len(items) != 1 || items[0].Name != "dev-extension" || !items[0].Dev {
			t.Fatalf("scoped list = %#v, want dev extension overlay", items)
		}
	})

	t.Run("Should read status from the resolved workspace extension overlay", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			listProfilesFn: func(context.Context) ([]contract.Profile, error) {
				return []contract.Profile{{ID: "profile-marketing", Name: "marketing", State: "active"}}, nil
			},
			getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
				if got, want := ref, "workspace-alias"; got != want {
					t.Fatalf("GetWorkspace() ref = %q, want %q", got, want)
				}
				return WorkspaceDetailRecord{Workspace: WorkspaceRecord{
					ID: "workspace-stable", Name: "workspace-alias", RootDir: t.TempDir(),
				}}, nil
			},
			extensionStatusScopedFn: func(
				ctx context.Context,
				workspaceRef string,
				name string,
			) (ExtensionRecord, error) {
				if got := profileQueryValues(ctx, nil).Get(profileFlagName); got != "marketing" {
					t.Fatalf("ExtensionStatusScoped() profile query = %q, want marketing", got)
				}
				if got, want := workspaceRef, "workspace-stable"; got != want {
					t.Fatalf("ExtensionStatusScoped() workspace = %q, want %q", got, want)
				}
				if got, want := name, "dev-extension"; got != want {
					t.Fatalf("ExtensionStatusScoped() name = %q, want %q", got, want)
				}
				return ExtensionRecord{
					Name: name, WorkspaceID: workspaceRef, Source: "workspace", Dev: true, State: "active",
				}, nil
			},
		}
		deps, _ := newExtensionLocalDeps(t, client)
		deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
			return compozydaemon.Info{PID: 101, StartedAt: fixedTestNow}, nil
		}
		deps.processAlive = func(int) bool { return true }

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"extension",
			"status",
			"dev-extension",
			"--workspace",
			"workspace-alias",
			"--profile",
			"marketing",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("extension status --workspace error = %v", err)
		}
		var item ExtensionRecord
		if err := json.Unmarshal([]byte(stdout), &item); err != nil {
			t.Fatalf("json.Unmarshal(scoped status) error = %v", err)
		}
		if item.Name != "dev-extension" || !item.Dev || item.State != "active" {
			t.Fatalf("scoped status = %#v, want active dev extension overlay", item)
		}
	})

	t.Run("Should read inventory through the selected profile", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			listProfilesFn: func(context.Context) ([]contract.Profile, error) {
				return []contract.Profile{{ID: "profile-marketing", Name: "marketing", State: "active"}}, nil
			},
			getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
				return WorkspaceDetailRecord{}, &workspacePathNotRegisteredError{path: ref}
			},
			extensionInventoryFn: func(ctx context.Context, name string) (ExtensionInventoryRecord, error) {
				if got := profileQueryValues(ctx, nil).Get(profileFlagName); got != "marketing" {
					t.Fatalf("ExtensionInventory() profile query = %q, want marketing", got)
				}
				if name != "dev-extension" {
					t.Fatalf("ExtensionInventory() name = %q, want dev-extension", name)
				}
				return ExtensionInventoryRecord{Extension: name, Enabled: true}, nil
			},
		}
		deps, _ := newExtensionLocalDeps(t, client)
		deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
			return compozydaemon.Info{PID: 101, StartedAt: fixedTestNow}, nil
		}
		deps.processAlive = func(int) bool { return true }

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"extension",
			"inventory",
			"dev-extension",
			"--profile",
			"marketing",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("extension inventory --profile error = %v", err)
		}
		var inventory ExtensionInventoryRecord
		if err := json.Unmarshal([]byte(stdout), &inventory); err != nil {
			t.Fatalf("json.Unmarshal(inventory) error = %v", err)
		}
		if inventory.Extension != "dev-extension" || !inventory.Enabled {
			t.Fatalf("inventory = %#v, want enabled dev-extension", inventory)
		}
	})
}

func TestExtensionStatusOnlineUsesDaemonClient(t *testing.T) {
	t.Parallel()

	expected := ExtensionRecord{
		Name:          "runtime-ext",
		Version:       "1.2.3",
		Type:          "subprocess",
		Source:        "user",
		Enabled:       true,
		State:         "active",
		Capabilities:  []string{"tool.provider"},
		Permissions:   []string{"tasks/create"},
		PID:           4242,
		UptimeSeconds: 120,
		Health:        "healthy",
		DaemonRunning: true,
	}
	deps, _ := newExtensionLocalDeps(t, &stubClient{
		extensionStatusFn: func(_ context.Context, name string) (ExtensionRecord, error) {
			if name != "runtime-ext" {
				t.Fatalf("ExtensionStatus() name = %q, want %q", name, "runtime-ext")
			}
			return expected, nil
		},
	})
	deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
		return compozydaemon.Info{PID: 999, StartedAt: fixedTestNow}, nil
	}
	deps.processAlive = func(int) bool { return true }

	stdout, _, err := executeRootCommand(t, deps, "extension", "status", "runtime-ext", "-o", "json")
	if err != nil {
		t.Fatalf("extension status error = %v", err)
	}

	var item ExtensionRecord
	if err := json.Unmarshal([]byte(stdout), &item); err != nil {
		t.Fatalf("json.Unmarshal(status) error = %v", err)
	}
	if !reflect.DeepEqual(item, expected) {
		t.Fatalf("status payload = %#v, want %#v", item, expected)
	}
}

func TestExtensionStatusOfflineUsesRegistryState(t *testing.T) {
	t.Parallel()

	deps, homePaths := newExtensionLocalDeps(t, &stubClient{})
	dir := writeExtensionFixture(t, "offline-ext", extensionFixtureOptions{
		capabilities: []string{"tool.provider"},
	})
	installExtensionFixture(t, homePaths, dir)

	_, _, err := executeRootCommand(t, deps, "extension", "status", "offline-ext", "-o", "json")
	if err == nil || !strings.Contains(err.Error(), "running daemon") {
		t.Fatalf("extension status offline error = %v, want running daemon requirement", err)
	}
}

func TestExtensionStatusOfflineReportsMissingEnvWithoutLeakingValues(t *testing.T) {
	t.Parallel()

	deps, homePaths := newExtensionLocalDeps(t, &stubClient{})
	deps.getenv = func(key string) string {
		switch key {
		case "PRESENT_TOKEN", "GITHUB_PAT":
			return "super-secret-present-value"
		case "REGION":
			return "private-region"
		}
		return ""
	}
	opts := extensionFixtureOptions{requiresEnv: []string{"PRESENT_TOKEN", "MISSING_TOKEN", "REGION", "GITHUB_PAT"}}
	dir := writeExtensionFixture(t, "env-ext", opts)
	writeExtensionManifest(t, filepath.Join(dir, "extension.toml"), extensionFixtureManifest("env-ext", opts)+`
[[inputs]]
id = "region"
prompt = "Region"
type = "string"
required = true
binding = { type = "env", name = "REGION" }

[resources.mcp_servers.geo]
command = "geo"
env = { REGION = "region" }

[subprocess.env]
GITHUB_PAT = "{{env:GITHUB_PAT}}"
`)
	installExtensionFixture(t, homePaths, dir)

	deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
		return compozydaemon.Info{PID: 999, StartedAt: fixedTestNow}, nil
	}
	deps.processAlive = func(int) bool { return true }
	statusClient := &stubClient{
		extensionStatusFn: func(_ context.Context, name string) (ExtensionRecord, error) {
			if name != "env-ext" {
				t.Fatalf("ExtensionStatus() name = %q, want env-ext", name)
			}
			return withLocalExtensionRegistry(
				t.Context(),
				deps,
				func(_ *runtimeContext, registry localExtensionRegistry) (ExtensionRecord, error) {
					info, err := registry.Get(name)
					if err != nil {
						return ExtensionRecord{}, err
					}
					return registry.localExtensionRecord(
						t.Context(),
						info,
						deps.now,
						deps.getenv,
						extensionpkg.ProfileLens{
							ID: store.DefaultProfileID, Name: configDefaultKey,
						},
					)
				},
			)
		},
	}
	deps.newClient = func(ClientTarget) (DaemonClient, error) {
		return statusClient, nil
	}

	stdout, _, err := executeRootCommand(t, deps, "extension", "status", "env-ext", "-o", "json")
	if err != nil {
		t.Fatalf("extension status env-ext error = %v", err)
	}
	if strings.Contains(stdout, "super-secret-present-value") {
		t.Fatalf("extension status leaked env value:\n%s", stdout)
	}

	var item ExtensionRecord
	if err := json.Unmarshal([]byte(stdout), &item); err != nil {
		t.Fatalf("json.Unmarshal(status env-ext) error = %v", err)
	}
	if !reflect.DeepEqual(item.RequiresEnv, opts.requiresEnv) {
		t.Fatalf("RequiresEnv = %#v, want %q", item.RequiresEnv, opts.requiresEnv)
	}
	if !slices.Equal(item.DaemonEnv, []string{"PRESENT_TOKEN", "REGION"}) ||
		strings.Contains(stdout, "private-region") {
		t.Fatal("daemon_env must combine unforwarded names without their values")
	}
	if !reflect.DeepEqual(item.MissingEnv, []string{"MISSING_TOKEN"}) {
		t.Fatalf("MissingEnv = %#v, want MISSING_TOKEN", item.MissingEnv)
	}

	human, _, err := executeRootCommand(t, deps, "extension", "status", "env-ext")
	if err != nil {
		t.Fatalf("extension status human env-ext error = %v", err)
	}
	if !strings.Contains(human, "Missing Env") || !strings.Contains(human, "MISSING_TOKEN") {
		t.Fatalf("extension status human = %q, want missing env diagnostic", human)
	}
	if strings.Contains(human, "super-secret-present-value") || strings.Contains(human, "private-region") {
		t.Fatal("extension status human output leaked an environment value")
	}
}

func TestExtensionInstallUsesDaemonClientWhenRunning(t *testing.T) {
	t.Parallel()
	// Invariant: preview and install receive the same explicit scope and resolved workspace ID.
	// Owner: CLI request construction; canonical suite: TestExtensionInstallUsesDaemonClientWhenRunning.
	for _, scenario := range []struct {
		name          string
		flags         []string
		envProfile    string
		wantScope     string
		wantWorkspace string
		wantProfile   string
		wantEnable    bool
		failEnable    bool
		jsonOutput    bool
	}{
		{name: "Should preserve omitted selectors"},
		{name: "Should return activation failure in command JSON", flags: []string{"--enable", "-o", "json"}, wantEnable: true, failEnable: true, jsonOutput: true},
		{name: "Should forward enable for install and preview", flags: []string{"--enable", "-o", "json"}, wantEnable: true, jsonOutput: true},
		{name: "Should keep successful exit and show retry when enable fails", flags: []string{"--enable"}, wantEnable: true, failEnable: true},
		{name: "Should forward an explicit global profile", flags: []string{"--scope", "global", "--profile", "marketing"}, wantScope: "global", wantProfile: "marketing"},
		{name: "Should resolve workspace and profile for both requests", flags: []string{"--workspace", "alpha", "--profile", "marketing"}, wantScope: "workspace", wantWorkspace: "ws-alpha", wantProfile: "marketing"},
		{name: "Should honor explicit environment profile", envProfile: "marketing", wantProfile: "marketing"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()
			dir := writeExtensionFixture(t, "scope-install-ext", extensionFixtureOptions{})
			var previewed, installed *InstallExtensionRequest
			deps, _ := newExtensionLocalDeps(t, &stubClient{
				listProfilesFn: func(context.Context) ([]contract.Profile, error) {
					return []contract.Profile{
						{ID: "default", Name: "default", State: "active"},
						{ID: "profile-marketing", Name: "marketing", State: "active"},
					}, nil
				},
				getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
					if ref != "alpha" {
						t.Fatalf("workspace lookup = %q", ref)
					}
					return WorkspaceDetailRecord{Workspace: WorkspaceRecord{ID: "ws-alpha"}}, nil
				},
				previewExtensionInstallFn: func(_ context.Context, request InstallExtensionRequest) (ExtensionInstallPreviewRecord, error) {
					previewed = &request
					return ExtensionInstallPreviewRecord{Name: "scope-install-ext"}, nil
				},
				installExtensionFn: func(_ context.Context, request InstallExtensionRequest) (ExtensionRecord, error) {
					installed = &request
					item := ExtensionRecord{Name: "scope-install-ext", Enabled: request.Enable && !scenario.failEnable}
					if scenario.failEnable {
						item.InstallEnableError = &contract.ExtensionEnableError{
							Error: "couldn't turn on scope-install-ext",
							Code:  "manifest_permission_denied",
						}
					}
					return item, nil
				},
			})
			deps.getenv = func(key string) string {
				if key == profileEnvName {
					return scenario.envProfile
				}
				return ""
			}
			deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
				return compozydaemon.Info{PID: 101, StartedAt: fixedTestNow}, nil
			}
			deps.processAlive = func(int) bool { return true }
			args := append([]string{"extension", "install", dir, "--allow-unverified", "--yes"}, scenario.flags...)
			stdout, _, err := executeRootCommand(t, deps, args...)
			if err != nil {
				t.Fatal(err)
			}
			if scenario.failEnable && !scenario.jsonOutput &&
				!strings.Contains(stdout, "Retry: compozy extension enable scope-install-ext") {
				t.Fatalf("failure output = %s", stdout)
			}
			if scenario.jsonOutput {
				var response contract.InstallExtensionResponse
				if err := json.Unmarshal([]byte(stdout), &response); err != nil {
					t.Fatal(err)
				}
				if response.Extension.Enabled != (scenario.wantEnable && !scenario.failEnable) ||
					(response.EnableError != nil) != scenario.failEnable {
					t.Fatalf("install output = %s", stdout)
				}
			}
			requests := []*InstallExtensionRequest{installed}
			if !scenario.jsonOutput {
				requests = append(requests, previewed)
			}
			for _, request := range requests {
				if request == nil || request.Scope != scenario.wantScope ||
					request.WorkspaceID != scenario.wantWorkspace ||
					request.Profile != scenario.wantProfile || request.Enable != scenario.wantEnable {
					t.Fatalf("forwarded request = %#v", request)
				}
			}
		})
	}

	dir := writeExtensionFixture(t, "online-install-ext", extensionFixtureOptions{})
	var captured InstallExtensionRequest
	deps, _ := newExtensionLocalDeps(t, &stubClient{
		installExtensionFn: func(_ context.Context, request InstallExtensionRequest) (ExtensionRecord, error) {
			captured = request
			return ExtensionRecord{
				Name:          "online-install-ext",
				Version:       "0.1.0",
				Type:          "resource",
				Source:        "user",
				Enabled:       true,
				State:         "active",
				DaemonRunning: true,
			}, nil
		},
	})
	deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
		return compozydaemon.Info{PID: 101, StartedAt: fixedTestNow}, nil
	}
	deps.processAlive = func(int) bool { return true }

	if _, _, err := executeRootCommand(
		t,
		deps,
		"extension",
		"install",
		dir,
		"--allow-unverified",
		"--yes",
		"-o",
		"json",
	); err != nil {
		t.Fatalf("extension install online error = %v", err)
	}
	if captured.Source != contract.InstallExtensionSourceLocalPath ||
		captured.Ref != filepath.Clean(dir) ||
		!captured.AllowUnverified {
		t.Fatalf("captured install request = %#v, want local_path ref and allow_unverified", captured)
	}

	t.Run("Should print the declared-profile preview before installing [UT-058][E2E-008]", func(t *testing.T) {
		var previewed bool
		var previewRequest InstallExtensionRequest
		var installRequest InstallExtensionRequest
		client := &stubClient{
			previewExtensionInstallFn: func(
				_ context.Context,
				request InstallExtensionRequest,
			) (ExtensionInstallPreviewRecord, error) {
				previewed = true
				previewRequest = request
				return ExtensionInstallPreviewRecord{
					Name: "growth-kit",
					DeclaredProfiles: []contract.ExtensionInstallDeclaredProfilePayload{{
						Name: "growth", Create: true,
						Credentials: []contract.ProfileCredentialRequirement{{Provider: "openai", Slot: "api_key"}},
					}},
					Placements: []contract.ExtensionPlacementPayload{{
						Kind: "skill", Resource: "tweet-writer", Profile: "growth",
					}},
				}, nil
			},
			installExtensionFn: func(
				_ context.Context,
				request InstallExtensionRequest,
			) (ExtensionRecord, error) {
				installRequest = request
				if !previewed {
					t.Fatal("InstallExtension called before PreviewExtensionInstall")
				}
				return ExtensionRecord{Name: "growth-kit", Enabled: true}, nil
			},
		}
		previewDeps, _ := newExtensionLocalDeps(t, client)
		previewDeps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
			return compozydaemon.Info{PID: 102, StartedAt: fixedTestNow}, nil
		}
		previewDeps.processAlive = func(int) bool { return true }

		_, stderr, err := executeRootCommand(
			t,
			previewDeps,
			"extension",
			"install",
			dir,
			"--allow-unverified",
			"--yes",
		)
		if err != nil {
			t.Fatalf("extension install human preview error = %v", err)
		}
		if previewRequest.Source != contract.InstallExtensionSourceLocalPath ||
			installRequest.Source != contract.InstallExtensionSourceLocalPath ||
			previewRequest.Ref != filepath.Clean(dir) ||
			installRequest.Ref != filepath.Clean(dir) ||
			!previewRequest.AllowUnverified ||
			!installRequest.AllowUnverified {
			t.Fatalf(
				"extension install requests = preview %#v install %#v, want identical trust fields",
				previewRequest,
				installRequest,
			)
		}
		for _, want := range []string{
			"growth-kit will:",
			"create profile growth (needs openai api_key)",
			"add skill tweet-writer to profile growth",
		} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("extension install preview = %q, want %q", stderr, want)
			}
		}
	})
}

func TestExtensionDevBindsResolvedCurrentWorkspace(t *testing.T) {
	t.Parallel()

	sourceDir := filepath.Join(t.TempDir(), "cli-dev-extension")
	if err := os.MkdirAll(sourceDir, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(sourceDir) error = %v", err)
	}
	writeExtensionManifest(t, filepath.Join(sourceDir, "go.mod"), "module example.com/cli-dev-extension\n\ngo 1.26.4\n")
	writeExtensionManifest(t, filepath.Join(sourceDir, "main.go"), `package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "__describe" {
		fmt.Print(`+"`"+`{"name":"cli-dev","version":"0.1.0","description":"CLI dev fixture","provides":[],"permissions":[],"subprocess":{"command":"./bin"},"sdk":{"name":"go","version":"0.1.0","protocol_version":"1","min_compozy_version":"0.3.0-beta.1"}}`+"`"+`)
	}
}
`)

	var capturedWorkspace string
	var capturedRequest DevLinkExtensionRequest
	client := &stubClient{
		getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
			if ref != "workspace-alias" {
				t.Fatalf("GetWorkspace() ref = %q, want workspace-alias", ref)
			}
			return WorkspaceDetailRecord{Workspace: WorkspaceRecord{
				ID:      "workspace-stable",
				Name:    "workspace-alias",
				RootDir: filepath.Dir(sourceDir),
			}}, nil
		},
		devExtensionFn: func(
			_ context.Context,
			workspaceRef string,
			request DevLinkExtensionRequest,
		) (ExtensionRecord, error) {
			capturedWorkspace = workspaceRef
			capturedRequest = request
			return ExtensionRecord{
				Name:          "cli-dev",
				WorkspaceID:   workspaceRef,
				Version:       "0.1.0",
				Dev:           true,
				DaemonRunning: true,
			}, nil
		},
	}
	deps, _ := newExtensionLocalDeps(t, client)
	deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
		return compozydaemon.Info{PID: 101, StartedAt: fixedTestNow}, nil
	}
	deps.processAlive = func(int) bool { return true }

	stdout, _, err := executeRootCommand(
		t,
		deps,
		"extension",
		"dev",
		sourceDir,
		"--workspace",
		"workspace-alias",
		"-o",
		"json",
	)
	if err != nil {
		t.Fatalf("extension dev error = %v", err)
	}
	if capturedWorkspace != "workspace-stable" {
		t.Fatalf("DevExtension() workspace = %q, want stable resolved ID", capturedWorkspace)
	}
	wantOrigin, err := filepath.Abs(sourceDir)
	if err != nil {
		t.Fatalf("filepath.Abs(sourceDir) error = %v", err)
	}
	if capturedRequest.OriginPath != wantOrigin || len(capturedRequest.GenerationHash) != 64 {
		t.Fatalf("DevExtension() request = %#v, want canonical origin and content hash", capturedRequest)
	}
	var output ExtensionRecord
	if err := json.Unmarshal([]byte(stdout), &output); err != nil {
		t.Fatalf("json.Unmarshal(extension dev) error = %v", err)
	}
	if output.WorkspaceID != "workspace-stable" || !output.Dev {
		t.Fatalf("extension dev output = %#v", output)
	}
}

func TestExtensionDevWatchReloadsResourceOnlyChanges(t *testing.T) {
	t.Parallel()

	t.Run("Should rebuild and reload a changed resource-only source", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			sourceDir := filepath.Join(t.TempDir(), "resource-watch")
			skillDir := filepath.Join(sourceDir, "skills", "writer")
			if err := os.MkdirAll(skillDir, 0o755); err != nil {
				t.Fatalf("os.MkdirAll(skillDir) error = %v", err)
			}
			writeExtensionManifest(t, filepath.Join(sourceDir, "extension.toml"), `[extension]
name = "resource-watch"
version = "0.1.0"
description = "Resource-only watch fixture"
min_compozy_version = "0.5.0"

[[resources.skills]]
path = "skills"
`)
			skillPath := filepath.Join(skillDir, "SKILL.md")
			writeExtensionManifest(t, skillPath, `---
name: writer
description: Write clear release notes.
---

# Writer
`)

			initialHash := make(chan string, 1)
			reloadHash := make(chan string, 1)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			client := &stubClient{
				getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
					if ref != "workspace-alias" {
						return WorkspaceDetailRecord{}, fmt.Errorf(
							"GetWorkspace() ref = %q, want workspace-alias",
							ref,
						)
					}
					return WorkspaceDetailRecord{Workspace: WorkspaceRecord{
						ID: "workspace-stable", Name: ref, RootDir: filepath.Dir(sourceDir),
					}}, nil
				},
				devExtensionFn: func(
					_ context.Context,
					workspaceRef string,
					request DevLinkExtensionRequest,
				) (ExtensionRecord, error) {
					initialHash <- request.GenerationHash
					return ExtensionRecord{
						Name: "resource-watch", WorkspaceID: workspaceRef, Dev: true, DaemonRunning: true,
					}, nil
				},
				reloadDevExtensionFn: func(
					_ context.Context,
					workspaceRef string,
					name string,
					request ReloadExtensionRequest,
				) (ExtensionRecord, error) {
					if workspaceRef != "workspace-stable" || name != "resource-watch" {
						return ExtensionRecord{}, fmt.Errorf(
							"ReloadDevExtension() target = %q/%q, want workspace-stable/resource-watch",
							workspaceRef,
							name,
						)
					}
					reloadHash <- request.GenerationHash
					cancel()
					return ExtensionRecord{
						Name: name, WorkspaceID: workspaceRef, Dev: true, DaemonRunning: true,
					}, nil
				},
			}
			deps, homePaths := newExtensionLocalDeps(t, client)
			deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
				return compozydaemon.Info{PID: 101, StartedAt: fixedTestNow}, nil
			}
			deps.processAlive = func(int) bool { return true }
			deps.loadConfig = func() (compozyconfig.Config, error) {
				cfg := compozyconfig.DefaultWithHome(homePaths)
				cfg.Extensions.Dev.WatchInterval = time.Second
				return cfg, nil
			}

			result := make(chan error, 1)
			go func() {
				command := newRootCommand(deps)
				command.SetOut(io.Discard)
				command.SetErr(io.Discard)
				command.SetArgs([]string{
					"extension", "dev", sourceDir, "--watch", "--workspace", "workspace-alias", "-o", "json",
				})
				result <- command.ExecuteContext(ctx)
			}()

			firstGeneration := <-initialHash
			synctest.Wait()
			writeExtensionManifest(t, skillPath, `---
name: writer
description: Write concise release notes.
---

# Writer
`)
			time.Sleep(time.Second)
			synctest.Wait()

			secondGeneration := <-reloadHash
			if secondGeneration == firstGeneration {
				t.Fatalf("reload generation = %q, want a new hash after the skill changed", secondGeneration)
			}
			if err := <-result; !errors.Is(err, context.Canceled) {
				t.Fatalf("extension dev --watch error = %v, want context cancellation", err)
			}
		})
	})
}

func TestExtensionBundleAndHelpers(t *testing.T) {
	t.Parallel()

	item := ExtensionRecord{
		Name:          "bundle-ext",
		Version:       "0.1.0",
		Type:          "resource",
		Source:        "user",
		Enabled:       true,
		State:         "active",
		Capabilities:  []string{"observe.exporter"},
		Permissions:   []string{"observe/health"},
		PID:           321,
		UptimeSeconds: 3660,
		Health:        "healthy",
		HealthMessage: "steady",
		LastError:     "",
		DaemonRunning: true,
	}

	bundle := extensionBundle(&item)
	human, err := bundle.human()
	if err != nil {
		t.Fatalf("bundle.human() error = %v", err)
	}
	if !strings.Contains(human, "Daemon") || !strings.Contains(human, "running") || !strings.Contains(human, "1h 1m") {
		t.Fatalf("human output = %q, want daemon/uptime content", human)
	}

	toon, err := bundle.toon()
	if err != nil {
		t.Fatalf("bundle.toon() error = %v", err)
	}
	if !strings.Contains(
		toon,
		"extension{name,version,type,format,source,enabled,state,daemon_running,"+
			"pid,uptime_seconds,health,last_error,capabilities,permissions,requires_env,missing_env,"+
			"consecutive_failures,restart_backoff_ms,summary,diagnostics,unmet_dependencies}:",
	) {
		t.Fatalf("toon output = %q, want extension TOON object", toon)
	}

	if got := formatExtensionUptime(59); got != "59s" {
		t.Fatalf("formatExtensionUptime(59) = %q, want %q", got, "59s")
	}
	if got := formatExtensionUptime(0); got != "" {
		t.Fatalf("formatExtensionUptime(0) = %q, want empty string", got)
	}
	if got := formatExtensionUptime(3600); got != "1h" {
		t.Fatalf("formatExtensionUptime(3600) = %q, want %q", got, "1h")
	}
	if got := joinExtensionHealth("healthy", "steady"); got != "healthy (steady)" {
		t.Fatalf("joinExtensionHealth() = %q, want %q", got, "healthy (steady)")
	}
	if got := joinExtensionHealth("healthy", ""); got != "healthy" {
		t.Fatalf("joinExtensionHealth(no message) = %q, want %q", got, "healthy")
	}
	if got := joinExtensionHealth("", "steady"); got != "" {
		t.Fatalf("joinExtensionHealth(no health) = %q, want empty string", got)
	}
	if got := boolLabel(false, "running", "offline"); got != "offline" {
		t.Fatalf("boolLabel(false) = %q, want %q", got, "offline")
	}
}

// Invariant: a dependent left unmet by a forced dependency removal shows the repair signal in human and TOON
// status/list output, not only in JSON (D10). Owner: CLI extension output; canonical suite: extension_test.go.
func TestExtensionOutputShowsUnmetDependencies(t *testing.T) {
	t.Parallel()

	item := ExtensionRecord{
		Name: "root", Version: "1.0.0", Enabled: true, State: "active",
		UnmetDependencies: []contract.ExtensionDependencyPayload{{Name: "dep-core", State: "missing"}},
	}
	t.Run("Should show unmet dependencies in status", func(t *testing.T) {
		t.Parallel()
		bundle := extensionBundle(&item)
		human, err := bundle.human()
		if err != nil || !strings.Contains(human, "Unmet Dependencies") ||
			!strings.Contains(human, "dep-core (missing)") {
			t.Fatalf("human = %q, %v; want the unmet dependency", human, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "dep-core (missing)") {
			t.Fatalf("toon = %q, %v; want the unmet dependency", toon, err)
		}
	})
	t.Run("Should show unmet dependencies in list", func(t *testing.T) {
		t.Parallel()
		bundle := extensionListBundle([]ExtensionRecord{item})
		for name, render := range map[string]func() (string, error){"human": bundle.human, "toon": bundle.toon} {
			out, err := render()
			if err != nil || !strings.Contains(out, "dep-core (missing)") {
				t.Fatalf("%s = %q, %v; want the unmet dependency", name, out, err)
			}
		}
	})
}

func newExtensionLocalDeps(t *testing.T, client DaemonClient) (commandDeps, compozyconfig.HomePaths) {
	t.Helper()

	deps := newTestDeps(t, client)
	homePaths, err := deps.resolveHome()
	if err != nil {
		t.Fatalf("resolveHome() error = %v", err)
	}
	if err := cliTestStoreSeed.Clone(homePaths.DatabaseFile); err != nil {
		t.Fatalf("cli store seed Clone() error = %v", err)
	}
	deps.ensureHome = compozyconfig.EnsureHomeLayout
	deps.loadConfig = func() (compozyconfig.Config, error) {
		cfg := compozyconfig.DefaultWithHome(homePaths)
		cfg.Extensions.Trust.AllowUnverified = true
		return cfg, nil
	}
	return deps, homePaths
}

func TestExtensionInstallReplaceReplacesInstalledVersion(t *testing.T) {
	t.Parallel()

	deps, homePaths := newExtensionLocalDeps(t, &stubClient{})
	dir := writeExtensionFixture(t, "cli-replace-ext", extensionFixtureOptions{})
	if _, _, err := executeRootCommand(
		t, deps, "extension", "install", dir, "--allow-unverified", "--yes", "-o", "json",
	); err != nil {
		t.Fatalf("extension install error = %v", err)
	}
	first := getInstalledExtension(t, homePaths, "cli-replace-ext")

	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("fixture v2"), 0o644); err != nil {
		t.Fatalf("os.WriteFile(README.md) error = %v", err)
	}
	_, _, err := executeRootCommand(
		t, deps, "extension", "install", dir, "--allow-unverified", "--yes", "-o", "json",
	)
	if !errors.Is(err, extensionpkg.ErrExtensionExists) {
		t.Fatalf("extension install duplicate error = %v, want ErrExtensionExists", err)
	}

	if _, _, err := executeRootCommand(
		t, deps, "extension", "install", dir, "--replace", "--allow-unverified", "--yes", "-o", "json",
	); err != nil {
		t.Fatalf("extension install --replace error = %v", err)
	}
	second := getInstalledExtension(t, homePaths, "cli-replace-ext")
	if second.Checksum == first.Checksum {
		t.Fatalf("replaced checksum = %q, want a new checksum", second.Checksum)
	}
	wantChecksum, err := extensionpkg.ComputeDirectoryChecksum(dir)
	if err != nil {
		t.Fatalf("ComputeDirectoryChecksum(source) error = %v", err)
	}
	if second.Checksum != wantChecksum {
		t.Fatalf("recorded checksum = %q, want %q", second.Checksum, wantChecksum)
	}
	if _, err := extensionpkg.LoadManifest(extensionpkg.ManagedInstallPath(homePaths, "cli-replace-ext")); err != nil {
		t.Fatalf("LoadManifest(replaced) error = %v", err)
	}
	entries, err := os.ReadDir(extensionpkg.ManagedInstallRoot(homePaths))
	if err != nil {
		t.Fatalf("os.ReadDir(managed root) error = %v", err)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".compozy-backup-") {
			t.Fatalf("leftover managed install backup %q", entry.Name())
		}
	}
}

func TestExtensionInstallReplaceFlagReachesDaemon(t *testing.T) {
	t.Parallel()

	var captured InstallExtensionRequest
	deps, _ := newExtensionLocalDeps(t, &stubClient{
		installExtensionFn: func(_ context.Context, request InstallExtensionRequest) (ExtensionRecord, error) {
			captured = request
			return ExtensionRecord{
				Name:          "replace-flag-ext",
				Version:       "0.1.0",
				Source:        string(contract.InstallExtensionSourceLocalPath),
				State:         "active",
				DaemonRunning: true,
			}, nil
		},
	})
	markExtensionDaemonRunning(&deps)
	dir := writeExtensionFixture(t, "replace-flag-ext", extensionFixtureOptions{})

	if _, _, err := executeRootCommand(
		t, deps, "extension", "install", dir, "--replace", "--allow-unverified", "--yes", "-o", "json",
	); err != nil {
		t.Fatalf("extension install --replace error = %v", err)
	}
	if !captured.Replace {
		t.Fatal("InstallExtension request replace = false, want true")
	}
	if captured.Source != contract.InstallExtensionSourceLocalPath || captured.Ref != dir {
		t.Fatalf("InstallExtension request = %#v, want local path %q", captured, dir)
	}
}

func writeExtensionFixture(t *testing.T, name string, opts extensionFixtureOptions) string {
	t.Helper()

	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(%q) error = %v", dir, err)
	}
	writeExtensionManifest(t, filepath.Join(dir, "extension.toml"), extensionFixtureManifest(name, opts))
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("fixture"), 0o644); err != nil {
		t.Fatalf("os.WriteFile(README.md) error = %v", err)
	}
	return dir
}

func extensionFixtureManifest(name string, opts extensionFixtureOptions) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, `[extension]
name = %q
version = "0.1.0"
description = "CLI extension test fixture"
min_compozy_version = "0.5.0"
`, name)
	if len(opts.requiresEnv) > 0 {
		fmt.Fprintf(&builder, `requires_env = [%s]
`, quotedTOMLValues(opts.requiresEnv))
	}
	builder.WriteString(`
[resources]
`)

	if len(opts.capabilities) > 0 {
		fmt.Fprintf(&builder, `
[capabilities]
provides = [%s]
`, quotedTOMLValues(opts.capabilities))
	}
	if len(opts.permissions) > 0 {
		fmt.Fprintf(&builder, `
[permissions]
requires = [%s]
`, quotedTOMLValues(opts.permissions))
	}
	return builder.String()
}

func quotedTOMLValues(values []string) string {
	quoted := make([]string, 0, len(values))
	for _, value := range values {
		quoted = append(quoted, fmt.Sprintf("%q", value))
	}
	return strings.Join(quoted, ", ")
}

func writeExtensionManifest(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("os.WriteFile(%q) error = %v", path, err)
	}
}

func installExtensionFixture(
	t *testing.T,
	homePaths compozyconfig.HomePaths,
	dir string,
	opts ...extensionpkg.InstallOption,
) {
	t.Helper()

	registry, cleanup := openExtensionRegistry(t, homePaths)
	defer cleanup()

	manifest, err := extensionpkg.LoadManifest(dir)
	if err != nil {
		t.Fatalf("LoadManifest(%q) error = %v", dir, err)
	}
	checksum, err := extensionpkg.ComputeDirectoryChecksum(dir)
	if err != nil {
		t.Fatalf("ComputeDirectoryChecksum(%q) error = %v", dir, err)
	}
	if err := registry.Install(manifest, dir, checksum, opts...); err != nil {
		t.Fatalf("registry.Install(%q) error = %v", dir, err)
	}
}

func openExtensionRegistry(t *testing.T, homePaths compozyconfig.HomePaths) (*extensionpkg.Registry, func()) {
	t.Helper()

	if err := compozyconfig.EnsureHomeLayout(homePaths); err != nil {
		t.Fatalf("EnsureHomeLayout() error = %v", err)
	}
	db, err := globaldb.OpenGlobalDB(testutil.Context(t), homePaths.DatabaseFile)
	if err != nil {
		t.Fatalf("OpenGlobalDB() error = %v", err)
	}
	return extensionpkg.NewRegistry(db.DB()), func() {
		if err := db.Close(testutil.Context(t)); err != nil {
			t.Fatalf("GlobalDB.Close() error = %v", err)
		}
	}
}

func getInstalledExtension(t *testing.T, homePaths compozyconfig.HomePaths, name string) *extensionpkg.ExtensionInfo {
	t.Helper()

	registry, cleanup := openExtensionRegistry(t, homePaths)
	defer cleanup()

	info, err := registry.Get(name)
	if err != nil {
		t.Fatalf("registry.Get(%q) error = %v", name, err)
	}
	return info
}

// Invariant: setup prompts only for what its mode selects, keeps daemon_env inputs unbound on Enter,
// writes without prompting for --input, never prompts for structured output, and exits 2 when required
// inputs stay missing in human output. Owner: CLI setup boundary (T-11). Canonical suite: extension_test.go.
func TestExtensionSetupCommand(t *testing.T) {
	t.Parallel()
	input := func(id, prompt, kind string, required bool, state string, targets ...string) contract.ExtensionInputStatusPayload {
		return contract.ExtensionInputStatusPayload{
			ID: id, Prompt: prompt, Type: kind, Required: required, State: state,
			Binding: contract.MarketplaceInputBindingPayload{Type: "env", Name: strings.ToUpper(id)},
			Targets: append([]string{"subprocess"}, targets...),
		}
	}
	defaultState := func() ExtensionInputsRecord {
		return ExtensionInputsRecord{
			Extension: "acme-tool", Profile: "default", Enabled: true,
			Inputs: []contract.ExtensionInputStatusPayload{
				input("token", "API token for Acme", "secret", true, contract.ExtensionInputStateMissing),
				input("project", "Acme project ID", "identifier", true, contract.ExtensionInputStateInvalid),
				input("owner", "Owner", "string", true, contract.ExtensionInputStateSet),
				input("region", "Acme region", "string", false, contract.ExtensionInputStateDaemonEnv, "mcp:acme"),
				input("verbose", "Verbose logs", "boolean", false, contract.ExtensionInputStateMissing),
			},
			Missing:        []string{"token"},
			Invalid:        []string{"project"},
			DaemonEnv:      []string{"region"},
			MissingEnv:     []string{},
			MCPAuthServers: []string{"acme"},
		}
	}
	type setupRun struct {
		stdout, stderr string
		err            error
		writes         []contract.SetExtensionInputsRequest
		reads, written []extensionCLIScope
	}
	run := func(t *testing.T, state ExtensionInputsRecord, terminal bool, stdin string, args ...string) setupRun {
		t.Helper()
		var result setupRun
		deps := newTestDeps(t, &stubClient{
			getWorkspaceFn: func(context.Context, string) (WorkspaceDetailRecord, error) {
				return WorkspaceDetailRecord{Workspace: WorkspaceRecord{ID: "ws-alpha"}}, nil
			},
			extensionInputsFn: func(
				_ context.Context, name string, selected extensionCLIScope,
			) (ExtensionInputsRecord, error) {
				if name != "acme-tool" {
					t.Fatalf("setup read name = %q", name)
				}
				result.reads = append(result.reads, selected)
				return state, nil
			},
			setExtensionInputsFn: func(
				_ context.Context, _ string, selected extensionCLIScope, request contract.SetExtensionInputsRequest,
			) (ExtensionInputsRecord, error) {
				result.writes = append(result.writes, request)
				result.written = append(result.written, selected)
				after := state
				after.Inputs = slices.Clone(state.Inputs)
				for index := range after.Inputs {
					if _, written := request.Inputs[after.Inputs[index].ID]; written {
						after.Inputs[index].State = contract.ExtensionInputStateSet
						after.Changed = append(after.Changed, after.Inputs[index].ID)
					}
				}
				after.Missing, after.Invalid, after.Reloaded = []string{}, []string{}, true
				return after, nil
			},
		})
		markExtensionDaemonRunning(&deps)
		deps.inputIsTerminal = func(io.Reader) bool { return terminal }
		deps.outputIsTerminal = func(io.Writer) bool { return terminal }
		result.stdout, result.stderr, result.err = executeRootCommandWithInput(
			t, deps, stdin, append([]string{"extension", "setup", "acme-tool"}, args...)...,
		)
		return result
	}

	t.Run("Should prompt required missing and invalid inputs and every daemon_env input", func(t *testing.T) {
		t.Parallel()
		got := run(t, defaultState(), true, "tok-value\nplatform\n\n")
		if got.err != nil {
			t.Fatalf("setup error = %v", got.err)
		}
		if len(got.writes) != 1 {
			t.Fatalf("writes = %d, want 1", len(got.writes))
		}
		values := got.writes[0].Inputs
		if len(values) != 2 || string(values["token"].Value) != `"tok-value"` ||
			string(values["project"].Value) != `"platform"` {
			t.Fatalf("written inputs = %#v, want token and project only (daemon_env kept unbound)", values)
		}
		for _, want := range []string{
			"API token for Acme (secret): ",
			"Acme project ID: ",
			"Acme region (daemon environment — Enter keeps it unbound): ",
			"Acme region: still using the daemon environment; the extension process does not receive it.",
		} {
			if !strings.Contains(got.stderr, want) {
				t.Fatalf("prompts = %q, want %q", got.stderr, want)
			}
		}
		if strings.Contains(got.stderr, "Owner") || strings.Contains(got.stderr, "Verbose") ||
			strings.Contains(got.stderr, "tok-value") {
			t.Fatalf("prompts = %q, want no set or optional input and no echoed secret", got.stderr)
		}
		for _, want := range []string{
			"Updated 2 inputs of acme-tool. Restarted acme-tool.",
			"Sign in: compozy mcp auth login acme",
		} {
			if !strings.Contains(got.stdout, want) {
				t.Fatalf("output = %q, want %q", got.stdout, want)
			}
		}
	})

	t.Run("Should keep set and daemon_env values on Enter under --all", func(t *testing.T) {
		t.Parallel()
		state := defaultState()
		for index := range state.Inputs {
			if state.Inputs[index].State != contract.ExtensionInputStateDaemonEnv {
				state.Inputs[index].State = contract.ExtensionInputStateSet
			}
		}
		state.Inputs[4].State = contract.ExtensionInputStateMissing
		state.Missing, state.Invalid = []string{}, []string{}
		got := run(t, state, true, "\n\n\n\n\n", "--all")
		if got.err != nil || len(got.writes) != 0 {
			t.Fatalf("setup --all: writes=%d err=%v, want no write", len(got.writes), got.err)
		}
		for _, want := range []string{
			"API token for Acme (secret, set — Enter keeps it): ",
			"Owner (set — Enter keeps it): ",
			"Verbose logs [y/N]: ",
			"Acme region: still using the daemon environment; the extension process does not receive it.",
		} {
			if !strings.Contains(got.stderr, want) {
				t.Fatalf("prompts = %q, want %q", got.stderr, want)
			}
		}
		if !strings.Contains(got.stdout, "All required inputs of acme-tool are set.") {
			t.Fatalf("output = %q, want the idempotent summary", got.stdout)
		}
	})

	t.Run("Should write --input values without prompting", func(t *testing.T) {
		t.Parallel()
		got := run(t, defaultState(), false, "", "--input", "token=abc", "--input", "project=platform")
		if got.err != nil || len(got.writes) != 1 || got.stderr != "" {
			t.Fatalf("setup --input: writes=%d stderr=%q err=%v", len(got.writes), got.stderr, got.err)
		}
		if string(got.writes[0].Inputs["project"].Value) != `"platform"` || len(got.writes[0].Inputs) != 2 {
			t.Fatalf("written inputs = %#v", got.writes[0].Inputs)
		}
	})

	t.Run("Should write to the same workspace instance it read", func(t *testing.T) {
		t.Parallel()
		state := defaultState()
		state.WorkspaceID = "ws-alpha"
		got := run(t, state, false, "", "--workspace", "alpha", "--input", "token=abc", "--input", "project=platform")
		if got.err != nil || len(got.reads) != 1 || len(got.written) != 1 {
			t.Fatalf("setup --workspace: reads=%v writes=%v err=%v", got.reads, got.written, got.err)
		}
		if got.written[0] != got.reads[0] || got.written[0].workspaceID != "ws-alpha" {
			t.Fatalf(
				"write scope = %#v, read scope = %#v, want both on workspace ws-alpha",
				got.written[0],
				got.reads[0],
			)
		}
	})

	t.Run("Should keep the instance selectors in the secrets set hint", func(t *testing.T) {
		t.Parallel()
		state := defaultState()
		state.MissingEnv = []string{"LEGACY_KEY"}
		workspace := state
		workspace.WorkspaceID = "ws-alpha"
		got := run(t, workspace, false, "", "--workspace", "alpha")
		want := "Set them with: compozy extension secrets set acme-tool --workspace ws-alpha --env <KEY>"
		if !strings.Contains(got.stdout, want) {
			t.Fatalf("workspace setup output = %q, want %q", got.stdout, want)
		}
		rendered := renderExtensionSetupHuman(workspace, false, "dev")
		want = "Set them with: compozy extension secrets set acme-tool --workspace ws-alpha --profile dev --env <KEY>"
		if !strings.Contains(rendered, want) {
			t.Fatalf("profile setup output = %q, want %q", rendered, want)
		}
		got = run(t, state, false, "", "--scope", "global")
		want = "Set them with: compozy extension secrets set acme-tool --env <KEY>"
		if !strings.Contains(got.stdout, want) {
			t.Fatalf("global setup output = %q, want %q without selectors", got.stdout, want)
		}
	})

	t.Run("Should say an MCP-only daemon_env value is stored for the MCP server [F-5]", func(t *testing.T) {
		t.Parallel()
		state := defaultState()
		state.Inputs[3].Targets = []string{"mcp:acme"}
		got := run(t, state, true, "tok-value\nplatform\n\n")
		if got.err != nil {
			t.Fatalf("setup error = %v", got.err)
		}
		want := "Acme region: still using the daemon environment; a value saved here is stored for the MCP server."
		if !strings.Contains(got.stderr, want) {
			t.Fatalf("prompts = %q, want %q", got.stderr, want)
		}
		if strings.Contains(got.stderr, "extension process does not receive") {
			t.Fatalf("prompts = %q, want no subprocess note for an MCP-only input", got.stderr)
		}
	})

	t.Run("Should refuse before prompting when a workspace selects a global installation [F-3]", func(t *testing.T) {
		t.Parallel()
		for _, args := range [][]string{
			{"--workspace", "alpha"},
			{"--workspace", "alpha", "--input", "token=abc"},
		} {
			got := run(t, defaultState(), true, "tok-value\nplatform\n\n", args...)
			if got.err == nil ||
				!strings.Contains(got.err.Error(), "compozy extension setup acme-tool --scope global") {
				t.Fatalf("setup %v error = %v, want the --scope global guidance", args, got.err)
			}
			if len(got.writes) != 0 || got.stderr != "" {
				t.Fatalf(
					"setup %v: writes=%d stderr=%q, want no prompt and no write",
					args,
					len(got.writes),
					got.stderr,
				)
			}
		}
	})

	t.Run("Should print the read payload for JSON output without prompting", func(t *testing.T) {
		t.Parallel()
		got := run(t, defaultState(), true, "", "-o", "json")
		if got.err != nil || len(got.writes) != 0 || got.stderr != "" {
			t.Fatalf("setup -o json: writes=%d stderr=%q err=%v", len(got.writes), got.stderr, got.err)
		}
		var payload ExtensionInputsRecord
		if err := json.Unmarshal([]byte(got.stdout), &payload); err != nil {
			t.Fatalf("decode setup JSON: %v", err)
		}
		if !reflect.DeepEqual(payload.Missing, []string{"token"}) || payload.Inputs[3].State != "daemon_env" {
			t.Fatalf("setup JSON = %#v, want the GET payload", payload)
		}
	})

	t.Run("Should exit 2 when required inputs stay missing without a terminal", func(t *testing.T) {
		t.Parallel()
		got := run(t, defaultState(), false, "")
		if len(got.writes) != 0 || cliExitCodeForError(got.err) != 2 {
			t.Fatalf("setup non-terminal: writes=%d err=%v, want exit 2", len(got.writes), got.err)
		}
		if !strings.Contains(got.err.Error(), "token, project") ||
			!strings.Contains(got.stdout, "Sign in: compozy mcp auth login acme") {
			t.Fatalf("setup non-terminal: stdout=%q err=%v", got.stdout, got.err)
		}
	})
}
