package globaldb

import (
	"errors"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func TestGlobalDBDeadEntityStore(t *testing.T) {
	t.Parallel()

	t.Run("Should isolate marks by workspace and refresh one entity in place", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		workspaceA := registerWorkspaceForGlobalTests(t, globalDB, "dead-entity-a", t.TempDir())
		workspaceB := registerWorkspaceForGlobalTests(t, globalDB, "dead-entity-b", t.TempDir())
		firstMarkedAt := deadEntityTestTime()

		markDeadEntityForTest(t, globalDB, store.DeadEntity{
			ProfileID:   store.DefaultProfileID,
			WorkspaceID: workspaceA,
			Kind:        store.DeadEntityKindMCPSidecar,
			EntityID:    "github",
			Reason:      "process exited permanently",
			MarkedAt:    firstMarkedAt,
		})
		markDeadEntityForTest(t, globalDB, store.DeadEntity{
			ProfileID:   store.DefaultProfileID,
			WorkspaceID: workspaceB,
			Kind:        store.DeadEntityKindMCPSidecar,
			EntityID:    "github",
			Reason:      "workspace-b failure",
			MarkedAt:    firstMarkedAt.Add(time.Minute),
		})
		markDeadEntityForTest(t, globalDB, store.DeadEntity{
			ProfileID:   store.DefaultProfileID,
			WorkspaceID: workspaceA,
			Kind:        store.DeadEntityKindExtension,
			EntityID:    "adapter",
			Reason:      "extension credentials rejected",
			MarkedAt:    firstMarkedAt.Add(2 * time.Minute),
		})

		refreshedAt := firstMarkedAt.Add(3 * time.Minute)
		markDeadEntityForTest(t, globalDB, store.DeadEntity{
			ProfileID:   store.DefaultProfileID,
			WorkspaceID: workspaceA,
			Kind:        store.DeadEntityKindMCPSidecar,
			EntityID:    "github",
			Reason:      "configuration remains invalid",
			MarkedAt:    refreshedAt,
		})

		got, found, err := globalDB.FindDeadEntity(
			ctx,
			store.DeadEntityKey{ProfileID: store.DefaultProfileID, WorkspaceID: workspaceA,
				Kind: store.DeadEntityKindMCPSidecar, EntityID: "github"},
		)
		if err != nil {
			t.Fatalf("FindDeadEntity() error = %v", err)
		}
		if !found {
			t.Fatal("FindDeadEntity() found = false, want true")
		}
		if got.Reason != "configuration remains invalid" || !got.MarkedAt.Equal(refreshedAt) {
			t.Fatalf("FindDeadEntity() = %#v, want refreshed reason and timestamp", got)
		}

		listedA, err := globalDB.ListDeadEntities(
			ctx, store.ReadScope{ProfileID: store.DefaultProfileID}, workspaceA,
		)
		if err != nil {
			t.Fatalf("ListDeadEntities(workspace A) error = %v", err)
		}
		if len(listedA) != 2 {
			t.Fatalf("ListDeadEntities(workspace A) = %#v, want two rows", listedA)
		}
		if listedA[0].EntityID != "github" || listedA[1].EntityID != "adapter" {
			t.Fatalf("ListDeadEntities(workspace A) order = %#v, want newest first", listedA)
		}
		listedB, err := globalDB.ListDeadEntities(
			ctx, store.ReadScope{ProfileID: store.DefaultProfileID}, workspaceB,
		)
		if err != nil {
			t.Fatalf("ListDeadEntities(workspace B) error = %v", err)
		}
		if len(listedB) != 1 || listedB[0].Reason != "workspace-b failure" {
			t.Fatalf("ListDeadEntities(workspace B) = %#v, want isolated row", listedB)
		}

		foreignProfileID := "dddddddddddddddddddddddddd"
		if _, err := globalDB.db.ExecContext(ctx, `
			INSERT INTO profiles (id, name, color, icon, state, created_at)
			VALUES (?, 'reliability-foreign', '#D6A647', 'triangle', 'active', ?)`,
			foreignProfileID, store.FormatTimestamp(firstMarkedAt),
		); err != nil {
			t.Fatalf("insert foreign profile error = %v", err)
		}
		markDeadEntityForTest(t, globalDB, store.DeadEntity{
			ProfileID: foreignProfileID, WorkspaceID: workspaceA,
			Kind: store.DeadEntityKindMCPSidecar, EntityID: "github",
			Reason: "foreign profile failure", MarkedAt: firstMarkedAt.Add(4 * time.Minute),
		})
		if _, err := globalDB.db.ExecContext(ctx, `UPDATE profiles
			SET state = 'archived', archived_at = ? WHERE id = ?`,
			store.FormatTimestamp(firstMarkedAt.Add(5*time.Minute)), foreignProfileID,
		); err != nil {
			t.Fatalf("archive foreign profile error = %v", err)
		}
		scopedA, err := globalDB.ListDeadEntities(
			ctx, store.ReadScope{ProfileID: store.DefaultProfileID}, workspaceA,
		)
		if err != nil {
			t.Fatalf("ListDeadEntities(scoped profile) error = %v", err)
		}
		if len(scopedA) != 2 {
			t.Fatalf("ListDeadEntities(scoped profile) = %#v, want two default rows", scopedA)
		}
		aggregateA, err := globalDB.ListDeadEntities(
			ctx, store.ReadScope{AllProfiles: true}, workspaceA,
		)
		if err != nil {
			t.Fatalf("ListDeadEntities(aggregate) error = %v", err)
		}
		if len(aggregateA) != 3 || !hasDeadEntityOwner(aggregateA, foreignProfileID, true) {
			t.Fatalf("ListDeadEntities(aggregate) = %#v, want same-key archived owner-labeled row", aggregateA)
		}
	})

	t.Run("Should clear idempotently and cascade marks with their workspace", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(t, globalDB, "dead-entity-clear", t.TempDir())
		entity := store.DeadEntity{
			ProfileID:   store.DefaultProfileID,
			WorkspaceID: workspaceID,
			Kind:        store.DeadEntityKindExtension,
			EntityID:    "audit-extension",
			Reason:      "extension startup failed",
			MarkedAt:    deadEntityTestTime(),
		}
		markDeadEntityForTest(t, globalDB, entity)

		if err := globalDB.ClearDeadEntity(ctx, entity.DeadEntityKey); err != nil {
			t.Fatalf("ClearDeadEntity() error = %v", err)
		}
		if err := globalDB.ClearDeadEntity(ctx, entity.DeadEntityKey); err != nil {
			t.Fatalf("ClearDeadEntity(missing) error = %v", err)
		}
		_, found, err := globalDB.FindDeadEntity(ctx, entity.DeadEntityKey)
		if err != nil || found {
			t.Fatalf("FindDeadEntity(after clear) found = %t, error = %v, want false/nil", found, err)
		}

		markDeadEntityForTest(t, globalDB, entity)
		if err := globalDB.DeleteWorkspace(ctx, workspaceID); err != nil {
			t.Fatalf("DeleteWorkspace() error = %v", err)
		}
		var count int
		if err := globalDB.db.QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM dead_entities WHERE workspace_id = ?`,
			workspaceID,
		).Scan(&count); err != nil {
			t.Fatalf("query dead entity cascade count error = %v", err)
		}
		if count != 0 {
			t.Fatalf("dead entity cascade count = %d, want 0", count)
		}
	})

	t.Run("Should mark a User scope Loop target and refuse other kinds without a workspace", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		target := store.DeadEntity{
			DeadEntityKey: store.DeadEntityKey{
				ProfileID: store.DefaultProfileID, Kind: store.DeadEntityKindLoopTarget, EntityID: "run-agent:coder",
			},
			Reason: "provider exited", MarkedAt: deadEntityTestTime(),
		}
		markDeadEntityForTest(t, globalDB, target)
		got, found, err := globalDB.FindDeadEntity(ctx, target.DeadEntityKey)
		if err != nil || !found || got.WorkspaceID != "" || got.Reason != target.Reason {
			t.Fatalf("FindDeadEntity(User Loop target) = %#v, %t, %v, want the stored mark", got, found, err)
		}
		if err := globalDB.ClearDeadEntity(ctx, target.DeadEntityKey); err != nil {
			t.Fatalf("ClearDeadEntity(User Loop target) error = %v", err)
		}
		for _, kind := range []store.DeadEntityKind{store.DeadEntityKindExtension, store.DeadEntityKindMCPSidecar} {
			target.Kind = kind
			if err := globalDB.MarkDeadEntity(ctx, target); !errors.Is(err, store.ErrInvalidDeadEntity) {
				t.Fatalf("MarkDeadEntity(%s, no workspace) error = %v, want ErrInvalidDeadEntity", kind, err)
			}
		}
	})
}

func hasDeadEntityOwner(entities []store.DeadEntity, profileID string, archived bool) bool {
	for _, entity := range entities {
		if entity.ProfileID == profileID && entity.ProfileArchived == archived {
			return true
		}
	}
	return false
}

func markDeadEntityForTest(t *testing.T, globalDB *GlobalDB, entity store.DeadEntity) {
	t.Helper()
	if entity.ProfileID == "" {
		entity.ProfileID = store.DefaultProfileID
	}

	if err := globalDB.MarkDeadEntity(testutil.Context(t), entity); err != nil {
		t.Fatalf("MarkDeadEntity(%q/%q/%q) error = %v", entity.WorkspaceID, entity.Kind, entity.EntityID, err)
	}
}

func deadEntityTestTime() time.Time {
	return time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC)
}
