package session

import (
	"context"
	"encoding/json"
	"testing"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/ui/a2ui"
)

// Suite: the durable surface replay page size.
// Invariant: the replay page size is configuration-backed, and the read limit
// and the termination check read the same value, so a replay neither stops
// early nor loops on a full page. The manager receives the bound once from the
// daemon's global configuration, so the replay reads the same value for every
// session and never resolves a workspace overlay.
// Owning layer: internal/session. Canonical suite: this file.

// surfacePageRecorder records the page limit every durable surface event read asked for.
type surfacePageRecorder struct {
	limits []int
}

// surfacePageStore wraps a session event store and records the page limit every
// durable surface event read asked for.
type surfacePageStore struct {
	EventRecorder
	recorder *surfacePageRecorder
}

func (s *surfacePageStore) Query(
	ctx context.Context,
	query store.EventQuery,
) ([]store.SessionEvent, error) {
	if query.Type == a2ui.SurfaceEventType {
		s.recorder.limits = append(s.recorder.limits, query.Limit)
	}
	return s.EventRecorder.Query(ctx, query)
}

func (s *surfacePageStore) AppendEventsIfAbsent(
	ctx context.Context,
	events []store.SessionEvent,
) ([]store.SessionEvent, bool, error) {
	appender, ok := s.EventRecorder.(interface {
		AppendEventsIfAbsent(context.Context, []store.SessionEvent) ([]store.SessionEvent, bool, error)
	})
	if !ok {
		return nil, false, store.ErrClosed
	}
	return appender.AppendEventsIfAbsent(ctx, events)
}

func TestSurfaceReplayPageSizeIsConfigurationBacked(t *testing.T) {
	t.Parallel()

	t.Run("Should read the configured page size from the replay query", func(t *testing.T) {
		t.Parallel()
		recorder := &surfacePageRecorder{}
		h := newHarness(t,
			WithSessionSurfaceConfig(compozyconfig.SessionSurfaceConfig{ReplayPageSize: 64}),
			func(manager *Manager) {
				original := manager.openStore
				manager.openStore = func(
					ctx context.Context,
					owner store.SessionDBOwner,
					path string,
				) (EventRecorder, error) {
					writer, err := original(ctx, owner, path)
					if err != nil {
						return nil, err
					}
					return &surfacePageStore{EventRecorder: writer, recorder: recorder}, nil
				}
			},
		)
		sess := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, sess.ID) })

		create := json.RawMessage(
			`{"version":"1.0","createSurface":{"surfaceId":"paged","catalogId":"compozy/ui/v1",` +
				`"components":[{"id":"root","component":"Text","text":"hello"}]}}`,
		)
		if _, err := h.manager.PublishSurface(t.Context(), SurfaceBatch{
			SessionID: sess.ID,
			Messages:  []json.RawMessage{create},
		}); err != nil {
			t.Fatalf("PublishSurface() error = %v", err)
		}

		h.manager.invalidateSurfaceCache(sess.ID)
		if _, err := h.manager.Surface(t.Context(), sess.ID, "paged"); err != nil {
			t.Fatalf("Surface() error = %v", err)
		}
		if len(recorder.limits) == 0 {
			t.Fatal("the surface replay read no page")
		}
		for _, limit := range recorder.limits {
			if limit != 64 {
				t.Fatalf("replay page limit = %d, want the configured 64", limit)
			}
		}
	})

	t.Run("Should keep the default page size when no configuration is injected", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		if got := h.manager.surfaceReplayPageLimit(); got != 500 {
			t.Fatalf("default replay page limit = %d, want 500", got)
		}
	})
}
