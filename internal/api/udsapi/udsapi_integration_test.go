//go:build integration

package udsapi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	apitestutil "github.com/compozy/compozy/internal/api/testutil"
	automationpkg "github.com/compozy/compozy/internal/automation"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/observe"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/runtimemcp"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/workspacedb"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	terminaljournal "github.com/compozy/compozy/internal/terminal/journal"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/windowmanager"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	sdk "github.com/compozy/compozy/sdk/go/client"
	"github.com/gorilla/websocket"
)

func TestUDSFullRoundTripWithRealSessionManager(t *testing.T) {
	runtime := newIntegrationRuntime(t)

	statusResp := mustUnixRequest(t, runtime.client, http.MethodGet, "http://unix/api/status", nil, nil)
	if statusResp.StatusCode != http.StatusOK {
		t.Fatalf("daemon status = %d, want %d", statusResp.StatusCode, http.StatusOK)
	}
	closeHTTPBody(t, statusResp.Body)

	createResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodPost,
		"http://unix/api/sessions",
		[]byte(`{"agent_name":"coder","name":"demo","workspace_path":"`+runtime.workspace+`"}`),
		nil,
	)
	if createResp.StatusCode != http.StatusCreated {
		body := readAndCloseHTTPBody(t, createResp)
		t.Fatalf(
			"create session status = %d, want %d; body=%s",
			createResp.StatusCode,
			http.StatusCreated,
			string(body),
		)
	}
	var created struct {
		Session sessionPayload `json:"session"`
	}
	decodeHTTPJSON(t, createResp, &created)
	if created.Session.ID == "" {
		t.Fatal("expected created session id")
	}
	if created.Session.WorkspaceID == "" {
		t.Fatal("expected created session workspace id")
	}
	waitForIntegrationSessionActive(t, runtime.manager, created.Session.ID)

	listResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodGet,
		"http://unix/api/sessions?all_workspaces=true&profile=default",
		nil,
		nil,
	)
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("list sessions status = %d, want %d", listResp.StatusCode, http.StatusOK)
	}
	var listed struct {
		Sessions []sessionPayload `json:"sessions"`
	}
	decodeHTTPJSON(t, listResp, &listed)
	if len(listed.Sessions) != 1 || listed.Sessions[0].ID != created.Session.ID {
		t.Fatalf("listed sessions = %#v", listed.Sessions)
	}

	promptResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodPost,
		sessionAPIPath(created.Session.WorkspaceID, created.Session.ID, "/prompt"),
		integrationPromptJSON(t, "hello"),
		nil,
	)
	if promptResp.StatusCode != http.StatusOK {
		body := readAndCloseHTTPBody(t, promptResp)
		t.Fatalf("prompt status = %d, want %d; body=%s", promptResp.StatusCode, http.StatusOK, string(body))
	}
	if got := promptResp.Header.Get("x-vercel-ai-ui-message-stream"); got != "v1" {
		t.Fatalf("x-vercel-ai-ui-message-stream = %q, want v1", got)
	}
	promptBody, err := io.ReadAll(promptResp.Body)
	closeHTTPBody(t, promptResp.Body)
	if err != nil {
		t.Fatalf("io.ReadAll(prompt SSE) error = %v", err)
	}
	promptEvents := parseSSE(t, string(promptBody))
	if len(promptEvents) < 5 {
		t.Fatalf("prompt SSE events = %d, want at least 5; body=%s", len(promptEvents), string(promptBody))
	}
	if string(promptEvents[len(promptEvents)-1].Data) != "[DONE]" {
		t.Fatalf("last prompt SSE data = %q, want [DONE]", string(promptEvents[len(promptEvents)-1].Data))
	}

	partTypes := make([]string, 0, len(promptEvents))
	for _, record := range promptEvents[:len(promptEvents)-1] {
		if len(record.Data) == 0 || string(record.Data) == "[DONE]" {
			continue
		}
		var payload struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(record.Data, &payload); err != nil {
			t.Fatalf("json.Unmarshal(prompt part) error = %v; data=%s", err, string(record.Data))
		}
		partTypes = append(partTypes, payload.Type)
	}
	hasType := func(target string) bool {
		return slices.Contains(partTypes, target)
	}
	if !hasType("start") || !hasType("text-start") || !hasType("text-delta") ||
		!hasType("text-end") || !hasType("finish") {
		t.Fatalf("prompt SSE part types = %#v", partTypes)
	}

	eventsResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodGet,
		sessionAPIPath(created.Session.WorkspaceID, created.Session.ID, "/events"),
		nil,
		nil,
	)
	if eventsResp.StatusCode != http.StatusOK {
		t.Fatalf("session events status = %d, want %d", eventsResp.StatusCode, http.StatusOK)
	}
	var events struct {
		Events []sessionEventPayload `json:"events"`
	}
	decodeHTTPJSON(t, eventsResp, &events)
	if len(events.Events) < 2 {
		t.Fatalf("persisted session events = %d, want at least 2", len(events.Events))
	}

	stopResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodDelete,
		sessionAPIPath(created.Session.WorkspaceID, created.Session.ID, ""),
		nil,
		nil,
	)
	if stopResp.StatusCode != http.StatusNoContent {
		body := readAndCloseHTTPBody(t, stopResp)
		t.Fatalf("stop session status = %d, want %d; body=%s", stopResp.StatusCode, http.StatusNoContent, string(body))
	}
	closeHTTPBody(t, stopResp.Body)
}

func TestUDSWindowManagerWebSocketStream(t *testing.T) {
	t.Run("Should stream one client fence and drain over the Unix socket", func(t *testing.T) {
		t.Parallel()
		runtime := newIntegrationRuntime(t)
		const workspaceID = "window-manager-workspace"
		streamURL := "ws://unix/api/workspaces/" + workspaceID + "/window-manager/stream"
		dialer := websocket.Dialer{
			NetDialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var netDialer net.Dialer
				return netDialer.DialUnix(
					ctx,
					"unix",
					nil,
					&net.UnixAddr{Name: runtime.socket, Net: "unix"},
				)
			},
		}

		missingDialContext, cancelMissingDial := context.WithTimeout(t.Context(), time.Second)
		missingConnection, response, err := dialer.DialContext(
			missingDialContext,
			streamURL+"?client_id=missing",
			nil,
		)
		cancelMissingDial()
		if err != nil {
			if response != nil && response.Body != nil {
				closeHTTPBody(t, response.Body)
			}
			t.Fatalf("DialContext(missing client) error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := missingConnection.Close(); closeErr != nil {
				t.Errorf("missing-client websocket Close() error = %v", closeErr)
			}
		})
		if deadlineErr := missingConnection.SetReadDeadline(time.Now().Add(time.Second)); deadlineErr != nil {
			t.Fatalf("SetReadDeadline(missing-client frame) error = %v", deadlineErr)
		}
		var terminal contract.WindowManagerErrorFrame
		if readErr := missingConnection.ReadJSON(&terminal); readErr != nil {
			t.Fatalf("ReadJSON(missing-client error) error = %v", readErr)
		}
		if terminal.Type != contract.WindowManagerFrameError ||
			terminal.Error.Code != contract.WindowManagerErrorClientNotFound ||
			terminal.Error.WorkspaceID != workspaceID {
			t.Fatalf("missing-client terminal frame = %+v", terminal)
		}
		if deadlineErr := missingConnection.SetReadDeadline(time.Now().Add(time.Second)); deadlineErr != nil {
			t.Fatalf("SetReadDeadline(missing client) error = %v", deadlineErr)
		}
		_, _, readErr := missingConnection.ReadMessage()
		if !websocket.IsCloseError(readErr, websocket.ClosePolicyViolation) {
			t.Fatalf("ReadMessage(missing client) error = %v, want policy-violation close", readErr)
		}

		registerResponse := mustUnixRequest(
			t,
			runtime.client,
			http.MethodPost,
			"http://unix/api/workspaces/"+workspaceID+"/window-manager/clients",
			[]byte(`{"workspace_id":"`+workspaceID+`","client_id":"client-a"}`),
			nil,
		)
		if registerResponse.StatusCode != http.StatusCreated {
			body := readAndCloseHTTPBody(t, registerResponse)
			t.Fatalf(
				"register client status = %d, want %d; body=%s",
				registerResponse.StatusCode,
				http.StatusCreated,
				string(body),
			)
		}
		var registered contract.WindowManagerClientView
		decodeHTTPJSON(t, registerResponse, &registered)
		if registered.ClientID != "client-a" || registered.PresentationRevision != 1 {
			t.Fatalf("registered client = %+v", registered)
		}

		registeredDialContext, cancelRegisteredDial := context.WithTimeout(t.Context(), time.Second)
		connection, response, err := dialer.DialContext(
			registeredDialContext,
			streamURL+"?client_id=client-a",
			nil,
		)
		cancelRegisteredDial()
		if err != nil {
			if response != nil && response.Body != nil {
				closeHTTPBody(t, response.Body)
			}
			t.Fatalf("DialContext(registered client) error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := connection.Close(); closeErr != nil {
				t.Errorf("registered-client websocket Close() error = %v", closeErr)
			}
		})
		if deadlineErr := connection.SetReadDeadline(time.Now().Add(time.Second)); deadlineErr != nil {
			t.Fatalf("SetReadDeadline(client fence) error = %v", deadlineErr)
		}
		var fence contract.WindowManagerSnapshotFrame
		if readErr := connection.ReadJSON(&fence); readErr != nil {
			t.Fatalf("ReadJSON(client fence) error = %v", readErr)
		}
		if fence.Type != contract.WindowManagerFrameSnapshot ||
			fence.WorkspaceID != workspaceID ||
			fence.Client == nil ||
			fence.Client.ClientID != "client-a" ||
			fence.Client.PresentationRevision != 1 {
			t.Fatalf("client-bound fence = %+v", fence)
		}

		shutdownContext, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 2*time.Second)
		defer cancel()
		if shutdownErr := runtime.server.Shutdown(shutdownContext); shutdownErr != nil {
			t.Fatalf("server.Shutdown() error = %v", shutdownErr)
		}
		if deadlineErr := connection.SetReadDeadline(time.Now().Add(time.Second)); deadlineErr != nil {
			t.Fatalf("SetReadDeadline(shutdown) error = %v", deadlineErr)
		}
		_, _, readErr = connection.ReadMessage()
		if !websocket.IsCloseError(readErr, websocket.CloseGoingAway) {
			t.Fatalf("ReadMessage(shutdown) error = %v, want going-away close", readErr)
		}
	})
}

