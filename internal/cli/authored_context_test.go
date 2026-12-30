package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"bytes"

	"github.com/charmbracelet/x/xpty"
	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	apitestutil "github.com/compozy/compozy/internal/api/testutil"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cobra"
)

func TestAgentSoulLanguage(t *testing.T) {
	t.Run("Should translate known SOUL.md diagnostics and keep field names and unknown messages", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		record := AgentSoulMutationRecord{
			Soul: AgentSoulRecord{
				AgentName: "active", SourcePath: "pending/SOUL.md", Valid: false, ValidationStatus: "invalid",
				Diagnostics: []contract.AuthoredContextDiagnosticPayload{
					{
						Code:     "forbidden_field",
						Field:    "tools",
						Severity: "error",
						Message:  "SOUL.md frontmatter field \"tools\" belongs to AGENT.md",
					},
					{
						Code:     "oversized_body",
						Severity: "error",
						Message:  "SOUL.md body exceeds agents.soul.max_body_bytes (1024)",
					},
					{Code: "external", Severity: "warning", Message: "waiting"},
				},
			},
			Revision: AgentSoulRevisionRecord{ID: "pending", Action: "rollback", CreatedAt: fixedTestNow},
		}
		bundle := agentSoulMutationBundle(&record)
		got, err := bundle.human()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"pending/SOUL.md", "inválida", "o campo \"tools\" do frontmatter de SOUL.md pertence a AGENT.md",
			"agents.soul.max_body_bytes (1.024)", "restauração", "03/04/2026 12:00:00 +00:00", "aviso", "external", "waiting",
		} {
			if !strings.Contains(got, want) {
				t.Fatalf("missing %q in %q", want, got)
			}
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "rollback") || !strings.Contains(toon, "2026-04-03T12:00:00Z") {
			t.Fatalf("revision TOON = %q, error = %v", toon, err)
		}
	})
}

func TestAgentSoulCommands(t *testing.T) {
	t.Run("Should inspect soul as json and human with workspace scope", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			getAgentSoulFn: func(_ context.Context, name string, query AgentQuery) (AgentSoulRecord, error) {
				if name != "coder" {
					t.Fatalf("GetAgentSoul() name = %q, want coder", name)
				}
				if query.Workspace != "checkout-api" {
					t.Fatalf("GetAgentSoul() workspace = %q, want checkout-api", query.Workspace)
				}
				return AgentSoulRecord{
					AgentName:        "coder",
					Enabled:          true,
					Present:          true,
					Active:           true,
					Valid:            true,
					ValidationStatus: contract.AuthoredValidationValid,
					Digest:           "sha256:soul",
					SourcePath:       ".compozy/agents/coder/SOUL.md",
				}, nil
			},
		}
		deps := newWorkspaceTestDeps(t, client)

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"agent",
			"soul",
			"inspect",
			"coder",
			"--workspace",
			"checkout-api",
			"--json",
		)
		if err != nil {
			t.Fatalf("agent soul inspect --json error = %v", err)
		}
		if strings.Contains(stdout, "/Users/") {
			t.Fatalf("agent soul inspect leaked absolute source path: %s", stdout)
		}
		var payload AgentSoulRecord
		if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
			t.Fatalf("json.Unmarshal(agent soul inspect) error = %v", err)
		}
		if payload.AgentName != "coder" || payload.Digest != "sha256:soul" || !payload.Valid {
			t.Fatalf("payload = %#v, want valid coder soul", payload)
		}

		human, _, err := executeRootCommand(
			t,
			deps,
			"agent",
			"soul",
			"inspect",
			"coder",
			"--workspace",
			"checkout-api",
		)
		if err != nil {
			t.Fatalf("agent soul inspect human error = %v", err)
		}
		if !strings.Contains(human, "Agent Soul") || !strings.Contains(human, "sha256:soul") {
			t.Fatalf("human output = %q, want soul summary", human)
		}
	})

	t.Run("Should write soul with expected digest and file body", func(t *testing.T) {
		t.Parallel()

		bodyPath := filepath.Join(t.TempDir(), "SOUL.md")
		if err := os.WriteFile(bodyPath, []byte("# Soul\n\nBe precise.\n"), 0o600); err != nil {
			t.Fatalf("os.WriteFile(SOUL.md) error = %v", err)
		}
		client := &stubClient{
			putAgentSoulFn: func(_ context.Context, name string, request AgentSoulPutRequest) (AgentSoulMutationRecord, error) {
				if name != "coder" || request.AgentName != "coder" {
					t.Fatalf("PutAgentSoul() agent = %q/%q, want coder", name, request.AgentName)
				}
				if request.WorkspaceID != "checkout-api" {
					t.Fatalf("PutAgentSoul() workspace = %q, want checkout-api", request.WorkspaceID)
				}
				if request.ExpectedDigest != "sha256:old" {
					t.Fatalf("PutAgentSoul() expected_digest = %q, want sha256:old", request.ExpectedDigest)
				}
				if request.Body != "# Soul\n\nBe precise.\n" {
					t.Fatalf("PutAgentSoul() body = %q", request.Body)
				}
				return AgentSoulMutationRecord{
					Soul: AgentSoulRecord{
						AgentName:        "coder",
						Valid:            true,
						ValidationStatus: contract.AuthoredValidationValid,
						Digest:           "sha256:new",
					},
					Revision: AgentSoulRevisionRecord{
						ID:        "rev-1",
						AgentName: "coder",
						Action:    contract.AgentSoulRevisionPut,
						NewDigest: "sha256:new",
						CreatedAt: fixedTestNow,
					},
				}, nil
			},
		}

		stdout, _, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			"agent",
			"soul",
			"write",
			"coder",
			"--file",
			bodyPath,
			"--expected-digest",
			"sha256:old",
			"--workspace",
			"checkout-api",
			"--json",
		)
		if err != nil {
			t.Fatalf("agent soul write error = %v", err)
		}
		var payload AgentSoulMutationRecord
		if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
			t.Fatalf("json.Unmarshal(agent soul write) error = %v", err)
		}
		if payload.Revision.ID != "rev-1" || payload.Soul.Digest != "sha256:new" {
			t.Fatalf("payload = %#v, want mutation response", payload)
		}
	})

	t.Run("Should create soul without expected digest when file is absent", func(t *testing.T) {
		t.Parallel()

		bodyPath := filepath.Join(t.TempDir(), "SOUL.md")
		if err := os.WriteFile(bodyPath, []byte("# Soul\n\nCreate me.\n"), 0o600); err != nil {
			t.Fatalf("os.WriteFile(SOUL.md) error = %v", err)
		}
		client := &stubClient{
			putAgentSoulFn: func(_ context.Context, name string, request AgentSoulPutRequest) (AgentSoulMutationRecord, error) {
				if name != "coder" || request.AgentName != "coder" {
					t.Fatalf("PutAgentSoul() agent = %q/%q, want coder", name, request.AgentName)
				}
				if request.ExpectedDigest != "" {
					t.Fatalf("PutAgentSoul() expected_digest = %q, want empty create digest", request.ExpectedDigest)
				}
				if request.WorkspaceID != "checkout-api" || request.Body != "# Soul\n\nCreate me.\n" {
					t.Fatalf("PutAgentSoul() request = %#v", request)
				}
				return AgentSoulMutationRecord{
					Soul: AgentSoulRecord{
						AgentName:        "coder",
						Valid:            true,
						ValidationStatus: contract.AuthoredValidationValid,
						Digest:           "sha256:created",
					},
					Revision: AgentSoulRevisionRecord{
						ID:        "rev-create",
						AgentName: "coder",
						Action:    contract.AgentSoulRevisionPut,
						NewDigest: "sha256:created",
						CreatedAt: fixedTestNow,
					},
				}, nil
			},
		}

		stdout, stderr, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			"agent",
			"soul",
			"write",
			"coder",
			"--file",
			bodyPath,
			"--workspace",
			"checkout-api",
			"--json",
		)
		if err != nil {
			t.Fatalf("agent soul create error = %v; stderr=%s; stdout=%s", err, stderr, stdout)
		}
		var payload AgentSoulMutationRecord
		if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
			t.Fatalf("json.Unmarshal(agent soul create) error = %v", err)
		}
		if payload.Revision.ID != "rev-create" || payload.Soul.Digest != "sha256:created" {
			t.Fatalf("payload = %#v, want created soul mutation", payload)
		}
	})

	t.Run("Should report stale soul conflicts deterministically", func(t *testing.T) {
		t.Parallel()

		bodyPath := filepath.Join(t.TempDir(), "SOUL.md")
		if err := os.WriteFile(bodyPath, []byte("# Soul\n"), 0o600); err != nil {
			t.Fatalf("os.WriteFile(SOUL.md) error = %v", err)
		}
		client := &stubClient{
			putAgentSoulFn: func(context.Context, string, AgentSoulPutRequest) (AgentSoulMutationRecord, error) {
				return AgentSoulMutationRecord{}, errors.New("soul_conflict: expected_digest is stale")
			},
		}
		_, _, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			"agent",
			"soul",
			"write",
			"coder",
			"--file",
			bodyPath,
			"--expected-digest",
			"sha256:old",
			"--json",
		)
		if err == nil || !strings.Contains(err.Error(), "soul_conflict") {
			t.Fatalf("agent soul write error = %v, want soul_conflict", err)
		}
	})
}

