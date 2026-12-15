//go:build integration

package core_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/cmdpalette"
	protocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionpanel"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/gin-gonic/gin"
)

const panelFixturePath = "/api/workspaces/alpha/sessions/lead/panels"
const panelFixtureID = "/ext.swarm.main"

func TestSessionPanelTransport(t *testing.T) {
	t.Parallel()
	t.Run("Should authorize the bound action before replay [IT-010]", func(t *testing.T) {
		t.Parallel()
		fixture := &panelTransportFixture{operatorOnly: true}
		engine := panelTransportEngine(t, fixture)
		path := panelFixturePath + panelFixtureID
		read := panelTransportRequest(t, engine, http.MethodGet, path, "")
		requirePanelResponse(t, read, http.StatusOK, "revision")
		var panel sessionpanel.PanelReadResponse
		if err := json.Unmarshal(read.Body.Bytes(), &panel); err != nil {
			t.Fatal(err)
		}
		body := `{"revision":"` + panel.Revision + `","action_id":"pause","confirmed":true,"idempotency_key":"once"}`
		for _, managed := range []bool{true, false, true, false} {
			request := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				path+"/actions",
				strings.NewReader(body),
			)
			request.Header.Set("Content-Type", "application/json")
			if managed {
				request.Header.Set(agentidentity.HeaderSessionID, "member")
				request.Header.Set(agentidentity.HeaderAgent, "worker")
			}
			response := httptest.NewRecorder()
			engine.ServeHTTP(response, request)
			if managed {
				requirePanelResponse(t, response, http.StatusForbidden, "tool_denied")
			} else {
				requirePanelResponse(t, response, http.StatusOK, "paused")
			}
		}
		if fixture.actionCalls != 1 || !fixture.operator.LocalOperator || fixture.operator.SessionID != "lead" {
			t.Fatalf("action calls = %d, actor = %+v", fixture.actionCalls, fixture.operator)
		}
	})

	t.Run("Should open an attached panel with daemon-stamped context [IT-017]", func(t *testing.T) {
		t.Parallel()
		fixture := &panelTransportFixture{}
		engine := panelTransportEngine(t, fixture)
		for _, body := range []string{`{}`, `{"attachment_token":"wrong"}`} {
			response := panelTransportRequest(t, engine, http.MethodPost, panelFixturePath+panelFixtureID+"/open", body)
			requirePanelResponse(t, response, http.StatusUnauthorized, "attachment_token_invalid")
		}
		response := panelTransportRequest(t, engine, http.MethodPost,
			strings.Replace(panelFixturePath, "/lead/", "/foreign/", 1)+panelFixtureID+"/open",
			`{"attachment_token":"transport-test-token"}`)
		requirePanelResponse(t, response, http.StatusNotFound, "session_not_found")

		response = panelTransportRequest(t, engine, http.MethodPost, panelFixturePath+panelFixtureID+"/open",
			`{"attachment_token":"transport-test-token","args":{"session":{"id":"foreign"}},
				"protocol_version":1,"capabilities":["resync","collection"],"blocks":["header"]}`)
		requirePanelResponse(t, response, http.StatusCreated, "first_frame")
		var opened sessionpanel.PanelOpenResponse
		if err := json.Unmarshal(response.Body.Bytes(), &opened); err != nil {
			t.Fatal(err)
		}
		req := fixture.open
		if req.Session == nil || req.Session.ID != "lead" || req.Session.Workspace != "workspace-canonical" ||
			req.Session.Annotation.Key != "group" || req.Args != nil || req.Host == nil || len(req.Host.Blocks) != 1 {
			t.Fatalf("provider open = %+v", req)
		}
		if opened.ViewSession == "" || opened.StreamToken == "" || opened.Revision == "" ||
			opened.Revision != opened.FirstFrame.Revision || opened.FirstFrame.Payload.Panel == nil {
			t.Fatalf("open response = %+v", opened)
		}
		response = panelTransportRequest(t, engine, http.MethodPost, "/api/cmd-palette/views/ext.notes.browser/open",
			`{"workspace":"alpha"}`)
		requirePanelResponse(t, response, http.StatusOK, "stream_token")
		if fixture.open.Session != nil {
			t.Fatalf("palette open has a session %+v", fixture.open.Session)
		}
	})

	t.Run("Should authorize the desktop partition and keep the session data workspace [IT-017]", func(t *testing.T) {
		t.Parallel()
		fixture := &panelTransportFixture{attachmentWorkspace: "global"}
		engine := panelTransportEngine(t, fixture)
		path := panelFixturePath + panelFixtureID + "/open"
		const body = `{"attachment_token":"transport-test-token"}`
		for _, partition := range []string{"", "workspace-canonical", "workspace-foreign"} {
			response := panelTransportRequest(t, engine, http.MethodPost, path, body, partition)
			requirePanelResponse(t, response, http.StatusUnauthorized, "attachment_token_invalid")
		}
		response := panelTransportRequest(t, engine, http.MethodPost, path, body, "global")
		requirePanelResponse(t, response, http.StatusCreated, "first_frame")
		if req := fixture.open; req.Session == nil || req.Session.Workspace != "workspace-canonical" ||
			req.Workspace != "workspace-canonical" {
			t.Fatalf("provider open = %+v, want the session data workspace", req)
		}
	})

	t.Run("Should read scoped session truth and run the confirmed headless binding [IT-018]", func(t *testing.T) {
		t.Parallel()
		fixture := &panelTransportFixture{}
		engine := panelTransportEngine(t, fixture)
		response := panelTransportRequest(t, engine, http.MethodGet, panelFixturePath, "")
		requirePanelResponse(t, response, http.StatusOK, "ext.swarm.main")
		response = panelTransportRequest(t, engine, http.MethodGet, panelFixturePath+panelFixtureID+"?tab=overview", "")
		requirePanelResponse(t, response, http.StatusOK, "Working member")
		var result sessionpanel.PanelReadResponse
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		rows := result.Tree.Blocks[0].Groups[0].Rows
		if result.Revision == "" || !strings.Contains(result.Text, "Working member") ||
			rows[0].Session == nil || !rows[0].Session.Available || rows[0].Session.Provider != "codex" ||
			rows[1].Session == nil || rows[1].Session.Available {
			t.Fatalf("read result = %+v, rows = %+v", result, rows)
		}
		action := panelFixturePath + panelFixtureID + "/actions"
		response = panelTransportRequest(t, engine, http.MethodPost, action,
			`{"revision":"old","action_id":"pause","idempotency_key":"old"}`)
		requirePanelResponse(t, response, http.StatusConflict, "action_stale")
		request := `{"revision":"` + result.Revision + `","action_id":"pause","idempotency_key":"pause"`
		response = panelTransportRequest(t, engine, http.MethodPost, action, request+"}")
		requirePanelResponse(t, response, http.StatusBadRequest, "confirmation_required")
		response = panelTransportRequest(t, engine, http.MethodPost, action, request+`,"confirmed":true}`)
		requirePanelResponse(t, response, http.StatusOK, "paused")
		if !fixture.operator.Operator || fixture.operator.ActorKind != "human" || fixture.operator.SessionID != "lead" {
			t.Fatalf("action caller = %+v", fixture.operator)
		}

		fixture.foreignAction = true
		response = panelTransportRequest(t, engine, http.MethodGet, panelFixturePath+panelFixtureID, "")
		requirePanelResponse(t, response, http.StatusBadRequest, "must be a tool of extension")
		fixture.unavailable = true
		response = panelTransportRequest(t, engine, http.MethodPost, panelFixturePath+panelFixtureID+"/open",
			`{"attachment_token":"transport-test-token"}`)
		requirePanelResponse(t, response, http.StatusServiceUnavailable, "extension_unavailable")
	})
}