func TestUDSSessionTranscriptEndpointIncludesSyntheticTurns(t *testing.T) {
	runtime := newIntegrationRuntime(t)
	created := createLiveIntegrationSessionPayload(t, runtime)
	sessionID := created.ID

	const promptTimeout = 5 * time.Second

	userCtx, cancelUser := context.WithTimeout(t.Context(), promptTimeout)
	userEvents, userErr := runtime.manager.Prompt(userCtx, sessionID, "hello")
	collectIntegrationPromptEvents(t, mustIntegrationPrompt(t, userEvents, userErr), promptTimeout)
	cancelUser()

	syntheticCtx, cancelSynthetic := context.WithTimeout(t.Context(), promptTimeout)
	syntheticEvents, syntheticErr := runtime.manager.PromptSynthetic(
		syntheticCtx,
		sessionID,
		session.SyntheticPromptOpts{
			Message: "daemon wake-up",
			Metadata: acp.PromptSyntheticMeta{
				TaskRunID: "run-1",
				Reason:    "task_run_completed",
				Summary:   "background work finished",
			},
		},
	)
	collectIntegrationPromptEvents(t, mustIntegrationPrompt(t, syntheticEvents, syntheticErr), promptTimeout)
	cancelSynthetic()

	resp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodGet,
		sessionAPIPath(created.WorkspaceID, sessionID, "/transcript"),
		nil,
		nil,
	)
	if resp.StatusCode != http.StatusOK {
		body := readAndCloseHTTPBody(t, resp)
		t.Fatalf("transcript status = %d, want %d; body=%s", resp.StatusCode, http.StatusOK, string(body))
	}

	var payload contract.SessionTranscriptResponse
	decodeHTTPJSON(t, resp, &payload)
	messages := transcript.MessagesFromEntries(payload.Entries)
	if len(messages) != 5 {
		t.Fatalf("len(messages) = %d, want 5", len(messages))
	}
	if got := messages[0].Role; got != transcript.UIRoleUser {
		t.Fatalf("messages[0].Role = %q, want %q", got, transcript.UIRoleUser)
	}
	if got := transcript.UIMessageText(messages[0]); got != "hello" {
		t.Fatalf("messages[0] text = %q, want %q", got, "hello")
	}
	if got := messages[1].Role; got != transcript.UIRoleAssistant {
		t.Fatalf("messages[1].Role = %q, want %q", got, transcript.UIRoleAssistant)
	}
	if got := messages[2].Role; got != transcript.UIRoleSystem {
		t.Fatalf("messages[2].Role = %q, want %q", got, transcript.UIRoleSystem)
	}
	if got := transcript.UIMessageText(messages[2]); got != "daemon wake-up" {
		t.Fatalf("messages[2] text = %q, want %q", got, "daemon wake-up")
	}
	// Dispatch acknowledgment and agent output are persisted by independent owners.
	dispatchReceipt, syntheticReply := messages[3], messages[4]
	if len(dispatchReceipt.Parts) != 1 || dispatchReceipt.Parts[0].Type != "data-compozy-event" {
		dispatchReceipt, syntheticReply = syntheticReply, dispatchReceipt
	}
	if len(dispatchReceipt.Parts) != 1 || dispatchReceipt.Parts[0].Type != "data-compozy-event" {
		t.Fatalf("dispatchReceipt = %#v, want queue dispatch marker", dispatchReceipt)
	}
	var marker acp.AgentEvent
	if err := json.Unmarshal(dispatchReceipt.Parts[0].Data, &marker); err != nil {
		t.Fatalf("decode queue dispatch marker: %v", err)
	}
	if marker.Title != transcript.MarkerPromptAccepted {
		t.Fatalf("queue dispatch marker = %q, want %q", marker.Title, transcript.MarkerPromptAccepted)
	}
	if got := syntheticReply.Role; got != transcript.UIRoleAssistant {
		t.Fatalf("syntheticReply.Role = %q, want %q", got, transcript.UIRoleAssistant)
	}
}

func TestUDSResourceCRUDRoundTrip(t *testing.T) {
	runtime := newIntegrationRuntime(t)

	createResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodPut,
		"http://unix/api/resources/integration.fixture/demo",
		[]byte(`{"scope":{"kind":"user"},"spec":{"enabled":true}}`),
		nil,
	)
	if createResp.StatusCode != http.StatusCreated {
		body := readAndCloseHTTPBody(t, createResp)
		t.Fatalf(
			"create resource status = %d, want %d; body=%s",
			createResp.StatusCode,
			http.StatusCreated,
			string(body),
		)
	}
	var created contract.ResourceResponse
	decodeHTTPJSON(t, createResp, &created)
	if created.Record.Version != 1 {
		t.Fatalf("created version = %d, want 1", created.Record.Version)
	}
	if strings.TrimSpace(string(created.Record.Spec)) != `{"enabled":true}` {
		t.Fatalf("created spec = %s, want enabled true", string(created.Record.Spec))
	}

	updateResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodPut,
		"http://unix/api/resources/integration.fixture/demo",
		[]byte(
			fmt.Sprintf(
				`{"scope":{"kind":"user"},"expected_version":%d,"spec":{"enabled":false}}`,
				created.Record.Version,
			),
		),
		nil,
	)
	if updateResp.StatusCode != http.StatusOK {
		body := readAndCloseHTTPBody(t, updateResp)
		t.Fatalf("update resource status = %d, want %d; body=%s", updateResp.StatusCode, http.StatusOK, string(body))
	}
	var updated contract.ResourceResponse
	decodeHTTPJSON(t, updateResp, &updated)
	if updated.Record.Version != 2 {
		t.Fatalf("updated version = %d, want 2", updated.Record.Version)
	}
	if strings.TrimSpace(string(updated.Record.Spec)) != `{"enabled":false}` {
		t.Fatalf("updated spec = %s, want enabled false", string(updated.Record.Spec))
	}

	getResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodGet,
		"http://unix/api/resources/integration.fixture/demo",
		nil,
		nil,
	)
	if getResp.StatusCode != http.StatusOK {
		body := readAndCloseHTTPBody(t, getResp)
		t.Fatalf("get resource status = %d, want %d; body=%s", getResp.StatusCode, http.StatusOK, string(body))
	}
	var fetched contract.ResourceResponse
	decodeHTTPJSON(t, getResp, &fetched)
	if fetched.Record.Version != updated.Record.Version {
		t.Fatalf("fetched version = %d, want %d", fetched.Record.Version, updated.Record.Version)
	}

	listResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodGet,
		"http://unix/api/resources/integration.fixture?scope_kind=user",
		nil,
		nil,
	)
	if listResp.StatusCode != http.StatusOK {
		body := readAndCloseHTTPBody(t, listResp)
		t.Fatalf("list resources status = %d, want %d; body=%s", listResp.StatusCode, http.StatusOK, string(body))
	}
	var listed contract.ResourcesResponse
	decodeHTTPJSON(t, listResp, &listed)
	if len(listed.Records) != 1 || listed.Records[0].ID != "demo" ||
		listed.Records[0].Version != updated.Record.Version {
		t.Fatalf("listed records = %#v, want updated demo record", listed.Records)
	}

	staleDelete := mustUnixRequest(
		t,
		runtime.client,
		http.MethodDelete,
		"http://unix/api/resources/integration.fixture/demo",
		[]byte(fmt.Sprintf(`{"expected_version":%d}`, created.Record.Version)),
		nil,
	)
	if staleDelete.StatusCode != http.StatusConflict {
		body := readAndCloseHTTPBody(t, staleDelete)
		t.Fatalf(
			"stale delete status = %d, want %d; body=%s",
			staleDelete.StatusCode,
			http.StatusConflict,
			string(body),
		)
	}
	closeHTTPBody(t, staleDelete.Body)

	deleteResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodDelete,
		"http://unix/api/resources/integration.fixture/demo",
		[]byte(fmt.Sprintf(`{"expected_version":%d}`, updated.Record.Version)),
		nil,
	)
	if deleteResp.StatusCode != http.StatusNoContent {
		body := readAndCloseHTTPBody(t, deleteResp)
		t.Fatalf(
			"delete resource status = %d, want %d; body=%s",
			deleteResp.StatusCode,
			http.StatusNoContent,
			string(body),
		)
	}
	closeHTTPBody(t, deleteResp.Body)

	getResp = mustUnixRequest(
		t,
		runtime.client,
		http.MethodGet,
		"http://unix/api/resources/integration.fixture/demo",
		nil,
		nil,
	)
	if getResp.StatusCode != http.StatusNotFound {
		body := readAndCloseHTTPBody(t, getResp)
		t.Fatalf(
			"get deleted resource status = %d, want %d; body=%s",
			getResp.StatusCode,
			http.StatusNotFound,
			string(body),
		)
	}
}

func TestUDSToolResourceCRUDRoundTripTriggersProjection(t *testing.T) {
	t.Parallel()

	t.Run("Should create update tool resource and trigger projection", func(t *testing.T) {
		t.Parallel()

		runtime := newIntegrationRuntime(t)

		createResp := mustUnixRequest(
			t,
			runtime.client,
			http.MethodPut,
			"http://unix/api/resources/tool/lookup",
			[]byte(`{
				"scope":{"kind":"user"},
				"spec":{
					"id":" dyn__lookup ",
					"backend":{"kind":"native_go","native_name":" lookup "},
					"description":" search workspace ",
					"input_schema":{"type":"object"},
					"read_only":true,
					"source":{"kind":"dynamic","owner":" udsapi "},
					"visibility":"operator",
					"risk":"read"
				}
			}`),
			nil,
		)
		if createResp.StatusCode != http.StatusCreated {
			body, err := io.ReadAll(createResp.Body)
			if err != nil {
				t.Fatalf("io.ReadAll(create tool resource body) error = %v", err)
			}
			if err := createResp.Body.Close(); err != nil {
				t.Fatalf("create tool resource body close error = %v", err)
			}
			t.Fatalf(
				"create tool resource status = %d, want %d; body=%s",
				createResp.StatusCode,
				http.StatusCreated,
				string(body),
			)
		}
		var created contract.ResourceResponse
		decodeHTTPJSON(t, createResp, &created)
		var createdSpec map[string]any
		if err := json.Unmarshal(created.Record.Spec, &createdSpec); err != nil {
			t.Fatalf("json.Unmarshal(created tool spec) error = %v", err)
		}
		backend, ok := createdSpec["backend"].(map[string]any)
		if !ok {
			t.Fatalf("created tool backend = %#v, want object", createdSpec["backend"])
		}
		source, ok := createdSpec["source"].(map[string]any)
		if !ok {
			t.Fatalf("created tool source = %#v, want object", createdSpec["source"])
		}
		inputSchema, ok := createdSpec["input_schema"].(map[string]any)
		if !ok {
			t.Fatalf("created tool input_schema = %#v, want object", createdSpec["input_schema"])
		}
		if createdSpec["id"] != "dyn__lookup" ||
			createdSpec["description"] != "search workspace" ||
			createdSpec["visibility"] != "operator" ||
			createdSpec["risk"] != "read" ||
			createdSpec["read_only"] != true ||
			inputSchema["type"] != "object" ||
			backend["kind"] != "native_go" ||
			backend["native_name"] != "lookup" ||
			source["kind"] != "dynamic" ||
			source["owner"] != "udsapi" {
			t.Fatalf("created tool spec = %#v, want normalized fields", createdSpec)
		}

		waitForProjectedToolRevision(t, runtime, 1)
		revision, records := runtime.toolCatalog.snapshot()
		if revision != 1 || len(records) != 1 || records[0].Spec.ID != toolspkg.ToolID("dyn__lookup") {
			t.Fatalf("tool projection after create = revision:%d records:%#v, want lookup@1", revision, records)
		}

		updateResp := mustUnixRequest(
			t,
			runtime.client,
			http.MethodPut,
			"http://unix/api/resources/tool/lookup",
			[]byte(fmt.Sprintf(`{
				"scope":{"kind":"user"},
				"expected_version":%d,
				"spec":{
					"id":"dyn__lookup",
					"backend":{"kind":"native_go","native_name":"lookup"},
					"description":"search workspace v2",
					"input_schema":{"type":"object"},
					"read_only":true,
					"source":{"kind":"dynamic","owner":"udsapi"},
					"visibility":"operator",
					"risk":"read"
				}
			}`, created.Record.Version)),
			nil,
		)
		if updateResp.StatusCode != http.StatusOK {
			body, err := io.ReadAll(updateResp.Body)
			if err != nil {
				t.Fatalf("io.ReadAll(update tool resource body) error = %v", err)
			}
			if err := updateResp.Body.Close(); err != nil {
				t.Fatalf("update tool resource body close error = %v", err)
			}
			t.Fatalf(
				"update tool resource status = %d, want %d; body=%s",
				updateResp.StatusCode,
				http.StatusOK,
				string(body),
			)
		}
		var updated contract.ResourceResponse
		decodeHTTPJSON(t, updateResp, &updated)
		waitForProjectedToolRevision(t, runtime, 2)

		_, records = runtime.toolCatalog.snapshot()
		if got, want := len(records), 1; got != want {
			t.Fatalf("projected tool count after update = %d, want %d", got, want)
		}
		if got, want := records[0].Spec.ID, toolspkg.ToolID("dyn__lookup"); got != want {
			t.Fatalf("projected tool ID after update = %q, want %q", got, want)
		}
		if got, want := records[0].Spec.Description, "search workspace v2"; got != want {
			t.Fatalf("projected tool description = %q, want %q", got, want)
		}
	})
}