func TestHeartbeatPolicyLanguage(t *testing.T) {
	t.Run(
		"Should translate heartbeat validation and wake outcomes without translating policy content",
		func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", cliPortuguese)
			policy := AgentHeartbeatRecord{
				AgentName: "pending", Summary: "waiting", Digest: "active", Enabled: true, ValidationStatus: "invalid",
				Diagnostics: []contract.AuthoredContextDiagnosticPayload{
					{
						Code:    "heartbeat_invalid_field_type",
						Field:   "preferences",
						Message: "HEARTBEAT.md frontmatter field \"preferences.active_hours\"[1].start must be a string",
					},
					{Code: "heartbeat_invalid_time_window", Message: "time window start \"25:08\" must use HH:MM"},
					{
						Code:    "heartbeat_source_ref_invalid",
						Message: "heartbeat_source_ref_invalid: source \"pending\": invalid source declaration",
					},
					{
						Code:    "heartbeat_check_ins_invalid",
						Message: "heartbeat_check_ins_invalid: max_tool_calls 20 exceeds daemon limit 10",
					},
				},
			}
			got, err := agentHeartbeatBundle(&policy).human()
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{
				"pending", "waiting", "active", "inválida", "\"preferences.active_hours\"[1].start deve ser uma string",
				"heartbeat_source_ref_invalid: fonte \"pending\": declaração de fonte inválida",
				"o início \"25:08\" do intervalo deve usar o formato HH:MM", "max_tool_calls com valor 20 excede o limite do daemon de 10",
			} {
				if !strings.Contains(got, want) {
					t.Fatalf("missing %q in %q", want, got)
				}
			}
			bundle := agentHeartbeatWakeBundle(
				AgentHeartbeatWakeDecisionRecord{WakeEventID: "pending", Result: "skipped", Reason: "quiet_window"},
			)
			text, err := bundle.human()
			if err != nil || !strings.Contains(text, "ignorada") || !strings.Contains(text, "horário de silêncio") {
				t.Fatalf("human = %q, error = %v", text, err)
			}
			toon, err := bundle.toon()
			if err != nil || !strings.Contains(toon, "pending,skipped,quiet_window") {
				t.Fatalf("TOON = %q, error = %v", toon, err)
			}
		},
	)
}

