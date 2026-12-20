package browser

import (
	"context"
	"errors"
	"testing"
)

type devServerSnapshot struct {
	profile string
	calls   int
	err     error
	rows    []DevServerInfo
}

func (s *devServerSnapshot) DevServers(_ context.Context, profile string) ([]DevServerInfo, error) {
	s.profile = profile
	s.calls++
	return s.rows, s.err
}
func TestListWorkspaceDevServers(t *testing.T) {
	t.Parallel()
	t.Run("Should page equal ports by their project and User owners", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		processes := &devServerSnapshot{}
		for _, owner := range []string{"ws_a", "ws_b", "user-p", "unavailable"} {
			processes.rows = append(
				processes.rows,
				DevServerInfo{WorkspaceID: owner, SessionID: "s", URL: "http://localhost:5173"},
			)
		}
		manager := NewService(&ServiceConfig{Processes: processes, Runtime: RuntimeConfig{
			WorkspaceIDs: func(context.Context) ([]string, error) { return []string{"ws_b", userWorkspace, "ws_a"}, nil },
		}})
		t.Cleanup(func() { requireOK(t, manager.Shutdown(context.WithoutCancel(ctx))) })
		a := Actor{Kind: ActorHuman, ID: "operator", ProfileID: "p"}
		raw := []byte(`{"limit":2}`)
		first, err := manager.Execute(ctx, a, "all-servers", "", raw)
		requireOK(t, err)
		p := first.(map[string]any)
		rows := p["servers"].([]DevServerInfo)
		if processes.calls != 1 || p["total"] != 3 || len(rows) != 2 || rows[0].WorkspaceID != userWorkspace ||
			rows[1].WorkspaceID != "ws_a" {
			t.Fatal(p)
		}
		raw = []byte(`{"limit":2,"cursor":"` + p["next_cursor"].(string) + `"}`)
		next, err := manager.Execute(ctx, a, "all-servers", "", raw)
		requireOK(t, err)
		p = next.(map[string]any)
		rows = p["servers"].([]DevServerInfo)
		if processes.calls != 2 || len(rows) != 1 || rows[0].WorkspaceID != "ws_b" || p["next_cursor"] != "" {
			t.Fatal(p)
		}
		processes.err = errors.New("process snapshot unavailable")
		if partial, err := manager.Execute(
			ctx,
			a,
			"all-servers",
			"",
			raw,
		); !errors.Is(err, processes.err) ||
			partial != nil {
			t.Fatalf("snapshot failure returned %v, %v", partial, err)
		}
		processes.err = nil
		a.ProfileID = "other"
		_, err = manager.Execute(ctx, a, "all-servers", "", raw)
		requireCode(t, err, ErrorCodeInvalidRequest)
	})
	t.Run("Should project live session ports without connecting to listeners", func(t *testing.T) {
		t.Parallel()
		a := Actor{Kind: ActorHuman, ID: "operator", ProfileID: "p", WorkspaceID: "w"}
		s := &devServerSnapshot{
			rows: []DevServerInfo{
				{WorkspaceID: "w", SessionID: "s", Label: "worker", URL: "http://0.0.0.0:5432"},
				{WorkspaceID: "w", SessionID: "s", URL: "http://example.org:1234"},
			},
		}
		rows, err := ListWorkspaceDevServers(t.Context(), a, s)
		requireOK(t, err)
		if s.profile != a.ProfileID || len(rows) != 1 || rows[0].URL != "http://localhost:5432" ||
			rows[0].Label != "worker" ||
			rows[0].SessionID != "s" {
			t.Fatalf("unexpected projection %v, %v", s.profile, rows)
		}
		s.rows = nil
		rows, err = ListWorkspaceDevServers(t.Context(), a, s)
		requireOK(t, err)
		if len(rows) != 0 {
			t.Fatal("stopped process remained visible")
		}
	})
}

type unavailableOwnerJournal struct {
	JournalBackend
	err error
}

func (j unavailableOwnerJournal) List(_ context.Context, a Actor, _ JournalListRequest) (JournalPage, error) {
	if a.WorkspaceID == "ws_b" {
		return JournalPage{}, j.err
	}
	return JournalPage{Entries: []JournalEntry{{ID: "earlier"}}}, nil
}

func (j unavailableOwnerJournal) Facets(_ context.Context, a Actor, _ JournalListRequest) (JournalFacets, error) {
	if a.WorkspaceID == "ws_b" {
		return JournalFacets{}, j.err
	}
	return JournalFacets{Kinds: []JournalFacet{{Value: "navigate", Count: 1}}}, nil
}

func TestBrowserAggregateJournal(t *testing.T) {
	t.Parallel()
	t.Run("Should stop aggregate reads on resolution failures and omit only denied owners", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		unavailable := errors.New("project resolution interrupted")
		resolutionErr := unavailable
		manager := NewService(&ServiceConfig{
			Runtime: RuntimeConfig{
				WorkspaceIDs: func(context.Context) ([]string, error) {
					return []string{userWorkspace, "ws_a", "ws_b"}, nil
				},
			},
			Authorize: func(_ context.Context, actor Actor) error {
				switch actor.WorkspaceID {
				case "ws_a":
					return browserDisabled()
				case "ws_b":
					return resolutionErr
				default:
					return nil
				}
			},
		})
		t.Cleanup(func() { requireOK(t, manager.Shutdown(context.WithoutCancel(ctx))) })
		a := Actor{Kind: ActorHuman, ID: "operator", ProfileID: "p"}
		for _, op := range []string{"all-list", "all-servers", "all-journal-list", "all-journal-facets"} {
			t.Run("Should fail "+op+" before pagination", func(t *testing.T) {
				got, err := manager.Execute(ctx, a, op, "", nil)
				if !errors.Is(err, unavailable) || got != nil {
					t.Fatalf("result=%v, error=%v", got, err)
				}
			})
		}
		resolutionErr = denied()
		owners, err := manager.aggregateOwners(ctx, a)
		requireOK(t, err)
		if len(owners) != 1 || owners[0].WorkspaceID != userWorkspace {
			t.Fatalf("unexpected owners: %v", owners)
		}
	})
	t.Run("Should return no partial page or facets if an authorized project fails", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		unavailable := errors.New("journal unavailable")
		m := NewService(&ServiceConfig{Journal: unavailableOwnerJournal{err: unavailable}})
		t.Cleanup(func() { requireOK(t, m.Shutdown(context.WithoutCancel(ctx))) })
		a := Actor{Kind: ActorHuman, ID: "operator", ProfileID: "p", WorkspaceID: "ws_a"}
		b := a
		b.WorkspaceID = "ws_b"
		owners := []Actor{a, b}
		page, err := m.aggregateJournal(ctx, a.ProfileID, owners, JournalListRequest{Limit: 1})
		if !errors.Is(err, unavailable) || len(page.Entries) != 0 || page.NextCursor != "" {
			t.Fatalf("partial page=%v, error=%v", page, err)
		}
		facets, err := m.aggregateFacets(ctx, owners, JournalListRequest{})
		if !errors.Is(err, unavailable) || facets.Total != 0 {
			t.Fatalf("partial facets=%v, error=%v", facets, err)
		}
	})
}