func TestUDSAutomationJobsRoundTrip(t *testing.T) {
	runtime := newIntegrationRuntime(t)

	createResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodPost,
		"http://unix/api/automation/jobs",
		[]byte(
			`{"scope":"global","name":"nightly-review","agent_name":"coder","prompt":"review repo","schedule":{"mode":"every","interval":"1h"}}`,
		),
		nil,
	)
	if createResp.StatusCode != http.StatusCreated {
		body := readAndCloseHTTPBody(t, createResp)
		t.Fatalf("create job status = %d, want %d; body=%s", createResp.StatusCode, http.StatusCreated, string(body))
	}
	var created contract.JobResponse
	decodeHTTPJSON(t, createResp, &created)
	if created.Job.ID == "" {
		t.Fatal("expected created automation job id")
	}

	updateResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodPatch,
		"http://unix/api/automation/jobs/"+created.Job.ID,
		[]byte(`{"prompt":"review repo now"}`),
		nil,
	)
	if updateResp.StatusCode != http.StatusOK {
		body := readAndCloseHTTPBody(t, updateResp)
		t.Fatalf("update job status = %d, want %d; body=%s", updateResp.StatusCode, http.StatusOK, string(body))
	}
	var updated contract.JobResponse
	decodeHTTPJSON(t, updateResp, &updated)
	if updated.Job.Prompt != "review repo now" {
		t.Fatalf("updated job prompt = %q, want %q", updated.Job.Prompt, "review repo now")
	}

	triggerResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodPost,
		"http://unix/api/automation/jobs/"+created.Job.ID+"/trigger",
		nil,
		nil,
	)
	if triggerResp.StatusCode != http.StatusOK {
		body := readAndCloseHTTPBody(t, triggerResp)
		t.Fatalf("trigger job status = %d, want %d; body=%s", triggerResp.StatusCode, http.StatusOK, string(body))
	}
	var run contract.RunResponse
	decodeHTTPJSON(t, triggerResp, &run)
	if run.Run.JobID != created.Job.ID {
		t.Fatalf("job run = %#v, want job_id %q", run.Run, created.Job.ID)
	}

	runsResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodGet,
		"http://unix/api/automation/jobs/"+created.Job.ID+"/runs",
		nil,
		nil,
	)
	if runsResp.StatusCode != http.StatusOK {
		body := readAndCloseHTTPBody(t, runsResp)
		t.Fatalf("job runs status = %d, want %d; body=%s", runsResp.StatusCode, http.StatusOK, string(body))
	}
	var runs contract.RunsResponse
	decodeHTTPJSON(t, runsResp, &runs)
	if !containsAutomationRun(runs.Runs, run.Run.ID) {
		t.Fatalf("job runs missing %q: %#v", run.Run.ID, runs.Runs)
	}

	deleteResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodDelete,
		"http://unix/api/automation/jobs/"+created.Job.ID,
		nil,
		nil,
	)
	if deleteResp.StatusCode != http.StatusNoContent {
		body := readAndCloseHTTPBody(t, deleteResp)
		t.Fatalf("delete job status = %d, want %d; body=%s", deleteResp.StatusCode, http.StatusNoContent, string(body))
	}
	closeHTTPBody(t, deleteResp.Body)
}

func TestUDSAutomationResourceWritesProjectJobsAndTriggers(t *testing.T) {
	runtime := newIntegrationRuntime(t)

	jobID := "resource-job"
	jobApplies := runtime.reconcileEvents.count(automationpkg.JobResourceKind)
	createJobResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodPut,
		"http://unix/api/resources/automation.job/"+jobID,
		[]byte(
			`{"scope":{"kind":"user"},"spec":{"scope":"global","name":"resource-job","agent_name":"coder","prompt":"review from resource","schedule":{"mode":"every","interval":"1h"},"enabled":true,"source":"dynamic"}}`,
		),
		nil,
	)
	if createJobResp.StatusCode != http.StatusCreated {
		body := readAndCloseHTTPBody(t, createJobResp)
		t.Fatalf(
			"create automation.job resource status = %d, want %d; body=%s",
			createJobResp.StatusCode,
			http.StatusCreated,
			string(body),
		)
	}
	var createdJobResource contract.ResourceResponse
	decodeHTTPJSON(t, createJobResp, &createdJobResource)
	runtime.reconcileEvents.waitFor(t, automationpkg.JobResourceKind, jobApplies)
	projectedJob := assertAutomationJobPrompt(t, runtime, jobID, "review from resource")
	if projectedJob.Source != automationpkg.JobSourceDynamic {
		t.Fatalf("projected job source = %q, want %q", projectedJob.Source, automationpkg.JobSourceDynamic)
	}

	triggerRunResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodPost,
		"http://unix/api/automation/jobs/"+jobID+"/trigger",
		nil,
		nil,
	)
	if triggerRunResp.StatusCode != http.StatusOK {
		body := readAndCloseHTTPBody(t, triggerRunResp)
		t.Fatalf(
			"trigger resource job status = %d, want %d; body=%s",
			triggerRunResp.StatusCode,
			http.StatusOK,
			string(body),
		)
	}
	var jobRun contract.RunResponse
	decodeHTTPJSON(t, triggerRunResp, &jobRun)
	if jobRun.Run.JobID != jobID {
		t.Fatalf("resource job run = %#v, want job_id %q", jobRun.Run, jobID)
	}

	jobApplies = runtime.reconcileEvents.count(automationpkg.JobResourceKind)
	updateJobResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodPut,
		"http://unix/api/resources/automation.job/"+jobID,
		[]byte(fmt.Sprintf(
			`{"scope":{"kind":"user"},"expected_version":%d,"spec":{"scope":"global","name":"resource-job","agent_name":"coder","prompt":"review after resource update","schedule":{"mode":"every","interval":"1h"},"enabled":true,"source":"dynamic"}}`,
			createdJobResource.Record.Version,
		)),
		nil,
	)
	if updateJobResp.StatusCode != http.StatusOK {
		body := readAndCloseHTTPBody(t, updateJobResp)
		t.Fatalf(
			"update automation.job resource status = %d, want %d; body=%s",
			updateJobResp.StatusCode,
			http.StatusOK,
			string(body),
		)
	}
	var updatedJobResource contract.ResourceResponse
	decodeHTTPJSON(t, updateJobResp, &updatedJobResource)
	runtime.reconcileEvents.waitFor(t, automationpkg.JobResourceKind, jobApplies)
	assertAutomationJobPrompt(t, runtime, jobID, "review after resource update")

	runResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodGet,
		"http://unix/api/automation/runs/"+jobRun.Run.ID,
		nil,
		nil,
	)
	if runResp.StatusCode != http.StatusOK {
		body := readAndCloseHTTPBody(t, runResp)
		t.Fatalf("get resource job run status = %d, want %d; body=%s", runResp.StatusCode, http.StatusOK, string(body))
	}
	var fetchedRun contract.RunResponse
	decodeHTTPJSON(t, runResp, &fetchedRun)
	if fetchedRun.Run.ID != jobRun.Run.ID || fetchedRun.Run.JobID != jobID {
		t.Fatalf("fetched resource job run = %#v, want run %q for job %q", fetchedRun.Run, jobRun.Run.ID, jobID)
	}

	triggerID := "resource-trigger"
	triggerApplies := runtime.reconcileEvents.count(automationpkg.TriggerResourceKind)
	createTriggerResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodPut,
		"http://unix/api/resources/automation.trigger/"+triggerID,
		[]byte(
			`{"scope":{"kind":"user"},"spec":{"scope":"global","name":"resource-trigger","agent_name":"coder","prompt":"inspect {{ index .Data \"session_id\" }}","event":"session.stopped","enabled":true,"source":"dynamic"}}`,
		),
		nil,
	)
	if createTriggerResp.StatusCode != http.StatusCreated {
		body := readAndCloseHTTPBody(t, createTriggerResp)
		t.Fatalf(
			"create automation.trigger resource status = %d, want %d; body=%s",
			createTriggerResp.StatusCode,
			http.StatusCreated,
			string(body),
		)
	}
	var createdTriggerResource contract.ResourceResponse
	decodeHTTPJSON(t, createTriggerResp, &createdTriggerResource)
	runtime.reconcileEvents.waitFor(t, automationpkg.TriggerResourceKind, triggerApplies)
	projectedTrigger := assertAutomationTriggerPrompt(t, runtime, triggerID, `inspect {{ index .Data "session_id" }}`)
	if projectedTrigger.Source != automationpkg.JobSourceDynamic {
		t.Fatalf("projected trigger source = %q, want %q", projectedTrigger.Source, automationpkg.JobSourceDynamic)
	}

	triggerApplies = runtime.reconcileEvents.count(automationpkg.TriggerResourceKind)
	updateTriggerResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodPut,
		"http://unix/api/resources/automation.trigger/"+triggerID,
		[]byte(fmt.Sprintf(
			`{"scope":{"kind":"user"},"expected_version":%d,"spec":{"scope":"global","name":"resource-trigger","agent_name":"coder","prompt":"inspect resource {{ index .Data \"session_id\" }}","event":"session.stopped","enabled":true,"source":"dynamic"}}`,
			createdTriggerResource.Record.Version,
		)),
		nil,
	)
	if updateTriggerResp.StatusCode != http.StatusOK {
		body := readAndCloseHTTPBody(t, updateTriggerResp)
		t.Fatalf(
			"update automation.trigger resource status = %d, want %d; body=%s",
			updateTriggerResp.StatusCode,
			http.StatusOK,
			string(body),
		)
	}
	var updatedTriggerResource contract.ResourceResponse
	decodeHTTPJSON(t, updateTriggerResp, &updatedTriggerResource)
	runtime.reconcileEvents.waitFor(t, automationpkg.TriggerResourceKind, triggerApplies)
	assertAutomationTriggerPrompt(t, runtime, triggerID, `inspect resource {{ index .Data "session_id" }}`)

	triggerApplies = runtime.reconcileEvents.count(automationpkg.TriggerResourceKind)
	deleteTriggerResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodDelete,
		"http://unix/api/resources/automation.trigger/"+triggerID,
		[]byte(fmt.Sprintf(`{"expected_version":%d}`, updatedTriggerResource.Record.Version)),
		nil,
	)
	if deleteTriggerResp.StatusCode != http.StatusNoContent {
		body := readAndCloseHTTPBody(t, deleteTriggerResp)
		t.Fatalf(
			"delete automation.trigger resource status = %d, want %d; body=%s",
			deleteTriggerResp.StatusCode,
			http.StatusNoContent,
			string(body),
		)
	}
	closeHTTPBody(t, deleteTriggerResp.Body)
	runtime.reconcileEvents.waitFor(t, automationpkg.TriggerResourceKind, triggerApplies)
	assertAutomationTriggerMissing(t, runtime, triggerID)

	jobApplies = runtime.reconcileEvents.count(automationpkg.JobResourceKind)
	deleteJobResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodDelete,
		"http://unix/api/resources/automation.job/"+jobID,
		[]byte(fmt.Sprintf(`{"expected_version":%d}`, updatedJobResource.Record.Version)),
		nil,
	)
	if deleteJobResp.StatusCode != http.StatusNoContent {
		body := readAndCloseHTTPBody(t, deleteJobResp)
		t.Fatalf(
			"delete automation.job resource status = %d, want %d; body=%s",
			deleteJobResp.StatusCode,
			http.StatusNoContent,
			string(body),
		)
	}
	closeHTTPBody(t, deleteJobResp.Body)
	runtime.reconcileEvents.waitFor(t, automationpkg.JobResourceKind, jobApplies)
	assertAutomationJobMissing(t, runtime, jobID)

	runAfterDeleteResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodGet,
		"http://unix/api/automation/runs/"+jobRun.Run.ID,
		nil,
		nil,
	)
	if runAfterDeleteResp.StatusCode != http.StatusOK {
		body := readAndCloseHTTPBody(t, runAfterDeleteResp)
		t.Fatalf(
			"get run after resource delete status = %d, want %d; body=%s",
			runAfterDeleteResp.StatusCode,
			http.StatusOK,
			string(body),
		)
	}
	var runAfterDelete contract.RunResponse
	decodeHTTPJSON(t, runAfterDeleteResp, &runAfterDelete)
	if runAfterDelete.Run.ID != jobRun.Run.ID || runAfterDelete.Run.JobID != jobID {
		t.Fatalf("run after resource delete = %#v, want run %q for job %q", runAfterDelete.Run, jobRun.Run.ID, jobID)
	}
}

