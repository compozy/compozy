package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

func TestHumanOutputProducesStyledTable(t *testing.T) {
	t.Parallel()

	t.Run("Should produce styled table", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			listAgentsFn: func(_ context.Context, _ AgentQuery) ([]AgentRecord, error) {
				return []AgentRecord{{
					Name:        "coder",
					Provider:    "codex",
					Model:       "gpt-5.4",
					Tools:       []string{"shell", "edit"},
					Permissions: "approve-reads",
				}}, nil
			},
		})

		stdout, _, err := executeRootCommand(t, deps, "agent", "list", "-o", "human")
		if err != nil {
			t.Fatalf("executeRootCommand() error = %v", err)
		}
		if !strings.Contains(stdout, "Agents") || !strings.Contains(stdout, "Provider") ||
			!strings.Contains(stdout, "----") {
			t.Fatalf("human output = %q, want styled table", stdout)
		}
	})
}

func TestJSONOutputProducesValidJSON(t *testing.T) {
	t.Parallel()

	t.Run("Should produce valid JSON", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			listSessionsFn: func(_ context.Context, _ SessionListQuery) ([]SessionRecord, error) {
				return []SessionRecord{{
					ID:            "sess-1",
					Name:          "demo",
					AgentName:     "coder",
					WorkspaceID:   "ws-1",
					WorkspacePath: "/workspace/project",
					State:         "active",
					CreatedAt:     fixedTestNow.Add(-time.Minute),
					UpdatedAt:     fixedTestNow,
				}}, nil
			},
		})

		stdout, _, err := executeRootCommand(t, deps, "session", "list", "-o", "json")
		if err != nil {
			t.Fatalf("executeRootCommand() error = %v", err)
		}

		var decoded SessionListPage
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if len(decoded.Sessions) != 1 || decoded.Sessions[0].ID != "sess-1" || decoded.Page.Total != 1 {
			t.Fatalf("decoded = %#v, want one session", decoded)
		}
	})
}

func TestToonOutputProducesToonDocument(t *testing.T) {
	t.Parallel()

	t.Run("Should produce TOON document", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			listAgentsFn: func(_ context.Context, _ AgentQuery) ([]AgentRecord, error) {
				return []AgentRecord{{Name: "coder", Provider: "codex", Tools: []string{"shell"}}}, nil
			},
		})

		stdout, _, err := executeRootCommand(t, deps, "agent", "list", "-o", "toon")
		if err != nil {
			t.Fatalf("executeRootCommand() error = %v", err)
		}
		if !strings.Contains(
			stdout,
			"agents[1]{name,provider,model,category,origin,workspace_id,disabled_skills,layer,shadows,definition_digest,tool_count,permissions}:",
		) {
			t.Fatalf("toon output = %q, want TOON header", stdout)
		}
	})
}

func TestWorkspaceResolutionFormatting(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		format string
		items  []map[string]string
	}{
		{name: "Should annotate JSON output", format: "json", items: []map[string]string{{"id": "one"}}},
		{name: "Should preserve literal HTML characters", format: "json", items: []map[string]string{{"id": "<one>"}}},
		{name: "Should annotate populated JSONL output", format: "jsonl", items: []map[string]string{{"id": "one"}}},
		{name: "Should annotate empty JSONL output", format: "jsonl"},
		{name: "Should prefix TOON output", format: "toon", items: []map[string]string{{"id": "one"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cmd := &cobra.Command{Use: "format-test"}
			cmd.SetContext(t.Context())
			cmd.Flags().String(outputFlagName, tt.format, "")
			var stdout bytes.Buffer
			cmd.SetOut(&stdout)
			recordWorkspaceResolution(cmd, workspaceResolution{ID: "ws-1", Source: workspaceResolutionCWD})
			bundle := listBundle(
				map[string]any{"items": tt.items},
				tt.items,
				"Items",
				[]string{"ID"},
				"items",
				[]string{"id"},
				func(item map[string]string) []string { return []string{item["id"]} },
				func(item map[string]string) []string { return []string{item["id"]} },
			)
			if err := writeCommandOutput(cmd, bundle); err != nil {
				t.Fatalf("writeCommandOutput(%s) error = %v", tt.format, err)
			}
			if !strings.Contains(stdout.String(), "resolution_source") ||
				!strings.Contains(stdout.String(), workspaceResolutionCWD) {
				t.Fatalf("%s output = %q, want cwd resolution provenance", tt.format, stdout.String())
			}
			if tt.format == "jsonl" && len(tt.items) > 0 {
				var row map[string]any
				if err := json.Unmarshal([]byte(strings.TrimSpace(stdout.String())), &row); err != nil {
					t.Fatalf("json.Unmarshal(populated JSONL) error = %v", err)
				}
				if row["resolution_source"] != workspaceResolutionCWD {
					t.Fatalf("JSONL resolution_source = %#v, want %q", row["resolution_source"], workspaceResolutionCWD)
				}
			}
			if len(tt.items) > 0 && tt.items[0]["id"] == "<one>" {
				if !strings.Contains(stdout.String(), "<one>") || strings.Contains(stdout.String(), `\u003c`) {
					t.Fatalf("JSON output = %q, want unescaped literal HTML characters", stdout.String())
				}
			}
		})
	}
}

