package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/listcursor"

	compozyconfig "github.com/compozy/compozy/internal/config"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cmdpalette"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/terminal"
	toolspkg "github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type workspaceResolveServiceStub struct {
	resolve func(context.Context, string) (workspacepkg.ResolvedWorkspace, error)
}

func (s workspaceResolveServiceStub) Register(
	context.Context,
	workspacepkg.RegisterOptions,
) (workspacepkg.Workspace, error) {
	return workspacepkg.Workspace{}, workspacepkg.ErrWorkspaceNotFound
}

func (s workspaceResolveServiceStub) Unregister(context.Context, string) error {
	return workspacepkg.ErrWorkspaceNotFound
}

func (s workspaceResolveServiceStub) Update(context.Context, string, workspacepkg.UpdateOptions) error {
	return workspacepkg.ErrWorkspaceNotFound
}

func (s workspaceResolveServiceStub) List(context.Context) ([]workspacepkg.Workspace, error) {
	return nil, nil
}

func (s workspaceResolveServiceStub) Get(context.Context, string) (workspacepkg.Workspace, error) {
	return workspacepkg.Workspace{}, workspacepkg.ErrWorkspaceNotFound
}

func (s workspaceResolveServiceStub) ResolveRegistration(
	ctx context.Context,
	ref string,
) (workspacepkg.Workspace, error) {
	resolved, err := s.Resolve(ctx, ref)
	return resolved.Workspace, err
}

func (s workspaceResolveServiceStub) Resolve(ctx context.Context, ref string) (workspacepkg.ResolvedWorkspace, error) {
	if s.resolve == nil {
		return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
	}
	return s.resolve(ctx, ref)
}

func (s workspaceResolveServiceStub) ResolveOrRegister(
	context.Context,
	string,
) (workspacepkg.ResolvedWorkspace, error) {
	return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
}

func TestCreateAgentDefinitionPath(t *testing.T) {
	t.Parallel()

	t.Run("Should return workspace root missing for empty resolved roots", func(t *testing.T) {
		t.Parallel()

		handlers := &BaseHandlers{
			TransportName: "api-core-test",
			Workspaces: workspaceResolveServiceStub{
				resolve: func(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
					return workspacepkg.ResolvedWorkspace{
						ID:          "ws-empty-root",
						Name:        "alpha",
						RootDir:     "",
						WorkspaceID: "ws-empty-root",
					}, nil
				},
			},
		}

		_, err := handlers.createAgentDefinitionPath(t.Context(), contract.CreateAgentRequest{
			Scope:     contract.AgentCreateScopeWorkspace,
			Workspace: "alpha",
			Agent: contract.CreateAgentPayload{
				Name: "operator",
			},
		})
		if !errors.Is(err, workspacepkg.ErrWorkspaceRootMissing) {
			t.Fatalf("createAgentDefinitionPath() error = %v, want ErrWorkspaceRootMissing", err)
		}
	})
}

func (s workspaceResolveServiceStub) SetArchived(context.Context, string, bool) (workspacepkg.Workspace, error) {
	return workspacepkg.Workspace{}, workspacepkg.ErrWorkspaceNotFound
}

