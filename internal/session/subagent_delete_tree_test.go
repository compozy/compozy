package session

import (
	"context"
	"errors"
	"testing"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

func TestSubagentDeleteTree(t *testing.T) {
	t.Parallel()
	t.Run("Should delete descendant subagent sessions and their roster rows with the tree", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newProfileMoveHarness(t)
		parent := h.stoppedSource(t, "", "")
		child := h.stoppedSource(t, "", parent.ID, store.SubagentSpawnRole)
		grandchild := h.stoppedSource(t, "", child.ID, store.SubagentSpawnRole)
		service := registerSubagentDeleteTree(t, h, child, grandchild)
		if err := service.Delete(ctx, SubagentActor{Kind: SubagentActorOperator}, h.workspaceID, child.ID,
			SubagentDeleteOptions{WithChildren: true}); err != nil {
			t.Fatal(err)
		}
		for _, target := range []*Info{child, grandchild} {
			if _, err := h.manager.Status(ctx, target.ID); !errors.Is(err, ErrSessionNotFound) {
				t.Fatalf("session %q survived tree delete: %v", target.ID, err)
			}
			if _, err := h.db.GetSubagent(ctx, h.workspaceID, target.ID); !errors.Is(err, store.ErrSubagentNotFound) {
				t.Fatalf("roster row %q survived tree delete: %v", target.ID, err)
			}
		}
		if _, err := h.manager.Status(ctx, parent.ID); err != nil {
			t.Fatalf("parent disappeared: %v", err)
		}
	})
	// Invariant: a parent stop does not wait for its delegates, so a later delete must.
	t.Run("Should stop a live delegate before its stopped parent is deleted", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newProfileMoveHarness(t)
		parent := h.stoppedSource(t, "", "")
		child, err := h.manager.Create(ctx, &CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, Type: SessionTypeSpawned,
			Lineage: &store.SessionLineage{
				Kind: store.LineageKindSpawn, SpawnRole: store.SubagentSpawnRole, AutoStopOnParent: true,
				ParentSessionID: parent.ID, RootSessionID: parent.ID, SpawnDepth: 1,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		registerSubagentDeleteTree(t, h, child.Info())
		if err := h.manager.Delete(ctx, parent.ID); err != nil {
			t.Fatal(err)
		}
		if info, err := h.manager.Status(ctx, child.ID); err != nil || info.State != StateStopped {
			t.Fatalf("delegate after its parent was deleted = %#v, %v", info, err)
		}
	})
	t.Run("Should retain the root roster when a descendant cleanup reports a missing session", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newProfileMoveHarness(t)
		parent := h.stoppedSource(t, "", "")
		child := h.stoppedSource(t, "", parent.ID, store.SubagentSpawnRole)
		grandchild := h.stoppedSource(t, "", child.ID, store.SubagentSpawnRole)
		service := registerSubagentDeleteTree(t, h, child, grandchild)
		opts := SubagentDeleteOptions{
			WithChildren: true,
			BeforeDelete: func(_ context.Context, info *Info) error {
				if info.ID != grandchild.ID {
					t.Fatalf("cleanup target = %q, want descendant %q", info.ID, grandchild.ID)
				}
				return store.ErrSessionNotFound
			},
		}
		actor := SubagentActor{Kind: SubagentActorOperator}
		if err := service.Delete(ctx, actor, h.workspaceID, child.ID, opts); !errors.Is(err, store.ErrSessionNotFound) {
			t.Fatalf("delete error = %v, want the descendant cleanup error", err)
		}
		if row, err := h.db.GetSubagentByChild(ctx, child.ID); err != nil || row.ID != child.ID {
			t.Fatalf("root roster after failed delete = %q, %v", row.ID, err)
		}
		if _, err := h.manager.Status(ctx, child.ID); err != nil {
			t.Fatalf("root history after failed delete: %v", err)
		}
		opts.BeforeDelete = nil
		if err := service.Delete(ctx, actor, h.workspaceID, child.ID, opts); err != nil {
			t.Fatalf("retry after descendant cleanup failure: %v", err)
		}
	})
	// Invariant: canceling after stop preserves history and hands off process cleanup.
	// Owner: linked subagent tree deletion. Suite: TestSubagentDeleteTree.
	t.Run("Should continue process cleanup when tree deletion is canceled after stop", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		catalog := &deleteTreeCatalog{}
		h := newProfileMoveHarnessWith(t, func(db *globaldb.GlobalDB) store.SessionCatalog {
			catalog.GlobalDB = db
			return catalog
		})
		parent := h.stoppedSource(t, "", "")
		child, err := h.manager.Create(ctx, &CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, Type: SessionTypeSpawned,
			Lineage: &store.SessionLineage{
				Kind: store.LineageKindSpawn, SpawnRole: store.SubagentSpawnRole,
				ParentSessionID: parent.ID, RootSessionID: parent.ID, SpawnDepth: 1,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		service := registerSubagentDeleteTree(t, h, child.Info())
		catalog.afterProjectedRead = func(readCtx context.Context, rootID string) {
			if readCtx.Done() == ctx.Done() && rootID == child.ID && child.Info().State == StateStopped {
				cancel()
			}
		}
		var continued string
		opts := SubagentDeleteOptions{
			WithChildren: true,
			ContinueCleanup: func(id string, err error) {
				if !errors.Is(err, context.Canceled) || continued != "" {
					t.Fatalf("cleanup continuation for %q with %v after %q", id, err, continued)
				}
				continued = id
			},
		}
		actor := SubagentActor{Kind: SubagentActorOperator}
		if err := service.Delete(ctx, actor, h.workspaceID, child.ID, opts); !errors.Is(err, context.Canceled) {
			t.Fatalf("delete after cancellation = %v", err)
		}
		if continued != child.ID {
			t.Fatalf("cleanup continued for %q, want %q", continued, child.ID)
		}
		if info, err := h.manager.Status(t.Context(), child.ID); err != nil || info.State != StateStopped {
			t.Fatalf("child after canceled delete = %#v, %v", info, err)
		}
	})
}

type deleteTreeCatalog struct {
	*globaldb.GlobalDB
	afterProjectedRead func(context.Context, string)
}

func (c *deleteTreeCatalog) ListProjectedSessionDescendants(
	ctx context.Context, workspaceID, rootID string,
) ([]store.SessionInfo, error) {
	rows, err := c.GlobalDB.ListProjectedSessionDescendants(ctx, workspaceID, rootID)
	if err == nil && c.afterProjectedRead != nil {
		c.afterProjectedRead(ctx, rootID)
	}
	return rows, err
}

func registerSubagentDeleteTree(t *testing.T, h *profileMoveHarness, members ...*Info) SubagentService {
	t.Helper()
	ctx := t.Context()
	for _, target := range members {
		row := store.SessionSubagent{
			ID: target.ID, WorkspaceID: h.workspaceID, ParentSessionID: target.Lineage.ParentSessionID,
			ParentTurnID: "turn", Origin: store.SubagentOriginDelegated, IdempotencyKey: target.ID,
			RequestFingerprint: target.ID, Title: target.Name,
			Depth: target.Lineage.SpawnDepth, WakePolicy: store.SubagentWakePolicySettledOnly,
		}
		if _, _, err := h.db.ReserveSubagent(ctx, &row); err != nil {
			t.Fatal(err)
		}
		if _, err := h.db.LinkChild(ctx, row.ID, target.ID, target.UpdatedAt); err != nil {
			t.Fatal(err)
		}
	}
	service, err := NewSubagentService(h.db, h.manager)
	if err != nil {
		t.Fatal(err)
	}
	h.manager.SetSubagentService(service)
	return service
}