func TestAgentCategoryLabel(t *testing.T) {
	t.Parallel()

	t.Run("Should render category path with single space delimiters", func(t *testing.T) {
		t.Parallel()

		if got := agentCategoryLabel([]string{"Marketing", "Sales"}); got != "Marketing / Sales" {
			t.Fatalf("agentCategoryLabel() = %q, want %q", got, "Marketing / Sales")
		}
	})
}

func TestHumanFormattingUsesRuneWidths(t *testing.T) {
	t.Parallel()

	t.Run("Should size human section underlines with rune widths", func(t *testing.T) {
		t.Parallel()

		rendered, err := renderHumanSectionResult("Agênts", []keyValue{{Label: "Status", Value: "ready"}})
		if err != nil {
			t.Fatalf("renderHumanSectionResult() error = %v", err)
		}

		lines := strings.Split(rendered, "\n")
		if len(lines) < 2 {
			t.Fatalf("renderHumanSectionResult() lines = %#v, want title and underline", lines)
		}
		if got, want := lines[1], strings.Repeat("=", humanTableCellWidth("Agênts")); got != want {
			t.Fatalf("section underline = %q, want %q", got, want)
		}
	})

	t.Run("Should size human table title and separators with rune widths", func(t *testing.T) {
		t.Parallel()

		rendered := renderHumanTable("Agênts", []string{"Náme", "Status"}, [][]string{{"bot", "ready"}})
		lines := strings.Split(rendered, "\n")
		if len(lines) < 4 {
			t.Fatalf("renderHumanTable() lines = %#v, want title, underline, header, and separator", lines)
		}
		if got, want := lines[1], strings.Repeat("=", humanTableCellWidth("Agênts")); got != want {
			t.Fatalf("table underline = %q, want %q", got, want)
		}
		if got, want := lines[3], "----  ------"; got != want {
			t.Fatalf("table separator = %q, want %q", got, want)
		}
	})
}

func TestHumanTableLayout(t *testing.T) {
	t.Parallel()

	t.Run("Should keep each row on one line", func(t *testing.T) {
		t.Parallel()

		rendered := renderHumanTable("", []string{"Name", "Status"}, [][]string{{"fix\r\nthe\tbug\x1b[2J", "ready"}})
		lines := strings.Split(rendered, "\n")
		if len(lines) != 3 || lines[2] != "fix the bug [2J  ready" {
			t.Fatalf("renderHumanTable() lines = %q, want one clean row", lines)
		}
	})

	t.Run("Should align cells by their display width", func(t *testing.T) {
		t.Parallel()

		rendered := renderHumanTable("", []string{"Name", "Status"}, [][]string{{"修正", "ready"}, {"café", "ready"}})
		if !strings.HasSuffix(rendered, "\n修正  ready\ncafé  ready") {
			t.Fatalf("renderHumanTable() = %q, want aligned rows", rendered)
		}
	})

	headers := []string{"ID", "Title", "Failure", "Root", "Branch"}
	rows := [][]string{
		{
			"sess-01k5d3h6v7", "Make the session list readable in a normal terminal", "--",
			"/workspace/customers/checkout-api", "fix/session-list-columns",
		},
		{"sess-01k5d3h6v8", "Release", "--", "/workspace/site", "main"},
	}

	t.Run("Should fit a terminal without an empty column or a cut identifier", func(t *testing.T) {
		t.Parallel()

		rendered := humanTableLayout{columns: 80}.render("Sessions", headers, rows)
		lines := strings.Split(rendered, "\n")
		for _, line := range lines {
			if width := humanTableCellWidth(line); width > 80 {
				t.Fatalf("line has %d cells, want at most 80: %q", width, line)
			}
		}
		for _, want := range []string{
			"sess-01k5d3h6v7", "fix/session-list-columns", "Make the", "…", "checkout-api  fix", "/workspace/site",
		} {
			if !strings.Contains(rendered, want) {
				t.Fatalf("table lacks %q:\n%s", want, rendered)
			}
		}
		if strings.Contains(rendered, "Failure") {
			t.Fatalf("table has a column without a value:\n%s", rendered)
		}
	})

	t.Run("Should keep the complete table outside a terminal", func(t *testing.T) {
		t.Parallel()

		rendered := humanTableLayout{}.render("Sessions", headers, rows)
		for _, want := range append([]string{"Failure"}, rows[0]...) {
			if !strings.Contains(rendered, want) {
				t.Fatalf("table lacks %q:\n%s", want, rendered)
			}
		}
	})
}