func TestAgentIdentityPreservation(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve omitted fields and unchanged future appearance on PUT", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "AGENT.md")
		raw := []byte(
			"---\nname: triage\ndisplay_name: Triage Lead\ndescription: Watches issues\nkind: always_on\nappearance:\n  version: 99\n  future: true\n---\nTriage issues.\n",
		)
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		a, err := compozyconfig.LoadAgentDefFile(path)
		if err != nil {
			t.Fatal(err)
		}
		p := contract.CreateAgentPayload{Name: a.Name, Prompt: a.Prompt}
		draft, err := updateAgentDraft(p, a)
		if err != nil {
			t.Fatal(err)
		}
		if draft.DisplayName != a.DisplayName || draft.Description != a.Description || draft.Kind != a.Kind ||
			!compozyconfig.EqualAgentAppearance(draft.Appearance, a.Appearance) {
			t.Fatalf("identity lost: %#v", draft)
		}
		p.Kind = "on_demand"
		if _, err := updateAgentDraft(p, a); !errors.Is(err, compozyconfig.ErrAgentKindImmutable) {
			t.Fatalf("kind: %v", err)
		}
		clone, err := duplicateAgentDraft(a, contract.DuplicateAgentRequest{Name: "triage-lite", Kind: "on_demand"})
		if err != nil || clone.Kind != "on_demand" || clone.DisplayName != "Triage Lead copy" {
			t.Fatalf("duplicate: %#v %v", clone, err)
		}
	})
	t.Run("Should group identical digests and retain distinct definitions", func(t *testing.T) {
		t.Parallel()
		rows := []contract.AgentCatalogItemPayload{
			{Agent: contract.AgentPayload{Name: "triage", DefinitionDigest: "one", WorkspaceID: "a"}},
			{Agent: contract.AgentPayload{Name: "triage", DefinitionDigest: "one", WorkspaceID: "b"}},
			{Agent: contract.AgentPayload{Name: "triage", DefinitionDigest: "two", WorkspaceID: "c"}},
		}
		grouped := groupedAgentRows(rows)
		if len(grouped) != 2 || len(grouped[0].Scopes) != 2 {
			t.Fatalf("grouped: %#v", grouped)
		}
	})
}

func TestAgentIdentityGroupedPaging(t *testing.T) {
	t.Parallel()
	t.Run("Should page five hundred grouped definitions without dropping scopes", func(t *testing.T) {
		t.Parallel()
		rows := make([]contract.AgentCatalogItemPayload, 0, 1000)
		for i := range 500 {
			for _, scope := range []string{"a", "b"} {
				rows = append(
					rows,
					contract.AgentCatalogItemPayload{
						Agent: contract.AgentPayload{
							Name:             fmt.Sprintf("agent-%03d", i),
							DefinitionDigest: "digest",
							WorkspaceID:      scope,
						},
					},
				)
			}
		}
		grouped := groupedAgentRows(rows)
		seen := make(map[string]bool)
		paging := aggregateAgentPaging{fingerprint: "identity-paging", limit: 50}
		for {
			response := contract.AgentCatalogResponse{
				Agents: append([]contract.AgentCatalogItemPayload(nil), grouped...),
			}
			if err := paging.finish(&response); err != nil {
				t.Fatal(err)
			}
			if response.Page.Total != 500 {
				t.Fatalf("total=%d", response.Page.Total)
			}
			for _, row := range response.Agents {
				if seen[row.Agent.Name] || len(row.Scopes) != 2 {
					t.Fatalf("invalid page row: %#v", row)
				}
				seen[row.Agent.Name] = true
			}
			if !response.Page.HasMore {
				break
			}
			paging.cursor = response.Page.NextCursor
			after, err := listcursor.Decode[aggregateAgentPosition](
				paging.cursor,
				1,
				"agents_aggregate",
				paging.fingerprint,
				listcursor.DefaultMaxEncodedSize,
			)
			if err != nil {
				t.Fatal(err)
			}
			paging.after = after
		}
		if len(seen) != 500 {
			t.Fatalf("visited %d agents", len(seen))
		}
	})
}

func TestAgentPermissionPolicyAuthoringBoundary(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, field, code string }{
		{"Should refuse an agent approval authority grant", `"session_approval":"workspace"`, "session_approval_operator_only"},
		{"Should refuse an agent permission rule", `"permission_rules":[{"kind":"edit","decision":"allow"}]`, "permission_rules_operator_only"},
		{"Should refuse clearing rules through an agent write", `"permission_rules":[]`, "permission_rules_operator_only"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := &BaseHandlers{}
			engine := gin.New()
			engine.POST("/agents", h.CreateAgent)
			engine.PUT("/agents/:name", h.UpdateAgent)
			for _, method := range []string{http.MethodPost, http.MethodPut} {
				target := "/agents"
				if method == http.MethodPut {
					target += "/policy-agent"
				}
				body := `{"scope":"global","expected_digest":"test","agent":{"name":"policy-agent","prompt":"Assist.",` + tc.field + `}}`
				if method == http.MethodPost {
					body = strings.ReplaceAll(body, `"expected_digest":"test",`, "")
				} else {
					body = strings.ReplaceAll(body, `"scope":"global",`, "")
				}
				request := httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
				request.Header.Set("Content-Type", "application/json")
				request.Header.Set(agentidentity.HeaderSessionID, "caller")
				response := httptest.NewRecorder()
				engine.ServeHTTP(response, request)
				var payload contract.ErrorPayload
				if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
					t.Fatal(err)
				}
				if response.Code != http.StatusForbidden || payload.Code != tc.code {
					t.Fatalf("method=%s status=%d body=%s", method, response.Code, response.Body.String())
				}
			}
		})
	}
}

