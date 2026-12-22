package cli

import (
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/browser/driver/headless"
)

func TestBrowserCommands(t *testing.T) {
	t.Parallel()
	t.Run("Should list profiles without a workspace and warn about the old flag", func(t *testing.T) {
		t.Parallel()
		for _, legacy := range []bool{false, true} {
			client, _ := newRenameDaemonClient(t, map[string]string{"GET /api/browser-profiles": `{"profiles":[]}`})
			args := []string{"browser", "profiles", "list", "-o", "json"}
			if legacy {
				args = append(args, "--workspace", "unused")
			}
			stdout, stderr, err := executeRootCommand(t, newTestDeps(t, client), args...)
			if err != nil || strings.Contains(stderr, "--workspace") != legacy || !json.Valid([]byte(stdout)) {
				t.Fatalf("legacy=%t stdout=%q stderr=%q err=%v", legacy, stdout, stderr, err)
			}
		}
	})
	t.Run("Should list profiles even when stderr rejects the workspace warning", func(t *testing.T) {
		t.Parallel()
		client, calls := newRenameDaemonClient(t, map[string]string{"GET /api/browser-profiles": `{"profiles":[]}`})
		cmd := newRootCommand(newTestDeps(t, client))
		var stdout strings.Builder
		stderr := &extensionSecretTestWriter{err: io.ErrClosedPipe}
		cmd.SetOut(&stdout)
		cmd.SetErr(stderr)
		cmd.SetArgs([]string{"browser", "profiles", "list", "--workspace", "unused", "-o", "json"})
		if err := cmd.ExecuteContext(t.Context()); err != nil {
			t.Fatal(err)
		}
		if stderr.writes == 0 || len(calls()) != 1 || !json.Valid([]byte(stdout.String())) {
			t.Fatalf("warnings=%d calls=%v stdout=%q", stderr.writes, calls(), stdout.String())
		}
	})
	t.Run("Should keep engine status as structured JSON", func(t *testing.T) {
		t.Parallel()
		client, _ := newRenameDaemonClient(
			t,
			map[string]string{"GET /api/browser/engine": `{"engine":{"state":"installed"},"active_tabs":2}`},
		)
		stdout, _, err := executeRootCommand(t, newTestDeps(t, client), "browser", "status", "-o", "json")
		if err != nil {
			t.Fatal(err)
		}
		var result struct {
			Active int `json:"active_tabs"`
		}
		if err := json.Unmarshal([]byte(stdout), &result); err != nil || result.Active != 2 {
			t.Fatalf("status = %q, %v", stdout, err)
		}
	})
	t.Run("Should preserve typed browser fields and distinguish the browser profile", func(t *testing.T) {
		t.Parallel()
		for _, spec := range browserCommands {
			if spec.op != "open" {
				continue
			}
			cmd := newBrowserOperation(commandDeps{}, spec)
			if err := cmd.ParseFlags(
				[]string{"--browser-profile", "saved", "--reveal", "--viewport", `{"width":900,"height":600}`},
			); err != nil {
				t.Fatal(err)
			}
			params, _, err := browserArguments(cmd, spec, []string{"https://example.com"})
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(params)
			if err != nil {
				t.Fatal(err)
			}
			var result struct {
				Profile  string `json:"browser_profile"`
				Reveal   bool
				Viewport struct{ Width int }
				URL      string
			}
			if err := json.Unmarshal(
				raw,
				&result,
			); err != nil || result.Profile != "saved" || !result.Reveal || result.Viewport.Width != 900 ||
				result.URL != "https://example.com" {
				t.Fatalf("input = %s, %v", raw, err)
			}
			return
		}
		t.Fatal("missing open command")
	})
	t.Run("Should preserve journal filters and runtime scope", func(t *testing.T) {
		t.Parallel()
		for _, spec := range browserCommands {
			switch spec.op {
			case "journal-export":
				cmd := newBrowserOperation(commandDeps{}, spec)
				if err := cmd.ParseFlags([]string{"--tab", "brw_a", "--format", "markdown-zip"}); err != nil {
					t.Fatal(err)
				}
				_, q, err := browserArguments(cmd, spec, nil)
				if err != nil || q.Get("tab_id") != "brw_a" || q.Get("format") != "markdown-zip" {
					t.Fatalf("Journal query = %v, error = %v", q, err)
				}
			case "runtime":
				cmd := newBrowserOperation(commandDeps{}, spec)
				body, _, err := browserArguments(cmd, spec, []string{"brw_a", "desktop"})
				fields, ok := body.(map[string]any)
				if err != nil || !ok || fields["scope"] != "profile" || fields["runtime"] != "desktop" {
					t.Fatalf("Runtime = %v, error = %v", body, err)
				}
			}
		}
	})
}

func TestBrowserLanguage(t *testing.T) {
	t.Run("Should keep the host failure code and remediation command intact", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		err := headless.ClassifyHostFailure("linux", "amd64", 1000, "no usable sandbox")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "browser_host_setup_required: o host bloqueia") ||
			!strings.Contains(got, "Execute compozy browser setup.") ||
			!strings.Contains(err.Error(), "The host blocks Chromium user namespaces") {
			t.Fatalf("setup error = %q, %v", got, err)
		}
	})
	t.Run("Should translate flag errors without rewriting browser responses", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		cmd, out := newOutputTestCommand(t, OutputHuman)
		spec := browserCommandSpec{fields: "viewport"}
		addBrowserFlags(cmd, spec.fields)
		if err := cmd.Flags().Set("viewport", "{"); err != nil {
			t.Fatal(err)
		}
		_, _, err := browserArguments(cmd, spec, nil)
		if err == nil || err.Error() != "invalid JSON for --viewport" ||
			humanCLIErrorText(err) != "JSON inválido para --viewport" {
			t.Fatalf("viewport error = %v", err)
		}
		raw := json.RawMessage("{\"title\":\"active\",\"body\":\"the browser client is unavailable\"}")
		if err := browserOutput(cmd, raw); err != nil || !strings.Contains(out.String(), "\"title\": \"active\"") ||
			!strings.Contains(out.String(), "the browser client is unavailable") {
			t.Fatalf("browser output = %q, %v", out.String(), err)
		}
	})
}

func TestBrowserWaitControlAvailable(t *testing.T) {
	t.Parallel()
	for _, spec := range browserCommands {
		if spec.op != "wait" {
			continue
		}
		cmd := newBrowserOperation(commandDeps{}, spec)
		if err := cmd.ParseFlags([]string{"--control-available", "--timeout-ms", "23"}); err != nil {
			t.Fatal(err)
		}
		params, _, err := browserArguments(cmd, spec, []string{"brw_test"})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(params)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := json.Unmarshal(
			raw,
			&fields,
		); err != nil || fields["control_available"] != true || fields["timeout_ms"] != float64(23) ||
			len(fields) != 2 {
			t.Fatalf("Wait payload = %s, error = %v", raw, err)
		}
		return
	}
	t.Fatal("The browser wait command is absent.")
}