func TestAgentHeartbeatCommands(t *testing.T) {
	t.Run("Should return heartbeat status json with session health", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			getAgentHeartbeatStatusFn: func(
				_ context.Context,
				name string,
				request AgentHeartbeatStatusRequest,
			) (AgentHeartbeatStatusRecord, error) {
				if name != "coder" || request.AgentName != "coder" {
					t.Fatalf("GetAgentHeartbeatStatus() agent = %q/%q, want coder", name, request.AgentName)
				}
				if request.WorkspaceID != "checkout-api" || request.SessionID != "sess-1" {
					t.Fatalf("GetAgentHeartbeatStatus() request = %#v", request)
				}
				if !request.IncludeSessionHealth {
					t.Fatalf("GetAgentHeartbeatStatus() IncludeSessionHealth = false, want true")
				}
				return AgentHeartbeatStatusRecord{
					AgentName:        "coder",
					Enabled:          true,
					Present:          true,
					Active:           true,
					Valid:            true,
					ValidationStatus: contract.AuthoredValidationValid,
					Digest:           "sha256:heartbeat",
					ConfigDigest:     "sha256:config",
					SessionHealth: &SessionHealthRecord{
						SessionID:       "sess-1",
						WorkspaceID:     "ws-1",
						AgentName:       "coder",
						State:           contract.SessionHealthStateIdle,
						Health:          contract.SessionHealthHealthy,
						Attachable:      true,
						EligibleForWake: true,
						UpdatedAt:       fixedTestNow,
					},
				}, nil
			},
		}

		stdout, _, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			"agent",
			"heartbeat",
			"status",
			"coder",
			"--workspace",
			"checkout-api",
			"--session",
			"sess-1",
			"--json",
		)
		if err != nil {
			t.Fatalf("agent heartbeat status error = %v", err)
		}
		var payload AgentHeartbeatStatusRecord
		if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
			t.Fatalf("json.Unmarshal(agent heartbeat status) error = %v", err)
		}
		if payload.ConfigDigest != "sha256:config" || payload.SessionHealth == nil ||
			!payload.SessionHealth.EligibleForWake {
			t.Fatalf("payload = %#v, want config digest and eligible session health", payload)
		}
	})

	t.Run("Should write heartbeat with expected digest mapped to expected digest", func(t *testing.T) {
		t.Parallel()

		bodyPath := filepath.Join(t.TempDir(), "HEARTBEAT.md")
		if err := os.WriteFile(bodyPath, []byte("# Heartbeat\n\nCheck in.\n"), 0o600); err != nil {
			t.Fatalf("os.WriteFile(HEARTBEAT.md) error = %v", err)
		}
		client := &stubClient{
			putAgentHeartbeatFn: func(
				_ context.Context,
				name string,
				request AgentHeartbeatPutRequest,
			) (AgentHeartbeatMutationRecord, error) {
				if name != "coder" || request.ExpectedDigest != "sha256:old" {
					t.Fatalf("PutAgentHeartbeat() = %q/%#v, want expected digest", name, request)
				}
				if request.WorkspaceID != "checkout-api" || request.Body != "# Heartbeat\n\nCheck in.\n" {
					t.Fatalf("PutAgentHeartbeat() request = %#v", request)
				}
				return AgentHeartbeatMutationRecord{
					Heartbeat: AgentHeartbeatRecord{
						AgentName:        "coder",
						Valid:            true,
						ValidationStatus: contract.AuthoredValidationValid,
						Digest:           "sha256:new",
					},
					Revision: AgentHeartbeatRevisionRecord{
						ID:        "rev-hb-1",
						AgentName: "coder",
						Operation: contract.HeartbeatRevisionWrite,
						NewDigest: "sha256:new",
						CreatedAt: fixedTestNow,
					},
				}, nil
			},
		}

		stdout, _, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			"agent",
			"heartbeat",
			"write",
			"coder",
			"--file",
			bodyPath,
			"--expected-digest",
			"sha256:old",
			"--workspace",
			"checkout-api",
			"--json",
		)
		if err != nil {
			t.Fatalf("agent heartbeat write error = %v", err)
		}
		var payload AgentHeartbeatMutationRecord
		if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
			t.Fatalf("json.Unmarshal(agent heartbeat write) error = %v", err)
		}
		if payload.Revision.ID != "rev-hb-1" || payload.Heartbeat.Digest != "sha256:new" {
			t.Fatalf("payload = %#v, want heartbeat mutation", payload)
		}
	})

	t.Run("Should create heartbeat without expected digest when file is absent", func(t *testing.T) {
		t.Parallel()

		bodyPath := filepath.Join(t.TempDir(), "HEARTBEAT.md")
		if err := os.WriteFile(bodyPath, []byte("# Heartbeat\n\nCreate policy.\n"), 0o600); err != nil {
			t.Fatalf("os.WriteFile(HEARTBEAT.md) error = %v", err)
		}
		client := &stubClient{
			putAgentHeartbeatFn: func(
				_ context.Context,
				name string,
				request AgentHeartbeatPutRequest,
			) (AgentHeartbeatMutationRecord, error) {
				if name != "coder" || request.AgentName != "coder" {
					t.Fatalf("PutAgentHeartbeat() agent = %q/%q, want coder", name, request.AgentName)
				}
				if request.ExpectedDigest != "" {
					t.Fatalf(
						"PutAgentHeartbeat() expected_digest = %q, want empty create digest",
						request.ExpectedDigest,
					)
				}
				if request.WorkspaceID != "checkout-api" || request.Body != "# Heartbeat\n\nCreate policy.\n" {
					t.Fatalf("PutAgentHeartbeat() request = %#v", request)
				}
				return AgentHeartbeatMutationRecord{
					Heartbeat: AgentHeartbeatRecord{
						AgentName:        "coder",
						Valid:            true,
						ValidationStatus: contract.AuthoredValidationValid,
						Digest:           "sha256:heartbeat-created",
					},
					Revision: AgentHeartbeatRevisionRecord{
						ID:        "rev-hb-create",
						AgentName: "coder",
						Operation: contract.HeartbeatRevisionWrite,
						NewDigest: "sha256:heartbeat-created",
						CreatedAt: fixedTestNow,
					},
				}, nil
			},
		}

		stdout, stderr, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			"agent",
			"heartbeat",
			"write",
			"coder",
			"--file",
			bodyPath,
			"--workspace",
			"checkout-api",
			"--json",
		)
		if err != nil {
			t.Fatalf("agent heartbeat create error = %v; stderr=%s; stdout=%s", err, stderr, stdout)
		}
		var payload AgentHeartbeatMutationRecord
		if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
			t.Fatalf("json.Unmarshal(agent heartbeat create) error = %v", err)
		}
		if payload.Revision.ID != "rev-hb-create" || payload.Heartbeat.Digest != "sha256:heartbeat-created" {
			t.Fatalf("payload = %#v, want heartbeat create mutation", payload)
		}
	})
}

func TestSessionHealthLanguage(t *testing.T) {
	t.Run("Should localize session health and wake events without changing wire values", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		record := SessionStatusRecord{
			SessionID:           "pending",
			AgentName:           "healthy",
			State:               "idle",
			Health:              "stale",
			Verified:            new(true),
			IneligibilityReason: "session_health_stale",
			Attention:           "ended_early",
			UpdatedAt:           fixedTestNow,
			Diagnostics:         core.MissingWorkspaceDiagnostics("ws-test"),
			WakeState: &contract.HeartbeatWakeStatePayload{
				LastResult:     "coalesced",
				LastReason:     "cooldown_active",
				CoalescedCount: 1234,
			},
		}
		bundle := sessionStatusBundle(record)
		got, err := bundle.human()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"pending", "healthy", "ociosa", "desatualizada", "turno encerrado antes do previsto",
			"dados de integridade da sessão desatualizados", "03/04/2026 12:00:00 +00:00",
			"workspace_root_missing: A pasta do workspace", "agrupada", "intervalo de espera em vigor", "1.234",
		} {
			if !strings.Contains(got, want) {
				t.Fatalf("missing %q in %q", want, got)
			}
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "session_health_stale") ||
			!strings.Contains(toon, "The workspace folder is missing.") {
			t.Fatalf("TOON status = %q, error = %v", toon, err)
		}
		events := wakeEventsTable([]contract.HeartbeatWakeEventPayload{
			{
				ID:        "pending",
				Source:    "scheduler",
				Result:    "skipped",
				Reason:    "outside_active_days",
				CreatedAt: fixedTestNow,
			},
		})
		if !strings.Contains(events, "agendador") || !strings.Contains(events, "fora dos dias de atividade") {
			t.Fatalf("events = %q", events)
		}
	})
}