func panelTransportRequest(
	t *testing.T, engine *gin.Engine, method, path, body string, attachmentWorkspace ...string,
) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Compozy-Client-Token", "transport-test-token")
	if len(attachmentWorkspace) > 0 && attachmentWorkspace[0] != "" {
		request.Header.Set("X-Compozy-Client-Workspace", attachmentWorkspace[0])
	}
	result := httptest.NewRecorder()
	engine.ServeHTTP(result, request)
	return result
}

func requirePanelResponse(t *testing.T, response *httptest.ResponseRecorder, code int, body string) {
	t.Helper()
	if response.Code != code || !strings.Contains(response.Body.String(), body) {
		t.Fatalf("response = %d %s, want %d containing %q", response.Code, response.Body.String(), code, body)
	}
}

func panelTransportEngine(t *testing.T, fixture *panelTransportFixture) *gin.Engine {
	t.Helper()
	service, err := cmdpalette.NewRegistry(
		[]cmdpalette.ProviderRegistration{{
			Source: cmdpalette.Source{Kind: cmdpalette.SourceKindExtension, Extension: "notes"}, Provider: fixture,
		}},
		fixture, nil, fixture,
		cmdpalette.WithViewProviders([]cmdpalette.ViewProviderRegistration{{
			Descriptor: cmdpalette.ViewDescriptor{
				ID:        "ext.notes.browser",
				Title:     "Notes",
				Kind:      cmdpalette.ViewKindList,
				Program:   true,
				Extension: "notes",
			},
			Provider: fixture,
		}}),
		cmdpalette.WithViewProgramProvider(fixture),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		lens := cmdpalette.ScopedProfileLens(cmdpalette.ProfileLensID(store.DefaultProfileID), "default")
		workspace := cmdpalette.WorkspaceID("workspace-canonical")
		if fixture.attachmentWorkspace != "" {
			workspace = fixture.attachmentWorkspace
		}
		if err := service.CloseClientSessions(
			context.WithoutCancel(t.Context()), lens, workspace, "transport-test-client",
		); err != nil {
			t.Error(err)
		}
	})
	handlers := newCmdPaletteHandlers(service, nil)
	handlers.Sessions = &testutil.StubSessionManager{StatusFn: fixture.status}
	handlers.SessionPanels = sessionpanel.New(
		fixture.status,
		fixture.contributions,
		service.OpenSession,
		fixture,
		nil,
		nil,
	)

	engine := gin.New()
	core.RegisterSessionPanelRoutes(engine.Group("/api/workspaces/:workspace_id/sessions"), handlers)
	engine.POST("/api/cmd-palette/views/:id/open", handlers.OpenCmdPaletteViewSession)
	return engine
}

