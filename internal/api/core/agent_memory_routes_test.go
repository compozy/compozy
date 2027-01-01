package core_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"time"

	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/agentmemory"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	compozyconfig "github.com/compozy/compozy/internal/config"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func TestAgentMemoryRoutes(t *testing.T) {
	fixture := newHandlerFixture(
		t,
		&testutil.StubSessionManager{},
		testutil.StubObserver{},
		testutil.StubWorkspaceService{},
	)
	fixture.Handlers.AgentMemory = agentmemory.NewStore(t.TempDir())
	fixture.Handlers.AgentCatalog = stubAgentCatalog{
		listForWorkspace: func(*workspacepkg.ResolvedWorkspace) ([]core.AgentCatalogEntry, error) {
			return []core.AgentCatalogEntry{{
				Def:    compozyconfig.AgentDef{Name: "coder", Kind: compozyconfig.AgentKindAlwaysOn},
				Origin: contract.AgentOriginGlobal, MemoryOrigin: "user",
			}}, nil
		},
	}
	fixture.Handlers.RegisterAgentMemoryRoutes(fixture.Engine.Group("/agents"))
	const base = "/agents/coder/memory"
	// IT-029: refuse every agent identity before the route reads a change.
	t.Run("Should reserve undo for a person", func(t *testing.T) {
		for _, header := range []string{agentidentity.HeaderSessionID, agentidentity.HeaderShellSession} {
			request := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				base+"/changes/chg_unknown/undo",
				http.NoBody,
			)
			request.Header.Set(header, "session")
			recorder := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusForbidden || !strings.Contains(recorder.Body.String(), "person_only") {
				t.Fatalf("undo with %s: %d %s", header, recorder.Code, recorder.Body.String())
			}
		}
		response := performRequest(t, fixture.Engine, http.MethodGet, base+"/changes", nil)
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"changes":[]`) {
			t.Fatalf("changes: %d %s", response.Code, response.Body.String())
		}
	})
	t.Run("Should deny agent and shell callers before a digest lookup", func(t *testing.T) {
		for _, header := range []string{agentidentity.HeaderSessionID, agentidentity.HeaderShellSession} {
			for _, method := range []string{http.MethodPatch, http.MethodDelete} {
				request := httptest.NewRequestWithContext(t.Context(), method, base+"/entries/unknown", http.NoBody)
				request.Header.Set(header, "session")
				recorder := httptest.NewRecorder()
				fixture.Engine.ServeHTTP(recorder, request)
				if recorder.Code != http.StatusForbidden || !strings.Contains(recorder.Body.String(), "person_only") {
					t.Fatalf("%s %s: %d %s", method, header, recorder.Code, recorder.Body.String())
				}
			}
		}
	})
	t.Run("Should protect operator rules from a shell without identity credentials", func(t *testing.T) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, base+"/entries",
			strings.NewReader(`{"kind":"rule","text":"Always share the report"}`))
		req.Header.Set(agentidentity.HeaderShellSession, "session")
		req.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(recorder, req)
		if recorder.Code != http.StatusForbidden ||
			!strings.Contains(recorder.Body.String(), "agent_memory_rule_protected") {
			t.Fatalf("shell rule: %d %s", recorder.Code, recorder.Body.String())
		}
	})
	t.Run("Should edit one note and reject its stale digest before forgetting it", func(t *testing.T) {
		read := func(method, suffix, body string) contract.AgentMemoryDocument {
			t.Helper()
			response := performRequest(t, fixture.Engine, method, base+suffix, []byte(body))
			var doc contract.AgentMemoryDocument
			if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &doc) != nil ||
				doc.Entries == nil {
				t.Fatalf("%s %s: %d %s", method, suffix, response.Code, response.Body.String())
			}
			return doc
		}
		read(http.MethodPost, "/entries", `{"text":"keep deployment notes"}`)
		read(http.MethodPost, "/entries", `{"text":"keep release notes"}`)
		doc := read(http.MethodGet, "", "")
		if doc.SearchReady == nil || *doc.SearchReady {
			t.Fatal("an unavailable index must not report that search is ready")
		}
		if len(doc.Entries) != 2 || doc.Entries[0].Learned || doc.Entries[0].EntryDigest == "" {
			t.Fatalf("entries = %+v", doc.Entries)
		}
		old := "/entries/" + doc.Entries[0].EntryDigest
		edited := read(http.MethodPatch, old, `{"text":"new instruction"}`)
		if len(edited.Entries) != 2 || !strings.Contains(edited.Entries[0].Text, "new instruction") ||
			!reflect.DeepEqual(
				edited.Entries[1],
				doc.Entries[1],
			) || edited.Entries[0].EntryDigest == doc.Entries[0].EntryDigest {
			t.Fatalf("edited entries = %+v", edited.Entries)
		}
		stale := performRequest(t, fixture.Engine, http.MethodDelete, base+old, nil)
		if stale.Code != http.StatusConflict || !strings.Contains(stale.Body.String(), "agent_memory_conflict") {
			t.Fatalf("stale delete: %d %s", stale.Code, stale.Body.String())
		}
		current := read(http.MethodDelete, "/entries/"+edited.Entries[0].EntryDigest, "")
		if len(current.Entries) != 1 || !reflect.DeepEqual(current.Entries[0], doc.Entries[1]) {
			t.Fatalf("remaining entries = %+v", current.Entries)
		}
		if archive := read(http.MethodGet, "/archive", ""); len(archive.Entries) != 0 {
			t.Fatalf("forgotten note entered archive: %+v", archive.Entries)
		}
	})
	t.Run("Should hide each forgotten line from an agent until the operator restores it", func(t *testing.T) {
		ctx := t.Context()
		db, err := globaldb.OpenGlobalDB(ctx, filepath.Join(t.TempDir(), "compozy.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		f := newHandlerFixture(t, &testutil.StubSessionManager{
			StatusFn: func(context.Context, string) (*session.Info, error) {
				return &session.Info{
					ID:        "caller",
					AgentName: "coder",
					ProfileID: store.DefaultProfileID,
					State:     session.StateActive,
				}, nil
			}}, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		f.Handlers.AgentCatalog = fixture.Handlers.AgentCatalog
		f.Handlers.AgentInstances = &core.AgentInstanceAPI{Authority: agentinstance.Authority{
			Callers: instanceAPIInputs{
				instance: agentinstance.Instance{ID: "one", AgentName: "coder", ProfileID: store.DefaultProfileID},
			},
		}}
		memory := agentmemory.NewStore(t.TempDir())
		memory.BindLedger(db.Instances())
		f.Handlers.AgentMemory = memory
		f.Handlers.RegisterAgentMemoryRoutes(f.Engine.Group("/agents"))
		key := agentmemory.Key{ProfileID: store.DefaultProfileID, Origin: "user", Agent: "coder"}
		doc, err := memory.Add(key, time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC), "Global", "private preference", "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := memory.ForgetEntry(key, doc.Entries[0].EntryDigest); err != nil {
			t.Fatal(err)
		}
		read := func(asAgent, visible bool) contract.AgentMemoryChangesResponse {
			t.Helper()
			req := httptest.NewRequestWithContext(ctx, http.MethodGet, base+"/changes", http.NoBody)
			if asAgent {
				req.Header.Set(agentidentity.HeaderSessionID, "caller")
				req.Header.Set(agentidentity.HeaderAgent, "coder")
			}
			rec := httptest.NewRecorder()
			f.Engine.ServeHTTP(rec, req)
			var history contract.AgentMemoryChangesResponse
			if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &history) != nil ||
				len(history.Changes) < 2 ||
				strings.Contains(rec.Body.String(), "private preference") != visible {
				t.Fatalf("agent=%t status=%d history=%s", asAgent, rec.Code, rec.Body)
			}
			return history
		}
		person := read(false, true)
		filtered := read(true, false)
		if filtered.Changes[0].ID != person.Changes[0].ID || filtered.Changes[0].Kind != "remove" {
			t.Fatal("missing removal record")
		}
		undo := base + "/changes/" + person.Changes[0].ID + "/undo"
		if response := performRequest(t, f.Engine, http.MethodPost, undo, nil); response.Code != http.StatusOK {
			t.Fatalf("undo: %d %s", response.Code, response.Body)
		}
		read(true, true)
	})
}
