package cli

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/computers/sshsetup"
)

func TestComputerOutputLanguage(t *testing.T) {
	t.Run(
		"Should keep names, setup identifiers and TOON values when the connection state changes language",
		func(t *testing.T) {
			item := contract.Computer{Name: "connected", ID: "cmp_one", Status: "connected", PlanState: "limited"}
			setup := contract.ComputerSetupStatus{SetupID: "running", Step: "verify", State: "needs_input"}
			t.Setenv("COMPOZY_LANG", "")
			if got := computerSetupStatusLine(setup); got != "running  verify  needs_input" {
				t.Fatalf("English setup status = %q", got)
			}
			t.Setenv("COMPOZY_LANG", cliPortuguese)
			if got := computerSetupStatusLine(setup); got != "running  Verificando a versão  aguardando resposta" {
				t.Fatalf("Portuguese setup status = %q", got)
			}
			if got := computerHumanRow(item); got[0] != item.Name || got[2] != "conectado" || got[4] != "limitado" {
				t.Fatalf("human computer row = %q", got)
			}
			if got := computerRow(item); got[2] != item.Status || got[4] != item.PlanState {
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

func TestComputerClientLanguage(t *testing.T) {
	for _, item := range []struct {
		name string
		args []string
		want string
	}{
		{"Should explain the missing computer client", []string{computerFlagName, cliListVerb},
			"não aceita comandos de computador"}, //nolint:misspell // pt-BR catalog text
		{"Should explain the missing bridge", []string{openCommandKey, "--computer", "build"},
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
