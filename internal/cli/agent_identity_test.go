package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/credential"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

func TestResolveAgentCallerFromEnv(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{
			name: "Should use daemon session lookup",
			run: func(t *testing.T) {
				t.Helper()

				deps := newTestDeps(t, &stubClient{})
				deps.getenv = func(key string) string {
					switch key {
					case agentidentity.EnvSessionID:
						return "sess-1"
					case agentidentity.EnvAgent:
						return "coder"
					default:
						return ""
					}
				}

				client := &stubClient{
					getSessionFn: func(ctx context.Context, id string) (SessionRecord, error) {
						if id != "sess-1" {
							t.Fatalf("GetSession() id = %q, want sess-1", id)
						}
						if values := profileQueryValues(ctx, nil); values.Get("all_profiles") != "true" {
							t.Fatalf("GetSession() profile query = %v, want all_profiles=true", values)
						}
						return SessionRecord{
							ID:          "sess-1",
							ProfileID:   store.DefaultProfileID,
							AgentName:   "coder",
							WorkspaceID: "ws-1",
							State:       session.StateActive,
						}, nil
					},
				}

				caller, err := resolveAgentCallerFromEnv(t.Context(), deps, client, "agent.cli.test")
				if err != nil {
					t.Fatalf("resolveAgentCallerFromEnv() error = %v", err)
				}
				if caller.Actor.Actor.Kind != actor.KindAgentSession ||
					caller.Actor.Origin.Kind != actor.OriginKindCLI {
					t.Fatalf("caller.Actor = %#v, want agent-session actor with CLI origin", caller.Actor)
				}
			},
		},
		{
			name: "Should reject missing identity before lookup",
			run: func(t *testing.T) {
				t.Helper()

				deps := newTestDeps(t, &stubClient{})
				client := &stubClient{
					getSessionFn: func(context.Context, string) (SessionRecord, error) {
						t.Fatal("GetSession() should not be called when env identity is missing")
						return SessionRecord{}, errors.New("unexpected")
					},
				}

				_, err := resolveAgentCallerFromEnv(t.Context(), deps, client, "agent.cli.test")
				if !errors.Is(err, agentidentity.ErrIdentityRequired) {
					t.Fatalf("resolveAgentCallerFromEnv() error = %v, want ErrIdentityRequired", err)
				}
				if got := cliExitCodeForError(err); got != agentidentity.ExitIdentityRequired {
					t.Fatalf("cliExitCodeForError() = %d, want %d", got, agentidentity.ExitIdentityRequired)
				}
			},
		},
		{
			name: "Should wrap daemon session lookup errors with session id",
			run: func(t *testing.T) {
				t.Helper()

				deps := newTestDeps(t, &stubClient{})
				deps.getenv = func(key string) string {
					switch key {
					case agentidentity.EnvSessionID:
						return "sess-missing"
					case agentidentity.EnvAgent:
						return "coder"
					default:
						return ""
					}
				}
				client := &stubClient{
					getSessionFn: func(context.Context, string) (SessionRecord, error) {
						return SessionRecord{}, session.ErrSessionNotFound
					},
				}

				lookup := agentSessionLookup(client)
				_, err := lookup(t.Context(), "sess-missing")
				if !errors.Is(err, session.ErrSessionNotFound) {
					t.Fatalf("agentSessionLookup() error = %v, want ErrSessionNotFound", err)
				}
				if !strings.Contains(err.Error(), "sess-missing") {
					t.Fatalf("agentSessionLookup() error = %v, want session id context", err)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.run(t)
		})
	}
}

func TestAgentIdentityLanguage(t *testing.T) {
	t.Run("Should translate the caller guidance and preserve the structured failure and exit code", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		deps := newTestDeps(t, &stubClient{})
		exit, stdout, stderr := executeRootCommandWithExit(t, deps, "me", "context")
		if exit != agentidentity.ExitIdentityRequired || stdout != "" {
			t.Fatalf("identity exit = %d, stdout = %q", exit, stdout)
		}
		for _, want := range []string{
			"erro: Erro de identidade do agente",
			"os comandos de agente exigem COMPOZY_SESSION_ID", //nolint:misspell // pt-BR catalog text
			"tente: execute este comando em uma sessão de agente " + //nolint:misspell // pt-BR catalog text
				"gerenciada pelo CompozyOS",
		} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("missing %q in %q", want, stderr)
			}
		}
		exit, _, stderr = executeRootCommandWithExit(t, deps, "me", "context", "-o", "json")
		var payload struct {
			Error agentidentity.ErrorPayload `json:"error"`
		}
		if err := json.Unmarshal([]byte(stderr), &payload); err != nil {
			t.Fatal(err)
		}
		if exit != agentidentity.ExitIdentityRequired || payload.Error.Code != "identity_required" ||
			payload.Error.Message != "COMPOZY_SESSION_ID is required for agent commands" ||
			payload.Error.Action != "run this command from a CompozyOS-managed agent session" {
			t.Fatalf("identity exit = %d, error = %+v", exit, payload.Error)
		}
	})
}

