//go:build integration && !windows

package components_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cmdpalette"
	"github.com/compozy/compozy/internal/components"
	compozyconfig "github.com/compozy/compozy/internal/config"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/e2e"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/transcriptblock"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const (
	actionAgent           = "transcript-components-agent"
	showActionFence       = "show action fence"
	fixtureActionTool     = "ext__fixture__assign_issue"
	componentFixText      = "Investigate and fix ENG-142: Fix login redirect"
	approveActionPath     = "/api/tools/approvals/"
	extensionAssignAction = "assign"
	extensionFixAction    = "fix"
)

func TestTranscriptComponentActions(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should authorize and execute persisted actions through the daemon [IT-009 IT-010 IT-011 IT-012 IT-024]",
		func(t *testing.T) {
			t.Parallel()
			f := newActionHarness(t, compozyconfig.ToolsExternalDefaultAsk, true)
			f.assertRejectedAction(t, "nope", http.StatusNotFound, components.ErrActionNotFound)
			f.assertRejectedAction(t, "other", http.StatusForbidden, components.ErrActionForbidden)
			f.assertRejectedAction(t, "invalid", http.StatusUnprocessableEntity, components.ErrActionInvalidInput)
			var failure contract.ErrorPayload
			route := actionPath(f.sessionID, f.blockID) + "/" + extensionAssignAction
			componentJSON(t, f.h, http.MethodPost, route, map[string]string{"content": "forged"},
				http.StatusUnprocessableEntity, &failure)
			if failure.Code != components.ErrActionInvalidInput.Error() {
				t.Fatalf("client-submitted action content = %+v", failure)
			}
			componentJSON(t, f.h, http.MethodPost, route, contract.RunSessionComponentActionRequest{
				ViewSession: "absent", Revision: "vr_1",
			}, http.StatusNotFound, &failure)
			if failure.Code != cmdpalette.ErrLiveViewNotFound.Error() {
				t.Fatalf("unknown frame authority = %+v", failure)
			}

			otherID := f.createSession(t)
			requireActionError(t, f.h, actionPath(otherID, f.blockID)+"/"+extensionAssignAction,
				http.StatusNotFound, components.ErrActionBlockNotFound)

			approval := f.run(t, extensionAssignAction, http.StatusAccepted)
			if approval.Kind != transcriptblock.ActionTool || approval.ApprovalID == "" {
				t.Fatalf("pending tool action = %+v", approval)
			}
			f.assertAssignCalls(t, 0)
			approvalPath := approveActionPath + approval.ApprovalID
			var status contract.ToolApprovalStatusResponse
			if err := f.h.HTTPJSON(t.Context(), http.MethodPost, approvalPath+"/resolve",
				contract.ResolveToolApprovalRequest{Decision: tools.ApprovalApproved}, &status); err != nil {
				t.Fatal(err)
			}
			testutil.Eventually(t, "approved component tool", 5*time.Second, func() bool {
				err := f.h.HTTPJSON(t.Context(), http.MethodGet, approvalPath, nil, &status)
				return err == nil && status.ExecutionStatus == tools.ApprovalCompleted
			})
			f.assertAssignCalls(t, 1)
			f.assertOperatorToolEvent(t)

			f.assertPromptQueued(t)
			f.assertInactive(t)
		},
	)

	t.Run("Should run allowed tools and omit prompts without the grant [IT-009 IT-011]", func(t *testing.T) {
		t.Parallel()
		f := newActionHarness(t, compozyconfig.ToolsExternalDefaultEnabled, false)
		result := f.run(t, extensionAssignAction, http.StatusOK)
		if result.Kind != transcriptblock.ActionTool || result.ToolCall == nil ||
			result.ToolCall.Status != "completed" || result.ApprovalID != "" {
			t.Fatalf("completed tool action = %+v", result)
		}
		f.assertAssignCalls(t, 1)

		f.assertRejectedAction(t, extensionFixAction, http.StatusForbidden, components.ErrActionForbidden)
		if ids := f.available(
			t,
		); !slices.Contains(ids, extensionAssignAction) ||
			slices.Contains(ids, extensionFixAction) {
			t.Fatalf("available action ids = %v", ids)
		}
		result = f.run(t, "navigate", http.StatusOK)
		if result.Kind != transcriptblock.ActionNavigate || result.App != "tasks" {
			t.Fatalf("navigate result = %+v", result)
		}
	})
}

