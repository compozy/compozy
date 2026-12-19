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