func TestAgentCommandErrorRendering(t *testing.T) {
	t.Parallel()

	t.Run("Should render identity required as JSON when output json is requested", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, &stubClient{})

		exitCode, stdout, stderr := executeRootCommandWithExit(t, deps, "me", "context", "-o", "json")
		if exitCode != agentidentity.ExitIdentityRequired {
			t.Fatalf(
				"executeRootCommandWithExit() exit code = %d, want %d",
				exitCode,
				agentidentity.ExitIdentityRequired,
			)
		}
		if strings.TrimSpace(stdout) != "" {
			t.Fatalf("executeRootCommandWithExit() stdout = %q, want empty", stdout)
		}

		var payload struct {
			Error agentidentity.ErrorPayload `json:"error"`
		}
		if err := json.Unmarshal([]byte(stderr), &payload); err != nil {
			t.Fatalf("json.Unmarshal(stderr) error = %v", err)
		}
		if payload.Error.Code != "identity_required" {
			t.Fatalf("payload.Error.Code = %q, want %q", payload.Error.Code, "identity_required")
		}
		if payload.Error.ExitCode != agentidentity.ExitIdentityRequired {
			t.Fatalf("payload.Error.ExitCode = %d, want %d", payload.Error.ExitCode, agentidentity.ExitIdentityRequired)
		}
		if !strings.Contains(payload.Error.Message, agentidentity.EnvSessionID+" is required") {
			t.Fatalf("payload.Error.Message = %q, want COMPOZY_SESSION_ID guidance", payload.Error.Message)
		}
	})

	t.Run("Should render identity required as JSONL when output jsonl is requested", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, &stubClient{})

		exitCode, stdout, stderr := executeRootCommandWithExit(
			t,
			deps,
			"me",
			"context",
			"-o",
			"jsonl",
		)
		if exitCode != agentidentity.ExitIdentityRequired {
			t.Fatalf(
				"executeRootCommandWithExit() exit code = %d, want %d",
				exitCode,
				agentidentity.ExitIdentityRequired,
			)
		}
		if strings.TrimSpace(stdout) != "" {
			t.Fatalf("executeRootCommandWithExit() stdout = %q, want empty", stdout)
		}

		var payload struct {
			Type  string                     `json:"type"`
			Error agentidentity.ErrorPayload `json:"error"`
		}
		if err := json.Unmarshal([]byte(stderr), &payload); err != nil {
			t.Fatalf("json.Unmarshal(stderr) error = %v", err)
		}
		if payload.Type != "error" {
			t.Fatalf("payload.Type = %q, want %q", payload.Type, "error")
		}
		if payload.Error.Code != "identity_required" {
			t.Fatalf("payload.Error.Code = %q, want %q", payload.Error.Code, "identity_required")
		}
	})

	t.Run("Should keep human error rendering when structured output is not requested", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, &stubClient{})

		exitCode, stdout, stderr := executeRootCommandWithExit(t, deps, "me", "context")
		if exitCode != agentidentity.ExitIdentityRequired {
			t.Fatalf(
				"executeRootCommandWithExit() exit code = %d, want %d",
				exitCode,
				agentidentity.ExitIdentityRequired,
			)
		}
		if strings.TrimSpace(stdout) != "" {
			t.Fatalf("executeRootCommandWithExit() stdout = %q, want empty", stdout)
		}
		for _, want := range []string{
			"error: Agent identity error",
			"COMPOZY_SESSION_ID is required for agent commands",
			"try: run this command from a CompozyOS-managed agent session",
		} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("executeRootCommandWithExit() stderr = %q, want %q", stderr, want)
			}
		}
	})
}

