//go:build integration && !windows

package components_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/components"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const (
	fixtureComponentID     = "ext.fixture.issue_card"
	fixtureOpenUIName      = "Ext_Fixture_IssueCard"
	componentLibrarySuffix = "library"
	componentResolveSuffix = "resolve"
)

func TestResolveComponent(t *testing.T) {
	t.Parallel()

	t.Run("Should converge concurrent requests and replay the message snapshot [IT-006]", func(t *testing.T) {
		t.Parallel()
		f := newRenderFixture(t)
		req := f.openUIRequest(t)
		req.FenceIndex = 1
		req.Props = json.RawMessage(`{"id":"ENG-142","status":"slow"}`)
		handler := &core.BaseHandlers{Sessions: transcriptSessions{db: f.db}, SessionComponents: f.service}
		router := gin.New()
		const route = "/api/sessions/"
		router.POST(route+":session_id/components/resolve", handler.ResolveSessionComponent)
		payload, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		resolve := func() (*httptest.ResponseRecorder, contract.ResolveSessionComponentResponse) {
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequestWithContext(
				t.Context(), http.MethodPost, route+fixtureSession+"/components/resolve", bytes.NewReader(payload),
			))
			var body contract.ResolveSessionComponentResponse
			if response.Code == http.StatusOK {
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
					t.Error(err)
				}
			}
			return response, body
		}
		type result struct {
			response *httptest.ResponseRecorder
			record   contract.SessionComponentRecord
		}
		var wg sync.WaitGroup
		var results [10]result
		start := make(chan struct{})
		for i := range results {
			wg.Go(func() {
				<-start
				response, body := resolve()
				results[i] = result{response, body.Record}
			})
		}
		close(start)
		defer wg.Wait()
		claim := decodeComponentRecord(t, f.awaitComponentEvent(t, 1))
		pending, message := transcriptPart(t, f.transcript(t, f.db), claim.BlockID)
		if data := decodeProjectedComponent(t, pending); data.Status != store.ComponentPending ||
			data.FenceIndex != req.FenceIndex || data.NodePath != req.NodePath || message.Message.ID != req.EntryKey {
			t.Fatalf("pending placement = %+v in message %s, want %+v", data, message.Message.ID, req)
		}
		wg.Wait()
		want := results[0].record
		for _, got := range results {
			if got.response.Code != http.StatusOK {
				t.Fatalf("resolve = %d, body %s", got.response.Code, got.response.Body.String())
			}
			if got.record.BlockID == "" || got.record.Status != store.ComponentOK ||
				!reflect.DeepEqual(got.record, want) {
				t.Fatalf("resolve = %+v, want the same finalized block %+v", got.record, want)
			}
		}
		if count, events := f.renderCount(t), f.events(t); count != 1 || len(events) != 2 {
			t.Fatalf("got %d renders and %d events, want one render and two events", count, len(events))
		}
		stored, err := f.db.ComponentBlock(t.Context(), want.BlockID)
		if err != nil || stored.Status != store.ComponentOK {
			t.Fatalf("stored snapshot = %+v, error %v", stored, err)
		}
		part, entry := transcriptPart(t, f.transcript(t, f.db), claim.BlockID)
		if data := decodeProjectedComponent(t, part); data.Status != store.ComponentOK ||
			part.ID != stored.BlockID || entry.StartSequence != message.StartSequence ||
			entry.Message.ID != req.EntryKey || stored.OpenUIName != fixtureOpenUIName {
			t.Fatalf("resolved placement = %+v in message %s, stored snapshot = %+v", data, entry.Message.ID, stored)
		}

		if err := f.registry.SetEnabledForProfile("fixture", store.DefaultProfileID, false); err != nil {
			t.Fatal(err)
		}
		response, replayed := resolve()
		if response.Code != http.StatusOK || !reflect.DeepEqual(replayed.Record, want) || f.renderCount(t) != 1 {
			t.Fatalf("resolve after disable = %d, body %s", response.Code, response.Body.String())
		}
	})

	t.Run("Should reject the 21st distinct resolve for a message [IT-007]", func(t *testing.T) {
		t.Parallel()
		f := newRenderFixture(t)
		req := f.openUIRequest(t)
		for i := range store.MaxAgentComponentsPerEntry {
			req.NodePath = fmt.Sprintf("root/%d", i)
			record, err := f.resolveOpenUI(req)
			if err != nil || record.Status != store.ComponentOK {
				t.Fatalf("resolve(%d) = %+v, %v", i, record, err)
			}
		}
		req.FenceIndex++
		if _, err := f.resolveOpenUI(req); !errors.Is(err, store.ErrComponentResolveLimit) {
			t.Fatalf("new resolve in another fence = %v, want %v", err, store.ErrComponentResolveLimit)
		}
	})

	t.Run("Should enforce the entry limit across concurrent resolves [IT-026]", func(t *testing.T) {
		t.Parallel()
		f := newRenderFixture(t)
		base := f.openUIRequest(t)
		var wg sync.WaitGroup
		const extraRequests = 5
		type result struct {
			record store.ComponentRecord
			err    error
		}
		var results [store.MaxAgentComponentsPerEntry + extraRequests]result
		start := make(chan struct{})
		for i := range results {
			wg.Go(func() {
				req := base
				req.NodePath = fmt.Sprintf("root/%d", i)
				<-start
				record, err := f.resolveOpenUI(req)
				results[i] = result{record, err}
			})
		}
		close(start)
		wg.Wait()
		var admitted, limited int
		for _, got := range results {
			switch {
			case errors.Is(got.err, store.ErrComponentResolveLimit):
				limited++
			case got.err == nil && got.record.Status == store.ComponentOK:
				admitted++
			default:
				t.Fatalf("resolve = %+v, %v", got.record, got.err)
			}
		}
		if admitted != store.MaxAgentComponentsPerEntry || limited != extraRequests || f.renderCount(t) != admitted {
			t.Fatalf("admitted %d, limited %d, rendered %d", admitted, limited, f.renderCount(t))
		}
	})

	t.Run("Should list a disabled component for first view and reject its resolve before claiming", func(t *testing.T) {
		t.Parallel()
		f := newRenderFixture(t)
		req := f.openUIRequest(t)
		invalid := req
		invalid.Props = json.RawMessage(`{"id":1}`)
		if _, err := f.resolveOpenUI(invalid); !errors.Is(err, extensionpkg.ErrComponentPropsInvalid) {
			t.Fatalf("invalid props error = %v", err)
		}
		if err := f.registry.SetEnabledForProfile("fixture", store.DefaultProfileID, false); err != nil {
			t.Fatal(err)
		}
		assertDisabledComponentRoutes(t, f, req)
		if f.renderCount(t) != 0 || len(f.events(t)) != 0 {
			t.Fatal("rejected resolve ran or persisted a render")
		}
		if err := f.registry.SetEnabledForProfile("fixture", store.DefaultProfileID, true); err != nil {
			t.Fatal(err)
		}
		if record, err := f.resolveOpenUI(req); err != nil || record.Status != store.ComponentOK {
			t.Fatalf("resolve after enabling = %+v, %v", record, err)
		}
	})

	t.Run(
		"Should require workspace access for User component routes and reject aggregate resolve [TC-A08 TC-A09]",
		func(t *testing.T) {
			t.Parallel()
			f := newRenderFixture(t)
			input, err := json.Marshal(f.openUIRequest(t))
			if err != nil {
				t.Fatal(err)
			}
			caller := session.Info{
				ID: "sess_caller", AgentName: "workspace-agent", ProfileID: store.DefaultProfileID,
				WorkspaceID: f.owner.WorkspaceID, State: session.StateActive,
			}
			wantTarget := workspaceaccess.TargetRef{Kind: workspaceaccess.TargetUser, ProfileID: caller.ProfileID}
			var workspaceChecks int
			handler := &core.BaseHandlers{
				Sessions:          componentScopeSessions{caller: &caller},
				SessionComponents: f.service,
				WorkspaceAccess: componentScopePolicy(
					func(_ context.Context, req workspaceaccess.Request) (workspaceaccess.Decision, error) {
						workspaceChecks++
						if req.Target != wantTarget || req.Actor.SessionID != caller.ID ||
							req.Actor.WorkspaceID != caller.WorkspaceID {
							t.Fatalf(
								"workspace authorization = %+v, want caller %s and target %+v",
								req,
								caller.ID,
								wantTarget,
							)
						}
						if caller.EffectiveWorkspaceAccess == workspaceaccess.Unrestricted {
							return workspaceaccess.Decision{
								Allowed: true,
								Source:  workspaceaccess.SourceAgentGrant,
							}, nil
						}
						return workspaceaccess.Decision{Source: workspaceaccess.SourceDenied}, nil
					},
				),
			}
			router := gin.New()
			const prefix = "/api/sessions/"
			const routes = "/components/"
			router.GET(prefix+":session_id"+routes+componentLibrarySuffix, handler.SessionComponentLibrary)
			router.POST(prefix+":session_id"+routes+componentResolveSuffix, handler.ResolveSessionComponent)
			base := prefix + fixtureSession + routes
			request := func(method, suffix string, agent bool) *httptest.ResponseRecorder {
				req := httptest.NewRequestWithContext(t.Context(), method, base+suffix, bytes.NewReader(input))
				if agent {
					req.Header.Set(agentidentity.HeaderSessionID, caller.ID)
					req.Header.Set(agentidentity.HeaderAgent, caller.AgentName)
				}
				res := httptest.NewRecorder()
				router.ServeHTTP(res, req)
				return res
			}
			for _, res := range []*httptest.ResponseRecorder{
				request(http.MethodGet, componentLibrarySuffix, true), request(http.MethodPost, componentResolveSuffix, true),
			} {
				if res.Code != http.StatusForbidden || !strings.Contains(res.Body.String(), "requested workspace") {
					t.Fatalf("User component route without a grant = %d: %s", res.Code, res.Body.String())
				}
			}
			aggregate := request(http.MethodPost, componentResolveSuffix+"?all_profiles=true", false)
			if aggregate.Code != http.StatusBadRequest ||
				!strings.Contains(aggregate.Body.String(), "profile_selection_conflict") {
				t.Fatalf("aggregate resolve = %d: %s", aggregate.Code, aggregate.Body.String())
			}
			if f.renderCount(t) != 0 || len(f.events(t)) != 0 {
				t.Fatal("refused resolve claimed or rendered a block")
			}

			caller.EffectiveWorkspaceAccess = workspaceaccess.Unrestricted
			list := request(http.MethodGet, componentLibrarySuffix, true)
			var library contract.SessionComponentLibraryResponse
			if err := json.Unmarshal(list.Body.Bytes(), &library); err != nil {
				t.Fatal(err)
			}
			if list.Code != http.StatusOK || len(library.Components) != 1 ||
				library.Components[0].ID != fixtureComponentID {
				t.Fatalf("User library with a grant = %d: %s", list.Code, list.Body.String())
			}
			resolve := request(http.MethodPost, componentResolveSuffix, true)
			var resolved contract.ResolveSessionComponentResponse
			if err := json.Unmarshal(resolve.Body.Bytes(), &resolved); err != nil {
				t.Fatal(err)
			}
			if resolve.Code != http.StatusOK || resolved.Record.Status != store.ComponentOK ||
				resolved.Record.Block == nil {
				t.Fatalf("User resolve with a grant = %d: %s", resolve.Code, resolve.Body.String())
			}
			if workspaceChecks != 4 {
				t.Fatalf("User routes made %d workspace checks, want 4", workspaceChecks)
			}
		},
	)
}

