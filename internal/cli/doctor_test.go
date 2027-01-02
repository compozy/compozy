package cli

// Suite: compozy doctor
// Invariant: the local checks report without a daemon, and the report never hides an item or its cause.
// Boundary IN: filter routing, the merged report, its output formats, and the exit code.
// Boundary OUT: daemon probes, owned by internal/api/core. Filter rules, owned by internal/doctor.

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	compozydaemon "github.com/compozy/compozy/internal/daemon"
	diagnosticspkg "github.com/compozy/compozy/internal/diagnostics"
)

const doctorTestDaemonPID = 42

// newDoctorTestDeps gives a healthy computer with a daemon that answers with the given items.
func newDoctorTestDeps(t *testing.T, items ...contract.DiagnosticItem) (commandDeps, *[]DoctorQuery) {
	t.Helper()
	queries := &[]DoctorQuery{}
	deps := newTestDeps(t, &stubClient{doctorFn: func(_ context.Context, query DoctorQuery) (DoctorRecord, error) {
		*queries = append(*queries, query)
		return DoctorRecord{SchemaVersion: contract.StatusSchemaVersion, Status: contract.SeverityOK, Items: items}, nil
	}})
	homePaths, err := deps.resolveHome()
	if err != nil {
		t.Fatalf("resolveHome() error = %v", err)
	}
	socket := filepath.Join(homePaths.HomeDir, "running.sock")
	writeFile(t, socket, "")
	deps.readDaemonInfo = func(string) (compozydaemon.Info, error) {
		return compozydaemon.Info{PID: doctorTestDaemonPID, StartedAt: fixedTestNow, Socket: socket}, nil
	}
	deps.processAlive = func(int) bool { return true }
	deps.freeDiskBytes = func(string) (uint64, error) { return 64 << 30, nil }
	return deps, queries
}

func doctorTestMCPItem() contract.DiagnosticItem {
	return diagnosticspkg.NewItem(diagnosticspkg.ItemSpec{
		ID: "doctor.mcp.linear", Code: contract.CodeMCPAuthRequired, Category: contract.CategoryMCP,
		Title: "MCP server needs attention", Message: `MCP server "linear": sign in again`,
		Severity: contract.SeverityWarn, DataFreshness: contract.FreshnessLive,
	})
}

func runDoctorJSON(t *testing.T, deps commandDeps, args ...string) (DoctorRecord, error) {
	t.Helper()
	stdout, _, runErr := executeRootCommand(t, deps, append([]string{"doctor", "-o", "json"}, args...)...)
	var report DoctorRecord
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatalf("doctor output %q error = %v; command error = %v", stdout, err, runErr)
	}
	return report, runErr
}