func TestUDSAutomationTriggerRunsAndOmitsWebhookRoutes(t *testing.T) {
	t.Run("Should expose the latest completed trigger run over UDS", func(t *testing.T) {
		t.Parallel()
		runtime := newIntegrationRuntime(t)

		resolveResp := mustUnixRequest(
			t,
			runtime.client,
			http.MethodPost,
			"http://unix/api/workspaces/resolve",
			[]byte(`{"path":"`+runtime.workspace+`"}`),
			nil,
		)
		if resolveResp.StatusCode != http.StatusOK {
			body := readAndCloseHTTPBody(t, resolveResp)
			t.Fatalf(
				"resolve workspace status = %d, want %d; body=%s",
				resolveResp.StatusCode,
				http.StatusOK,
				string(body),
			)
		}
		var resolved contract.WorkspaceResponse
		decodeHTTPJSON(t, resolveResp, &resolved)
		if resolved.Workspace.ID == "" {
			t.Fatal("expected resolved workspace id")
		}
		createdSession := createIntegrationSessionPayload(t, runtime)
		if createdSession.WorkspaceID != resolved.Workspace.ID {
			t.Fatalf(
				"created session workspace_id = %q, want resolved workspace id %q",
				createdSession.WorkspaceID,
				resolved.Workspace.ID,
			)
		}

		createResp := mustUnixRequest(
			t,
			runtime.client,
			http.MethodPost,
			"http://unix/api/automation/triggers",
			[]byte(
				`{"scope":"workspace","workspace_id":"`+createdSession.WorkspaceID+`","name":"session-stop-review","agent_name":"coder","prompt":"review {{ index .Data \"session_id\" }}","event":"session.stopped","filter":{"data.session_type":"user"}}`,
			),
			nil,
		)
		if createResp.StatusCode != http.StatusCreated {
			body := readAndCloseHTTPBody(t, createResp)
			t.Fatalf(
				"create trigger status = %d, want %d; body=%s",
				createResp.StatusCode,
				http.StatusCreated,
				string(body),
			)
		}
		var created contract.TriggerResponse
		decodeHTTPJSON(t, createResp, &created)
		if created.Trigger.ID == "" {
			t.Fatal("expected created automation trigger id")
		}

		updateResp := mustUnixRequest(
			t,
			runtime.client,
			http.MethodPatch,
			"http://unix/api/automation/triggers/"+created.Trigger.ID,
			[]byte(`{"prompt":"inspect {{ index .Data \"session_id\" }}"}`),
			nil,
		)
		if updateResp.StatusCode != http.StatusOK {
			body := readAndCloseHTTPBody(t, updateResp)
			t.Fatalf("update trigger status = %d, want %d; body=%s", updateResp.StatusCode, http.StatusOK, string(body))
		}
		var updated contract.TriggerResponse
		decodeHTTPJSON(t, updateResp, &updated)
		if updated.Trigger.Prompt != `inspect {{ index .Data "session_id" }}` {
			t.Fatalf("updated trigger prompt = %q", updated.Trigger.Prompt)
		}

		for _, path := range []string{"/api/automation/triggers", "/api/automation/triggers/" + created.Trigger.ID} {
			response := mustUnixRequest(t, runtime.client, http.MethodGet, "http://unix"+path, nil, nil)
			if response.StatusCode != http.StatusOK {
				body := readAndCloseHTTPBody(t, response)
				t.Fatalf("never-run trigger status = %d; body=%s", response.StatusCode, body)
			}
			body := readAndCloseHTTPBody(t, response)
			if strings.Contains(string(body), `"last_run"`) {
				t.Fatalf("never-run trigger must omit last_run: %s", body)
			}
		}

		stopIntegrationSession(t, runtime, createdSession.WorkspaceID, createdSession.ID)

		var runs contract.RunsResponse
		deadline := time.After(2 * time.Second)
		ticker := time.NewTicker(25 * time.Millisecond)
		defer ticker.Stop()
		for {
			runsResp := mustUnixRequest(
				t,
				runtime.client,
				http.MethodGet,
				"http://unix/api/automation/triggers/"+created.Trigger.ID+"/runs?limit=1",
				nil,
				nil,
			)
			if runsResp.StatusCode != http.StatusOK {
				body := readAndCloseHTTPBody(t, runsResp)
				t.Fatalf("trigger runs status = %d, want %d; body=%s", runsResp.StatusCode, http.StatusOK, string(body))
			}

			runs = contract.RunsResponse{}
			decodeHTTPJSON(t, runsResp, &runs)
			if len(runs.Runs) == 1 && runs.Runs[0].Status == automationpkg.RunCompleted {
				break
			}

			select {
			case <-deadline:
				t.Fatalf("expected trigger run history, got %#v", runs.Runs)
			case <-ticker.C:
			}
		}
		runID := runs.Runs[0].ID

		runResp := mustUnixRequest(
			t,
			runtime.client,
			http.MethodGet,
			"http://unix/api/automation/runs/"+runID,
			nil,
			nil,
		)
		if runResp.StatusCode != http.StatusOK {
			body := readAndCloseHTTPBody(t, runResp)
			t.Fatalf("get trigger run status = %d, want %d; body=%s", runResp.StatusCode, http.StatusOK, string(body))
		}
		var run contract.RunResponse
		decodeHTTPJSON(t, runResp, &run)
		if run.Run.TriggerID != created.Trigger.ID {
			t.Fatalf("trigger run = %#v, want trigger_id %q", run.Run, created.Trigger.ID)
		}

		for _, path := range []string{"/api/automation/triggers", "/api/automation/triggers/" + created.Trigger.ID} {
			response := mustUnixRequest(t, runtime.client, http.MethodGet, "http://unix"+path, nil, nil)
			if response.StatusCode != http.StatusOK {
				body := readAndCloseHTTPBody(t, response)
				t.Fatalf("trigger summary status = %d; body=%s", response.StatusCode, body)
			}
			var summary *contract.AutomationLastRunPayload
			if path == "/api/automation/triggers" {
				var result contract.TriggersResponse
				decodeHTTPJSON(t, response, &result)
				if len(result.Triggers) != 1 {
					t.Fatalf("listed triggers = %#v", result.Triggers)
				}
				summary = result.Triggers[0].LastRun
			} else {
				var result contract.TriggerResponse
				decodeHTTPJSON(t, response, &result)
				summary = result.Trigger.LastRun
			}
			latest := runs.Runs[0]
			if summary == nil || summary.ID != latest.ID || summary.Status != latest.Status ||
				summary.StartedAt == nil || latest.StartedAt == nil || !summary.StartedAt.Equal(*latest.StartedAt) ||
				summary.EndedAt == nil || latest.EndedAt == nil || !summary.EndedAt.Equal(*latest.EndedAt) || summary.SkipReason != "" {
				t.Fatalf("%s last_run = %#v, latest run = %#v", path, summary, latest)
			}
		}

		webhookResp := mustUnixRequest(
			t,
			runtime.client,
			http.MethodPost,
			"http://unix/api/webhooks/global/deploy-review--wbh_test",
			[]byte(`{"payload":"deploy"}`),
			nil,
		)
		if webhookResp.StatusCode != http.StatusNotFound {
			body := readAndCloseHTTPBody(t, webhookResp)
			t.Fatalf(
				"webhook route status = %d, want %d; body=%s",
				webhookResp.StatusCode,
				http.StatusNotFound,
				string(body),
			)
		}
		closeHTTPBody(t, webhookResp.Body)

		deleteResp := mustUnixRequest(
			t,
			runtime.client,
			http.MethodDelete,
			"http://unix/api/automation/triggers/"+created.Trigger.ID,
			nil,
			nil,
		)
		if deleteResp.StatusCode != http.StatusNoContent {
			body := readAndCloseHTTPBody(t, deleteResp)
			t.Fatalf(
				"delete trigger status = %d, want %d; body=%s",
				deleteResp.StatusCode,
				http.StatusNoContent,
				string(body),
			)
		}
		closeHTTPBody(t, deleteResp.Body)
	})
}

func TestUDSSessionStreamReconnectsWithLastEventID(t *testing.T) {
	runtime := newIntegrationRuntime(t)
	created := createIntegrationSessionPayload(t, runtime)
	sessionID := created.ID
	sendPrompt(t, runtime, created.WorkspaceID, sessionID, "hello")
	stopIntegrationSession(t, runtime, created.WorkspaceID, sessionID)

	streamResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodGet,
		sessionAPIPath(created.WorkspaceID, sessionID, "/stream?frames=raw&limit=200"),
		nil,
		nil,
	)
	if streamResp.StatusCode != http.StatusOK {
		body := readAndCloseHTTPBody(t, streamResp)
		t.Fatalf("session stream status = %d, want %d; body=%s", streamResp.StatusCode, http.StatusOK, string(body))
	}
	initial := collectLiveSSEUntilEvent(t, streamResp.Body, session.EventTypeSessionStopped, 2*time.Second)
	if len(initial) < 3 {
		t.Fatalf("initial stream events = %d, want 3", len(initial))
	}
	if initial[len(initial)-1].Event != session.EventTypeSessionStopped {
		t.Fatalf("last event = %q, want %q", initial[len(initial)-1].Event, session.EventTypeSessionStopped)
	}

	headers := map[string]string{"Last-Event-ID": initial[0].ID}
	replayResp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodGet,
		sessionAPIPath(created.WorkspaceID, sessionID, "/stream?frames=raw&limit=200"),
		nil,
		headers,
	)
	if replayResp.StatusCode != http.StatusOK {
		body := readAndCloseHTTPBody(t, replayResp)
		t.Fatalf("replay stream status = %d, want %d; body=%s", replayResp.StatusCode, http.StatusOK, string(body))
	}
	replayed := collectLiveSSE(t, replayResp.Body, 2, 2*time.Second)
	if len(replayed) < 2 {
		t.Fatalf("replayed events = %d, want 2", len(replayed))
	}
	if replayed[0].ID != initial[1].ID {
		t.Fatalf("replayed first id = %q, want %q", replayed[0].ID, initial[1].ID)
	}
	if replayed[0].ID == initial[0].ID {
		t.Fatalf("replayed first id = %q, should skip Last-Event-ID", replayed[0].ID)
	}
}

func TestUDSShutdownWaitsForInflightRequests(t *testing.T) {
	homePaths := newTestHomePaths(t)
	socketPath := shortSocketPath(t)
	cfg := compozyconfig.DefaultWithHome(homePaths)
	cfg.Daemon.Socket = socketPath

	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	server, err := New(
		WithHomePaths(homePaths),
		WithConfig(&cfg),
		WithSocketPath(socketPath),
		WithLogger(discardLogger()),
		WithSessionManager(&stubSessionManager{
			ListAllFn: func(context.Context) ([]*session.Info, error) {
				entered <- struct{}{}
				<-release
				return []*session.Info{newSessionInfo("sess-1")}, nil
			},
		}),
		WithObserver(stubObserver{
			HealthFn: func(context.Context) (observe.Health, error) { return observe.Health{Status: "ok"}, nil },
		}),
		WithWorkspaceResolver(stubWorkspaceService{}),
	)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := server.Start(t.Context()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	released := false
	defer func() {
		if !released {
			close(release)
		}
		if err := server.Shutdown(t.Context()); err != nil {
			t.Errorf("server.Shutdown() error = %v", err)
		}
	}()

	client := newUnixClient(t, socketPath)
	respCh := make(chan *http.Response, 1)
	errCh := make(chan error, 1)
	go func() {
		resp, err := client.Get("http://unix/api/sessions?all_workspaces=true&profile=default")
		if err != nil {
			errCh <- err
			return
		}
		respCh <- resp
	}()

	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for in-flight request")
	}

	shutdownDone := make(chan error, 1)
	shutdownStarted := registerUDSServerShutdownSignal(t, server)
	go func() {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		shutdownDone <- server.Shutdown(ctx)
	}()
	waitForUDSServerSignal(t, shutdownStarted, "UDS shutdown to start draining")
	select {
	case err := <-shutdownDone:
		t.Fatalf("Shutdown() returned early: %v", err)
	default:
	}

	close(release)
	released = true

	select {
	case err := <-shutdownDone:
		if err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for shutdown")
	}

	select {
	case err := <-errCh:
		t.Fatalf("request error = %v", err)
	case resp := <-respCh:
		if resp.StatusCode != http.StatusOK {
			body := readAndCloseHTTPBody(t, resp)
			t.Fatalf("request status = %d, want %d; body=%s", resp.StatusCode, http.StatusOK, string(body))
		}
		closeHTTPBody(t, resp.Body)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for request response")
	}
}