func TestSessionStatusStopOutput(t *testing.T) {
	record := SessionStatusRecord{
		SessionID:  "sess-failed",
		State:      contract.SessionHealthStateStopped,
		StopReason: store.StopError,
		StopDetail: "start agent",
		Failure: &contract.SessionFailurePayload{
			Kind: store.FailureStartup, Summary: "node is missing", CrashBundlePath: "/crash/bundle.json",
		},
	}
	t.Run("Should explain the stop and the failure to a person", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", "en")
		got, err := sessionStatusBundle(record).human()
		if err != nil {
			t.Fatal(err)
		}
		for label, want := range map[string]string{
			"Stop Reason": "error", "Stop Detail": "start agent", "Failure Kind": "startup_failure",
			"Failure Summary": "node is missing", "Crash Bundle": "/crash/bundle.json",
		} {
			if !regexp.MustCompile(label + `: +` + regexp.QuoteMeta(want)).MatchString(got) {
				t.Errorf("status = %q, want %s: %s", got, label, want)
			}
		}
	})
	t.Run("Should omit the stop of a session that runs", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", "en")
		got, err := sessionStatusBundle(SessionStatusRecord{SessionID: "sess-live"}).human()
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(got, "Stop Reason") || strings.Contains(got, "Failure") {
			t.Fatalf("status = %q, want no stop lines", got)
		}
	})
	t.Run("Should return the stop and the failure in TOON", func(t *testing.T) {
		t.Parallel()
		got, err := sessionStatusBundle(record).toon()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"stop_reason,stop_detail,failure_kind,failure_summary", "error,start agent,startup_failure,node is missing",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("status = %q, want %q", got, want)
			}
		}
	})
}

func TestSessionAuthoredContextCommands(t *testing.T) {
	t.Run("Should return session health and inspect json with closed enum values", func(t *testing.T) {
		t.Parallel()

		health := SessionHealthRecord{
			SessionID:           "sess-1",
			WorkspaceID:         "ws-1",
			AgentName:           "coder",
			State:               contract.SessionHealthStateIdle,
			Health:              contract.SessionHealthHealthy,
			Attachable:          true,
			EligibleForWake:     true,
			IneligibilityReason: "",
			UpdatedAt:           fixedTestNow,
		}
		client := &stubClient{
			getSessionHealthFn: func(_ context.Context, id string) (SessionHealthRecord, error) {
				if id != "sess-1" {
					t.Fatalf("GetSessionHealth() id = %q, want sess-1", id)
				}
				return health, nil
			},
			inspectSessionFn: func(_ context.Context, id string, query SessionInspectQuery) (SessionInspectRecord, error) {
				if id != "sess-1" || !query.IncludeRecentWakeEvents {
					t.Fatalf("InspectSession() = %q/%#v, want wake event expansion", id, query)
				}
				return SessionInspectRecord{SessionID: "sess-1", Health: health, ConfigDigest: "sha256:config"}, nil
			},
		}
		deps := newWorkspaceTestDeps(t, client)

		healthOut, _, err := executeRootCommand(t, deps, "session", "health", "sess-1", "--json")
		if err != nil {
			t.Fatalf("session health error = %v", err)
		}
		var healthPayload SessionHealthRecord
		if err := json.Unmarshal([]byte(healthOut), &healthPayload); err != nil {
			t.Fatalf("json.Unmarshal(session health) error = %v", err)
		}
		if healthPayload.State != contract.SessionHealthStateIdle ||
			healthPayload.Health != contract.SessionHealthHealthy ||
			!healthPayload.EligibleForWake {
			t.Fatalf("health payload = %#v, want closed healthy idle state", healthPayload)
		}

		inspectOut, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"inspect",
			"sess-1",
			"--include-wake-events",
			"--json",
		)
		if err != nil {
			t.Fatalf("session inspect error = %v", err)
		}
		var inspectPayload SessionInspectRecord
		if err := json.Unmarshal([]byte(inspectOut), &inspectPayload); err != nil {
			t.Fatalf("json.Unmarshal(session inspect) error = %v", err)
		}
		if inspectPayload.Health.State != contract.SessionHealthStateIdle ||
			inspectPayload.ConfigDigest != "sha256:config" {
			t.Fatalf("inspect payload = %#v, want health and config digest", inspectPayload)
		}
	})

	t.Run("Should refresh session soul through managed client", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			refreshSessionSoulFn: func(
				_ context.Context,
				id string,
				request SessionSoulRefreshRequest,
			) (AgentSoulRecord, error) {
				if id != "sess-1" || request.ExpectedDigest != "sha256:old" {
					t.Fatalf("RefreshSessionSoul() = %q/%#v, want expected digest", id, request)
				}
				return AgentSoulRecord{
					AgentName:        "coder",
					Valid:            true,
					ValidationStatus: contract.AuthoredValidationValid,
					Digest:           "sha256:new",
				}, nil
			},
		}

		stdout, _, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			"session",
			"soul",
			"refresh",
			"sess-1",
			"--expected-digest",
			"sha256:old",
			"--json",
		)
		if err != nil {
			t.Fatalf("session soul refresh error = %v", err)
		}
		var payload AgentSoulRecord
		if err := json.Unmarshal([]byte(stdout), &payload); err != nil {
			t.Fatalf("json.Unmarshal(session soul refresh) error = %v", err)
		}
		if payload.Digest != "sha256:new" {
			t.Fatalf("payload = %#v, want refreshed digest", payload)
		}
	})

	t.Run("Should not expose session heartbeat command", func(t *testing.T) {
		t.Parallel()

		root := newRootCommand(newWorkspaceTestDeps(t, &stubClient{}))
		found, _, err := root.Find([]string{"session", "heartbeat"})
		if err == nil && found != nil && found.Name() == "heartbeat" {
			t.Fatal("session heartbeat command exists")
		}
		sessionCmd, _, err := root.Find([]string{"session"})
		if err != nil {
			t.Fatalf("find session command: %v", err)
		}
		usage := sessionCmd.UsageString()
		if strings.Contains(usage, "heartbeat") {
			t.Fatalf("session help contains forbidden heartbeat command:\n%s", usage)
		}
	})
}

type memoryHTTPClient struct {
	*stubClient
	transport *daemonClient
}

var _ DaemonClient = (*memoryHTTPClient)(nil)

func (c *memoryHTTPClient) AgentMemory(
	ctx context.Context,
	name string,
	query AgentQuery,
	operation string,
	body any,
) (json.RawMessage, error) {
	return c.transport.AgentMemory(ctx, name, query, operation, body)
}