// Invariant: only a controller device that reaches this daemon through its remote bridge owns a
// panel view without a client attachment. A local caller or a hosted browser never gets that owner.
func TestRemoteDeviceViewOwner(t *testing.T) {
	t.Parallel()
	t.Run("Should map only a bridged controller device to the remote device owner", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name      string
			principal remotehost.Principal
			remote    bool
			want      cmdpalette.ViewSessionOwner
			bridged   bool
		}{
			{name: "local caller", principal: remotehost.Principal{DeviceID: "device-a"}},
			{
				name:      "hosted browser",
				principal: remotehost.Principal{DeviceID: "device-a", Browser: true},
				remote:    true,
			},
			{name: "blank device", principal: remotehost.Principal{DeviceID: " "}, remote: true},
			{
				name:      "controller device",
				principal: remotehost.Principal{DeviceID: "device-a"},
				remote:    true,
				want:      cmdpalette.RemoteDeviceViewOwner("device-a"),
				bridged:   true,
			},
		}
		for _, tc := range cases {
			owner, bridged := remoteDeviceViewOwner(tc.principal, tc.remote)
			if owner != tc.want || bridged != tc.bridged {
				t.Fatalf("%s: owner = %+v, %v; want %+v, %v", tc.name, owner, bridged, tc.want, tc.bridged)
			}
		}
	})
}

type remoteComputerStub struct {
	ComputersService
	roundTrip func(*http.Request) (*http.Response, error)
}

func (s remoteComputerStub) RoundTrip(
	_ context.Context, _ remoteproto.ComputerID, req *http.Request,
) (*http.Response, error) {
	return s.roundTrip(req)
}

type bridgedUploadWriter struct {
	*httptest.ResponseRecorder
	moved int
}

func (r *bridgedUploadWriter) SetReadDeadline(time.Time) error {
	r.moved++
	return nil
}

// Invariant: a bridged response has each browser policy once. A browser ignores a policy that it finds twice.
func TestBridgedResponseBrowserPolicy(t *testing.T) {
	t.Parallel()
	policy := http.Header{
		"X-Frame-Options": {
			"DENY",
		},
		"X-Content-Type-Options":       {"nosniff"},
		"Cross-Origin-Resource-Policy": {"same-origin"},
	}
	handlers := &BaseHandlers{Computers: remoteComputerStub{
		roundTrip: func(*http.Request) (*http.Response, error) {
			header := policy.Clone()
			header.Set("Content-Type", "image/png")
			return &http.Response{StatusCode: http.StatusOK, Header: header, Body: http.NoBody}, nil
		},
	}}
	for _, local := range []http.Header{policy, {}} {
		router := gin.New()
		router.Use(func(c *gin.Context) {
			for name := range local {
				c.Header(name, local.Get(name))
			}
		})
		router.Any(ComputerBridgeRoute, handlers.BridgeComputer)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequestWithContext(
			t.Context(), http.MethodGet, "/c/cmp_fixture/api/sessions", http.NoBody,
		))
		if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "image/png" {
			t.Fatalf("bridged response = %d %v", response.Code, response.Header())
		}
		for name := range policy {
			if got := response.Header().Values(name); len(got) != 1 || got[0] != policy.Get(name) {
				t.Errorf("%s with local policy %v = %q, want one %q", name, local, got, policy.Get(name))
			}
		}
	}
}

