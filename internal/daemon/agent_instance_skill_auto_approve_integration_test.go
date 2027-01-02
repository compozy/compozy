//go:build integration

package daemon

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// Invariant (IT-005, IT-006, IT-007, IT-022): the instance PATCH keeps one field per request on HTTP
// and UDS; with the toggle off a native proposal stays pending with toggled_off and writes no install
// log; once an operator turns it on, an eligible native proposal is installed through the service,
// listed with decided_via auto_approve, and visible in the next session's skill catalog.
// Owning layer: daemon routes and native tools over real HTTP/UDS, SQLite, disk and the catalog.
func TestInstanceSkillAutoApproveIntegration(t *testing.T) {
	t.Parallel()
	t.Run("Should gate, install and list automatic approvals end to end", func(t *testing.T) {
		t.Parallel()
		d, manager, workspace := newSubagentDaemonWithSetup(t, nil, "", func(d *Daemon) {
			path := filepath.Join(d.homePaths.AgentsDir, "subagent-test", "AGENT.md")
			body, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			body = []byte(
				strings.Replace(string(body), "name: subagent-test\n", "name: subagent-test\nkind: always_on\n", 1),
			)
			if err := os.WriteFile(path, body, 0o600); err != nil {
				t.Fatal(err)
			}
			for root, name := range map[string]string{
				d.homePaths.SkillsDir: "operator-checklist",
				filepath.Join(filepath.Dir(path), compozyconfig.SkillsDirName): "agent-checklist",
			} {
				dir := filepath.Join(root, "checklists", name)
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				definition := fmt.Sprintf(
					"---\nname: %s\ndescription: An operator checklist.\n---\n\nCheck the release.\n",
					name,
				)
				if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(definition), 0o600); err != nil {
					t.Fatal(err)
				}
			}
		})
		main, err := manager.Create(t.Context(), &session.CreateOpts{AgentName: "subagent-test", Workspace: workspace})
		if err != nil {
			t.Fatal(err)
		}
		db := d.registry.(*globaldb.GlobalDB)
		instance, err := db.Instances().Adopt(t.Context(), agentinstance.Instance{
			ProfileID: store.DefaultProfileID, AgentName: main.AgentName, WorkspaceID: workspace,
			PermissionCeiling: "{}", CreatedByKind: "human",
		}, main.ID, 10)
		if err != nil {
			t.Fatal(err)
		}
		var rootDir string
		if err := db.DB().QueryRowContext(t.Context(), "SELECT root_dir FROM workspaces WHERE id = ?", workspace).
			Scan(&rootDir); err != nil {
			t.Fatal(err)
		}
		skillsRoot := filepath.Join(rootDir, compozyconfig.DirName, compozyconfig.SkillsDirName)
		scope := toolspkg.Scope{
			SessionID: main.ID, WorkspaceID: workspace, ProfileID: store.DefaultProfileID, AgentName: main.AgentName,
		}
		propose := func(name, description string) contract.AgentSkillReviewResponse {
			t.Helper()
			result, err := d.toolRegistry.Call(t.Context(), scope, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDAgentSkillPropose,
				Input: []byte(`{"name":"` + name + `","description":"` + description +
					`","body":"Check the changelog before tagging.",` +
					`"lesson":{"cue":"Tagging a release","lesson":"Check the changelog first.",` +
					`"evidence":"The main session missed it.","confidence":"high"},` +
					`"evidence_session_ids":["` + main.ID + `"]}`),
				ApprovalGranted: true,
				ToolCallID:      "propose-" + name,
			})
			if err != nil {
				t.Fatal(err)
			}
			var proposed contract.AgentSkillReviewResponse
			if err := json.Unmarshal(result.Structured, &proposed); err != nil {
				t.Fatal(err)
			}
			return proposed
		}
		uds := daemonIntegrationUDSClient(d.homePaths.DaemonSocket)
		t.Cleanup(uds.CloseIdleConnections)
		httpBase := fmt.Sprintf("http://127.0.0.1:%d", d.info.Port)
		call := func(client *http.Client, base, method, path, body string) (int, []byte) {
			t.Helper()
			var reader io.Reader
			if body != "" {
				reader = bytes.NewReader([]byte(body))
			}
			req, err := http.NewRequestWithContext(t.Context(), method, base+path, reader)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			response, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			raw, readErr := io.ReadAll(response.Body)
			if err := errors.Join(readErr, response.Body.Close()); err != nil {
				t.Fatal(err)
			}
			return response.StatusCode, raw
		}
		instancePath := "/api/agent-instances/" + instance.ID

		t.Run("Should manage one follow-up across HTTP, UDS and native tools", func(t *testing.T) {
			followPath := instancePath + "/follow-ups"
			const draft = `{"title":"Call the bank","kind":"commitment","owner":"person","request_id":"add-bank"}`
			status, raw := call(http.DefaultClient, httpBase, http.MethodPost, followPath, draft)
			var created contract.FollowUpResponse
			if status != http.StatusCreated || json.Unmarshal(raw, &created) != nil ||
				created.FollowUp.InstanceID != instance.ID ||
				created.FollowUp.ID == "" {
				t.Fatalf("add follow-up = %d %s", status, raw)
			}
			status, raw = call(uds, "http://unix", http.MethodPost, followPath, draft)
			var replay contract.FollowUpResponse
			if status != http.StatusCreated || json.Unmarshal(raw, &replay) != nil ||
				replay.FollowUp.ID != created.FollowUp.ID {
				t.Fatalf("retry = %d %s", status, raw)
			}
			retry, retryErr := d.toolRegistry.Call(t.Context(), scope, toolspkg.CallRequest{
				ToolID: toolspkg.ToolIDFollowUpAdd, ToolCallID: "retry-add", ApprovalGranted: true,
				Input: []byte(`{"instance_id":"` + instance.ID + `","title":"Call the bank","request_id":"add-bank"}`),
			})
			if retryErr != nil || !bytes.Contains(retry.Structured, []byte(created.FollowUp.ID)) {
				t.Fatalf("native retry = %s, %v", retry.Structured, retryErr)
			}
			status, raw = call(uds, "http://unix", http.MethodPost, followPath,
				`{"title":"Another task","request_id":"add-bank"}`)
			if status != http.StatusConflict || len(raw) == 0 {
				t.Fatalf("key conflict = %d %s", status, raw)
			}
			status, raw = call(uds, "http://unix", http.MethodGet, followPath, "")
			var listed contract.FollowUpsResponse
			if status != http.StatusOK || json.Unmarshal(raw, &listed) != nil || len(listed.FollowUps) != 1 ||
				listed.FollowUps[0].ID != created.FollowUp.ID {
				t.Fatalf("list follow-ups = %d %s", status, raw)
			}
			read, readErr := d.toolRegistry.Call(
				t.Context(),
				scope,
				toolspkg.CallRequest{
					ToolID:     toolspkg.ToolIDFollowUpList,
					Input:      []byte(`{"instance_id":"` + instance.ID + `"}`),
					ToolCallID: "list-follow-ups",
				},
			)
			if readErr != nil || !bytes.Contains(read.Structured, []byte(created.FollowUp.ID)) {
				t.Fatalf("native list %s %v", read.Structured, readErr)
			}
			assertUpdateError := func(id, fields string, code toolspkg.ErrorCode, wantStatus int) {
				t.Helper()
				input := fmt.Sprintf(`{"instance_id":%q,"follow_up_id":%q,%s}`, instance.ID, id, fields)
				_, err := d.toolRegistry.Call(t.Context(), scope, toolspkg.CallRequest{
					ToolID: toolspkg.ToolIDFollowUpUpdate, ApprovalGranted: true,
					Input: []byte(input), ToolCallID: "update-follow-up-" + string(code),
				})
				failure, ok := errors.AsType[*toolspkg.ToolError](err)
				if !ok || failure.Code != code || failure.HTTPStatus != wantStatus {
					t.Fatalf("follow-up update returned %+v, want %s (%d)", failure, code, wantStatus)
				}
			}
			assertUpdateError(created.FollowUp.ID, `"state":"snoozed","snoozed_until":"2000-01-01T00:00:00Z"`,
				toolspkg.ErrorCodeInvalidInput, http.StatusBadRequest)
			assertUpdateError("missing", `"state":"open"`, toolspkg.ErrorCodeNotFound, http.StatusNotFound)
			_, denied := d.toolRegistry.Call(
				t.Context(),
				scope,
				toolspkg.CallRequest{
					ToolID:          toolspkg.ToolIDFollowUpUpdate,
					ApprovalGranted: true,
					Input: []byte(
						`{"instance_id":"` + instance.ID + `","follow_up_id":"` + created.FollowUp.ID + `","state":"dismissed"}`,
					),
					ToolCallID: "dismiss-follow-up",
				},
			)
			if toolErr, ok := errors.AsType[*toolspkg.ToolError](denied); !ok || toolErr.Code != "person_only" {
				t.Fatalf("agent dismissal error = %v, want person_only", denied)
			}
			status, raw = call(
				uds,
				"http://unix",
				http.MethodPatch,
				"/api/agent-instances/@owner/follow-ups/"+created.FollowUp.ID,
				`{"state":"done"}`,
			)
			if status != http.StatusOK || !bytes.Contains(raw, []byte(`"state":"done"`)) {
				t.Fatalf("complete follow-up = %d %s", status, raw)
			}
			assertUpdateError(created.FollowUp.ID, `"state":"open"`, toolspkg.ErrorCodeConflict, http.StatusConflict)
			status, raw = call(uds, "http://unix", http.MethodPost, followPath,
				`{"title":"Review budget","kind":"reply","expects":"approval"}`)
			var approval contract.FollowUpResponse
			if status != http.StatusCreated || json.Unmarshal(raw, &approval) != nil ||
				approval.FollowUp.Expects != "approval" {
				t.Fatalf("approval = %d %s", status, raw)
			}
			assertUpdateError(approval.FollowUp.ID, `"expects":"reply","clear_due":true`,
				"follow_up_needs_person", http.StatusForbidden)
			assertUpdateError(approval.FollowUp.ID, `"state":"done","evidence":"yes"`,
				"follow_up_needs_person", http.StatusForbidden)
		})
		// IT-007: off by default; the proposal stays pending and nothing is installed or logged.
		off := propose("off-checklist", "Off checklist")
		if off.Review.State != "pending" || off.AutoApproveSkipped != agentinstance.SkillAutoApproveToggledOff {
			t.Fatalf("propose with the toggle off = %+v", off)
		}
		if _, err := os.Stat(filepath.Join(skillsRoot, ".skill-installs", "off-checklist.jsonl")); !errors.Is(
			err, os.ErrNotExist) {
			t.Fatalf("install log written with the toggle off: %v", err)
		}

		// IT-022: one field per request on both transports; a single-field budget keeps its response.
		const xorMessage = "Specify exactly one instance setting."
		for _, transport := range []struct {
			client *http.Client
			base   string
		}{{http.DefaultClient, httpBase}, {uds, "http://unix"}} {
			status, raw := call(transport.client, transport.base, http.MethodPatch, instancePath,
				`{"checks_enabled":true,"skill_auto_approve":true}`)
			var failure contract.ErrorPayload
			if status != http.StatusUnprocessableEntity || json.Unmarshal(raw, &failure) != nil ||
				failure.Code != "" || failure.Error != xorMessage {
				t.Fatalf("%s PATCH two fields = %d %s", transport.base, status, raw)
			}
			if status, raw := call(transport.client, transport.base, http.MethodPatch, instancePath,
				`{"daily_budget":{}}`); status != http.StatusOK {
				t.Fatalf("%s PATCH daily_budget = %d %s", transport.base, status, raw)
			}
		}

		// IT-005: the operator turns it on; GET reads it back.
		if status, raw := call(http.DefaultClient, httpBase, http.MethodPatch, instancePath,
			`{"skill_auto_approve":true}`); status != http.StatusOK || !strings.Contains(string(raw),
			`"skill_auto_approve":true`) {
			t.Fatalf("PATCH on = %d %s", status, raw)
		}
		if status, raw := call(uds, "http://unix", http.MethodGet, instancePath, ""); status != http.StatusOK ||
			!strings.Contains(string(raw), `"skill_auto_approve":true`) {
			t.Fatalf("GET after on = %d %s", status, raw)
		}

		for _, name := range []string{"operator-checklist", "agent-checklist"} {
			shadow := propose(name, "A proposal with an existing name")
			if shadow.Review.State != "pending" ||
				shadow.AutoApproveSkipped != agentinstance.SkillAutoApproveOperatorAuthored {
				t.Fatalf("propose a name already in the catalog = %+v", shadow)
			}
			if _, err := os.Lstat(filepath.Join(skillsRoot, name)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("proposal with an existing name wrote to the workspace: %v", err)
			}
		}

		// IT-006: an eligible native proposal installs at once and reaches the catalog.
		approved := propose("release-checklist", "Automatic checklist")
		if approved.Review.State != "approved" || approved.Review.DecidedVia != "auto_approve" ||
			approved.AutoApproveSkipped != "" {
			t.Fatalf("propose with the toggle on = %+v", approved)
		}
		status, raw := call(http.DefaultClient, httpBase, http.MethodGet,
			"/api/agent-skill-reviews?workspace="+url.QueryEscape(workspace)+"&decided_via=auto_approve", "")
		var listed contract.AgentSkillReviewsResponse
		if status != http.StatusOK || json.Unmarshal(raw, &listed) != nil || len(listed.Reviews) != 1 ||
			listed.Reviews[0].ID != approved.Review.ID {
			t.Fatalf("list decided_via=auto_approve = %d %s", status, raw)
		}
		fresh, err := manager.Create(t.Context(), &session.CreateOpts{AgentName: main.AgentName, Workspace: workspace})
		if err != nil {
			t.Fatal(err)
		}
		events, err := manager.Prompt(t.Context(), fresh.ID, "child work")
		if err != nil {
			t.Fatal(err)
		}
		for event := range events {
			if event.Type == acp.EventTypeError || event.ToolError() {
				t.Fatalf("ACP prompt: %+v", event)
			}
		}
		resolved, err := d.workspaceResolver.Resolve(t.Context(), workspace)
		if err != nil {
			t.Fatal(err)
		}
		entries, err := d.skillsRegistry.ForAgentSession(t.Context(), &resolved, main.AgentName, fresh.ID)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, entry := range entries {
			found = found || (entry.Meta.Name == "release-checklist" && entry.Meta.Description == "Automatic checklist")
		}
		if !found {
			t.Fatal("the automatically approved skill is missing from the next session's catalog")
		}
	})
}