// The output suite owns format selection when a command reserves --output for a file.
func TestResultOutputFormatErrors(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name string
		args []string
	}{
		{
			name: "Should preserve the short format before a file flag",
			args: []string{"loop", "execution", "result", "-o", "json", "--output", "result.txt"},
		},
		{
			name: "Should preserve the long format with global selectors",
			args: []string{
				"--profile", "missing", "loop", "execution", "result", "--format=json", "--output=result.txt",
			},
		},
		{
			name: "Should preserve the root output format for other reads",
			args: []string{"loop", "executions", "--output", "json"},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			var stderr bytes.Buffer
			err := newProfileSelectionError("profile_not_found", "Profile missing", "Select a profile")
			code := writeExecutionError(&stderr, testCase.args, err)
			var payload struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if decodeErr := json.Unmarshal(stderr.Bytes(), &payload); decodeErr != nil {
				t.Fatalf("structured error: %v; %s", decodeErr, stderr.String())
			}
			if code != 1 || payload.Error.Code != "profile_not_found" {
				t.Fatalf("exit %d, payload %#v", code, payload)
			}
		})
	}
}

func TestRequestedOutputFormat(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		args string
		want OutputFormat
	}{
		{"Should read an attached value", "session list -ojsonl", OutputJSONL},
		{"Should read a disabled JSON flag", "session list --json=false", OutputHuman},
		{"Should not read a file path as the format", "support bundle --json --output report.zip", OutputJSON},
		{"Should not read the value of another flag", "session new --name -o --json", OutputJSON},
		{"Should stop at the end of the flags", "session prompt sess-1 -- -o json", OutputHuman},
		{"Should read the format of an unknown command", "sessions list -o json", OutputJSON},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := requestedOutputFormat(strings.Fields(tc.args)); got != tc.want {
				t.Fatalf("requestedOutputFormat(%q) = %q, want %q", tc.args, got, tc.want)
			}
		})
	}
}

func TestOutputFormatBeforeAction(t *testing.T) {
	t.Parallel()
	// Cobra runs only the nearest persistent hook, so each group with its own hook has a case.
	for _, args := range [][]string{
		{"session", "new"}, {"daemon", "stop"}, {"skill", "list"}, {"app-token", "list"},
		{"extension", "exec", "alpha", "--cmd", "run"},
	} {
		t.Run("Should refuse an unknown format before "+strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			code, stdout, stderr := executeRootCommandWithExit(
				t, newWorkspaceTestDeps(t, &stubClient{}), append(args, "-o", "yaml")...,
			)
			if code != 2 || stdout != "" || !strings.Contains(stderr, `invalid output format "yaml"`) {
				t.Fatalf("%v = exit %d, stdout %q, stderr %q", args, code, stdout, stderr)
			}
		})
	}
}

func TestAppTokenOutputLanguage(t *testing.T) {
	t.Run("Should keep issued values and the one-time disclosure in localized output", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		token := contract.AppTokenPayload{ID: "active", Name: "revoked"}
		bundle := appTokenIssuedOutput(contract.AppTokenIssuedResponse{AppToken: token, Token: "queued"})
		human, err := bundle.human()
		if err != nil || !strings.Contains(human, `Token de app "revoked" (active) criado`) ||
			!strings.Contains(human, "exibido uma única vez") || strings.Count(human, "\nqueued\n") != 1 ||
			!strings.Contains(human, "quem abrir a página poderá lê-lo") {
			t.Fatalf("human token = %q, %v", human, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "queued") || strings.Contains(toon, "Origens:") {
			t.Fatalf("TOON token = %q, %v", toon, err)
		}
	})
	t.Run("Should preserve API error codes and unrecognized details", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		for _, tc := range []struct{ detail, want string }{
			{"app token was revoked", "erro: o token de app foi revogado (app_token_revoked)"},
			{"active", "erro: active (app_token_revoked)"},
		} {
			apiErr := &daemonAPIError{payload: contract.ErrorPayload{Code: "app_token_revoked", Error: tc.detail}}
			if got, ok := renderHumanExecutionError(appTokenRequestError(apiErr)); !ok || got != tc.want {
				t.Fatalf("human token error = %q", got)
			}
			if apiErr.Error() != tc.detail {
				t.Fatalf("machine error = %q", apiErr.Error())
			}
		}
	})
}