func doctorTestItem(t *testing.T, report *DoctorRecord, id string) contract.DiagnosticItem {
	t.Helper()
	for _, item := range report.Items {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("doctor items = %#v, want %s", report.Items, id)
	return contract.DiagnosticItem{}
}

func TestDoctorCommandWithoutDaemon(t *testing.T) {
	t.Parallel()

	t.Run("Should count recent log failures without copying private fields", func(t *testing.T) {
		t.Parallel()
		deps, home := newStoppedDaemonTestDeps(t)
		current := deps.now()
		writeFile(t, home.LogFile, `{"level":"WARN","time":"`+current.Format(time.RFC3339)+`","msg":"secret-text"}
{"level":"ERROR","time":"`+current.Add(-25*time.Hour).Format(time.RFC3339)+`","msg":"old"}
`)
		report, err := runDoctorJSON(t, deps, "--only", doctorLocalLogID)
		if err != nil {
			t.Fatal(err)
		}
		item := doctorTestItem(t, &report, doctorLocalLogID)
		data, err := json.Marshal(item)
		if err != nil || strings.Contains(string(data), "secret-text") ||
			!strings.Contains(item.Message, "Warnings: 1. Errors: 0.") {
			t.Fatalf("log item = %s, %v", data, err)
		}
	})

	t.Run("Should explain a stopped daemon and keep the failure of the command", func(t *testing.T) {
		t.Parallel()
		deps, homePaths := newStoppedDaemonTestDeps(t)
		writeFile(t, homePaths.ConfigFile, "[defaults]\nprovider = \"codex\"\n")
		writeFile(
			t,
			homePaths.DaemonStdioLogFile,
			"older line\n\x1b[31mlisten tcp 127.0.0.1:2323: address already in use\n",
		)

		stdout, _, err := executeRootCommand(t, deps, "doctor")
		if !isDaemonUnavailableTransportError(err) {
			t.Fatalf("doctor error = %v, want the refused connection", err)
		}
		for _, want := range []string{
			"Config files are valid", "Daemon does not run", daemonStartCommand, "\n[31mlisten tcp 127.0.0.1:2323",
		} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("doctor output = %q, want %q", stdout, want)
			}
		}
		if strings.Contains(stdout, "\x1b") {
			t.Fatalf("doctor output = %q, want no terminal control from the log", stdout)
		}
	})

	t.Run("Should report an unknown toolset in a local user agent", func(t *testing.T) {
		t.Parallel()
		deps, home := newStoppedDaemonTestDeps(t)
		writeFile(
			t,
			filepath.Join(home.AgentsDir, "reviewer", "AGENT.md"),
			"---\nname: reviewer\ntoolsets: [compozy__missing]\n---\nReview changes.\n",
		)
		report, err := runDoctorJSON(t, deps, "--only", "local.config")
		if err != nil {
			t.Fatalf("doctor: %v", err)
		}
		issue := doctorTestItem(t, &report, "local.config.toolset.reviewer.0")
		if issue.Severity != contract.SeverityWarn || !strings.Contains(issue.Message, "compozy__missing") {
			t.Fatalf("toolset warning = %#v, want unknown ID", issue)
		}
	})

	t.Run("Should run the local checks when this computer is selected by name", func(t *testing.T) {
		t.Parallel()
		deps, homePaths := newStoppedDaemonTestDeps(t)
		writeFile(t, homePaths.ConfigFile, "[defaults\n")

		report, err := runDoctorJSON(t, deps, "--computer", "local", "--only", "config")
		if err == nil {
			t.Fatal("doctor error = nil, want the configuration error")
		}
		doctorTestItem(t, &report, doctorLocalConfigID)
	})

	t.Run("Should name a configuration that does not load", func(t *testing.T) {
		t.Parallel()
		deps, homePaths := newStoppedDaemonTestDeps(t)
		writeFile(t, homePaths.ConfigFile, "[defaults\n")

		report, err := runDoctorJSON(t, deps, "--only", "config")
		if err == nil {
			t.Fatal("doctor error = nil, want the configuration error")
		}
		item := doctorTestItem(t, &report, doctorLocalConfigID)
		if report.Status != contract.SeverityError || item.Severity != contract.SeverityError ||
			item.SuggestedCommand != configValidateCommand || !strings.Contains(item.Message, "config") {
			t.Fatalf("doctor report = %#v, want the config error and its next command", report)
		}
	})
}