func TestHeartbeatScriptAgentRejection(t *testing.T) {
	for _, revoke := range []bool{false, true} {
		t.Run(
			fmt.Sprintf("Should refuse script approval from an agent revoke=%t [UT-063]", revoke),
			func(t *testing.T) {
				t.Parallel()
				deps := newTestDeps(t, &stubClient{})
				deps.getenv = func(key string) string {
					if key == agentidentity.EnvSessionID {
						return "sess-agent"
					}
					return ""
				}
				cmd := newHeartbeatScriptApprovalCommand(deps, revoke)
				cmd.SetArgs([]string{"coder", "poll", "--yes"})
				if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "source_approval_operator_only") {
					t.Fatalf("error=%v", err)
				}
			},
		)
	}
}

type approvalCLIClient struct {
	*stubClient
	supported   bool
	identityErr error
	request     *contract.CreateCredentialRequest
}

func (c *approvalCLIClient) doJSON(_ context.Context, method, path string, _ url.Values, _, response any) error {
	if method != "GET" || path != "/api/status/identity" {
		return errors.New("unexpected credential operation")
	}
	if c.identityErr != nil {
		return c.identityErr
	}
	if c.supported {
		response.(*contract.RuntimeIdentityPayload).Capabilities = []string{contract.CapabilityCredentials}
	}
	return nil
}

func (c *approvalCLIClient) doJSONWithWait(
	ctx context.Context,
	wait time.Duration,
	method, path string,
	_ url.Values,
	input, _ any,
) error {
	if method != "POST" || path != "/api/workspaces/ws-1/sessions/sess-1/credential-requests" ||
		clientAgentCredentials(ctx).SessionID != "sess-1" ||
		wait < 20*time.Second {
		return errors.New("wrong request context")
	}
	c.request = new(input.(contract.CreateCredentialRequest))
	return credential.ErrApproverMissing
}

func TestCredentialIdentityErrors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		err         error
		unsupported bool
	}{
		{"report a missing identity route", &daemonAPIError{statusCode: http.StatusNotFound}, true},
		{"report a nested identity 404", &terminalAPIError{statusCode: http.StatusNotFound}, true},
		{"preserve an identity refusal", &daemonAPIError{statusCode: http.StatusForbidden}, false},
		{"preserve a server failure", &terminalAPIError{statusCode: http.StatusInternalServerError}, false},
		{"preserve an identity timeout", context.DeadlineExceeded, false},
	} {
		t.Run("Should "+tc.name+" on credential status", func(t *testing.T) {
			t.Parallel()
			client := &approvalCLIClient{stubClient: &stubClient{}, identityErr: tc.err}
			cmd := newCredentialCommand(newTestDeps(t, client))
			cmd.SetArgs([]string{credentialStatusKey})
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			want := tc.err
			if tc.unsupported {
				want = credential.ErrUnsupported
			}
			if err := cmd.ExecuteContext(t.Context()); !errors.Is(err, want) {
				t.Fatalf("credential status returned %v, want %v", err, want)
			}
		})
	}
}