func TestHumanOutputLanguage(t *testing.T) {
	t.Run("Should localize terminal notices without rewriting names, command data or JSON", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		command, output := newOutputTestCommand(t, OutputJSON)
		command.SetContext(t.Context())
		fixed := time.Date(2026, time.August, 25, 12, 30, 0, 0, time.UTC)
		bundle := terminalListBundle(command, []contract.TerminalInfoPayload{{
			ID: "term-test", Title: "running", State: contract.TerminalStateRunning,
			CreatedAt: fixed.Add(-2 * time.Minute),
		}}, func() time.Time { return fixed })
		rendered, err := bundle.human()
		if err != nil || !strings.Contains(rendered, "term-test\trunning\tem execução\t--\t--\thá 2m") {
			t.Fatalf("terminal list = %q, %v", rendered, err)
		}
		if err := writeCommandOutput(command, bundle); err != nil {
			t.Fatal(err)
		}
		var data struct {
			Terminals []contract.TerminalInfoPayload
		}
		if err := json.Unmarshal(output.Bytes(), &data); err != nil || len(data.Terminals) != 1 ||
			data.Terminals[0].State != contract.TerminalStateRunning || data.Terminals[0].Title != "running" {
			t.Fatalf("terminal JSON = %q, %v", output, err)
		}
		for count, want := range map[int]string{1: "1 byte", 1234: "1.234 bytes"} {
			got, err := terminalAnsweredInputBundle("input-a", count, false).human()
			if err != nil || got != "Entrada enviada ("+want+")." {
				t.Fatalf("input result = %q, %v", got, err)
			}
		}
	})

	t.Run("Should translate headers and keep names and machine output intact", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", "en")
		bundle := agentListBundle([]AgentRecord{{Name: "Session", Provider: "Model"}})
		original, err := bundle.toon()
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("COMPOZY_LANG", "pt-BR")
		human, err := bundle.human()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"Agentes", "Nome", "Modelo", "Session", "Model"} {
			if !strings.Contains(human, want) {
				t.Fatalf("human output = %q, want %q", human, want)
			}
		}
		if got, err := bundle.toon(); err != nil || got != original {
			t.Fatalf("toon output = %q, %v, want %q", got, err, original)
		}
		if got := renderHumanSection(
			"Session",
			[]keyValue{{Label: "Name", Value: "Session"}},
		); !strings.Contains(got, "Sessão") || !strings.Contains(got, "Nome:") ||
			!strings.Contains(got, "Session") {
			t.Fatalf("unexpected section: %q", got)
		}
	})
}

func TestOutputFormatLanguage(t *testing.T) {
	t.Run("Should keep invalid format names intact in human and programmatic errors", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		cmd := &cobra.Command{Use: "example"}
		cmd.Flags().StringP(outputFlagName, "o", "running", "")
		_, err := resolveOutputFormat(cmd)
		assertErrorContains(t, err, `invalid output format "running"`)
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, `formato de saída inválido "running"`) {
			t.Fatalf("human format error = %q", got)
		}
	})

	t.Run("Should keep conflicting flags in the output error", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		cmd := &cobra.Command{Use: "example"}
		cmd.Flags().StringP(outputFlagName, "o", string(OutputHuman), "")
		cmd.Flags().Bool(jsonFlagName, true, "")
		if err := cmd.Flags().Set(outputFlagName, string(OutputToon)); err != nil {
			t.Fatal(err)
		}
		_, err := resolveOutputFormat(cmd)
		assertErrorContains(t, err, "--json cannot be combined with a non-json output format")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "não combine --json com um formato de saída diferente de JSON") {
			t.Fatalf("human flag conflict = %q", got)
		}
	})
}