func TestUDSShutdownCancelsPersistentStreams(t *testing.T) {
	t.Run("Should cancel an active session catalog stream before the shutdown deadline", func(t *testing.T) {
		t.Parallel()

		homePaths := newTestHomePaths(t)
		socketPath := shortSocketPath(t)
		cfg := compozyconfig.DefaultWithHome(homePaths)
		cfg.Daemon.Socket = socketPath
		events := make(chan session.CatalogEvent)
		server, err := New(
			WithHomePaths(homePaths),
			WithConfig(&cfg),
			WithSocketPath(socketPath),
			WithLogger(discardLogger()),
			WithSessionManager(&stubSessionManager{
				SubscribeCatalogFn: func(context.Context, session.CatalogScope) (<-chan session.CatalogEvent, func(), error) {
					return events, func() {}, nil
				},
			}),
			WithObserver(stubObserver{}),
			WithWorkspaceResolver(stubWorkspaceService{}),
		)
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		if err := server.Start(t.Context()); err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		t.Cleanup(func() {
			cleanupCtx, cancelCleanup := context.WithTimeout(context.WithoutCancel(t.Context()), 2*time.Second)
			defer cancelCleanup()
			if err := server.Shutdown(cleanupCtx); err != nil {
				t.Errorf("Shutdown() during cleanup error = %v", err)
			}
		})

		streamResponse := mustUnixRequest(
			t,
			newUnixClient(t, socketPath),
			http.MethodGet,
			"http://unix/api/sessions/catalog-stream?all_workspaces=true",
			nil,
			nil,
		)
		if streamResponse.StatusCode != http.StatusOK {
			body := readAndCloseHTTPBody(t, streamResponse)
			t.Fatalf("stream status = %d, want %d; body=%s", streamResponse.StatusCode, http.StatusOK, body)
		}
		if contentType := streamResponse.Header.Get("Content-Type"); contentType != "text/event-stream" {
			closeHTTPBody(t, streamResponse.Body)
			t.Fatalf("stream content type = %q, want text/event-stream", contentType)
		}

		streamDone := make(chan error, 1)
		go func() {
			_, readErr := io.Copy(io.Discard, streamResponse.Body)
			streamDone <- errors.Join(readErr, streamResponse.Body.Close())
		}()

		shutdownCtx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			t.Fatalf("Shutdown() error = %v", err)
		}

		select {
		case err := <-streamDone:
			if err != nil {
				t.Fatalf("stream close error = %v", err)
			}
		case <-shutdownCtx.Done():
			t.Fatalf("stream remained active after shutdown: %v", shutdownCtx.Err())
		}
	})
}

type integrationRuntime struct {
	client          *http.Client
	server          *Server
	manager         *session.Manager
	observer        *observe.Observer
	registry        *globaldb.GlobalDB
	resourceDriver  resources.ReconcileDriver
	reconcileEvents *integrationReconcileEventSink
	toolCatalog     *integrationToolCatalog
	socket          string
	workspace       string
}

type integrationToolCatalog struct {
	mu       sync.Mutex
	revision int64
	records  []resources.Record[toolspkg.Tool]
	changed  chan struct{}
}

type integrationReconcileEventSink struct {
	mu      sync.Mutex
	counts  map[resources.ResourceKind]uint64
	changed chan struct{}
}

func newIntegrationReconcileEventSink() *integrationReconcileEventSink {
	return &integrationReconcileEventSink{
		counts:  make(map[resources.ResourceKind]uint64),
		changed: make(chan struct{}),
	}
}

func (s *integrationReconcileEventSink) ObserveReconcileEvent(_ context.Context, event resources.ReconcileEvent) {
	if event.Type != resources.ReconcileEventApplied {
		return
	}

	s.mu.Lock()
	s.counts[event.Kind.Normalize()]++
	close(s.changed)
	s.changed = make(chan struct{})
	s.mu.Unlock()
}

func (s *integrationReconcileEventSink) count(kind resources.ResourceKind) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.counts[kind.Normalize()]
}

func (s *integrationReconcileEventSink) waitFor(t *testing.T, kind resources.ResourceKind, after uint64) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	for {
		s.mu.Lock()
		count := s.counts[kind.Normalize()]
		changed := s.changed
		s.mu.Unlock()
		if count > after {
			return
		}

		select {
		case <-changed:
		case <-ctx.Done():
			t.Fatalf("timed out waiting for reconcile apply of %q after %d events: %v", kind, after, ctx.Err())
		}
	}
}

type integrationToolPlan struct {
	revision   int64
	operations int
	records    []resources.Record[toolspkg.Tool]
}

func (p *integrationToolPlan) Kind() resources.ResourceKind { return toolspkg.ToolResourceKind }
func (p *integrationToolPlan) Revision() int64              { return p.revision }
func (p *integrationToolPlan) OperationCount() int          { return p.operations }

type integrationToolProjector struct {
	catalog *integrationToolCatalog
}

func (p *integrationToolProjector) Kind() resources.ResourceKind {
	return toolspkg.ToolResourceKind
}

func (p *integrationToolProjector) DependsOn() []resources.ResourceKind {
	return nil
}

func (p *integrationToolProjector) Build(
	_ context.Context,
	records []resources.Record[toolspkg.Tool],
) (resources.ProjectionPlan, error) {
	var revision int64
	cloned := make([]resources.Record[toolspkg.Tool], 0, len(records))
	for _, record := range records {
		if record.Version > revision {
			revision = record.Version
		}
		next := record
		next.Spec = cloneIntegrationTool(record.Spec)
		cloned = append(cloned, next)
	}
	return &integrationToolPlan{
		revision:   revision,
		operations: len(records),
		records:    cloned,
	}, nil
}

func (p *integrationToolProjector) Apply(_ context.Context, plan resources.ProjectionPlan) error {
	typed, ok := plan.(*integrationToolPlan)
	if !ok {
		return fmt.Errorf("integration tool plan type = %T, want *integrationToolPlan", plan)
	}
	p.catalog.replace(typed.revision, typed.records)
	return nil
}

type integrationAutomationJobProjector struct {
	manager *automationpkg.Manager
}

func (p *integrationAutomationJobProjector) Kind() resources.ResourceKind {
	return automationpkg.JobResourceKind
}

func (p *integrationAutomationJobProjector) DependsOn() []resources.ResourceKind {
	return nil
}

func (p *integrationAutomationJobProjector) Build(
	ctx context.Context,
	records []resources.Record[automationpkg.Job],
) (resources.ProjectionPlan, error) {
	return p.manager.BuildJobResourceState(ctx, records)
}

func (p *integrationAutomationJobProjector) Apply(ctx context.Context, plan resources.ProjectionPlan) error {
	return p.manager.ApplyJobResourceState(ctx, plan)
}

type integrationAutomationTriggerProjector struct {
	manager *automationpkg.Manager
}

func (p *integrationAutomationTriggerProjector) Kind() resources.ResourceKind {
	return automationpkg.TriggerResourceKind
}

func (p *integrationAutomationTriggerProjector) DependsOn() []resources.ResourceKind {
	return nil
}

func (p *integrationAutomationTriggerProjector) Build(
	ctx context.Context,
	records []resources.Record[automationpkg.Trigger],
) (resources.ProjectionPlan, error) {
	return p.manager.BuildTriggerResourceState(ctx, records)
}

func (p *integrationAutomationTriggerProjector) Apply(ctx context.Context, plan resources.ProjectionPlan) error {
	return p.manager.ApplyTriggerResourceState(ctx, plan)
}

func newIntegrationToolCatalog() *integrationToolCatalog {
	return &integrationToolCatalog{changed: make(chan struct{})}
}

func (c *integrationToolCatalog) replace(revision int64, records []resources.Record[toolspkg.Tool]) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.revision = revision
	c.records = cloneIntegrationToolRecords(records)
	close(c.changed)
	c.changed = make(chan struct{})
}

func (c *integrationToolCatalog) snapshot() (int64, []resources.Record[toolspkg.Tool]) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.revision, cloneIntegrationToolRecords(c.records)
}

func cloneIntegrationToolRecords(records []resources.Record[toolspkg.Tool]) []resources.Record[toolspkg.Tool] {
	if len(records) == 0 {
		return nil
	}
	cloned := make([]resources.Record[toolspkg.Tool], 0, len(records))
	for _, record := range records {
		next := record
		next.Spec = cloneIntegrationTool(record.Spec)
		cloned = append(cloned, next)
	}
	return cloned
}

func cloneIntegrationTool(spec toolspkg.Tool) toolspkg.Tool {
	cloned := spec
	cloned.ToolPresentation = toolspkg.CloneToolPresentation(spec.ToolPresentation)
	cloned.ToolExecutionMetadata = toolspkg.CloneToolExecutionMetadata(spec.ToolExecutionMetadata)
	if len(spec.InputSchema) > 0 {
		cloned.InputSchema = append([]byte(nil), spec.InputSchema...)
	}
	return cloned
}

func assertAutomationJobPrompt(
	t *testing.T,
	runtime integrationRuntime,
	jobID string,
	wantPrompt string,
) contract.JobPayload {
	t.Helper()

	resp := mustUnixRequest(t, runtime.client, http.MethodGet, "http://unix/api/automation/jobs/"+jobID, nil, nil)
	if resp.StatusCode != http.StatusOK {
		body := readAndCloseHTTPBody(t, resp)
		t.Fatalf(
			"get automation job %q status = %d, want %d; body=%s",
			jobID,
			resp.StatusCode,
			http.StatusOK,
			string(body),
		)
	}
	var payload contract.JobResponse
	decodeHTTPJSON(t, resp, &payload)
	if payload.Job.Prompt != wantPrompt {
		t.Fatalf("automation job %q prompt = %q, want %q", jobID, payload.Job.Prompt, wantPrompt)
	}
	return payload.Job
}

func assertAutomationJobMissing(t *testing.T, runtime integrationRuntime, jobID string) {
	t.Helper()

	resp := mustUnixRequest(t, runtime.client, http.MethodGet, "http://unix/api/automation/jobs/"+jobID, nil, nil)
	if resp.StatusCode != http.StatusNotFound {
		body := readAndCloseHTTPBody(t, resp)
		t.Fatalf(
			"get deleted automation job %q status = %d, want %d; body=%s",
			jobID,
			resp.StatusCode,
			http.StatusNotFound,
			string(body),
		)
	}
	closeHTTPBody(t, resp.Body)
}

func assertAutomationTriggerPrompt(
	t *testing.T,
	runtime integrationRuntime,
	triggerID string,
	wantPrompt string,
) contract.TriggerPayload {
	t.Helper()

	resp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodGet,
		"http://unix/api/automation/triggers/"+triggerID,
		nil,
		nil,
	)
	if resp.StatusCode != http.StatusOK {
		body := readAndCloseHTTPBody(t, resp)
		t.Fatalf(
			"get automation trigger %q status = %d, want %d; body=%s",
			triggerID,
			resp.StatusCode,
			http.StatusOK,
			string(body),
		)
	}
	var payload contract.TriggerResponse
	decodeHTTPJSON(t, resp, &payload)
	if payload.Trigger.Prompt != wantPrompt {
		t.Fatalf("automation trigger %q prompt = %q, want %q", triggerID, payload.Trigger.Prompt, wantPrompt)
	}
	return payload.Trigger
}

func assertAutomationTriggerMissing(t *testing.T, runtime integrationRuntime, triggerID string) {
	t.Helper()

	resp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodGet,
		"http://unix/api/automation/triggers/"+triggerID,
		nil,
		nil,
	)
	if resp.StatusCode != http.StatusNotFound {
		body := readAndCloseHTTPBody(t, resp)
		t.Fatalf(
			"get deleted automation trigger %q status = %d, want %d; body=%s",
			triggerID,
			resp.StatusCode,
			http.StatusNotFound,
			string(body),
		)
	}
	closeHTTPBody(t, resp.Body)
}

func waitForProjectedToolRevision(t *testing.T, runtime integrationRuntime, want int64) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	for {
		runtime.toolCatalog.mu.Lock()
		revision := runtime.toolCatalog.revision
		changed := runtime.toolCatalog.changed
		runtime.toolCatalog.mu.Unlock()
		if revision >= want {
			return
		}
		select {
		case <-changed:
		case <-ctx.Done():
			revision, records := runtime.toolCatalog.snapshot()
			t.Fatalf(
				"timed out waiting for projected tool revision %d (got %d, records=%#v): %v",
				want,
				revision,
				records,
				ctx.Err(),
			)
		}
	}
}

type integrationNotifierFanout struct {
	notifiers []session.Notifier
}

func (f *integrationNotifierFanout) OnSessionCreated(ctx context.Context, sess *session.Session) {
	for _, notifier := range f.notifiers {
		notifier.OnSessionCreated(ctx, sess)
	}
}