// Invariant: a request body for another computer can take as long as its bytes keep coming, and the limit
// for its reads never ends the response.
func TestBridgedUploadLimit(t *testing.T) {
	t.Parallel()
	t.Run("Should deliver bytes that arrive after the read limit of the local server", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		reading := make(chan struct{})
		handlers := &BaseHandlers{Computers: remoteComputerStub{
			roundTrip: func(req *http.Request) (*http.Response, error) {
				close(reading)
				body, err := io.ReadAll(req.Body)
				if err != nil {
					return nil, errors.Join(computers.ErrRequestFailed, err)
				}
				return &http.Response{
					StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(body)),
				}, nil
			},
		}}
		router := gin.New()
		router.Any(ComputerBridgeRoute, handlers.BridgeComputer)
		server := httptest.NewUnstartedServer(router)
		// The limit for the complete request ends before the handler can read the first byte.
		server.Config.ReadTimeout = time.Nanosecond
		server.Config.ReadHeaderTimeout = time.Minute
		server.Config.IdleTimeout = time.Minute
		server.Start()
		t.Cleanup(server.Close)

		source, upload := io.Pipe()
		sent := make(chan error, 1)
		go func() {
			select {
			case <-reading:
			case <-ctx.Done():
			}
			_, err := io.WriteString(upload, "late bytes")
			sent <- errors.Join(err, upload.Close())
		}()
		request, err := http.NewRequestWithContext(
			ctx, http.MethodPost, server.URL+"/c/cmp_fixture/api/uploads", source,
		)
		if err != nil {
			t.Fatal(err)
		}
		response, err := server.Client().Do(request)
		if err != nil {
			t.Fatalf("upload error = %v", err)
		}
		defer response.Body.Close()
		if body, err := io.ReadAll(response.Body); err != nil || response.StatusCode != http.StatusOK ||
			string(body) != "late bytes" {
			t.Fatalf("upload = HTTP %d %q, %v; want the late bytes", response.StatusCode, body, err)
		}
		if err := <-sent; err != nil {
			t.Fatalf("send the late bytes: %v", err)
		}
	})

	t.Run("Should end an upload that stops", func(t *testing.T) {
		t.Parallel()
		ended := make(chan error, 1)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			_, err := io.Copy(io.Discard, &idleReadBody{
				ReadCloser: req.Body, controller: http.NewResponseController(w), idle: time.Millisecond,
			})
			ended <- err
		}))
		t.Cleanup(server.Close)
		source, upload := io.Pipe()
		t.Cleanup(func() {
			if err := upload.Close(); err != nil {
				t.Errorf("close the upload: %v", err)
			}
		})
		request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL, source)
		if err != nil {
			t.Fatal(err)
		}
		// The server can close the connection before its answer, so only the read result counts.
		if response, err := server.Client().Do(request); err == nil {
			defer response.Body.Close()
		}
		if err := <-ended; !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("stopped upload error = %v, want %v", err, os.ErrDeadlineExceeded)
		}
	})

	t.Run("Should not move the deadline after the last byte or after the close", func(t *testing.T) {
		t.Parallel()
		for name, end := range map[string]func(io.ReadCloser) error{
			"last byte": func(body io.ReadCloser) error { _, err := io.ReadAll(body); return err },
			"close":     func(body io.ReadCloser) error { return body.Close() },
		} {
			writer := &bridgedUploadWriter{ResponseRecorder: httptest.NewRecorder()}
			body := &idleReadBody{
				ReadCloser: io.NopCloser(strings.NewReader("upload")),
				controller: http.NewResponseController(writer), idle: time.Minute,
			}
			if _, err := body.Read(make([]byte, 1)); err != nil || writer.moved != 1 {
				t.Fatalf("%s: first read moved the deadline %d times, error %v; want one", name, writer.moved, err)
			}
			if err := end(body); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			moved := writer.moved
			if _, err := body.Read(make([]byte, 1)); err != nil && !errors.Is(err, io.EOF) {
				t.Fatalf("%s: later read error = %v", name, err)
			}
			if writer.moved != moved {
				t.Fatalf("%s: a later read moved the deadline of the connection", name)
			}
		}
	})
}

type reachWorkspaceStub struct{ workspaceResolveServiceStub }

func (reachWorkspaceStub) Get(_ context.Context, ref string) (workspacepkg.Workspace, error) {
	return workspacepkg.Workspace{ID: "resolved-" + ref}, nil
}

