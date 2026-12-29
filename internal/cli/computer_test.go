package cli

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/computers/sshsetup"
)

func TestComputerOutputLanguage(t *testing.T) {
	t.Run(
		"Should keep names, setup identifiers and TOON values when the connection state changes language",
		func(t *testing.T) {
			item := contract.Computer{
				Name: "connected", ID: "cmp_one", Status: "connected", PlanState: "limited",
				DeviceKind: "mac-studio", Model: "Mac Studio",
			}
			setup := contract.ComputerSetupStatus{SetupID: "running", Step: "verify", State: "needs_input"}
			t.Setenv("COMPOZY_LANG", "")
			if got := computerSetupStatusLine(setup); got != "running  verify  needs_input" {
				t.Fatalf("English setup status = %q", got)
			}
			t.Setenv("COMPOZY_LANG", cliPortuguese)
			if got := computerSetupStatusLine(setup); got != "running  Verificando a versão  aguardando resposta" {
				t.Fatalf("Portuguese setup status = %q", got)
			}
			if got := computerHumanRow(item); got[0] != item.Name || got[2] != "conectado" || got[4] != "limitado" ||
				got[5] != item.DeviceKind || got[6] != item.Model {
				t.Fatalf("human computer row = %q", got)
			}
			if got := computerRow(item); got[2] != item.Status || got[4] != item.PlanState ||
				got[5] != item.DeviceKind || got[6] != item.Model {
				t.Fatalf("TOON computer row = %q", got)
			}
		},
	)
	t.Run("Should explain in Portuguese why a password computer stays offline", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		const message = "This computer needs an SSH key or agent to reconnect. CompozyOS does not store SSH passwords. " +
			"Load a key, or run compozy computer update to enter the password again."
		const want = "precisa de uma chave SSH"
		status := computerStatusText(contract.Computer{Name: "devbox", Status: "offline",
			Diagnosis: &contract.ComputerDiagnosis{Code: sshsetup.CodeAuthFailed, Message: message}})
		text, ok := renderComputerExecutionError(&daemonAPIError{statusCode: http.StatusServiceUnavailable,
			payload: contract.ErrorPayload{Code: sshsetup.CodeAuthFailed, Error: message}})
		if !ok || !strings.Contains(text, want) || !strings.Contains(status, want) {
			t.Fatalf("status = %q, error = %q", status, text)
		}
	})
}

func TestComputerStatusShowsSessionMoveCapability(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		want, identity string
		status         int
	}{
		{"supported", `{"capabilities":["session_move/1"]}`, http.StatusOK},
		{"update required", `{}`, http.StatusOK},
		{"update required", `{"code":"route_not_remote"}`, http.StatusNotFound},
		{"unknown (computer unreachable)", `{"code":"computer_offline"}`, http.StatusServiceUnavailable},
	} {
		t.Run(tc.want, func(t *testing.T) {
			t.Parallel()
			const computer = `{"id":"cmp_one","name":"Build box","status":"connected"}`
			client := &daemonClient{target: LocalClientTarget("/tmp/compozy.sock"), httpClient: &http.Client{
				Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
					var body string
					status := http.StatusOK
					switch r.URL.Path {
					case "/api/computers":
						body = `{"computers":[` + computer + `]}`
					case "/api/computers/cmp_one":
						body = computer
					case "/c/cmp_one/api/status/identity":
						body, status = tc.identity, tc.status
					default:
						t.Errorf("unexpected request path %s", r.URL.Path)
						status = http.StatusNotFound
					}
					return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
				}),
			}}
			out, _, err := executeRootCommand(t, newTestDeps(t, client), "computer", "status", "Build box")
			if err != nil || !strings.Contains(out, "Session moves: "+tc.want) {
				t.Fatalf("computer status = %q, %v, want %q", out, err, tc.want)
			}
		})
	}
}