func TestDoctorCommandReport(t *testing.T) {
	t.Parallel()

	t.Run("Should join the local checks and the daemon items in one status", func(t *testing.T) {
		t.Parallel()
		deps, _ := newDoctorTestDeps(t, doctorTestMCPItem(), diagnosticspkg.NewItem(diagnosticspkg.ItemSpec{
			ID: "doctor.config.validate", Code: contract.CodeConfigValidated, Category: contract.CategoryConfig,
			Title: "Config is valid", Message: "Config is valid.",
			Severity: contract.SeverityOK, DataFreshness: contract.FreshnessLive,
		}))

		report, err := runDoctorJSON(t, deps)
		if err != nil {
			t.Fatalf("doctor error = %v", err)
		}
		if item := doctorTestItem(t, &report, doctorLocalDaemonID); item.Severity != contract.SeverityOK {
			t.Fatalf("daemon item = %#v, want a running daemon", item)
		}
		configItems := slices.DeleteFunc(slices.Clone(report.Items), func(item contract.DiagnosticItem) bool {
			return item.Category != contract.CategoryConfig
		})
		if len(configItems) != 1 || configItems[0].ID != "doctor.config.validate" {
			t.Fatalf("config items = %#v, want one item from the daemon", configItems)
		}
		if report.Status != contract.SeverityWarn || report.Summary.Total != len(report.Items) ||
			report.Summary.CountsBySeverity[contract.SeverityWarn] != 1 {
			t.Fatalf("doctor report = %#v, want the warning in the status and the counts", report)
		}
	})

	t.Run("Should send each filter to the side that knows it", func(t *testing.T) {
		t.Parallel()
		for _, test := range []struct {
			args  []string
			local []string
			sent  []string
		}{
			{args: []string{"--only", "local.daemon"}, local: []string{doctorLocalDaemonID}},
			{args: []string{"--only", "home"}},
			{args: []string{"--only", "provider,local.daemon"}, local: []string{doctorLocalDaemonID}, sent: []string{"provider"}},
			{args: []string{"--only", "runtime.providers"}, sent: []string{"runtime.providers"}},
			{
				args:  []string{"--only", "daemon", "--exclude", "local.service"},
				local: []string{doctorLocalDaemonID}, sent: []string{"daemon"},
			},
		} {
			deps, queries := newDoctorTestDeps(t)
			report, err := runDoctorJSON(t, deps, test.args...)
			if err != nil {
				t.Fatalf("doctor %v error = %v", test.args, err)
			}
			var ids []string
			for _, item := range report.Items {
				ids = append(ids, item.ID)
			}
			if !slices.Equal(ids, test.local) {
				t.Fatalf("doctor %v items = %v, want %v", test.args, ids, test.local)
			}
			var sent []string
			for _, query := range *queries {
				sent = append(sent, query.Only...)
				if slices.Contains(query.Exclude, doctorLocalServiceID) {
					t.Fatalf("doctor %v sent the local check in %#v", test.args, query)
				}
			}
			if !slices.Equal(sent, test.sent) {
				t.Fatalf("doctor %v sent %v, want %v", test.args, sent, test.sent)
			}
		}
	})

	t.Run("Should show the cause of each item in the table and in TOON", func(t *testing.T) {
		t.Parallel()
		for _, format := range []string{"human", "toon"} {
			deps, _ := newDoctorTestDeps(t, doctorTestMCPItem())
			stdout, _, err := executeRootCommand(t, deps, "doctor", "--only", "mcp", "-o", format)
			if err != nil {
				t.Fatalf("doctor -o %s error = %v", format, err)
			}
			if !strings.Contains(stdout, "linear") || !strings.Contains(stdout, "sign in again") {
				t.Fatalf("doctor -o %s = %q, want the server and the cause", format, stdout)
			}
		}
	})

	t.Run("Should report a daemon outside its service and a full disk", func(t *testing.T) {
		t.Parallel()
		deps, _ := newDoctorTestDeps(t)
		deps.freeDiskBytes = func(string) (uint64, error) { return 100 << 20, nil }
		deps.newUserService = func(compozyconfig.HomePaths, string) (userService, error) {
			return &testUserService{enabled: true, mainPID: doctorTestDaemonPID + 1}, nil
		}
		report, err := runDoctorJSON(t, deps)
		if err != nil {
			t.Fatalf("doctor error = %v", err)
		}
		if item := doctorTestItem(t, &report, doctorLocalServiceID); item.Severity != contract.SeverityWarn {
			t.Fatalf("service item = %#v, want a warning", item)
		}
		if item := doctorTestItem(t, &report, doctorLocalDiskID); item.Code != contract.CodeHomeDiskSpaceCritical {
			t.Fatalf("disk item = %#v, want critical disk space", item)
		}
	})
}