func TestAgentToolDestination(t *testing.T) {
	t.Parallel()
	for _, field := range []string{"workspace", "profile", "workspace_id"} {
		t.Run("Should refuse an outer "+field+" even when empty [UT-021]", func(t *testing.T) {
			t.Parallel()
			var e invokeEnvelope
			if err := json.Unmarshal([]byte(`{"`+field+`":null,"remote_caller":{},"input":{}}`), &e); err != nil {
				t.Fatal(err)
			}
			if _, outer := e.overrides(nil); !outer {
				t.Fatal("null selector was ignored")
			}
			if _, outer := (invokeEnvelope{}).overrides(map[string][]string{field: {""}}); !outer {
				t.Fatal("empty query selector was ignored")
			}
		})
	}
	for _, tc := range []struct{ name, input, workspace, profile string }{
		{"resolve a named workspace", `{"workspace":"lab"}`, "resolved-lab", store.DefaultProfileID},
		{"match the project owner", `{"workspace":"lab","session_id":"other","profile":"b"}`, "resolved-lab", "profile-b"},
		{"bind session owner", `{"session_id":"other"}`, "resolved-lab", "profile-b"},
		{"resolve User scope", `{"session_id":"user","workspace":"@user"}`, "", "profile-b"},
		{"infer User scope", `{"session_id":"user"}`, "", "profile-b"},
		{"hide a project mismatch", `{"workspace":"elsewhere","session_id":"other"}`, "", ""},
		{"hide a User mismatch", `{"workspace":"@user","session_id":"other"}`, "", ""},
		{"hide a profile mismatch", `{"workspace":"@user","session_id":"user","profile":"default"}`, "", ""},
		{"hide missing sessions", `{"session_id":"secret"}`, "", ""},
	} {
		t.Run("Should "+tc.name+" [UT-021]", func(t *testing.T) {
			t.Parallel()
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", http.NoBody)
			h := BaseHandlers{
				Workspaces: reachWorkspaceStub{},
				Profiles:   ownerTerminalProfileService{},
				Sessions: sessionManagerStub{status: func(_ context.Context, id string) (*session.Info, error) {
					switch id {
					case "other":
						return &session.Info{ID: id, WorkspaceID: "resolved-lab", ProfileID: "profile-b"}, nil
					case "user":
						return &session.Info{ID: id, ProfileID: "profile-b"}, nil
					}
					return nil, session.ErrSessionNotFound
				}},
			}
			scope := toolspkg.Scope{Operator: true}
			ok := h.bindAgentDestination(
				c,
				&scope,
				toolspkg.CallRequest{ToolID: toolspkg.ToolIDSessionPrompt, Input: json.RawMessage(tc.input)},
				&toolspkg.RemoteCaller{SessionID: "remote"},
			)
			if !ok {
				var payload contract.ErrorPayload
				if w.Code != http.StatusNotFound || json.Unmarshal(w.Body.Bytes(), &payload) != nil ||
					payload.Code != remoteResourceNotFoundCode || payload.Error != "Resource not found." {
					t.Fatalf("response=%d %s", w.Code, w.Body.String())
				}
			}
			if ok != (tc.profile != "") || scope.WorkspaceID != tc.workspace || scope.HumanOperator() ||
				(ok && scope.ProfileID != tc.profile) {
				t.Fatalf("scope=%+v response=%d %s", scope, w.Code, w.Body.String())
			}
		})
	}
}

type reachTerminalStub struct{ TerminalProvider }

func (reachTerminalStub) TerminalDestination(id terminal.ID) (terminal.Destination, bool) {
	return terminal.Destination{WorkspaceID: "owner", ProfileID: "profile-b"}, id == "term"
}

func (reachTerminalStub) PollMonitor(
	_ context.Context, owner terminal.Destination, id terminal.ID, _ int, _ string,
) (*terminal.WaitResult, error) {
	if owner.ProfileID != "profile-b" || owner.WorkspaceID != "owner" || id != "term" {
		return nil, terminal.ErrNotFound
	}
	return &terminal.WaitResult{Reason: monitor.ReasonMatch, Screen: "ready"}, nil
}