func TestComputerSelection(t *testing.T) {
	t.Parallel()

	newDeps := func(t *testing.T) commandDeps {
		t.Helper()
		transport := &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
			status, body := http.StatusNotFound, `{"code":"workspace_not_found","error":"Workspace not found."}`
			switch r.URL.Path {
			case "/api/computers":
				status, body = http.StatusOK, `{"computers":[{"id":"cmp_one","name":"Build box"}]}`
			case "/c/cmp_one/api/sessions/target":
				status, body = http.StatusOK, `{"session":{"id":"target","workspace_id":"ws-1"}}`
			case "/c/cmp_one/api/workspaces/ws-1/sessions/target/prompt":
				if r.Method != http.MethodPost || r.Header.Get(agentidentity.HeaderSessionID) != "" ||
					r.Header.Get(
						agentidentity.HeaderShellSession,
					) != "" || r.Header.Get(agentidentity.HeaderAgent) != "" {
					t.Fatalf("operator prompt = %s, headers %v", r.Method, r.Header)
				}
				status, body = http.StatusOK, `{"prompt":{"status":"accepted","target_session_id":"target"}}`
			case "/c/cmp_one/api/skills":
				status, body = http.StatusOK, `{"skills":[{"name":"build-box-skill","source":"user","enabled":true}]}`
			case "/c/cmp_one/api/providers/claude/auth/probe":
				status, body = http.StatusOK, `{"provider":"claude","auth_status":{"code":"build_box_probe"}}`
			}
			return &http.Response{
				StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)),
			}, nil
		})}
		deps := newTestDeps(t, nil)
		deps.newClient = func(target ClientTarget) (DaemonClient, error) {
			return &daemonClient{target: target, httpClient: transport}, nil
		}
		return deps
	}

	t.Run("Should keep a prompt from a person on the operator bridge", func(t *testing.T) {
		t.Parallel()
		out, stderr, err := executeRootCommand(t, newDeps(t), "session", "prompt", "target", "hi",
			"--computer", "Build box", "-o", "json")
		if err != nil || stderr != "" {
			t.Fatalf("operator prompt = %q, %q, %v", out, stderr, err)
		}
		var record SessionPromptRecord
		decodeJSONOutput(t, out, &record)
		if record.Prompt.Status != "accepted" || record.Prompt.TargetSessionID != "target" {
			t.Fatalf("operator prompt result = %+v", record)
		}
	})

	for _, item := range []struct {
		name string
		args []string
		want string
	}{
		{
			"Should list the skills of the selected computer outside its projects",
			[]string{"skill", "list"},
			"build-box-skill",
		},
		{
			"Should read the provider sign-in of the selected computer",
			[]string{"provider", "auth", "status", "claude"},
			"build_box_probe",
		},
	} {
		t.Run(item.name, func(t *testing.T) {
			t.Parallel()
			out, _, err := executeRootCommand(t, newDeps(t), append(item.args, "--computer", "Build box")...)
			if err != nil || !strings.Contains(out, item.want) {
				t.Fatalf("%q = %q, %v, want %q", item.args, out, err, item.want)
			}
		})
	}

	// The data of this computer must not stand in for a computer that the command cannot reach.
	for _, args := range [][]string{
		{"skill", "list"}, {"skill", "where", "compozy"}, {"extension", "list"},
	} {
		t.Run("Should refuse an unknown computer from "+strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			out, _, err := executeRootCommand(t, newDeps(t), append(args, "--computer", "Studio")...)
			if err == nil || err.Error() != "Computer not found." || out != "" {
				t.Fatalf("%q = %q, %v, want the missing computer", args, out, err)
			}
		})
	}

	t.Run("Should refuse a local provider probe for another computer", func(t *testing.T) {
		t.Parallel()
		_, _, err := executeRootCommand(
			t, newDeps(t), "provider", "auth", "status", "claude", "--local", "--computer", "Build box",
		)
		if cliExitCodeForError(err) != 2 || !strings.Contains(err.Error(), "provider auth status --local") {
			t.Fatalf("local probe for another computer = %v", err)
		}
	})
}

func TestComputerClientLanguage(t *testing.T) {
	for _, item := range []struct {
		name string
		args []string
		want string
	}{
		{"Should explain the missing computer client", []string{computerFlagName, cliListVerb},
			"não aceita comandos de computador"}, //nolint:misspell // pt-BR catalog text
		{"Should explain the missing bridge", []string{"workspace", cliListVerb, "--computer", "build"},
			"não permite selecionar um computador"},
		{"Should explain the missing account client", []string{remoteCommandName, "status"},
			"não aceita comandos de conta"}, //nolint:misspell // pt-BR catalog text
	} {
		t.Run(item.name, func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", cliPortuguese)
			var stderr bytes.Buffer
			code := executeContextWithDeps(t.Context(), newTestDeps(t, &stubClient{}), item.args, io.Discard, &stderr)
			if code == 0 || !strings.Contains(stderr.String(), item.want) {
				t.Fatalf("args = %q, error = %q, exit = %d", item.args, stderr.String(), code)
			}
		})
	}
}