func (f *integrationNotifierFanout) OnSessionStopped(ctx context.Context, sess *session.Session) {
	for _, notifier := range f.notifiers {
		notifier.OnSessionStopped(ctx, sess)
	}
}

func (f *integrationNotifierFanout) OnAgentEvent(ctx context.Context, sessionID string, event any) {
	for _, notifier := range f.notifiers {
		notifier.OnAgentEvent(ctx, sessionID, event)
	}
}

type integrationDriver struct {
	mu       sync.Mutex
	nextPID  int
	nextSess int
	states   map[*session.AgentProcess]chan struct{}
}

func newIntegrationDriver() *integrationDriver {
	return &integrationDriver{
		nextPID:  2000,
		nextSess: 1,
		states:   make(map[*session.AgentProcess]chan struct{}),
	}
}

// Synthetic process handles are identified by their completion channel, not the host PID table.
func (*integrationDriver) VerifyExit(proc *session.AgentProcess) (bool, error) {
	if proc == nil {
		return false, errors.New("integration driver: process is required")
	}
	select {
	case <-proc.Done():
		return true, nil
	default:
		return false, nil
	}
}

func (d *integrationDriver) Start(_ context.Context, opts acp.StartOpts) (*session.AgentProcess, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.nextPID++
	d.nextSess++
	done := make(chan struct{})
	sessionID := strings.TrimSpace(opts.ResumeSessionID)
	if sessionID == "" {
		sessionID = fmt.Sprintf("acp-session-%d", d.nextSess)
	}

	proc := session.NewAgentProcess(session.AgentProcessOptions{
		PID:       d.nextPID,
		AgentName: opts.AgentName,
		Command:   opts.Command,
		Cwd:       opts.Cwd,
		SessionID: sessionID,
		Caps: acp.Caps{
			SupportsLoadSession: true,
		},
		StartedAt: time.Now().UTC(),
		Done:      done,
		Wait: func() error {
			<-done
			return nil
		},
	})
	d.states[proc] = done
	return proc, nil
}

func (d *integrationDriver) Prompt(
	_ context.Context,
	proc *session.AgentProcess,
	req acp.PromptRequest,
) (<-chan acp.AgentEvent, error) {
	ch := make(chan acp.AgentEvent, 4)
	tool := acp.AgentEvent{
		Type:       acp.EventTypeToolCall,
		SessionID:  proc.SessionID,
		TurnID:     req.TurnID,
		Timestamp:  time.Now().UTC(),
		ToolCallID: "remote",
	}
	if strings.Contains(req.Message, "__finish_remote__") {
		ch <- tool
		tool.Type = acp.EventTypeToolResult
		tool.Raw = json.RawMessage(`{"rawOutput":{"ok":true}}`)
		ch <- tool
	} else if strings.Contains(req.Message, "__start_remote__") {
		ch <- tool.WithTool("mcp__demo__find", json.RawMessage(`{"ServerName":"demo","ToolName":"find","Arguments":{"query":"docs"}}`), false)
	}
	ch <- acp.AgentEvent{
		Type:      "agent_message",
		SessionID: proc.SessionID,
		TurnID:    req.TurnID,
		Timestamp: time.Now().UTC(),
		Text:      req.Message,
	}
	ch <- acp.AgentEvent{
		Type:       "done",
		SessionID:  proc.SessionID,
		TurnID:     req.TurnID,
		Timestamp:  time.Now().UTC(),
		StopReason: "end_turn",
	}
	close(ch)
	return ch, nil
}

func (d *integrationDriver) Cancel(context.Context, *session.AgentProcess) error {
	return nil
}

func (d *integrationDriver) Stop(_ context.Context, proc *session.AgentProcess) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	done, ok := d.states[proc]
	if !ok {
		return nil
	}
	select {
	case <-done:
	default:
		close(done)
	}
	delete(d.states, proc)
	return nil
}

// UDS fixtures admit no external MCP sources while retaining the session's native authority.
type integrationMCPAuthority struct{ manager *session.Manager }

func (r integrationMCPAuthority) EffectiveMCPAuthority(
	ctx context.Context,
	id string,
) (store.SessionPermissionPolicy, error) {
	info := session.MCPAuthoritySession(ctx, id)
	if info == nil {
		var err error
		info, err = r.manager.StoredStatus(ctx, id)
		if err != nil {
			return store.SessionPermissionPolicy{}, err
		}
	}
	lineage := store.NormalizeSessionLineage(id, info.Lineage)
	policy := store.DecodeIntent(lineage.PermissionPolicy.Thaw(), lineage.Kind, string(info.Type))
	policy.MCPServers = store.BoundMCPServers(policy, nil)
	return policy, nil
}

func newIntegrationRuntime(t *testing.T) integrationRuntime {
	t.Helper()

	homePaths := newTestHomePaths(t)
	socketPath := shortSocketPath(t)
	writeAgentDef(t, homePaths, "coder")

	workspace := t.TempDir()
	cfg := compozyconfig.DefaultWithHome(homePaths)
	cfg.Daemon.Socket = socketPath
	cfg.Providers = map[string]compozyconfig.ProviderConfig{
		"fake": {Command: "fake-agent"},
	}
	// Profile-aware resolution reads the fixture's actual home configuration.
	if err := os.WriteFile(
		homePaths.ConfigFile,
		[]byte("[providers.fake]\ncommand = \"fake-agent\"\n"),
		0o600,
	); err != nil {
		t.Fatalf("write integration provider config: %v", err)
	}

	registry, err := globaldb.OpenGlobalDB(t.Context(), homePaths.DatabaseFile)
	if err != nil {
		t.Fatalf("OpenGlobalDB() error = %v", err)
	}
	t.Cleanup(func() {
		if err := registry.Close(context.Background()); err != nil {
			t.Errorf("registry.Close() error = %v", err)
		}
	})
	resourceKernel, err := resources.NewKernel(registry.DB())
	if err != nil {
		t.Fatalf("resources.NewKernel() error = %v", err)
	}
	resourceActor := resources.MutationActor{
		Kind: resources.MutationActorKindDaemon,
		ID:   "uds-integration",
		Source: resources.ResourceSource{
			Kind: resources.ResourceSourceKind("daemon"),
			ID:   "uds-integration",
		},
		MaxScope: resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
	}
	resourceCodecs := resources.NewCodecRegistry()
	toolCodec, err := toolspkg.NewResourceCodec()
	if err != nil {
		t.Fatalf("toolspkg.NewResourceCodec() error = %v", err)
	}
	if err := resources.RegisterCodec(resourceCodecs, toolCodec); err != nil {
		t.Fatalf("resources.RegisterCodec(tool) error = %v", err)
	}
	jobCodec, err := automationpkg.NewJobResourceCodec()
	if err != nil {
		t.Fatalf("automation.NewJobResourceCodec() error = %v", err)
	}
	if err := resources.RegisterCodec(resourceCodecs, jobCodec); err != nil {
		t.Fatalf("resources.RegisterCodec(automation.job) error = %v", err)
	}
	jobResourceStore, err := resources.NewStore(resourceKernel, jobCodec)
	if err != nil {
		t.Fatalf("resources.NewStore(automation.job) error = %v", err)
	}
	triggerCodec, err := automationpkg.NewTriggerResourceCodec()
	if err != nil {
		t.Fatalf("automation.NewTriggerResourceCodec() error = %v", err)
	}
	if err := resources.RegisterCodec(resourceCodecs, triggerCodec); err != nil {
		t.Fatalf("resources.RegisterCodec(automation.trigger) error = %v", err)
	}
	triggerResourceStore, err := resources.NewStore(resourceKernel, triggerCodec)
	if err != nil {
		t.Fatalf("resources.NewStore(automation.trigger) error = %v", err)
	}
	var resourceDriver resources.ReconcileDriver
	resourceTrigger := func(ctx context.Context, kind resources.ResourceKind, reason resources.ReconcileReason) error {
		switch kind.Normalize() {
		case toolspkg.ToolResourceKind, automationpkg.JobResourceKind, automationpkg.TriggerResourceKind:
		default:
			return nil
		}
		if resourceDriver == nil {
			return nil
		}
		_, err := resourceDriver.Trigger(ctx, kind, reason)
		return err
	}

	profiles, err := profilepkg.NewManager(
		profilepkg.WithStore(registry),
		profilepkg.WithHomePaths(homePaths),
		profilepkg.WithLogger(discardLogger()),
	)
	if err != nil {
		t.Fatalf("profile.NewManager() error = %v", err)
	}
	fanout := &integrationNotifierFanout{}
	resolver, err := workspacepkg.NewResolver(
		registry,
		workspacepkg.WithHomePaths(homePaths),
		workspacepkg.WithOperatorHomeDir(t.TempDir()),
		workspacepkg.WithProfileAvailabilityChecker(profiles),
		workspacepkg.WithLogger(discardLogger()),
		workspacepkg.WithConfigLoader(func(string) (compozyconfig.Config, error) { return cfg, nil }),
		workspacepkg.WithProfileConfigLoader(func(root, profile string) (compozyconfig.Config, error) {
			return compozyconfig.LoadForHome(
				homePaths,
				compozyconfig.WithWorkspaceRoot(root),
				compozyconfig.WithProfile(profile),
			)
		}),
	)
	if err != nil {
		t.Fatalf("workspace.NewResolver() error = %v", err)
	}
	terminalDatabases, err := workspacedb.NewPool(homePaths.HomeDir, func(
		resolveCtx context.Context,
		workspaceID string,
	) (workspacedb.ResolvedRoot, error) {
		resolved, resolveErr := resolver.Resolve(resolveCtx, workspaceID)
		if resolveErr != nil {
			return workspacedb.ResolvedRoot{}, resolveErr
		}
		return workspacedb.ResolvedRoot{
			RootDir:     resolved.RootDir,
			WorkspaceID: resolved.WorkspaceID,
		}, nil
	})
	if err != nil {
		t.Fatalf("workspacedb.NewPool() error = %v", err)
	}
	journal, err := terminaljournal.New(t.Context(), terminaljournal.Options{
		Databases: terminalDatabases,
		HomeDir:   homePaths.HomeDir,
		Logger:    discardLogger(),
	})
	if err != nil {
		t.Fatalf("terminaljournal.New() error = %v", err)
	}
	terminalManager, err := terminalpkg.NewManager(
		terminalpkg.WithWorkspaceResolver(resolver),
		terminalpkg.WithLogger(discardLogger()),
		terminalpkg.WithJournal(journal),
	)
	if err != nil {
		t.Fatalf("terminal.NewManager() error = %v", err)
	}
	if err := terminalManager.Start(context.Background()); err != nil {
		t.Fatalf("terminalManager.Start() error = %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 3*time.Second)
		defer cancel()
		if err := terminalManager.Shutdown(ctx); err != nil {
			t.Errorf("terminalManager.Shutdown() error = %v", err)
		}
	})

	manager, err := session.NewManager(
		session.WithHomePaths(homePaths),
		session.WithRuntimeMCPReader(runtimemcp.Reader{DigestKey: []byte("session-runtime-mcp-test-key")}),
		session.WithWorkspaceResolver(resolver),
		session.WithLogger(discardLogger()),
		session.WithDriver(newIntegrationDriver()),
		session.WithNotifier(fanout),
		session.WithSessionCatalog(registry),
		session.WithSessionPromptAdmissionStore(registry),
		session.WithSessionInputQueueStore(registry),
	)
	if err != nil {
		t.Fatalf("session.NewManager() error = %v", err)
	}
	manager.SetMCPAuthorityResolver(integrationMCPAuthority{manager: manager})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 2*time.Second)
		defer cancel()
		if err := manager.Shutdown(ctx); err != nil {
			t.Errorf("manager.Shutdown() error = %v", err)
		}
	})
	windowManager, err := windowmanager.NewService(
		windowmanager.NewMemoryRepository(),
		windowmanager.NewMemoryWorkspaceResolver("window-manager-workspace"),
		nil,
		windowmanager.DefaultConfig(),
	)
	if err != nil {
		t.Fatalf("windowmanager.NewService() error = %v", err)
	}
	t.Cleanup(func() {
		if closeErr := windowManager.Close(); closeErr != nil {
			t.Errorf("windowManager.Close() error = %v", closeErr)
		}
	})

	observer, err := observe.New(
		t.Context(),
		observe.WithHomePaths(homePaths),
		observe.WithRegistry(registry),
		observe.WithSessionSource(manager),
		observe.WithLogger(discardLogger()),
	)
	if err != nil {
		t.Fatalf("observe.New() error = %v", err)
	}
	fanout.notifiers = append(fanout.notifiers, observer)

	automationManager, err := automationpkg.New(
		automationpkg.WithStore(registry),
		automationpkg.WithDispatcherOptions(
			automationpkg.WithDispatcherInstanceEvents(registry.InstanceEvents(time.Minute)),
		),
		automationpkg.WithSessions(manager),
		automationpkg.WithWorkspaceResolver(resolver),
		automationpkg.WithConfig(cfg.Automation),
		automationpkg.WithLogger(discardLogger()),
		automationpkg.WithResourceDefinitions(jobResourceStore, triggerResourceStore, resourceActor, resourceTrigger),
	)
	if err != nil {
		t.Fatalf("automation.New() error = %v", err)
	}
	if err := automationManager.Start(t.Context()); err != nil {
		t.Fatalf("automationManager.Start() error = %v", err)
	}
	fanout.notifiers = append(fanout.notifiers, automationManager.SessionObserver())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := automationManager.Shutdown(ctx); err != nil {
			t.Errorf("automationManager.Shutdown() error = %v", err)
		}
	})

	toolCatalog := newIntegrationToolCatalog()
	reconcileEvents := newIntegrationReconcileEventSink()
	toolRegistration, err := resources.NewTypedProjectorRegistration(
		toolCodec,
		&integrationToolProjector{catalog: toolCatalog},
	)
	if err != nil {
		t.Fatalf("resources.NewTypedProjectorRegistration(tool) error = %v", err)
	}
	jobRegistration, err := resources.NewTypedProjectorRegistration(
		jobCodec,
		&integrationAutomationJobProjector{manager: automationManager},
	)
	if err != nil {
		t.Fatalf("resources.NewTypedProjectorRegistration(automation.job) error = %v", err)
	}
	triggerRegistration, err := resources.NewTypedProjectorRegistration(
		triggerCodec,
		&integrationAutomationTriggerProjector{manager: automationManager},
	)
	if err != nil {
		t.Fatalf("resources.NewTypedProjectorRegistration(automation.trigger) error = %v", err)
	}
	resourceDriver, err = resources.NewReconcileDriver(
		resourceKernel,
		resourceActor,
		[]resources.ProjectorRegistration{toolRegistration, jobRegistration, triggerRegistration},
		resources.WithReconcileLogger(discardLogger()),
		resources.WithReconcileEventSink(reconcileEvents),
	)
	if err != nil {
		t.Fatalf("resources.NewReconcileDriver() error = %v", err)
	}
	t.Cleanup(func() {
		if err := resourceDriver.Close(context.Background()); err != nil {
			t.Errorf("resourceDriver.Close() error = %v", err)
		}
	})
	resourceService, err := core.NewOperatorResourceService(&core.ResourceServiceConfig{
		RawStore:      resourceKernel,
		CodecRegistry: resourceCodecs,
		Trigger:       resourceTrigger,
	})
	if err != nil {
		t.Fatalf("core.NewOperatorResourceService() error = %v", err)
	}

	server, err := New(
		WithHomePaths(homePaths),
		WithConfig(&cfg),
		WithSocketPath(socketPath),
		WithLogger(discardLogger()),
		WithSessionManager(manager),
		WithSessionCatalog(registry),
		WithObserver(observer),
		WithResourceService(resourceService),
		WithAutomation(automationManager),
		WithWorkspaceResolver(resolver),
		WithWindowManagerProvider(apitestutil.SingleProfileWindowManagers{Manager: windowManager}),
		WithTerminalProvider(terminalManager),
		WithPollInterval(10*time.Millisecond),
	)
	if err != nil {
		t.Fatalf("udsapi.New() error = %v", err)
	}
	if err := server.Start(t.Context()); err != nil {
		t.Fatalf("server.Start() error = %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			t.Errorf("server.Shutdown() error = %v", err)
		}
	})

	return integrationRuntime{
		client:          newUnixClient(t, socketPath),
		server:          server,
		manager:         manager,
		observer:        observer,
		registry:        registry,
		resourceDriver:  resourceDriver,
		reconcileEvents: reconcileEvents,
		toolCatalog:     toolCatalog,
		socket:          socketPath,
		workspace:       workspace,
	}
}