func TestAuthoredInputLanguage(t *testing.T) {
	t.Run("Should localize file and rollback errors without changing flag names", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		deps := newWorkspaceTestDeps(t, &stubClient{})
		for _, tc := range []struct {
			args                []string
			english, portuguese string
		}{
			{
				[]string{"soul", "validate", "coder", "--stdin", "--file", "SOUL.md"},
				"--file and --stdin cannot be combined", "não combine --file com --stdin",
			},
			{
				[]string{
					"heartbeat", "rollback", "coder", "--revision-id", "rev1",
					"--target-digest", "pending", "--expected-digest", "old",
				},
				"exactly one of --revision-id or --target-digest", "apenas uma das opções --revision-id ou --target-digest",
			},
			{
				[]string{
					"heartbeat", "rollback", "coder", "--revision-id", "rev1",
					"--expected-digest", "old", "--if-match", "other",
				},
				"use only one of --expected-digest or --if-match", "apenas uma das opções --expected-digest ou --if-match",
			},
		} {
			_, _, err := executeRootCommand(t, deps, append([]string{"agent"}, tc.args...)...)
			if err == nil || !strings.Contains(err.Error(), tc.english) {
				t.Fatalf("error for %v = %v", tc.args, err)
			}
			if got, ok := renderHumanExecutionError(err); !ok || !strings.Contains(got, tc.portuguese) {
				t.Fatalf("human error for %v = %q", tc.args, got)
			}
		}
	})
}

func TestAgentMemoryLanguage(t *testing.T) {
	t.Run("Should localize memory sizes and preserve authored content and TOON", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		raw := json.RawMessage(`{"content":"pending\n","digest":"active",` +
			`"budget":{"lines":1200,"max_lines":2000,"bytes":1536,"max_bytes":65536}}`)
		bundle := agentMemoryBundle(loopInspectKey, raw)
		got, err := bundle.human()
		if err != nil || got != "pending\nLimite: 1.200 de 2.000 linhas · 1,5 de 64 KiB\nDigest: active" {
			t.Fatalf("memory = %q, error = %v", got, err)
		}
		toon, err := bundle.toon()
		if err != nil || toon != "pending\nBudget: 1200 of 2000 lines · 1.5 of 64 KiB\nDigest: active" {
			t.Fatalf("memory TOON = %q, error = %v", toon, err)
		}
		saved := agentMemoryBundle(agentMemoryAddOperation, raw)
		message, err := saved.human()
		if err != nil || message != "Memória do agente salva." {
			t.Fatalf("saved = %q, error = %v", message, err)
		}
		original, err := saved.toon()
		if err != nil || original != "Saved agent memory." {
			t.Fatalf("TOON saved = %q, error = %v", original, err)
		}
	})
}

func TestAgentMemoryCommands(t *testing.T) {
	t.Run("Should identify learned notes in the archive", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		raw := json.RawMessage(`{"content":"note","entries":[{"text":"note","entry_digest":"abc",` +
			`"learned":true,"session_id":"session-a","turn_id":"turn-b"}]}`)
		got, err := agentMemoryBundle(agentMemoryArchiveOperation, raw).human()
		if err != nil || !strings.Contains(got, "abc note (origem na sessão session-a, turno turn-b)") {
			t.Fatalf("archive = %q, error = %v", got, err)
		}
	})
	for _, tc := range []struct {
		name, method, suffix, body string
		args                       []string
	}{
		{"shell rule", "POST", "/entries", `"kind":"rule"`, []string{"add", "triage", "use tests", "--kind", "rule"}},
		{"inspect", "GET", "", "", []string{"inspect", "triage"}},
		{"archive", "GET", "/archive", "", []string{"archive", "triage"}},
		{"edit", "PATCH", "/entries/abc", `"text":"updated"`, []string{"edit", "triage", "abc", "updated"}},
		{"forget", "DELETE", "/entries/abc", "", []string{"forget", "triage", "abc"}},
		{"add", "POST", "/entries", "remember", []string{"add", "triage", "remember", "--until", "2026-12-01"}},
		{"replace", "PATCH", "/entries", "replacement", []string{"replace", "triage", "match", "replacement"}},
		{"remove", "DELETE", "/entries", "match", []string{"remove", "triage", "match"}},
		{"search", "POST", "/search", "preview", []string{"search", "triage", "preview", "--include-sessions"}},
		{"history", "GET", "/history", "", []string{"history", "triage"}},
		{"rollback", "POST", "/rollback", "revision-one", []string{"rollback", "triage", "revision-one"}},
		{"write", "PUT", "", "digest-one", []string{"write", "triage", "--expected-digest", "digest-one"}},
		{"validate", "POST", "/validate", "note body", []string{"validate", "triage"}},
	} {
		t.Run("Should send "+tc.name+" through the daemon client", func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.name == "shell rule" && (r.Header.Get(agentidentity.HeaderSessionID) != "session" ||
					r.Header.Get(agentidentity.HeaderShellSession) != "session" ||
					r.Header.Get(agentidentity.HeaderAgent) != "triage") {
					t.Error("memory request lost the agent identity or shell marker")
				}
				if r.Method != tc.method || r.URL.Path != "/api/agents/triage/memory"+tc.suffix ||
					r.URL.Query().Get("workspace") != "checkout-api" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
				}
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				if tc.body != "" && !strings.Contains(string(body), tc.body) {
					t.Errorf("unexpected body %s", body)
				}
				w.Header().Set("Content-Type", "application/json")
				if _, err := io.WriteString(
					w,
					`{"content":"note body","digest":"digest-one","budget":{"lines":1,"max_lines":200,"bytes":9,"max_bytes":24576}}`,
				); err != nil {
					t.Error(err)
				}
			}))
			t.Cleanup(server.Close)
			transport := &daemonClient{
				target: LocalClientTarget("/tmp/compozy-memory.sock"),
				httpClient: &http.Client{
					Timeout: defaultUnixSocketClientTimeout,
					Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
						target, err := url.Parse(server.URL)
						if err != nil {
							return nil, err
						}
						r.URL.Scheme, r.URL.Host = target.Scheme, target.Host
						return server.Client().Transport.RoundTrip(r)
					}),
				},
			}
			stub := &stubClient{}
			withWorkspaceResolution(stub)
			deps := newTestDeps(t, &memoryHTTPClient{stubClient: stub, transport: transport})
			if tc.name == "shell rule" {
				stub.getSessionFn = func(_ context.Context, id string) (SessionRecord, error) {
					if id != "session" {
						t.Fatalf("unexpected session lookup %q", id)
					}
					return SessionRecord{
						ID: "session", ProfileID: store.DefaultProfileID, AgentName: "triage",
						State: session.StateActive, WorkspaceID: "checkout-api",
					}, nil
				}
				deps.getenv = testAgentIdentityEnv("session", "triage")
			}
			args := append([]string{"agent", "memory"}, tc.args...)
			if tc.name == "write" || tc.name == "validate" {
				path := filepath.Join(t.TempDir(), "MEMORY.md")
				if err := os.WriteFile(path, []byte("note body"), 0o600); err != nil {
					t.Fatal(err)
				}
				args = append(args, "--file", path)
			}
			args = append(args, "--workspace", "checkout-api", "--json")
			output, _, err := executeRootCommand(t, deps, args...)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(output, `"digest":"digest-one"`) &&
				!strings.Contains(output, `"digest": "digest-one"`) {
				t.Fatalf("unexpected output %s", output)
			}
		})
	}
}