type componentScopeSessions struct {
	transcriptSessions
	caller *session.Info
}

func (s componentScopeSessions) Status(ctx context.Context, id string) (*session.Info, error) {
	if id == s.caller.ID {
		return s.caller, nil
	}
	return s.transcriptSessions.Status(ctx, id)
}

type componentScopePolicy func(context.Context, workspaceaccess.Request) (workspaceaccess.Decision, error)

func (p componentScopePolicy) Authorize(
	ctx context.Context,
	req workspaceaccess.Request,
) (workspaceaccess.Decision, error) {
	return p(ctx, req)
}

func assertDisabledComponentRoutes(
	t *testing.T, f *renderFixture, req contract.ResolveSessionComponentRequest,
) {
	t.Helper()
	handler := &core.BaseHandlers{
		Sessions: transcriptSessions{db: f.db, workspaceID: f.owner.WorkspaceID}, SessionComponents: f.service,
	}
	router := gin.New()
	const prefix = "/api/sessions/"
	const routes = "/components/"
	router.GET(prefix+":session_id"+routes+componentLibrarySuffix, handler.SessionComponentLibrary)
	router.POST(prefix+":session_id"+routes+componentResolveSuffix, handler.ResolveSessionComponent)
	basePath := prefix + fixtureSession + routes

	response := httptest.NewRecorder()
	router.ServeHTTP(
		response,
		httptest.NewRequestWithContext(t.Context(), http.MethodGet, basePath+componentLibrarySuffix, nil),
	)
	if response.Code != http.StatusOK {
		t.Fatalf("GET library = %d, body %s", response.Code, response.Body.String())
	}
	var library contract.SessionComponentLibraryResponse
	if err := json.Unmarshal(response.Body.Bytes(), &library); err != nil {
		t.Fatal(err)
	}
	want := []contract.SessionComponentDescriptor{{
		OpenUIName: fixtureOpenUIName, ID: fixtureComponentID, Title: "Fixture issue",
		Args: []string{"id", "title", "status", "assignee"}, Status: contract.ExtensionComponentInactive,
	}}
	if !reflect.DeepEqual(library.Components, want) {
		t.Fatalf("disabled component descriptors = %+v, want %+v", library.Components, want)
	}
	var schema struct {
		Defs map[string]json.RawMessage `json:"$defs"`
	}
	if err := json.Unmarshal(library.LibrarySchema, &schema); err != nil {
		t.Fatal(err)
	}
	if len(schema.Defs[library.Root]) == 0 || len(schema.Defs[fixtureOpenUIName]) != 0 {
		t.Fatalf("library must retain the root and omit the inactive definition: %s", library.LibrarySchema)
	}

	payload, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequestWithContext(
		t.Context(), http.MethodPost, basePath+componentResolveSuffix, bytes.NewReader(payload),
	))
	var failure contract.ErrorPayload
	if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusConflict || failure.Code != extensionpkg.ErrComponentExtensionInactive.Error() {
		t.Fatalf("POST disabled resolve = %d, body %s", response.Code, response.Body.String())
	}
}

func (f *renderFixture) openUIRequest(t *testing.T) contract.ResolveSessionComponentRequest {
	t.Helper()
	f.addEvent(t, "turn-openui", acp.EventTypeAgentMessage, "", "Structured summary")
	for _, entry := range f.transcript(t, f.db).Entries {
		if entry.Message.Role == transcript.UIRoleAssistant {
			return contract.ResolveSessionComponentRequest{
				EntryKey: entry.Message.ID, NodePath: "root/1", Component: fixtureComponentID,
				Props: json.RawMessage(`{"id":"ENG-142"}`),
			}
		}
	}
	t.Fatal("assistant message was not projected")
	return contract.ResolveSessionComponentRequest{}
}

func (f *renderFixture) resolveOpenUI(req contract.ResolveSessionComponentRequest) (store.ComponentRecord, error) {
	return f.service.Resolve(f.ctx, components.ResolveRequest{
		SessionID:   fixtureSession,
		WorkspaceID: f.owner.WorkspaceID,
		ProfileID:   store.DefaultProfileID,
		EntryKey:    req.EntryKey,
		FenceIndex:  req.FenceIndex,
		NodePath:    req.NodePath,
		Component:   req.Component,
		Props:       req.Props,
	})
}
