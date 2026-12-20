package browser

import (
	"context"
	"testing"
)

type devServerSnapshot struct {
	scope Actor
	rows  []DevServerInfo
}

func (s *devServerSnapshot) DevServers(_ context.Context, a Actor) ([]DevServerInfo, error) {
	s.scope = a
	return s.rows, nil
}
func TestListWorkspaceDevServers(t *testing.T) {
	t.Parallel()
	t.Run("Should page equal ports by their project and User owners", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		processes := &devServerSnapshot{rows: []DevServerInfo{{SessionID: "s", URL: "http://localhost:5173"}}}
		manager := NewService(ServiceConfig{Processes: processes, Runtime: RuntimeConfig{
			WorkspaceIDs: func(context.Context) ([]string, error) { return []string{"ws_b", userWorkspace, "ws_a"}, nil },
		}})
		t.Cleanup(func() { requireOK(t, manager.Shutdown(context.WithoutCancel(ctx))) })
		a := Actor{Kind: ActorHuman, ID: "operator", ProfileID: "p"}
		raw := []byte(`{"limit":2}`)
		first, err := manager.Execute(ctx, a, "all-servers", "", raw)
		requireOK(t, err)
		p := first.(map[string]any)
		rows := p["servers"].([]DevServerInfo)
		if p["total"] != 3 || len(rows) != 2 || rows[0].WorkspaceID != userWorkspace || rows[1].WorkspaceID != "ws_a" {
			t.Fatal(p)
		}
		raw = []byte(`{"limit":2,"cursor":"` + p["next_cursor"].(string) + `"}`)
		next, err := manager.Execute(ctx, a, "all-servers", "", raw)
		requireOK(t, err)
		p = next.(map[string]any)
		rows = p["servers"].([]DevServerInfo)
		if len(rows) != 1 || rows[0].WorkspaceID != "ws_b" || p["next_cursor"] != "" {
			t.Fatal(p)
		}
		a.ProfileID = "other"
		_, err = manager.Execute(ctx, a, "all-servers", "", raw)
		requireCode(t, err, ErrorCodeInvalidRequest)
	})
	t.Run("Should project live session ports without connecting to listeners", func(t *testing.T) {
		t.Parallel()
		a := Actor{Kind: ActorHuman, ID: "operator", ProfileID: "p", WorkspaceID: "w"}
		s := &devServerSnapshot{
			rows: []DevServerInfo{
				{SessionID: "s", Label: "worker", URL: "http://0.0.0.0:5432"},
				{SessionID: "s", URL: "http://example.org:1234"},
			},
		}
		rows, err := ListWorkspaceDevServers(t.Context(), a, s)
		requireOK(t, err)
		if s.scope != a || len(rows) != 1 || rows[0].URL != "http://localhost:5432" || rows[0].Label != "worker" ||
			rows[0].SessionID != "s" {
			t.Fatalf("unexpected projection %v, %v", s.scope, rows)
		}
		s.rows = nil
		rows, err = ListWorkspaceDevServers(t.Context(), a, s)
		requireOK(t, err)
		if len(rows) != 0 {
			t.Fatal("stopped process remained visible")
		}
	})
}