func TestAgentMemoryWriteConflictGuard(t *testing.T) {
	t.Run("Should require an inspected digest before replacing memory", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "MEMORY.md")
		if err := os.WriteFile(path, []byte("edited notes"), 0o600); err != nil {
			t.Fatal(err)
		}
		deps := newWorkspaceTestDeps(t, &stubClient{})
		_, _, err := executeRootCommand(
			t,
			deps,
			"agent",
			"memory",
			"write",
			"triage",
			"--file",
			path,
			"--workspace",
			"checkout-api",
		)
		if err == nil || !strings.Contains(err.Error(), "--expected-digest is required") {
			t.Fatalf("unexpected error %v", err)
		}
	})
}

type heartbeatSourcesHTTPClient struct {
	*stubClient
	transport *daemonClient
}

func (c *heartbeatSourcesHTTPClient) HeartbeatSources(
	ctx context.Context,
	name string,
	query AgentQuery,
) (contract.HeartbeatSourceCatalogPayload, error) {
	return c.transport.HeartbeatSources(ctx, name, query)
}

func (c *heartbeatSourcesHTTPClient) HeartbeatScriptApproval(
	ctx context.Context,
	name, script string,
	query AgentQuery,
	hash string,
	revoke bool,
) error {
	return c.transport.HeartbeatScriptApproval(ctx, name, script, query, hash, revoke)
}

// Invariant (IT-013 CLI boundary): operator confirmation approves exactly the
// cataloged bytes through the production API, enabling the real script runner.
// Owner and canonical suite: CLI authored heartbeat commands.
func TestHeartbeatScriptApprovalRuntime(t *testing.T) {
	t.Run("Should approve the reviewed hash through the CLI and execute its bytes", func(t *testing.T) {
		t.Parallel()
		root, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		home, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(root, "home"))
		if err != nil {
			t.Fatal(err)
		}
		cfg := compozyconfig.DefaultWithHome(home)
		dir := filepath.Join(root, "coder")
		if err := os.MkdirAll(filepath.Join(dir, "sources"), 0700); err != nil {
			t.Fatal(err)
		}
		agentPath := filepath.Join(dir, "AGENT.md")
		if err := os.WriteFile(agentPath, []byte("Agent"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(dir, "sources", "poll"),
			[]byte("#!/bin/sh\ncat >/dev/null\necho '{\"items\":[{\"key\":\"1\",\"title\":\"approved item\"}]}'\n"),
			0700,
		); err != nil {
			t.Fatal(err)
		}
		dbPath := filepath.Join(root, "compozy.db")
		if err := cliTestStoreSeed.Clone(dbPath); err != nil {
			t.Fatal(err)
		}
		db, err := globaldb.OpenGlobalDB(t.Context(), dbPath)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		workspaces := apitestutil.StubWorkspaceService{
			ResolveFn: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
				return workspacepkg.ResolvedWorkspace{
					ID:          "checkout-api",
					WorkspaceID: "checkout-api",
					RootDir:     root,
					Config:      cfg,
					Agents: []compozyconfig.AgentDef{
						{Name: "coder", SourcePath: agentPath, SourceLayer: "workspace"},
					},
				}, nil
			},
		}
		handlers := core.NewBaseHandlers(
			&core.BaseHandlerConfig{
				HomePaths:      home,
				Config:         cfg,
				TransportName:  "httpapi",
				Workspaces:     workspaces,
				AgentInstances: &core.AgentInstanceAPI{Store: db.Instances()},
			},
		)
		router := gin.New()
		router.GET("/api/agents/:name/heartbeat/sources", handlers.GetAgentHeartbeatSources)
		router.POST("/api/agents/:name/heartbeat/scripts/:script/approve", handlers.ApproveAgentHeartbeatScript)
		router.DELETE("/api/agents/:name/heartbeat/scripts/:script/approve", handlers.RevokeAgentHeartbeatScript)
		server := httptest.NewServer(router)
		t.Cleanup(server.Close)
		transport := &daemonClient{
			target: LocalClientTarget("/tmp/compozy-source.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				target, err := url.Parse(server.URL)
				if err != nil {
					return nil, err
				}
				r.URL.Scheme, r.URL.Host = target.Scheme, target.Host
				return server.Client().Transport.RoundTrip(r)
			})},
		}
		stub := &stubClient{}
		withWorkspaceResolution(stub)
		deps := newTestDeps(t, &heartbeatSourcesHTTPClient{stubClient: stub, transport: transport})
		deps.getenv = func(string) string { return "" }
		runner := &source.ScriptRunner{
			DefinitionDir:  dir,
			ProfileID:      store.DefaultProfileID,
			Agent:          "coder",
			ScriptsEnabled: true,
			Timeout:        5 * time.Second,
			MaxOutputBytes: 64 * 1024,
			Approvals:      db.Instances(),
		}
		req := source.Request{Version: 1, SourceID: "s", Limits: source.Limits{MaxItems: 20, MaxStateBytes: 16 * 1024}}
		if _, err := runner.Poll(t.Context(), source.Ref{ID: "s", Script: "poll"}, req); err == nil {
			t.Fatal("unapproved script executed")
		}
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"agent",
			"heartbeat",
			"sources",
			"approve",
			"coder",
			"poll",
			"--workspace",
			"checkout-api",
			"--yes",
			"--json",
		)
		var approvedOutput map[string]any
		if err != nil {
			t.Fatalf("approval=%s %v", stdout, err)
		}
		if err := json.Unmarshal([]byte(stdout), &approvedOutput); err != nil || approvedOutput["action"] != "approve" {
			t.Fatalf("approval=%s %v", stdout, err)
		}
		_, hash, err := source.ReadScript(dir, "poll")
		if err != nil {
			t.Fatal(err)
		}
		approved, err := db.Instances().ApprovedHash(t.Context(), store.DefaultProfileID, dir, "poll")
		if err != nil || approved != hash {
			t.Fatalf("approved=%s want=%s %v", approved, hash, err)
		}
		baseArgs := []string{"agent", "heartbeat", "sources"}
		catalogOut, _, err := executeRootCommand(t, deps, append(baseArgs, "coder", "--workspace", "checkout-api")...)
		if err != nil || !strings.Contains(catalogOut, "SCRIPT  EXECUTABLE  APPROVED") ||
			!strings.Contains(catalogOut, "poll    true") ||
			!strings.Contains(catalogOut, "Scripts: enabled · Limits: 8 sources, 20 items per check") {
			t.Fatalf("catalog=%q %v", catalogOut, err)
		}
		staleOut, _, err := executeRootCommand(
			t,
			deps,
			append(
				baseArgs,
				"approve",
				"coder",
				"poll",
				"--workspace",
				"checkout-api",
				"--sha256",
				"sha256:stale",
				"--yes",
			)...)
		if err == nil || !strings.Contains(err.Error(), "source_script_changed: poll is "+hash+", not sha256:stale") {
			t.Fatalf("stale=%s %v", staleOut, err)
		}
		_, _, err = executeRootCommand(
			t,
			deps,
			append(baseArgs, "approve", "coder", "poll", "--workspace", "checkout-api")...)
		if err == nil || !strings.Contains(err.Error(), "requires --yes") {
			t.Fatalf("noninteractive=%v", err)
		}
		device, err := xpty.NewUnixPty(80, 24)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := device.Close(); err != nil {
				t.Error(err)
			}
		})
		if _, err := device.Master().WriteString("y\n"); err != nil {
			t.Fatal(err)
		}
		cmd := newRootCommand(deps)
		var out, review bytes.Buffer
		cmd.SetIn(device.Slave())
		cmd.SetOut(&out)
		cmd.SetErr(&review)
		cmd.SetArgs(append(baseArgs, "approve", "coder", "poll", "--workspace", "checkout-api"))
		if err := cmd.ExecuteContext(t.Context()); err != nil {
			t.Fatal(err)
		}
		if out.String() != "Approved poll ("+hash+")\n" ||
			!strings.Contains(review.String(), "Script poll (coder)\n  "+hash+"\n  3 lines, last modified ") ||
			!strings.Contains(review.String(), "Approve this exact file to run on check-ins? [y/N] ") {
			t.Fatalf("approve=%q review=%q", out.String(), review.String())
		}

		stdout, _, err = executeRootCommand(
			t,
			deps,
			append(baseArgs, "approve", "coder", "poll", "--workspace", "checkout-api", "--sha256", hash, "--yes")...)
		if err != nil || stdout != "Approved poll ("+hash+")\n" {
			t.Fatalf("exact hash approval=%q %v", stdout, err)
		}

		result, err := runner.Poll(t.Context(), source.Ref{ID: "s", Script: "poll"}, req)
		if err != nil || len(result.Items) != 1 || result.Items[0].Key != "1" {
			t.Fatalf("result=%+v %v", result, err)
		}
		revoked, _, err := executeRootCommand(
			t,
			deps,
			append(baseArgs, "revoke", "coder", "poll", "--workspace", "checkout-api", "--yes")...)
		if err != nil || revoked != "Revoked approval for poll\n" {
			t.Fatalf("revoke=%q %v", revoked, err)
		}
		if _, err := runner.Poll(t.Context(), source.Ref{ID: "s", Script: "poll"}, req); err == nil {
			t.Fatal("revoked script executed")
		}
		deps.getenv = func(key string) string {
			if key == "COMPOZY_SESSION_ID" {
				return "sess-agent"
			}
			return ""
		}
		_, _, err = executeRootCommand(t, deps, append(baseArgs, "approve", "coder", "poll", "--yes")...)
		if err == nil ||
			!strings.Contains(
				err.Error(),
				"source_approval_operator_only: only the operator can approve or revoke source scripts",
			) {
			t.Fatalf("agent approval=%v", err)
		}
	})
}