type panelTransportFixture struct {
	operatorOnly bool
	actionCalls  int
	viewTransportFixture
	toolspkg.Registry
	open                cmdpalette.ViewOpenRequest
	operator            toolspkg.Scope
	unavailable         bool
	foreignAction       bool
	attachmentWorkspace cmdpalette.WorkspaceID
}

func (f *panelTransportFixture) Authorize(
	ctx context.Context, profile cmdpalette.ProfileLens, workspace cmdpalette.WorkspaceID,
	client cmdpalette.ClientID, token string,
) error {
	if f.attachmentWorkspace != "" {
		if workspace != f.attachmentWorkspace {
			return cmdpalette.ErrClientUnauthorized
		}
		workspace = "workspace-canonical"
	}
	return f.viewTransportFixture.Authorize(ctx, profile, workspace, client, token)
}

func (*panelTransportFixture) status(_ context.Context, id string) (*session.Info, error) {
	info := &session.Info{
		ID: id, ProfileID: store.DefaultProfileID, WorkspaceID: "workspace-canonical", Provider: "codex",
		AgentName: "worker", State: session.StateActive,
		Annotation: &store.SessionAnnotation{Namespace: "swarm", Key: "group", Kind: "lead", Name: "lead"},
	}
	switch id {
	case "lead", "member":
		return info, nil
	case "foreign":
		info.WorkspaceID = "workspace-foreign"
		return info, nil
	default:
		return nil, session.ErrSessionNotFound
	}
}

func (f *panelTransportFixture) contributions(string, cmdpalette.ProfileLens) ([]sessionpanel.Contribution, error) {
	return []sessionpanel.Contribution{{
		Extension: "swarm", Healthy: !f.unavailable,
		OperatorOnly: map[string]bool{"ext__swarm__pause": f.operatorOnly},
		Manifest: protocol.SessionPanelManifest{
			ID: "main", Title: "Swarm", Icon: "network", Program: true,
			Source: protocol.PanelSource{Tool: "ext__swarm__read"},
			Activation: &protocol.PanelActivation{Annotation: protocol.PanelAnnotationMatch{
				Namespace: "swarm", Kinds: []string{"lead"},
			}},
		},
	}}, nil
}

func (f *panelTransportFixture) OpenProgram(
	ctx context.Context, name string, req cmdpalette.ViewOpenRequest,
) (cmdpalette.ViewFrame, uint64, error) {
	f.open = req
	if req.Session == nil {
		return f.viewTransportFixture.OpenProgram(ctx, name, req)
	}
	return cmdpalette.ViewFrame{
		ViewSession: req.ViewSession, Revision: "initial",
		Payload: &cmdpalette.ViewPayload{View: cmdpalette.ViewContractVersion, Panel: transportPanelTree()},
	}, 1, nil
}

func transportPanelTree() *protocol.Panel {
	return &protocol.Panel{Blocks: []protocol.PanelBlock{{
		Type: "list",
		Groups: []protocol.PanelRowGroup{{Title: "Members", Count: 2, Rows: []protocol.PanelRow{
			{ID: "member", SessionID: "member", Title: "Working member"},
			{ID: "foreign", SessionID: "foreign", Title: "Other member"},
		}}},
		Actions: []protocol.PanelAction{{
			ID: "pause", Label: "Pause", Tool: "ext__swarm__pause",
			Confirm: &protocol.PanelConfirmation{Title: "Pause?", Body: "Pause work", ActionLabel: "Pause"},
		}},
	}}}
}

func (f *panelTransportFixture) Call(
	_ context.Context, scope toolspkg.Scope, req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	switch req.ToolID {
	case "ext__swarm__read":
		tree := transportPanelTree()
		if f.foreignAction {
			tree.Blocks[0].Actions[0].Tool = "ext__foreign__pause"
		}
		wire, err := json.Marshal(protocol.PanelSourceResult{Tree: tree})
		return toolspkg.ToolResult{Structured: wire}, err
	case "ext__swarm__pause":
		f.actionCalls++
		f.operator = scope
		return toolspkg.ToolResult{Structured: json.RawMessage(`{"state":"paused"}`)}, nil
	default:
		return toolspkg.ToolResult{}, errors.New("unexpected tool invocation")
	}
}
