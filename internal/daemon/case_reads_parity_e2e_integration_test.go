//go:build integration && !windows

package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
)

const (
	quietGlobalAgent    = "quiet-parity-global"
	quietWorkspaceAgent = "quiet-parity-workspace"
)

// seedCaseParity stores a synthetic case where one agent is refused, another adds context and the first session
// resumes, plus one quiet heartbeat.
func seedCaseParity(ctx context.Context, t *testing.T, h *e2etest.RuntimeHarness) {
	t.Helper()
	db, err := globaldb.OpenGlobalDB(ctx, h.HomePaths.DatabaseFile)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	}()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.DB().ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO cases(id,profile_id,workspace_id,origin_kind,title,opened_at,updated_at,summarized_revision)
		VALUES ('case-parity',?,?,'synthetic','Checkout fails <b>','2026-01-01T09:00:00Z','2026-01-01T11:00:00Z',1)`,
		store.DefaultProfileID, h.WorkspaceID)
	exec(`INSERT INTO case_signals(id,case_id,signal_key,title,url,first_seen_at,last_seen_at)
		VALUES ('signal-parity','case-parity','SHOP-482','Checkout fails <b>','https://errors.example.com/SHOP-482',
		'2026-01-01T09:00:00Z','2026-01-01T09:00:00Z')`)
	for _, a := range []struct{ id, session, agent, start, end, status string }{
		{"attempt-1", "sess-demo-1", "Implementer", "2026-01-01T09:10:00Z", "2026-01-01T09:20:00Z", "completed"},
		{"attempt-2", "sess-demo-2", "Advisor", "2026-01-01T09:30:00Z", "2026-01-01T09:40:00Z", "failed"},
		{"attempt-3", "sess-demo-1", "Implementer", "2026-01-01T10:00:00Z", "2026-01-01T11:00:00Z", "completed"},
	} {
		exec(`INSERT INTO case_attempts(id,case_id,kind,session_id,workspace_id,profile_id,agent_name,title,
			last_status,started_at,ended_at) VALUES (?,'case-parity','delegated',?,?,?,?,?,?,?,?)`,
			a.id, a.session, h.WorkspaceID, store.DefaultProfileID, a.agent, "Fix checkout",
			a.status, a.start, a.end)
	}
	now := time.Now().UTC()
	for name, workspace := range map[string]string{quietGlobalAgent: "", quietWorkspaceAgent: h.WorkspaceID} {
		instance, _, err := db.Instances().AdmitCreate(ctx, agentinstance.Instance{
			AgentName: name, ProfileID: store.DefaultProfileID, WorkspaceID: workspace,
			CreatedByKind: "human", PermissionCeiling: "{}",
		}, 10)
		if err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO agent_heartbeat_wake_events
			(id,workspace_id,agent_name,instance_id,source,result,reason,created_at,expires_at,sources_asked)
			VALUES (?,?,?,?,'timer','skipped','digest_empty',?,?,1)`, name, workspace, name, instance.ID,
			now.Add(-time.Hour).Format("2006-01-02T15:04:05.000000000Z"),
			now.Add(24*time.Hour).Format("2006-01-02T15:04:05.000000000Z"))
	}
}

