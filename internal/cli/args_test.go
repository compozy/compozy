package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func renderHumanExecutionError(err error) (string, bool) {
	return OutputHuman.renderExecutionError(err)
}

func TestExactOneNonBlankArgRejectsBlankArgument(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		args []string
	}{
		{
			name: "Should reject blank role name",
			args: []string{"roles", "show", ""},
		},
		{
			name: "Should reject whitespace session id",
			args: []string{"session", "status", "   "},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, _, err := executeRootCommand(t, newTestDeps(t, &stubClient{}), tt.args...)
			if err == nil || !strings.Contains(err.Error(), "cannot be blank") {
				t.Fatalf("executeRootCommand(%v) error = %v, want cannot be blank", tt.args, err)
			}
		})
	}
}

func TestPositionalArgumentLanguage(t *testing.T) {
	t.Run("Should keep the command path and argument position", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, _, err := executeRootCommand(t, newTestDeps(t, &stubClient{}), "resource", "get", "agent", " ")
		assertErrorContains(t, err, `argument 2 for "compozy resource get" cannot be blank`)
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, `o argumento 2 de "compozy resource get" não pode ficar em branco`) {
			t.Fatalf("human argument error = %q", got)
		}
	})

	t.Run("Should distinguish one required argument from several without changing Cobra errors", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		for _, tc := range []struct {
			args []string
			want string
		}{
			{[]string{"session", "status"}, "exige 1 argumento e recebeu 0"},
			{
				[]string{"resource", "get", "agent"},
				"exige 2 argumentos e recebeu 1", //nolint:misspell // pt-BR catalog text
			},
			{
				[]string{"session", "input", "steer", "a", "b"},
				"exige 3 argumentos e recebeu 2", //nolint:misspell // pt-BR catalog text
			},
		} {
			_, _, err := executeRootCommand(t, newTestDeps(t, &stubClient{}), tc.args...)
			assertErrorContains(t, err, "arg(s), received")
			got, ok := renderHumanExecutionError(err)
			if !ok || !strings.Contains(got, tc.want) {
				t.Fatalf("args = %v, human error = %q", tc.args, got)
			}
		}
	})
}

func TestCommandFlagLanguage(t *testing.T) {
	t.Run("Should retain unknown flags and account usage exit codes", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		deps := newTestDeps(t, &stubClient{})
		_, _, err := executeRootCommand(t, deps, "account", "status", "--active")
		assertErrorContains(t, err, "unknown flag: --active")
		got, ok := renderHumanExecutionError(err)
		if !ok || cliExitCodeForError(err) != 2 || !strings.Contains(got, "flag desconhecida: --active") {
			t.Fatalf("human flag error = %q, code = %d", got, cliExitCodeForError(err))
		}
	})

	t.Run("Should translate missing and invalid values only at flag parsing", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		deps := newTestDeps(t, &stubClient{})
		_, _, err := executeRootCommand(t, deps, "version", "--output")
		assertErrorContains(t, err, "flag needs an argument: --output")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "a flag exige um argumento: --output") {
			t.Fatalf("human missing value = %q", got)
		}
		_, _, err = executeRootCommand(t, deps, "resource", "list", "--last", "running")
		assertErrorContains(t, err, `invalid argument "running"`)
		got, ok = renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, `valor "running" inválido para a flag "--last"`) {
			t.Fatalf("human invalid value = %q, err = %v", got, err)
		}
	})
}

func TestCommandFlagValidationLanguage(t *testing.T) {
	for _, item := range []struct {
		name       string
		args       []string
		english    string
		translated string
	}{
		{
			"Should keep a required flag name",
			[]string{"session", "approve", "active"},
			"required flag(s) \"decision\" not set",
			"informe a flag obrigatória \"decision\"",
		},
		{
			"Should list conflicting flags in the original order",
			[]string{"session", "wait", "active", "--timeout", "5s", "--unbounded"},
			"none of the others can be; [timeout unbounded] were all set",
			"use apenas uma flag do grupo [timeout unbounded]. Flags informadas: [timeout unbounded]",
		},
	} {
		t.Run(item.name, func(t *testing.T) {
			deps := newTestDeps(t, &stubClient{})
			var stderr bytes.Buffer
			t.Setenv("COMPOZY_LANG", "")
			code := executeContextWithDeps(t.Context(), deps, item.args, io.Discard, &stderr)
			if code == 0 || !strings.Contains(stderr.String(), item.english) {
				t.Fatalf("English flag error = %q, code %d", stderr.String(), code)
			}
			stderr.Reset()
			t.Setenv("COMPOZY_LANG", cliPortuguese)
			local := executeContextWithDeps(t.Context(), deps, item.args, io.Discard, &stderr)
			if code != local || !strings.Contains(stderr.String(), item.translated) {
				t.Fatalf("localized flag error = %q, code %d", stderr.String(), local)
			}
		})
	}
}