func TestDoctorCommandExitCode(t *testing.T) {
	t.Parallel()

	t.Run("Should give the severity as an exit code only on request", func(t *testing.T) {
		t.Parallel()
		deps, _ := newDoctorTestDeps(t, doctorTestMCPItem())
		if _, err := runDoctorJSON(t, deps); err != nil {
			t.Fatalf("doctor error = %v, want success without the flag", err)
		}
		if _, err := runDoctorJSON(t, deps, "--exit-code"); cliExitCodeForError(err) != agentidentity.ExitDoctorWarn {
			t.Fatalf("doctor --exit-code error = %v, want exit code 70", err)
		}
		deps.freeDiskBytes = func(string) (uint64, error) { return 0, syscall.EIO }
		if _, err := runDoctorJSON(t, deps, "--exit-code"); cliExitCodeForError(err) != agentidentity.ExitDoctorError {
			t.Fatalf("doctor --exit-code error = %v, want exit code 71", err)
		}
		healthy, _ := newDoctorTestDeps(t)
		if _, err := runDoctorJSON(t, healthy, "--exit-code"); err != nil {
			t.Fatalf("doctor --exit-code error = %v, want success on a healthy computer", err)
		}
	})
}

func TestDoctorCaseLedgerLanguage(t *testing.T) {
	item := diagnosticspkg.NewItem(diagnosticspkg.ItemSpec{
		ID: doctorCasesID, Code: contract.CodeDaemonHealthUnavailable, Category: contract.CategoryDaemon,
		Title: "Case ledger", Message: "Backfill complete: true.",
		Severity: contract.SeverityWarn, DataFreshness: contract.FreshnessLive,
	}, diagnosticspkg.WithEvidence(map[string]any{
		"backfill_complete": true, "repair_pending": 2, "unrecoverable": 1, "key_conflicts": 3,
		"source_warnings": []any{map[string]any{
			"code": "case_key_invalid", "profile": "default", "agent": "Triage", "source": "alerts",
		}},
	}))
	for _, test := range []struct {
		name, locale string
		want         []string
	}{
		{"Should write the case ledger in English", "en", []string{
			"Case ledger", "Cases that wait for repair: 2.", "Cases with a recorded key conflict: 3.", "invalid case_key: Triage/alerts (profile default).",
		}},
		{"Should write the case ledger in Portuguese", cliPortuguese, []string{
			"Histórico de casos", "Casos à espera de reparo: 2.", "Casos com um conflito de chave registrado: 3.", "case_key inválido: Triage/alerts (perfil default).",
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", test.locale)
			deps, _ := newDoctorTestDeps(t, item)
			stdout, _, err := executeRootCommand(t, deps, "doctor", "--only", doctorCasesID, "-o", "human")
			if err != nil {
				t.Fatalf("doctor error = %v", err)
			}
			for _, want := range test.want {
				if !strings.Contains(stdout, want) {
					t.Fatalf("doctor = %q, want %q", stdout, want)
				}
			}
			report, err := runDoctorJSON(t, deps, "--only", doctorCasesID)
			if err != nil {
				t.Fatalf("doctor error = %v", err)
			}
			if got := doctorTestItem(t, &report, doctorCasesID); got.Message != item.Message {
				t.Fatalf("json message = %q, want the daemon text", got.Message)
			}
		})
	}
}