func createIntegrationSession(t *testing.T, runtime integrationRuntime) string {
	t.Helper()

	return createIntegrationSessionPayload(t, runtime).ID
}

func createIntegrationSessionPayload(t *testing.T, runtime integrationRuntime) sessionPayload {
	t.Helper()
	return createIntegrationSessionPayloadFromRequest(t, runtime, map[string]any{
		"agent_name":     "coder",
		"workspace_path": runtime.workspace,
	})
}

func createLiveIntegrationSessionPayload(t *testing.T, runtime integrationRuntime) sessionPayload {
	t.Helper()
	return createIntegrationSessionPayloadFromRequest(t, runtime, map[string]any{
		"agent_name":     "coder",
		"workspace_path": runtime.workspace,
	})
}

func createIntegrationSessionPayloadFromRequest(
	t *testing.T,
	runtime integrationRuntime,
	request map[string]any,
) sessionPayload {
	t.Helper()

	body, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("json.Marshal(create session body) error = %v", err)
	}

	resp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodPost,
		"http://unix/api/sessions",
		body,
		nil,
	)
	if resp.StatusCode != http.StatusCreated {
		body := readAndCloseHTTPBody(t, resp)
		t.Fatalf("create session status = %d, want %d; body=%s", resp.StatusCode, http.StatusCreated, string(body))
	}
	var created struct {
		Session sessionPayload `json:"session"`
	}
	decodeHTTPJSON(t, resp, &created)
	if created.Session.ID == "" {
		t.Fatal("expected created session id")
	}
	if scope, _ := request["scope"].(string); scope == "user" {
		if created.Session.WorkspaceID != "" {
			t.Fatalf("expected empty workspace id for user-scoped session, got %q", created.Session.WorkspaceID)
		}
	} else if created.Session.WorkspaceID == "" {
		t.Fatal("expected created session workspace id")
	}
	waitForIntegrationSessionActive(t, runtime.manager, created.Session.ID)
	return created.Session
}

func waitForIntegrationSessionActive(t *testing.T, manager *session.Manager, sessionID string) {
	t.Helper()

	info, err := manager.Status(t.Context(), sessionID)
	if err != nil {
		t.Fatalf("Status(%q) error = %v", sessionID, err)
	}
	if info != nil && info.State == session.StateActive {
		return
	}

	catalogEvents, cancel, err := manager.SubscribeSessionCatalogEvents(
		t.Context(),
		session.CatalogScope{AllWorkspaces: true},
	)
	if err != nil {
		t.Fatalf("SubscribeSessionCatalogEvents() error = %v", err)
	}
	defer cancel()

	info, err = manager.Status(t.Context(), sessionID)
	if err != nil {
		t.Fatalf("Status(%q) after catalog subscription error = %v", sessionID, err)
	}
	if info != nil && info.State == session.StateActive {
		return
	}

	ctx, cancelTimeout := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancelTimeout()
	for {
		select {
		case event, ok := <-catalogEvents:
			if !ok {
				t.Fatalf("session catalog stream closed while waiting for session %q to become active", sessionID)
			}
			if event.Kind != session.CatalogEventUpserted || event.SessionID != sessionID {
				continue
			}

			info, err = manager.Status(t.Context(), sessionID)
			if err != nil {
				t.Fatalf("Status(%q) after catalog event error = %v", sessionID, err)
			}
			if info != nil && info.State == session.StateActive {
				return
			}
		case <-ctx.Done():
			t.Fatalf("session %q did not become active: info=%#v: %v", sessionID, info, ctx.Err())
		}
	}
}

func sessionAPIPath(workspaceID string, sessionID string, suffix string) string {
	return fmt.Sprintf("http://unix/api/workspaces/%s/sessions/%s%s", workspaceID, sessionID, suffix)
}

func sendPrompt(t *testing.T, runtime integrationRuntime, workspaceID string, sessionID string, message string) {
	t.Helper()

	body := integrationPromptJSON(t, message)

	resp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodPost,
		sessionAPIPath(workspaceID, sessionID, "/prompt"),
		body,
		nil,
	)
	if resp.StatusCode != http.StatusOK {
		body := readAndCloseHTTPBody(t, resp)
		t.Fatalf("prompt status = %d, want %d; body=%s", resp.StatusCode, http.StatusOK, string(body))
	}
	if _, err := io.ReadAll(resp.Body); err != nil {
		t.Fatalf("io.ReadAll(prompt response) error = %v", err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatalf("prompt response close error = %v", err)
	}
}

func integrationPromptJSON(t *testing.T, message string) []byte {
	t.Helper()

	identity := strings.NewReplacer("/", "-", " ", "-").Replace(t.Name() + "-" + message)
	body, err := json.Marshal(map[string]string{
		"message":         message,
		"message_id":      "msg-" + identity,
		"idempotency_key": "idem-" + identity,
	})
	if err != nil {
		t.Fatalf("json.Marshal(prompt body) error = %v", err)
	}
	return body
}

func mustIntegrationPrompt(t *testing.T, events <-chan acp.AgentEvent, err error) <-chan acp.AgentEvent {
	t.Helper()
	if err != nil {
		t.Fatalf("prompt submission error = %v", err)
	}
	return events
}

func collectIntegrationPromptEvents(
	t *testing.T,
	events <-chan acp.AgentEvent,
	timeout time.Duration,
) []acp.AgentEvent {
	t.Helper()

	collected := make([]acp.AgentEvent, 0, 4)
	timer := time.NewTimer(timeout)
	defer timer.Stop()

Loop:
	for {
		select {
		case event, ok := <-events:
			if !ok {
				break Loop
			}
			collected = append(collected, event)
		case <-timer.C:
			t.Fatalf("timed out waiting for prompt events after %v", timeout)
		}
	}
	if len(collected) == 0 {
		t.Fatal("prompt events = 0, want completed prompt stream")
	}
	if got := collected[len(collected)-1].Type; got != acp.EventTypeDone {
		t.Fatalf("last prompt event type = %q, want %q", got, acp.EventTypeDone)
	}
	return collected
}

func stopIntegrationSession(t *testing.T, runtime integrationRuntime, workspaceID string, sessionID string) {
	t.Helper()

	resp := mustUnixRequest(
		t,
		runtime.client,
		http.MethodPost,
		sessionAPIPath(workspaceID, sessionID, "/stop"),
		[]byte(`{"wait":true}`),
		map[string]string{"Content-Type": "application/json"},
	)
	if resp.StatusCode != http.StatusOK {
		body := readAndCloseHTTPBody(t, resp)
		t.Fatalf("stop status = %d, want %d; body=%s", resp.StatusCode, http.StatusOK, string(body))
	}
	body := readAndCloseHTTPBody(t, resp)
	var stopped contract.SessionStopPayload
	if err := json.Unmarshal(body, &stopped); err != nil || !stopped.Verified || stopped.SessionID != sessionID {
		t.Fatalf("verified stop = %+v, error = %v", stopped, err)
	}
}

func mustUnixRequest(
	t *testing.T,
	client *http.Client,
	method, url string,
	body []byte,
	headers map[string]string,
) *http.Response {
	t.Helper()

	var reader io.Reader
	if len(body) > 0 {
		reader = strings.NewReader(string(body))
	}
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		cancel()
		t.Fatalf("http.NewRequestWithContext() error = %v", err)
	}
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}

	resp, err := client.Do(req)
	if err != nil {
		cancel()
		t.Fatalf("client.Do() error = %v", err)
	}
	resp.Body = &integrationResponseBody{ReadCloser: resp.Body, cancel: cancel}
	return resp
}

// Cancel the request before closing its body so an in-flight stream read cannot enter draining.
type integrationResponseBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *integrationResponseBody) Close() error {
	b.cancel()
	return b.ReadCloser.Close()
}

func decodeHTTPJSON(t *testing.T, resp *http.Response, dest any) {
	t.Helper()

	body, err := io.ReadAll(resp.Body)
	closeErr := resp.Body.Close()
	if err != nil {
		t.Fatalf("io.ReadAll(response) error = %v", err)
	}
	if closeErr != nil {
		t.Fatalf("response body close error = %v", closeErr)
	}
	if err := json.Unmarshal(body, dest); err != nil {
		t.Fatalf("json.Unmarshal(response) error = %v; body=%s", err, string(body))
	}
}