func TestCobraArgumentLanguage(t *testing.T) {
	for _, item := range []struct {
		name string
		args []string
		want string
	}{
		{"Should translate a minimum", []string{"terminal", "exec"}, "exige pelo menos 1 argumento e recebeu 0"},
		{"Should translate a maximum", []string{"worktree", "create", "a", "b"},
			"aceita no máximo 1 argumento e recebeu 2"},
		{"Should translate a range", []string{"computer", "routes"},
			"aceita entre 1 e 3 argumentos e recebeu 0"}, //nolint:misspell // pt-BR catalog text
		{"Should translate an exact count", []string{"profile", "rename", "active"},
			"exige 2 argumentos e recebeu 1"}, //nolint:misspell // pt-BR catalog text
		{"Should retain the unknown command and suggestions", []string{"sessi"}, "Você quis dizer?\n\tsession"},
		{"Should retain the command path", []string{"account", "status", "active"},
			`"active" desconhecido para "compozy account status"`},
	} {
		t.Run(item.name, func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", cliPortuguese)
			var stderr bytes.Buffer
			code := executeContextWithDeps(t.Context(), newTestDeps(t, &stubClient{}), item.args, io.Discard, &stderr)
			if code == 0 || !strings.Contains(stderr.String(), item.want) {
				t.Fatalf("args = %v, error = %q, exit = %d", item.args, stderr.String(), code)
			}
		})
	}

	t.Run("Should leave a matching provider message alone when the arguments are valid", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		cmd := &cobra.Command{Use: "test", Args: cobra.NoArgs}
		original := errors.New("accepts 2 arg(s), received 0")
		if got := commandValidationError(cmd, original); !errors.Is(got, original) || errors.Unwrap(got) != nil {
			t.Fatalf("provider message was wrapped: %v", got)
		}
	})
}

func TestMachineExecutionErrorLanguage(t *testing.T) {
	const envelope = `{"error":"accepts 1 arg(s), received 0","code":"command_failed"}`
	for _, tc := range []struct{ flags, want string }{
		{"--json", envelope},
		{"--json=true", envelope},
		{"--output=json", envelope},
		{"-o json", envelope},
		{"-ojson", envelope},
		{"-o=json", envelope},
		{"-o jsonl", `{"type":"error","error":` + envelope + `}`},
		{"-o toon", "error: accepts 1 arg(s), received 0"},
	} {
		t.Run("Should keep English argument errors with "+tc.flags, func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", cliPortuguese)
			args := append([]string{"session", "status"}, strings.Fields(tc.flags)...)
			var stderr bytes.Buffer
			code := executeContextWithDeps(t.Context(), newTestDeps(t, &stubClient{}), args, io.Discard, &stderr)
			if code != 1 || stderr.String() != tc.want+"\n" {
				t.Fatalf("args = %v, error = %q, exit = %d", args, stderr.String(), code)
			}
		})
	}

	t.Run("Should keep both the tool JSON envelope and its English error envelope", func(t *testing.T) {
		args := []string{"tool", "artifact", "read", "invalid", "-o", "json"}
		deps := newTestDeps(t, &stubClient{})
		var stdout, stderr bytes.Buffer
		t.Setenv("COMPOZY_LANG", "")
		code := executeContextWithDeps(t.Context(), deps, args, &stdout, &stderr)
		wantOut, wantErr := stdout.String(), stderr.String()
		if code == 0 || !json.Valid(stdout.Bytes()) ||
			wantErr != `{"error":"artifact URI is invalid: invalid tool artifact URI","code":"tool_invalid_input"}`+"\n" {
			t.Fatalf("tool output = %q, error = %q, exit = %d", wantOut, wantErr, code)
		}
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		stdout.Reset()
		stderr.Reset()
		got := executeContextWithDeps(t.Context(), deps, args, &stdout, &stderr)
		if got != code || stdout.String() != wantOut || stderr.String() != wantErr {
			t.Fatalf("tool output = %q, error = %q, exit = %d", stdout.String(), stderr.String(), got)
		}
	})

	t.Run("Should retain the English recovery command for TOON diagnostics", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		err := newDaemonUnavailableError(
			"/tmp/compozy.sock",
			"GET",
			"/api/extensions",
			errors.New("connection refused"),
		)
		var stderr bytes.Buffer
		code := writeExecutionError(&stderr, []string{"extension", "list", "-o", "toon"}, err)
		const want = "error: Daemon unavailable\n" +
			"  CompozyOS daemon is not reachable at /tmp/compozy.sock while requesting GET /api/extensions.\n" +
			"try: compozy daemon start\n"
		if code == 0 || stderr.String() != want {
			t.Fatalf("diagnostic = %q, exit = %d", stderr.String(), code)
		}
	})
}
