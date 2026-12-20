package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/retired"
	"github.com/compozy/compozy/internal/version"
)

// UT-021: compozy task and any subcommand exit 1 with retirement guidance naming replacements.
func TestRetiredTaskCommandStub(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "Should reject bare task command", args: []string{"task"}},
		{name: "Should reject task list subcommand", args: []string{"task", "list"}},
		{name: "Should reject task create with flags", args: []string{"task", "create", "--title", "old"}},
		{name: "Should reject task help flag without printing legacy help", args: []string{"task", "--help"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			exitCode, stdout, stderr := executeRootCommandWithExit(t, newTestDeps(t, &stubClient{}), tc.args...)
			if exitCode != 1 {
				t.Fatalf("exit code = %d, want 1; stderr=%q", exitCode, stderr)
			}
			if strings.TrimSpace(stdout) != "" {
				t.Fatalf("stdout = %q, want empty", stdout)
			}
			for _, want := range []string{
				retired.RemovalVersion,
				"compozy loop executions",
				"compozy session",
				"compozy tasks-archive export",
			} {
				if !strings.Contains(stderr, want) {
					t.Fatalf("stderr = %q, want %q", stderr, want)
				}
			}
		})
	}

	t.Run("Should emit structured JSON error when -o json is requested", func(t *testing.T) {
		t.Parallel()
		exitCode, stdout, stderr := executeRootCommandWithExit(
			t,
			newTestDeps(t, &stubClient{}),
			"task", "list", "-o", "json",
		)
		if exitCode != 1 || strings.TrimSpace(stdout) != "" {
			t.Fatalf("exit=%d stdout=%q, want exit 1 with empty stdout", exitCode, stdout)
		}
		var payload contract.ErrorPayload
		if err := json.Unmarshal([]byte(stderr), &payload); err != nil {
			t.Fatalf("json.Unmarshal(stderr) error = %v; stderr=%q", err, stderr)
		}
		if payload.Code != taskSurfaceRemovedErrCode || !strings.Contains(payload.Error, retired.RemovalVersion) {
			t.Fatalf(
				"payload = %#v, want %s referencing %s",
				payload,
				taskSurfaceRemovedErrCode,
				retired.RemovalVersion,
			)
		}
	})
}

func TestRetiredTaskCommandRunsBeforeSignInGate(t *testing.T) {
	previous := version.SignInRequired
	version.SignInRequired = toolBoolTrue
	t.Cleanup(func() { version.SignInRequired = previous })

	exitCode, _, stderr := executeRootCommandWithExit(t, newTestDeps(t, &stubClient{}), "task", "list")
	if exitCode != 1 || !strings.Contains(stderr, retired.RemovalVersion) {
		t.Fatalf("exit=%d stderr=%q, want retirement message before sign-in gate", exitCode, stderr)
	}
}

func TestRetiredTaskLanguage(t *testing.T) {
	t.Run("Should translate removal guidance and preserve replacement commands", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		for _, tc := range []struct {
			args []string
			want string
		}{
			{[]string{"task", "list"}, "compozy tasks-archive export"},
			{[]string{"scheduler", "backlog"}, "compozy loop executions --status queued"},
		} {
			code, out, message := executeRootCommandWithExit(t, newTestDeps(t, &stubClient{}), tc.args...)
			if code != 1 || out != "" || !strings.Contains(message, "A versão "+retired.RemovalVersion+" removeu") ||
				!strings.Contains(message, tc.want) {
				t.Fatalf("retirement = %d, stdout = %q, stderr = %q", code, out, message)
			}
		}
	})

	t.Run("Should keep the structured retirement error in English", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		code, out, message := executeRootCommandWithExit(t, newTestDeps(t, &stubClient{}), "task", "list", "-o", "json")
		var payload contract.ErrorPayload
		if code != 1 || out != "" || json.Unmarshal([]byte(message), &payload) != nil ||
			payload.Code != taskSurfaceRemovedErrCode || !strings.Contains(payload.Error, "Tasks were removed in ") {
			t.Fatalf("retirement JSON = %d, stdout = %q, stderr = %q", code, out, message)
		}
	})
}