type actionHarness struct {
	h         *e2e.RuntimeHarness
	sessionID string
	entryKey  string
	blockID   string
	counter   string
}

func newActionHarness(t *testing.T, external compozyconfig.ToolsExternalDefault, promptGrant bool) *actionHarness {
	t.Helper()
	return newComponentActionHarness(t, external, func(h *e2e.RuntimeHarness, counter string) {
		fixture := e2e.BuildTranscriptComponentActionFixture(t, "0.1.0", counter, promptGrant)
		installed, err := h.InstallExtension(t.Context(), contract.InstallExtensionRequest{
			Source: contract.InstallExtensionSourceLocalPath, Ref: fixture.GenerationDir,
			AllowUnverified: true, Enable: true,
		})
		if err != nil || installed.Name != e2e.TranscriptFixtureName || !installed.Enabled {
			t.Fatalf("install action fixture = %+v, %v", installed, err)
		}
	})
}

func newComponentActionHarness(
	t *testing.T, external compozyconfig.ToolsExternalDefault, install func(*e2e.RuntimeHarness, string),
) *actionHarness {
	t.Helper()
	counter := filepath.Join(t.TempDir(), "actions.log")
	h := e2e.StartRuntimeHarness(t, &e2e.RuntimeHarnessOptions{
		ConfigSeed: e2e.ConfigSeedOptions{Mutate: func(cfg *compozyconfig.Config) {
			cfg.Extensions.Trust.AllowUnverified = true
			cfg.Tools.Policy.ExternalDefault = external
		}},
		MockAgents: []e2e.MockAgentSpec{
			{
				FixturePath: filepath.Join(
					"..",
					"testutil",
					"acpmock",
					"testdata",
					"browser_transcript_components_fixture.json",
				),
				FixtureAgent: actionAgent,
			},
		},
	})
	install(h, counter)
	f := &actionHarness{h: h, counter: counter}
	f.sessionID = f.createSession(t)
	if _, err := h.PromptSessionHTTP(t.Context(), f.sessionID, showActionFence); err != nil {
		t.Fatal(err)
	}
	page, err := h.SessionTranscript(t.Context(), f.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	for i := range page.Entries {
		entry := &page.Entries[i]
		if slices.ContainsFunc(entry.Message.Parts, func(part transcript.UIMessagePart) bool {
			return strings.Contains(part.Text, fixtureOpenUIName)
		}) {
			f.entryKey = entry.Message.ID
		}
	}
	if f.entryKey == "" {
		t.Fatal("fixture sent no OpenUI fence")
	}
	var resolved contract.ResolveSessionComponentResponse
	err = h.HTTPJSON(t.Context(), http.MethodPost, componentResolvePath(f.sessionID), f.resolveRequest(), &resolved)
	if err != nil || resolved.Record.Block == nil {
		t.Fatalf("resolve fixture component = %+v, %v", resolved, err)
	}
	f.blockID = resolved.Record.BlockID
	return f
}

func (f *actionHarness) createSession(t *testing.T) string {
	t.Helper()
	sess, err := f.h.CreateSession(t.Context(), contract.CreateSessionRequest{
		Workspace: f.h.WorkspaceID, AgentName: actionAgent,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if _, err := f.h.WaitForSessionActive(ctx, sess.ID); err != nil {
		t.Fatal(err)
	}
	return sess.ID
}

func (f *actionHarness) resolveRequest() contract.ResolveSessionComponentRequest {
	return contract.ResolveSessionComponentRequest{
		EntryKey: f.entryKey, FenceIndex: 0, NodePath: "root", Component: fixtureComponentID,
		Props: json.RawMessage(`{"id":"ENG-142","status":"actions"}`),
	}
}

func (f *actionHarness) run(t *testing.T, id string, status int) contract.SessionComponentActionResult {
	t.Helper()
	var response contract.RunSessionComponentActionResponse
	componentJSON(t, f.h, http.MethodPost, actionPath(f.sessionID, f.blockID)+"/"+id,
		contract.RunSessionComponentActionRequest{}, status, &response)
	return response.Result
}

func (f *actionHarness) assertRejectedAction(t *testing.T, id string, status int, code error) {
	t.Helper()
	requireActionError(t, f.h, actionPath(f.sessionID, f.blockID)+"/"+id, status, code)
}

func (f *actionHarness) available(t *testing.T) []string {
	t.Helper()
	var response contract.SessionComponentActionsResponse
	componentJSON(t, f.h, http.MethodGet, actionPath(f.sessionID, f.blockID), nil, http.StatusOK, &response)
	return response.AvailableActionIDs
}

func (f *actionHarness) assertInactive(t *testing.T) {
	t.Helper()
	ctx := t.Context()
	if _, err := f.h.SetExtensionEnablement(ctx, e2e.TranscriptFixtureName, "default", false); err != nil {
		t.Fatal(err)
	}
	f.assertRejectedAction(t, extensionAssignAction, http.StatusConflict, extensionpkg.ErrComponentExtensionInactive)
	if ids := f.available(t); !slices.Equal(ids, []string{"copy", "open"}) {
		t.Fatalf("inactive action ids = %v", ids)
	}

	req := f.resolveRequest()
	var replayed contract.ResolveSessionComponentResponse
	err := f.h.HTTPJSON(ctx, http.MethodPost, componentResolvePath(f.sessionID), req, &replayed)
	if err != nil || replayed.Record.BlockID != f.blockID || replayed.Record.Block == nil {
		t.Fatalf("disabled extension snapshot = %+v, %v", replayed, err)
	}
	req.FenceIndex++
	var failure contract.ErrorPayload
	componentJSON(t, f.h, http.MethodPost, componentResolvePath(f.sessionID), req, http.StatusConflict, &failure)
	if failure.Code != extensionpkg.ErrComponentExtensionInactive.Error() {
		t.Fatalf("disabled resolve = %+v", failure)
	}
	before, err := os.ReadFile(f.counter)
	if err != nil || strings.Count(string(before), "render\n") != 1 {
		t.Fatalf("render log during disable = %q, %v", before, err)
	}

	if _, err := f.h.SetExtensionEnablement(ctx, e2e.TranscriptFixtureName, "default", true); err != nil {
		t.Fatal(err)
	}
	var resolved contract.ResolveSessionComponentResponse
	if err := f.h.HTTPJSON(ctx, http.MethodPost, componentResolvePath(f.sessionID), req, &resolved); err != nil ||
		resolved.Record.Block == nil {
		t.Fatalf("reenabled resolve = %+v, %v", resolved, err)
	}
}

func (f *actionHarness) assertAssignCalls(t *testing.T, count int) {
	t.Helper()
	data, err := os.ReadFile(f.counter)
	if err != nil || strings.Count(string(data), "assign\n") != count {
		t.Fatalf("assignment log = %q, want %d calls: %v", data, count, err)
	}
}

func (f *actionHarness) assertOperatorToolEvent(t *testing.T) {
	t.Helper()
	input, err := json.Marshal(map[string]string{
		"query": fixtureActionTool, "session_id": f.sessionID, "type": string(tools.ToolCallCompleted),
	})
	if err != nil {
		t.Fatal(err)
	}
	var response contract.ToolInvokeResponse
	path := "/api/tools/" + string(tools.ToolIDObserveSearch) + "/invoke"
	err = f.h.HTTPJSON(t.Context(), http.MethodPost, path,
		contract.ToolInvokeRequest{WorkspaceID: f.h.WorkspaceID, Input: input}, &response)
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Events []contract.LogEventPayload `json:"events"`
	}
	if err := json.Unmarshal(response.Result.Structured, &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Events) != 1 {
		t.Fatalf("completed component tool events = %+v", page.Events)
	}
	var event tools.ToolCallEvent
	if err := json.Unmarshal(page.Events[0].Content, &event); err != nil {
		t.Fatal(err)
	}
	if event.ActorKind != string(workspaceaccess.ActorHuman) || event.SessionID != f.sessionID {
		t.Fatalf("tool event actor = %+v", event)
	}
}

func (f *actionHarness) assertPromptQueued(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if _, err := f.h.PromptSessionHTTPUntil(ctx, f.sessionID, "hold the action session", func(event e2e.SSEEvent) bool {
		return bytes.Contains(event.Data, []byte("Action session is busy."))
	}); err != nil {
		t.Fatal(err)
	}
	prompt := f.run(t, extensionFixAction, http.StatusOK)
	if prompt.Kind != transcriptblock.ActionPromptSession || prompt.InputID == "" {
		t.Fatalf("prompt action = %+v", prompt)
	}
	path := fmt.Sprintf("/api/workspaces/%s/sessions/%s/prompt/queue", f.h.WorkspaceID, f.sessionID)
	var queue contract.SessionInputListResponse
	componentJSON(t, f.h, http.MethodGet, path, nil, http.StatusOK, &queue)
	if len(queue.Inputs) != 1 {
		t.Fatalf("pending inputs = %+v", queue.Inputs)
	}
	entry := &queue.Inputs[0]
	if entry.ID != prompt.InputID || entry.Text != componentFixText ||
		entry.Origin == nil || entry.Origin.Provenance != "component:"+fixtureComponentID {
		t.Fatalf("queued component input = %+v", entry)
	}
	f.assertPromptMessage(t, entry.MessageID)
}

func (f *actionHarness) assertPromptMessage(t *testing.T, inputID string) {
	t.Helper()
	testutil.Eventually(t, "operator prompt and component provenance in transcript", 12*time.Second, func() bool {
		page, err := f.h.SessionTranscript(t.Context(), f.sessionID)
		if err != nil {
			return false
		}
		for i := range page.Entries {
			entry := &page.Entries[i]
			if entry.Message.Role != "user" {
				continue
			}
			var meta struct {
				MessageID string                `json:"message_id"`
				Origin    *acp.PromptOriginMeta `json:"origin"`
			}
			if err := json.Unmarshal(entry.Message.Metadata, &meta); err != nil || meta.MessageID != inputID {
				continue
			}
			if !meta.Origin.IsComponent() || meta.Origin.Provenance != "component:"+fixtureComponentID ||
				meta.Origin.TitleAtSend != "Fixture issue" {
				t.Fatalf("prompt provenance = %+v", meta.Origin)
			}
			return slices.ContainsFunc(entry.Message.Parts, func(part transcript.UIMessagePart) bool {
				return part.Text == componentFixText
			})
		}
		return false
	})
}

func requireActionError(t *testing.T, h *e2e.RuntimeHarness, path string, status int, code error) {
	t.Helper()
	var failure contract.ErrorPayload
	componentJSON(t, h, http.MethodPost, path, contract.RunSessionComponentActionRequest{}, status, &failure)
	if failure.Code != code.Error() {
		t.Fatalf("%s code = %q, want %q", path, failure.Code, code)
	}
}

func componentJSON(t *testing.T, h *e2e.RuntimeHarness, method, path string, payload any, status int, out any) {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, h.HTTPURL(path), bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := h.HTTPClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := res.Body.Close(); err != nil {
			t.Error(err)
		}
	}()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != status {
		t.Fatalf("%s %s = %d, want %d: %s", method, path, res.StatusCode, status, data)
	}
	if err := json.Unmarshal(data, out); err != nil {
		t.Fatal(err)
	}
}

func actionPath(sessionID, blockID string) string {
	return fmt.Sprintf("/api/sessions/%s/components/%s/actions", sessionID, blockID)
}

func componentResolvePath(sessionID string) string {
	return fmt.Sprintf("/api/sessions/%s/components/resolve", sessionID)
}