func readAndCloseHTTPBody(t *testing.T, resp *http.Response) []byte {
	t.Helper()

	body, readErr := io.ReadAll(resp.Body)
	closeErr := resp.Body.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		t.Fatalf("read and close HTTP response body: %v", err)
	}
	return body
}

func closeHTTPBody(t *testing.T, body io.Closer) {
	t.Helper()

	if err := body.Close(); err != nil {
		t.Errorf("close HTTP response body: %v", err)
	}
}

func containsAutomationRun(runs []contract.RunPayload, id string) bool {
	for _, run := range runs {
		if run.ID == id {
			return true
		}
	}
	return false
}

func registerUDSServerShutdownSignal(t *testing.T, server *Server) <-chan struct{} {
	t.Helper()

	server.mu.Lock()
	httpServer := server.httpServer
	server.mu.Unlock()
	if httpServer == nil {
		t.Fatal("UDS HTTP server was not initialized")
	}
	started := make(chan struct{})
	httpServer.RegisterOnShutdown(sync.OnceFunc(func() { close(started) }))
	return started
}

func waitForUDSServerSignal(t *testing.T, signal <-chan struct{}, name string) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 2*time.Second)
	defer cancel()
	select {
	case <-signal:
	case <-ctx.Done():
		t.Fatalf("timed out waiting for %s: %v", name, ctx.Err())
	}
}

const liveSSEJoinTimeout = 2 * time.Second

type liveSSEStreamResult struct {
	err error
}

type liveSSEStream struct {
	cancel  context.CancelFunc
	records <-chan sseRecord
	result  <-chan liveSSEStreamResult
}

func collectLiveSSE(t *testing.T, body io.ReadCloser, want int, timeout time.Duration) []sseRecord {
	t.Helper()

	return collectLiveSSEMatching(
		t,
		body,
		want+1,
		timeout,
		func(records []sseRecord) bool { return len(records) >= want },
		fmt.Sprintf("%d SSE records", want),
	)
}

func collectLiveSSEUntilEvent(t *testing.T, body io.ReadCloser, wantEvent string, timeout time.Duration) []sseRecord {
	t.Helper()

	return collectLiveSSEMatching(
		t,
		body,
		8,
		timeout,
		func(records []sseRecord) bool {
			return len(records) > 0 && records[len(records)-1].Event == wantEvent
		},
		fmt.Sprintf("SSE event %q", wantEvent),
	)
}

func collectLiveSSEMatching(
	t *testing.T,
	body io.ReadCloser,
	buffer int,
	timeout time.Duration,
	done func([]sseRecord) bool,
	want string,
) []sseRecord {
	t.Helper()

	stream := startLiveSSEStream(t.Context(), body, buffer)
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()

	records := make([]sseRecord, 0, buffer)
	var primaryErr error
	var terminalResult *liveSSEStreamResult
	for !done(records) && primaryErr == nil && terminalResult == nil {
		select {
		case record, ok := <-stream.records:
			if !ok {
				continue
			}
			records = append(records, record)
		case result := <-stream.result:
			terminalResult = &result
			for record := range stream.records {
				records = append(records, record)
			}
			if !done(records) {
				primaryErr = fmt.Errorf("live SSE ended after %d records before %s", len(records), want)
			}
		case <-deadline.C:
			primaryErr = fmt.Errorf("timed out waiting for %s; got %d records", want, len(records))
		}
	}

	stream.cancel()
	if terminalResult == nil {
		joinCtx, cancelJoin := context.WithTimeout(context.WithoutCancel(t.Context()), liveSSEJoinTimeout)
		defer cancelJoin()
		select {
		case result := <-stream.result:
			terminalResult = &result
		case <-joinCtx.Done():
			primaryErr = errors.Join(
				primaryErr,
				fmt.Errorf("live SSE reader did not terminate: %w", joinCtx.Err()),
			)
		}
	}
	if terminalResult != nil {
		primaryErr = errors.Join(primaryErr, terminalResult.err)
	}
	if primaryErr != nil {
		t.Fatalf("collect live SSE: %v", primaryErr)
	}
	return records
}

func startLiveSSEStream(ctx context.Context, body io.ReadCloser, buffer int) liveSSEStream {
	streamCtx, cancel := context.WithCancel(ctx)
	recordCh := make(chan sseRecord, buffer)
	resultCh := make(chan liveSSEStreamResult, 1)
	go readLiveSSEStream(streamCtx, body, recordCh, resultCh)
	return liveSSEStream{cancel: cancel, records: recordCh, result: resultCh}
}

func readLiveSSEStream(
	ctx context.Context,
	body io.ReadCloser,
	recordCh chan<- sseRecord,
	resultCh chan<- liveSSEStreamResult,
) {
	defer close(recordCh)

	var closeOnce sync.Once
	var closeErr error
	closeBody := func() {
		closeOnce.Do(func() {
			closeErr = body.Close()
		})
	}
	stopCloseOnCancel := context.AfterFunc(ctx, closeBody)
	emit := func(record sseRecord) bool {
		select {
		case recordCh <- record:
			return true
		case <-ctx.Done():
			return false
		}
	}

	scanner := bufio.NewScanner(body)
	current := sseRecord{}
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if !emit(current) {
				break
			}
			current = sseRecord{}
			continue
		}
		switch {
		case strings.HasPrefix(line, "id: "):
			current.ID = strings.TrimPrefix(line, "id: ")
		case strings.HasPrefix(line, "event: "):
			current.Event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			current.Data = append(current.Data, []byte(strings.TrimPrefix(line, "data: "))...)
		}
	}
	if ctx.Err() == nil && (current.Event != "" || current.ID != "" || len(current.Data) > 0) {
		emit(current)
	}
	scanErr := scanner.Err()
	if ctx.Err() != nil {
		scanErr = nil
	}
	stopCloseOnCancel()
	closeBody()
	resultCh <- liveSSEStreamResult{err: errors.Join(scanErr, closeErr)}
}

func TestUDSScheduledInstanceJob(t *testing.T) {
	t.Run("Should deliver a resource-backed scheduled job through the Unix socket", func(t *testing.T) {
		runtime := newIntegrationRuntime(t)
		const endpoint = "http://unix/api/automation/jobs"
		request := func(method, path, body string, want int, out any) {
			t.Helper()
			r := mustUnixRequest(t, runtime.client, method, endpoint+path, []byte(body), nil)
			if r.StatusCode != want {
				t.Fatalf("%s %s: %d %s", method, path, r.StatusCode, readAndCloseHTTPBody(t, r))
			}
			decodeHTTPJSON(t, r, out)
		}
		var created contract.JobResponse
		request(
			http.MethodPost,
			"",
			`{"scope":"global","name":"digest","target_kind":"agent_instance","agent_name":"coder","schedule":{"mode":"cron","expr":"0 9 * * *","timezone":"America/New_York"},"expires_at":"2031-01-01T00:00:00Z"}`,
			http.StatusCreated,
			&created,
		)
		job := created.Job
		if job.DeliveryMode != "check" || job.Warning != automationpkg.DeliveryModeWarning || job.Schedule == nil ||
			job.Schedule.Timezone != "America/New_York" ||
			job.ExpiresAt == nil ||
			job.RespectQuietWindow == nil ||
			!*job.RespectQuietWindow {
			t.Fatalf("create: %+v", job)
		}
		instance, _, err := runtime.registry.Instances().
			AdmitCreate(t.Context(), agentinstance.Instance{ProfileID: job.ProfileID, AgentName: job.AgentName, PermissionCeiling: "{}", CreatedByKind: "human"}, 10)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := runtime.registry.DB().
			ExecContext(t.Context(), "UPDATE agent_instances SET state='active' WHERE id=?", instance.ID); err != nil {
			t.Fatal(err)
		}
		var updated contract.JobResponse
		request(
			http.MethodPatch,
			"/"+job.ID,
			`{"delivery_mode":"act","prompt":"Write the report."}`,
			http.StatusOK,
			&updated,
		)
		if updated.Job.DeliveryMode != "act" || updated.Job.JobAuthorPayload == nil ||
			updated.Job.AuthoredBy != "operator" || updated.Job.Warning != "" {
			t.Fatalf("Act: %+v", updated.Job)
		}
		request(
			http.MethodPatch,
			"/"+job.ID,
			`{"delivery_mode":"report_always","respect_quiet_window":false}`,
			http.StatusOK,
			&updated,
		)
		var list contract.JobsResponse
		request(http.MethodGet, "?target=agent_instance&agent_name=coder&limit=1", "", http.StatusOK, &list)
		if list.Page.Total != 1 || len(list.Jobs) != 1 || list.Jobs[0].DeliveryMode != "report_always" ||
			list.Jobs[0].ID != job.ID {
			t.Fatalf("list: %+v", list)
		}
		var result contract.RunResponse
		request(http.MethodPost, "/"+job.ID+"/trigger?wait=true", "", http.StatusOK, &result)
		event, err := runtime.registry.Instances().
			PendingScheduledEvent(t.Context(), instance.ID, true, false, time.Now())
		if err != nil || event == nil || event.Fact.RunID != result.Run.ID || event.Fact.JobID != job.ID {
			t.Fatalf("delivery: %+v %v", event, err)
		}
	})
}

func TestUDSToolTranscriptParity(t *testing.T) {
	t.Parallel()
	runtime := newIntegrationRuntime(t)
	client, err := sdk.New(
		t.Context(),
		sdk.WithBaseURL("http://unix"),
		sdk.WithHTTPClient(runtime.client),
		sdk.WithToken(""),
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, global := range []bool{false, true} {
		request := map[string]any{"agent_name": "coder"}
		if global {
			request["scope"] = "user"
		} else {
			request["workspace_path"] = runtime.workspace
		}
		created := createIntegrationSessionPayloadFromRequest(t, runtime, request)
		base := sessionAPIPath(created.WorkspaceID, created.ID, "")
		if global {
			base = "http://unix/api/sessions/" + created.ID
		}
		for _, msg := range []string{"__start_remote__", "__finish_remote__"} {
			// Workspace-free sessions expose the read routes only.
			if global {
				events, promptErr := runtime.manager.Prompt(t.Context(), created.ID, msg)
				collectIntegrationPromptEvents(t, mustIntegrationPrompt(t, events, promptErr), 5*time.Second)
				if err := runtime.manager.WaitForPromptDrains(t.Context()); err != nil {
					t.Fatal(err)
				}
				continue
			}
			resp := mustUnixRequest(
				t,
				runtime.client,
				http.MethodPost,
				base+"/prompt",
				integrationPromptJSON(t, msg),
				nil,
			)
			body := string(readAndCloseHTTPBody(t, resp))
			if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"canonicalToolId":"mcp__demo__find"`) {
				t.Fatalf("prompt = %s", body)
			}
			if err := runtime.manager.WaitForPromptDrains(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		var page *sdk.SessionTranscriptResponse
		if global {
			page, err = client.GetGlobalSessionTranscript(
				t.Context(),
				sdk.GetGlobalSessionTranscriptParams{SessionID: created.ID},
			)
		} else {
			page, err = client.GetSessionTranscript(
				t.Context(),
				sdk.GetSessionTranscriptParams{WorkspaceID: created.WorkspaceID, SessionID: created.ID},
			)
		}
		if err != nil {
			t.Fatal(err)
		}
		var tool sdk.UIMessagePart
		for _, entry := range page.Entries {
			if entry.StartSequence == 0 {
				t.Fatal("missing start_sequence")
			}
			for _, part := range entry.Message.Parts {
				if part.ToolCallID == "remote" {
					tool = part
				}
			}
		}
		if tool.ToolOutcome != "completed" || tool.MCPServer != "demo" || tool.MCPTool != "find" ||
			!strings.Contains(string(tool.Input), `"Arguments"`) ||
			!strings.Contains(string(tool.Output), `"raw_output":{"ok":true}`) {
			t.Fatalf("non-hosted projection = %#v", tool)
		}
		for _, route := range []string{"/events?type=tool_result&limit=1", "/history?limit=1"} {
			resp := mustUnixRequest(t, runtime.client, http.MethodGet, base+route, nil, nil)
			body := string(readAndCloseHTTPBody(t, resp))
			if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"canonical_tool_id":"mcp__demo__find"`) {
				t.Fatalf("%s = %s", route, body)
			}
		}
	}
}