func TestHeartbeatSourceLanguage(t *testing.T) {
	t.Run("Should localize catalog limits and preserve script names and fingerprints", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		script := contract.HeartbeatSourceScriptPayload{
			Name: "active", SHA256: "sha256:abc", LineCount: 1, LastModified: new(fixedTestNow), Executable: true,
		}
		catalog := contract.HeartbeatSourceCatalogPayload{
			ScriptsEnabled: true, Scripts: []contract.HeartbeatSourceScriptPayload{script},
			Limits: contract.HeartbeatSourceLimitsPayload{MaxPerAgent: 1, MaxItems: 1000},
		}
		text, err := heartbeatSourceCatalogText(catalog)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"active", "APROVADO", "sim", "não", "1 fonte, 1.000 itens por verificação"} {
			if !strings.Contains(text, want) {
				t.Fatalf("missing %q in %q", want, text)
			}
		}
		if got := heartbeatScriptApprovalText(
			script.Name,
			script.SHA256,
			false,
		); got != "Script active aprovado (sha256:abc)\n" {
			t.Fatalf("approval = %q", got)
		}
	})

	t.Run("Should show the source warnings of the agent instances next to each source", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", "en")
		client := struct {
			*stubClient
			agentInstanceNameClient
		}{
			stubClient: &stubClient{},
			instances: []contract.AgentInstancePayload{{
				ID: "ainst-demo", AgentName: "coder",
				Sources: []heartbeat.HeartbeatSourceStatus{{
					ID: "errors", Script: "errors.py", Status: "ok", LastItemCount: 2,
					Warnings: []string{"case_key_invalid", "case_key_conflict", "item_status_invalid"},
				}},
			}},
		}
		cmd := &cobra.Command{}
		cmd.SetContext(t.Context())
		want := "\nInstance ainst-demo\nSources\n" +
			"  errors  script errors.py  ok  2 items  case_key_invalid  case_key_conflict  item_status_invalid\n"
		if got := heartbeatSourceStateText(cmd, client, "coder", ""); got != want {
			t.Fatalf("state = %q, want %q", got, want)
		}
	})

	t.Run("Should accept Portuguese confirmation only with the matching human prompt", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		cmd := newRootCommand(newTestDeps(t, &stubClient{}))
		if err := cmd.ParseFlags(nil); err != nil {
			t.Fatal(err)
		}
		var stderr strings.Builder
		cmd.SetErr(&stderr)
		cmd.SetIn(strings.NewReader("S\n"))
		ok, err := confirmHeartbeatAuthority(cmd, contract.HeartbeatAuthorityPayload{Digest: "active"}, false)
		if err != nil || !ok || !strings.Contains(stderr.String(), "Aprovar estas permissões de check-in? [s/N]") ||
			!strings.Contains(stderr.String(), "active") {
			t.Fatalf("approval = %t, %v, %q", ok, err, stderr.String())
		}
		if err := cmd.Flags().Set(outputFlagName, string(OutputJSON)); err != nil {
			t.Fatal(err)
		}
		if heartbeatApprovalAnswer(cmd, "s") || !heartbeatApprovalAnswer(cmd, "y") {
			t.Fatal("machine confirmation changed")
		}
	})
}