// IT-025, IT-026: HTTP, UDS, CLI and the native tools return the same payloads.
func TestDaemonE2ECaseReadParity(t *testing.T) {
	h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{})
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	seedCaseParity(ctx, t, h)
	invoke := func(t *testing.T, id string, input map[string]any) any {
		t.Helper()
		data, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		var response contract.ToolInvokeResponse
		args := []string{"tool", "invoke", id, "--input", string(data), "-o", "json"}
		if err := h.CLI.RunJSON(ctx, &response, args...); err != nil {
			t.Fatal(err)
		}
		var value any
		if err := json.Unmarshal(response.Result.Structured, &value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	read := func(t *testing.T, path string, cli ...string) any {
		t.Helper()
		var overHTTP, overUDS, overCLI any
		if err := h.HTTPJSON(ctx, http.MethodGet, path, nil, &overHTTP); err != nil {
			t.Fatal(err)
		}
		if err := h.UDSJSON(ctx, http.MethodGet, path, nil, &overUDS); err != nil {
			t.Fatal(err)
		}
		if err := h.CLI.RunJSON(ctx, &overCLI, append(cli, "-o", "json")...); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(overHTTP, overUDS) || !reflect.DeepEqual(overHTTP, overCLI) {
			t.Fatalf("%s differs\nhttp=%v\nuds=%v\ncli=%v", path, overHTTP, overUDS, overCLI)
		}
		return overHTTP
	}
	same := func(t *testing.T, want, got any) {
		t.Helper()
		if !reflect.DeepEqual(want, got) {
			t.Fatalf("native = %v, want %v", got, want)
		}
	}
	full := func(input map[string]any) map[string]any {
		input["result_view"] = "full"
		return input
	}
	t.Run("Should return the same list and case", func(t *testing.T) {
		list := read(t, "/api/cases?q=SHOP-482", "case", "list", "--search", "SHOP-482")
		same(t, list, invoke(t, "compozy__case_list", full(map[string]any{"q": "SHOP-482"})))
		detail := read(t, "/api/cases/case-parity", "case", "show", "case-parity")
		same(t, detail, invoke(t, "compozy__case_get", full(map[string]any{"case_id": "case-parity"})))
		compact, ok := invoke(t, "compozy__case_get", map[string]any{"case_id": "case-parity"}).(map[string]any)
		if !ok {
			t.Fatal("compact case is not an object")
		}
		payload, ok := detail.(map[string]any)
		if !ok {
			t.Fatal("case is not an object")
		}
		for _, key := range []string{"state", "main_path", "counts"} {
			same(t, payload[key], compact[key])
		}
		steps, ok := payload["steps"].([]any)
		if !ok || len(steps) < 2 {
			t.Fatalf("steps = %v", payload["steps"])
		}
		step, ok := steps[1].(map[string]any)
		if !ok {
			t.Fatal("step is not an object")
		}
		stepID, ok := step["id"].(string)
		if !ok {
			t.Fatal("step has no id")
		}
		attempts := read(t, "/api/cases/case-parity/attempts?step_id="+url.QueryEscape(stepID),
			"case", "attempts", "case-parity", "--step", stepID)
		same(t, attempts, invoke(t, "compozy__case_get",
			full(map[string]any{"case_id": "case-parity", "step_id": stepID})))
		events := read(t, "/api/cases/case-parity/events", "case", "events", "case-parity")
		same(t, events, invoke(t, "compozy__case_events", full(map[string]any{"case_id": "case-parity"})))
	})
	t.Run("Should return the same quiet groups", func(t *testing.T) {
		quiet := read(t, "/api/agent-instances/quiet-check-ins", "agent", "instance", "quiet")
		same(t, quiet, invoke(t, "compozy__agent_instance_quiet_check_ins", map[string]any{}))
	})
	for _, test := range []struct{ name, workspace, only, other string }{
		{"Should limit the quiet groups to the global agents", "@user", quietGlobalAgent, quietWorkspaceAgent},
		{"Should limit the quiet groups to one workspace", h.WorkspaceID, quietWorkspaceAgent, quietGlobalAgent},
	} {
		t.Run(test.name, func(t *testing.T) {
			quiet := read(t, "/api/agent-instances/quiet-check-ins?workspace="+url.QueryEscape(test.workspace),
				"agent", "instance", "quiet", "--workspace", test.workspace)
			same(t, quiet, invoke(t, "compozy__agent_instance_quiet_check_ins",
				map[string]any{"workspace": test.workspace}))
			text, err := json.Marshal(quiet)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(text), test.only) || strings.Contains(string(text), test.other) {
				t.Fatalf("quiet = %s, want only %s", text, test.only)
			}
		})
	}
}