func TestCredentialRequestCommand(t *testing.T) {
	t.Parallel()
	t.Run("Should check capabilities and preserve the native use digest (UT-002, IT-014)", func(t *testing.T) {
		t.Parallel()
		client := &approvalCLIClient{
			stubClient: &stubClient{getSessionFn: func(context.Context, string) (SessionRecord, error) {
				return SessionRecord{
					ID:          "sess-1",
					ProfileID:   store.DefaultProfileID,
					AgentName:   "coder",
					WorkspaceID: "ws-1",
					State:       session.StateActive,
				}, nil
			}},
		}
		deps := newTestDeps(t, client)
		deps.getenv = func(name string) string {
			return map[string]string{agentidentity.EnvSessionID: "sess-1", agentidentity.EnvAgent: "coder"}[name]
		}
		cwd := t.TempDir()
		run := func() error {
			cmd := newCredentialRequestCommand(deps)
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			cmd.SetArgs(
				[]string{
					"--purpose",
					"deploy",
					"--credential",
					"TOKEN=op://vault/item/field",
					"--env",
					"MODE=test",
					"--cwd",
					cwd,
					"--visible",
					"--",
					"deploy",
					"--dry-run",
				},
			)
			return cmd.ExecuteContext(t.Context())
		}
		if err := run(); !errors.Is(err, credential.ErrUnsupported) || client.request != nil {
			t.Fatal("unsupported daemon received a request", err)
		}
		client.supported = true
		if err := run(); !errors.Is(err, credential.ErrApproverMissing) || client.request == nil {
			t.Fatal("missing request", err)
		}
		r := client.request
		if len(r.Credentials) != 1 || r.Credentials[0].Ref != "op://vault/item/field" {
			t.Fatal("wrong field")
		}
		id := credential.FieldID{VaultID: "v", ItemID: "i", FieldID: "f"}
		native := credential.Use{
			Kind:      "command",
			SessionID: "sess-1",
			Command:   "deploy",
			Cwd:       cwd,
			Visible:   true,
			Args:      []string{"--dry-run"},
			Env:       map[string]string{"MODE": "test"},
			Bindings:  []credential.Binding{{Field: id, Env: "TOKEN"}},
		}
		fromCLI := credential.Use{
			Kind:      "command",
			SessionID: "sess-1",
			Command:   r.Command,
			Cwd:       r.Cwd,
			Visible:   r.Visible,
			Args:      r.Args,
			Env:       r.Env,
			Bindings:  []credential.Binding{{Field: id, Env: r.Credentials[0].Env}},
		}
		digest := func(u credential.Use) string {
			t.Helper()
			normalized, err := credential.NormalizeUse(u)
			if err != nil {
				t.Fatal(err)
			}
			d, err := normalized.Digest()
			if err != nil {
				t.Fatal(err)
			}
			return d
		}
		if digest(native) != digest(fromCLI) {
			t.Error("native and CLI approval scopes differ")
		}
	})
}

type sourceCLIClient struct {
	*approvalCLIClient
	reads, writes int
}

func (c *sourceCLIClient) doJSON(ctx context.Context, method, path string, q url.Values, body, out any) error {
	if method == "GET" && path == credentialSourcePath {
		c.reads++
		if c.writes > 0 {
			out.(*contract.CredentialSourceResponse).Source = &contract.CredentialSource{Revision: "csr_saved"}
		}
		return nil
	}
	if method == "DELETE" && path == credentialSourcePath {
		c.writes--
		return context.DeadlineExceeded
	}
	return c.approvalCLIClient.doJSON(ctx, method, path, q, body, out)
}

func (c *sourceCLIClient) doJSONWithWait(
	_ context.Context,
	wait time.Duration,
	method, path string,
	_ url.Values,
	body, _ any,
) error {
	req, ok := body.(contract.PutCredentialSourceRequest)
	if !ok || req.Token != "synthetic-input" || method != "PUT" || path != credentialSourcePath ||
		wait < 20*time.Second {
		return errors.New("unexpected source request")
	}
	c.writes++
	return context.DeadlineExceeded
}

func TestCredentialSourceCommand(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should read stdin only for a supported operator and reconcile timeouts without replay (IT-006)",
		func(t *testing.T) {
			t.Parallel()
			client := &sourceCLIClient{approvalCLIClient: &approvalCLIClient{stubClient: &stubClient{}}}
			deps := newTestDeps(t, client)
			input := strings.NewReader("synthetic-input\n")
			var output strings.Builder
			cmd := newCredentialSourceCommand(deps)
			cmd.Flags().String(outputFlagName, "json", "")
			cmd.SetContext(t.Context())
			cmd.SetIn(input)
			cmd.SetOut(&output)
			cmd.SetErr(io.Discard)
			deps.getenv = func(string) string { return "" }
			if err := changeCredentialSource(
				cmd,
				deps,
				true,
				false,
			); !errors.Is(err, credential.ErrUnsupported) ||
				input.Len() == 0 {
				t.Fatal("unsupported target consumed input")
			}
			client.supported = true
			deps.getenv = func(key string) string {
				if key == agentidentity.EnvSessionID {
					return "sess-1"
				}
				return ""
			}
			if err := changeCredentialSource(
				cmd,
				deps,
				true,
				false,
			); !errors.Is(err, credential.ErrOperatorOnly) ||
				input.Len() == 0 {
				t.Fatal("session consumed input")
			}
			deps.getenv = func(string) string { return "" }
			for _, connect := range []bool{true, false} {
				if err := changeCredentialSource(cmd, deps, connect, false); err != nil {
					t.Fatal("revision recovery failed", err)
				}
			}
			if client.reads != 4 || client.writes != 0 || strings.Contains(output.String(), "synthetic-input") {
				t.Fatal("unexpected source request count or private output")
			}
		},
	)
}