func TestHeartbeatSourceCatalogOutput(t *testing.T) {
	t.Parallel()
	// Invariant: the operator can discover available kinds, empty scripts, limits and missing-agent errors.
	// Owner and canonical suite: authored heartbeat CLI commands.
	t.Run("Should explain missing agent without an explicit workspace", func(t *testing.T) {
		t.Parallel()
		client := &daemonClient{
			target: LocalClientTarget("/tmp/compozy.sock"),
			httpClient: &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
				return newHTTPResponse(404, `{"code":"agent_not_found","error":"missing"}`), nil
			})},
		}
		_, err := client.HeartbeatSources(t.Context(), "typo", AgentQuery{})
		if err == nil || err.Error() != `agent_not_found: agent "typo" not found` {
			t.Fatalf("error=%v", err)
		}
	})
	for _, tc := range []struct {
		name, body, want string
		status           int
	}{
		{name: "Should list a kind and empty scripts", status: 200, body: `{"scripts_enabled":true,"limits":{"max_per_agent":8,"max_items":20},"kinds":[{"kind":"forge-github/issues","title":"New GitHub issues","extension":"forge-github"}],"scripts":[]}`, want: "KIND                 TITLE              FROM\nforge-github/issues  New GitHub issues  extension forge-github\nSCRIPT  EXECUTABLE  APPROVED\n(none)\nScripts: enabled · Limits: 8 sources, 20 items per check\n"},
		{name: "Should show empty catalogs and disabled scripts", status: 200, body: `{"scripts_enabled":false,"limits":{"max_per_agent":2,"max_items":5},"kinds":[],"scripts":[]}`, want: "KIND  TITLE  FROM\n(none)\nSCRIPT  EXECUTABLE  APPROVED\n(none)\nScripts: disabled · Limits: 2 sources, 5 items per check\n"},
		{name: "Should explain a missing agent", status: 404, body: `{"code":"agent_not_found","error":"agent_not_found: agent definition was not found"}`, want: `agent_not_found: agent "typo" not found in checkout-api`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/agents/typo/heartbeat/sources" ||
					r.URL.Query().Get("workspace") != "checkout-api" {
					t.Errorf("request=%s %s", r.Method, r.URL)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				if _, err := io.WriteString(w, tc.body); err != nil {
					t.Error(err)
				}
			}))
			t.Cleanup(server.Close)
			target, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			transport := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
					r.URL.Scheme, r.URL.Host = target.Scheme, target.Host
					return server.Client().Transport.RoundTrip(r)
				})},
			}
			stub := &stubClient{}
			withWorkspaceResolution(stub)
			deps := newTestDeps(t, &heartbeatSourcesHTTPClient{stubClient: stub, transport: transport})
			stdout, _, err := executeRootCommand(
				t,
				deps,
				"agent",
				"heartbeat",
				"sources",
				"typo",
				"--workspace",
				"checkout-api",
			)
			if tc.status != 200 {
				if err == nil || err.Error() != tc.want {
					t.Fatalf("error=%v, want %s", err, tc.want)
				}
				return
			}
			if err != nil || stdout != tc.want {
				t.Fatalf("output=%q err=%v, want %q", stdout, err, tc.want)
			}
		})
	}
}

func TestHeartbeatAuthorityWriteCommand(t *testing.T) {
	t.Run("Should save unchanged approved authority without prompting", func(t *testing.T) {
		t.Parallel()
		body := "---\nversion: 1\ncheck_ins:\n  allow_writes: [compozy__notify]\n---\nCheck issues.\n"
		path := filepath.Join(t.TempDir(), "HEARTBEAT.md")
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		digest, err := heartbeat.AuthorityDigest(
			heartbeat.CheckInsPolicy{AllowWrites: []string{"compozy__notify"}},
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		client := &stubClient{
			heartbeatAuthorityFn: func(context.Context, string, AgentQuery) (contract.HeartbeatAuthorityPayload, error) {
				return contract.HeartbeatAuthorityPayload{Digest: digest, Status: "approved"}, nil
			},
			putAgentHeartbeatFn: func(context.Context, string, AgentHeartbeatPutRequest) (AgentHeartbeatMutationRecord, error) {
				return AgentHeartbeatMutationRecord{}, nil
			},
		}
		deps := newWorkspaceTestDeps(t, client)
		deps.getenv = func(string) string { return "" }
		_, stderr, err := executeRootCommand(
			t,
			deps,
			"agent",
			"heartbeat",
			"write",
			"coder",
			"--file",
			path,
			"--workspace",
			"checkout-api",
			"--json",
		)
		if err != nil || strings.Contains(stderr, "Approve these") {
			t.Fatalf("unchanged approval: %s %v", stderr, err)
		}
	})

	for _, approve := range []bool{false, true} {
		name := "Should save without granting authority"
		if approve {
			name = "Should approve only with explicit flags and display the reviewed block"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "HEARTBEAT.md")
			body := "---\nversion: 1\ncheck_ins:\n  allow_writes: [compozy__notify]\n  max_tool_calls: 26\n---\nCheck issues.\n"
			if err := os.WriteFile(path, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			calls := 0
			client := &stubClient{
				putAgentHeartbeatFn: func(_ context.Context, _ string, req AgentHeartbeatPutRequest) (AgentHeartbeatMutationRecord, error) {
					calls++
					if (req.ApproveAuthoritySHA256 != "") != approve {
						t.Fatalf("approval=%q approve=%v", req.ApproveAuthoritySHA256, approve)
					}
					return AgentHeartbeatMutationRecord{}, nil
				},
			}
			deps := newWorkspaceTestDeps(t, client)
			deps.getenv = func(string) string { return "" }
			args := []string{
				"agent",
				"heartbeat",
				"write",
				"coder",
				"--file",
				path,
				"--workspace",
				"checkout-api",
				"--yes",
				"--json",
			}
			if approve {
				args = append(args, "--approve-authority")
			}
			_, stderr, err := executeRootCommand(t, deps, args...)
			if err != nil || calls != 1 {
				t.Fatalf("calls=%d err=%v stderr=%s", calls, err, stderr)
			}
			if approve && !strings.Contains(stderr, "compozy__notify") {
				t.Fatalf("review block missing: %s", stderr)
			}
		})
	}
}