func TestAgentTerminalDestination(t *testing.T) {
	t.Parallel()
	t.Run("Should bind the first remote monitor read and reject a different profile [UT-012]", func(t *testing.T) {
		t.Parallel()
		target := monitor.TerminalCondition{ID: "term", Pattern: "ready"}
		first := readTerminalState(t.Context(), reachTerminalStub{}, target)
		if first.ProfileID != "profile-b" || first.WorkspaceID != "owner" || first.Output != "ready" {
			t.Fatalf("first read = %+v", first)
		}
		target.WorkspaceID, target.ProfileID = first.WorkspaceID, "other"
		next := readTerminalState(t.Context(), reachTerminalStub{}, target)
		if next.Reason != monitor.ReasonTerminalFailed || next.Output != "" {
			t.Fatalf("mismatched read = %+v", next)
		}
	})
	for _, id := range []toolspkg.ToolID{toolspkg.ToolIDTerminalOpen, toolspkg.ToolIDTerminalExec, toolspkg.ToolIDTerminalList,
		toolspkg.ToolIDTerminalRead, toolspkg.ToolIDTerminalWrite, toolspkg.ToolIDTerminalWait, toolspkg.ToolIDTerminalSignal, toolspkg.ToolIDTerminalClose, toolspkg.ToolIDTerminalRequestInput,
		toolspkg.ToolIDTerminalRunAgain} {
		t.Run("Should resolve a remote workspace for "+id.String()+" [UT-021]", func(t *testing.T) {
			t.Parallel()
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", http.NoBody)
			h := BaseHandlers{Terminal: reachTerminalStub{}}
			scope := toolspkg.Scope{Operator: true, WorkspaceID: "source"}
			accepted := h.bindAgentDestination(
				c,
				&scope,
				toolspkg.CallRequest{ToolID: id, Input: json.RawMessage(`{"terminal_id":"term"}`)},
				&toolspkg.RemoteCaller{SessionID: "sender"},
			)
			switch id {
			case toolspkg.ToolIDTerminalOpen, toolspkg.ToolIDTerminalExec, toolspkg.ToolIDTerminalList:
				if accepted || w.Code != http.StatusBadRequest {
					t.Fatalf("missing workspace accepted=%v status=%d", accepted, w.Code)
				}
			default:
				if !accepted || scope.WorkspaceID != "owner" || scope.ProfileID != "profile-b" {
					t.Fatalf("accepted=%v scope=%+v", accepted, scope)
				}
			}
		})
	}
}

type reachDeriveStub struct {
	sessionManagerStub
	kind store.LineageKind
}

func (s *reachDeriveStub) RemoteDeriveOwner(
	ctx context.Context, id, key string, kind store.LineageKind,
) (string, string, error) {
	caller := session.ActingRemoteCaller(ctx)
	if caller == nil || caller.SenderKey() != "cmp:studio/sender" || kind != s.kind || id != "gone" || key != "retry" {
		return "", "", session.ErrSessionNotFound
	}
	return "owner", "profile-b", nil
}

func TestAgentDeriveDestination(t *testing.T) {
	t.Parallel()
	for id, kind := range map[toolspkg.ToolID]store.LineageKind{
		toolspkg.ToolIDSessionContinue: store.LineageKindContinue,
		toolspkg.ToolIDSessionFork:     store.LineageKindFork,
	} {
		t.Run("Should bind the sender's receipt for "+id.String()+" [UT-021]", func(t *testing.T) {
			t.Parallel()
			h := BaseHandlers{Sessions: &reachDeriveStub{kind: kind}}
			for _, computer := range []string{"studio", "other"} {
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", http.NoBody)
				scope := toolspkg.Scope{Operator: true}
				call := toolspkg.CallRequest{
					ToolID: id,
					Input:  json.RawMessage(`{"session_id":"gone","idempotency_key":"retry"}`),
				}
				ok := h.bindAgentDestination(
					c,
					&scope,
					call,
					&toolspkg.RemoteCaller{ComputerID: computer, SessionID: "sender"},
				)
				if computer == "studio" {
					if !ok || scope.WorkspaceID != "owner" || scope.ProfileID != "profile-b" {
						t.Fatalf("owner = %+v, accepted=%v", scope, ok)
					}
				} else if ok || w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), remoteResourceNotFoundCode) {
					t.Fatalf("foreign sender = %d %s", w.Code, w.Body.String())
				}
			}
		})
	}
}