func TestDoctorCheckpointLanguage(t *testing.T) {
	item := diagnosticspkg.NewItem(diagnosticspkg.ItemSpec{
		ID: "runtime.checkpoints", Code: contract.CodeDaemonHealthUnavailable, Category: contract.CategoryDaemon,
		Title:    "Checkpoint capture failures",
		Message:  "At least half of recent checkpoint captures failed. Check the stage durations in the daemon log.",
		Severity: contract.SeverityWarn, DataFreshness: contract.FreshnessLive,
	})
	for _, tc := range []struct{ name, locale, title, message string }{
		{"Should show the checkpoint warning in English", "en", item.Title, "Check the stage durations"},
		{"Should show the checkpoint warning in Portuguese", cliPortuguese, "Falhas na captura de checkpoints", "Consulte a duração"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", tc.locale)
			deps, _ := newDoctorTestDeps(t, item)
			stdout, _, err := executeRootCommand(t, deps, "doctor", "--only", item.ID, "-o", "human")
			if err != nil || !strings.Contains(stdout, tc.title) || !strings.Contains(stdout, tc.message) {
				t.Fatalf("doctor = %q, %v", stdout, err)
			}
			report, err := runDoctorJSON(t, deps, "--only", item.ID)
			if err != nil || doctorTestItem(t, &report, item.ID).Message != item.Message {
				t.Fatalf("doctor JSON = %+v, %v", report, err)
			}
		})
	}
}

func TestDoctorAlwaysOnLanguage(t *testing.T) {
	for _, tc := range []struct{ name, locale, action string }{
		{"Should explain a delayed move in English", "en", "Reconnect both computers"},
		{"Should explain a delayed move in Portuguese", cliPortuguese, "Reconecte os dois computadores"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", tc.locale)
			const selector = "runtime.agent_moves"
			move := diagnosticspkg.NewItem(diagnosticspkg.ItemSpec{
				ID: selector + ".im_late", Code: contract.CodeAgentMoveUnfinished, Category: contract.CategoryDaemon,
				Title: "Unfinished agent move", Message: "Reconnect both computers and check the move status.",
				Severity: contract.SeverityWarn, DataFreshness: contract.FreshnessLive,
			}, diagnosticspkg.WithEvidence(map[string]any{doctorMovePhaseKey: "activate"}))
			deps, _ := newDoctorTestDeps(t, move)
			out, _, err := executeRootCommand(t, deps, "doctor", "--only", selector, "-o", "human")
			if err != nil || !strings.Contains(out, tc.action) || !strings.Contains(out, "(activate)") {
				t.Fatalf("doctor = %q, %v", out, err)
			}
			report, err := runDoctorJSON(t, deps, "--only", selector)
			item := doctorTestItem(t, &report, move.ID)
			if err != nil || item.Evidence[doctorMovePhaseKey] != "activate" || item.Message != move.Message {
				t.Fatalf("doctor JSON = %+v, %v", item, err)
			}
		})
	}

	for _, tc := range []struct{ name, locale, precheck, desktop string }{
		{"Should explain precheck and permission failures in English", "en", "Review the source", "Check Accessibility"},
		{"Should explain precheck and permission failures in Portuguese", cliPortuguese, "Verifique a fonte", "Verifique as permissões"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", tc.locale)
			precheck := diagnosticspkg.NewItem(diagnosticspkg.ItemSpec{
				ID:            "runtime.automation_prechecks",
				Code:          contract.CodeAutomationPrecheckFailed,
				Category:      contract.CategoryTask,
				Title:         "Automation precheck failed",
				Message:       "Review the source and the last error in automation history.",
				Severity:      contract.SeverityWarn,
				DataFreshness: contract.FreshnessLive,
			})
			desktop := diagnosticspkg.NewItem(diagnosticspkg.ItemSpec{
				ID:            "runtime.native_apps",
				Code:          contract.CodeNativeAppPermission,
				Category:      contract.CategoryDaemon,
				Title:         "Desktop app permissions",
				Message:       "Check Accessibility, Screen Recording and Input Monitoring in System Settings.",
				Severity:      contract.SeverityWarn,
				DataFreshness: contract.FreshnessLive,
			}, diagnosticspkg.WithEvidence(map[string]any{"state": "permission_missing"}))
			deps, _ := newDoctorTestDeps(t, precheck, desktop)
			out, _, err := executeRootCommand(t, deps, "doctor", "--only", "task,runtime.native_apps", "-o", "human")
			if err != nil || !strings.Contains(out, tc.precheck) || !strings.Contains(out, tc.desktop) {
				t.Fatalf("doctor = %q, %v", out, err)
			}
			report, err := runDoctorJSON(t, deps, "--only", "task,runtime.native_apps")
			if err != nil || doctorTestItem(t, &report, desktop.ID).Evidence["state"] != "permission_missing" ||
				doctorTestItem(t, &report, precheck.ID).Message != precheck.Message {
				t.Fatalf("doctor JSON = %+v, %v", report, err)
			}
		})
	}
	t.Run("Should translate the pending shared limit without an agent name", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		title, message := humanDoctorText(&contract.DiagnosticItem{
			ID:      "runtime.monthly_budget",
			Title:   "Shared monthly limit pending",
			Message: "Usage history is incomplete. The daemon kept the previous limits and will try again next month.",
		})
		if title != "Limite mensal compartilhado pendente" ||
			!strings.Contains(message, "O histórico de uso está incompleto") {
			t.Fatalf("doctor=%q %q", title, message)
		}
	})
	for _, tc := range []struct{ id, title, message, translatedTitle, translatedMessage string }{
		{"runtime.background", "Native Antigravity cannot block all tools",
			"Set roles.background.provider to a provider that can block all tools.",
			"O Antigravity nativo não consegue bloquear todas as ferramentas", "Em roles.background.provider, selecione"},
		{"runtime.action_review", "Native Antigravity cannot block all tools",
			"You decide these actions. Set roles.action_review.provider to a provider that can block all tools.",
			"O Antigravity nativo não consegue bloquear todas as ferramentas", "Você decide essas ações. Em roles.action_review.provider"},
		{"runtime.action_review", "No action reviewer model", "Check roles.action_review and the provider for this agent.",
			"Sem modelo para revisar ações", "Verifique roles.action_review"},
		{"runtime.uncertain_operations", "Uncertain operations", "Check the external result before you repeat an operation.",
			"Operações com resultado incerto", "Verifique o resultado externo"},
		{"runtime.follow_up_sources", "Follow-up source failed", "Check access to the source before the next check-in.",
			"Falha na fonte de acompanhamento", "Verifique o acesso à fonte"},
		{"runtime.memory_index", "Stale memory index", "Search the agent memory to rebuild the index.",
			"Índice de memória desatualizado", "Pesquise na memória do agente"},
	} {
		t.Run("Should translate only the human report for "+tc.id, func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", cliPortuguese)
			item := contract.DiagnosticItem{
				ID:            tc.id + ".owner",
				Title:         tc.title,
				Message:       tc.message,
				Severity:      contract.SeverityWarn,
				Category:      contract.CategoryDaemon,
				Code:          contract.CodeDaemonHealthUnavailable,
				DataFreshness: contract.FreshnessLive,
				Evidence:      map[string]any{"instance_id": "owner"},
			}
			if tc.id == "runtime.action_review" || tc.id == "runtime.background" {
				item.Category = contract.CategoryProvider
				item.Code = contract.CodeModelUnavailable
			}
			deps, _ := newDoctorTestDeps(t, item)
			stdout, _, err := executeRootCommand(t, deps, "doctor", "--only", tc.id, "-o", "human")
			if err != nil || !strings.Contains(stdout, tc.translatedTitle+" (owner)") ||
				!strings.Contains(stdout, tc.translatedMessage) {
				t.Fatalf("doctor = %q, %v", stdout, err)
			}
			report, err := runDoctorJSON(t, deps, "--only", tc.id)
			if err != nil || doctorTestItem(t, &report, item.ID).Message != tc.message {
				t.Fatalf("doctor JSON = %+v, %v", report, err)
			}
		})
	}
}
