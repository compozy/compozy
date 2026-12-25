package daemon

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	compozyconfig "github.com/compozy/compozy/internal/config"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func TestLoopProjectorShouldBuildAndApplyCatalogSnapshot(t *testing.T) {
	t.Parallel()

	t.Run("Should build and apply a defensive loop catalog snapshot", func(t *testing.T) {
		t.Parallel()

		catalog := newResourceCatalog(looppkg.CloneResourceSpec)
		projector := newLoopProjector(catalog)
		if projector == nil {
			t.Fatal("newLoopProjector() = nil, want projector")
		}

		records := []resources.Record[looppkg.ResourceSpec]{
			{
				ID:      "loop-a",
				Version: 7,
				Scope:   resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
				Spec:    testLoopSpec(t, "loop-a", looppkg.SourceUser),
			},
		}
		plan, err := projector.Build(t.Context(), records)
		if err != nil {
			t.Fatalf("projector.Build() error = %v", err)
		}
		if got, want := plan.Kind(), looppkg.ResourceKind; got != want {
			t.Fatalf("plan.Kind() = %q, want %q", got, want)
		}
		if got, want := plan.Revision(), int64(7); got != want {
			t.Fatalf("plan.Revision() = %d, want %d", got, want)
		}
		if err := projector.Apply(t.Context(), plan); err != nil {
			t.Fatalf("projector.Apply() error = %v", err)
		}
		snapshot := catalog.Snapshot()
		if got, want := len(snapshot), 1; got != want {
			t.Fatalf("len(catalog.Snapshot()) = %d, want %d", got, want)
		}
		snapshot[0].Spec.Name = "mutated"
		if got, want := catalog.Snapshot()[0].Spec.Name, "loop-a"; got != want {
			t.Fatalf("catalog.Snapshot()[0].Spec.Name = %q, want %q", got, want)
		}
	})
}

func TestDaemonLoopAPIServiceShouldPublishWithServerManagedCASVersion(t *testing.T) {
	t.Parallel()

	t.Run("Should stamp the next version and reject stale publishes", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		db := openDaemonTestGlobalDB(t)
		homePaths := testHomePaths(t)
		workspaceRoot := filepath.Join(t.TempDir(), "workspace")
		if err := os.MkdirAll(workspaceRoot, 0o755); err != nil {
			t.Fatalf("MkdirAll(workspaceRoot) error = %v", err)
		}
		now := time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)
		if err := db.InsertWorkspace(ctx, workspacepkg.Workspace{
			ID:        "ws-1",
			Name:      "workspace-one",
			RootDir:   workspaceRoot,
			CreatedAt: now,
			UpdatedAt: now,
		}); err != nil {
			t.Fatalf("InsertWorkspace() error = %v", err)
		}
		resolver, err := workspacepkg.NewResolver(
			db,
			workspacepkg.WithHomePaths(homePaths),
			workspacepkg.WithLogger(discardLogger()),
		)
		if err != nil {
			t.Fatalf("workspace.NewResolver() error = %v", err)
		}

		loopRoot := filepath.Join(workspaceRoot, compozyconfig.DirName, compozyconfig.LoopsDirName)
		catalog := newResourceCatalog(looppkg.CloneResourceSpec)
		initialSpec := testLoopSpec(t, "alpha", looppkg.SourceWorkspace)
		initialSpec.Dir = filepath.Join(loopRoot, "alpha")
		initialSpec.FilePath = filepath.Join(loopRoot, "alpha", "loop.yaml")
		catalog.Replace(1, []resources.Record[looppkg.ResourceSpec]{{
			ID:      "loop:ws-1:alpha",
			Version: 1,
			Scope:   resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: "ws-1"},
			Spec:    initialSpec,
		}})
		service := &daemonLoopAPIService{
			catalog:           catalog,
			publisher:         &loopAPITestPublisher{},
			workspaceResolver: resolver,
			now:               func() time.Time { return now },
		}

		expected := 1
		response, err := service.PatchLoop(ctx, "ws-1", store.DefaultProfileID, "alpha", contract.PatchLoopRequest{
			ExpectedVersion: &expected,
			Definition:      loopAPITestDocument(t, "alpha", 1, "first publish"),
		})
		if err != nil {
			t.Fatalf("PatchLoop(first) error = %v", err)
		}
		if response.Loop.Version != 2 {
			t.Fatalf("PatchLoop(first) version = %d, want 2", response.Loop.Version)
		}
		published := readLoopDefinitionFile(t, filepath.Join(loopRoot, "alpha", "loop.yaml"))
		if published.Meta.Version != 2 {
			t.Fatalf("published meta.version = %d, want 2", published.Meta.Version)
		}

		_, err = service.PatchLoop(ctx, "ws-1", store.DefaultProfileID, "alpha", contract.PatchLoopRequest{
			ExpectedVersion: &expected,
			Definition:      loopAPITestDocument(t, "alpha", 1, "stale publish"),
		})

		conflict, conflictMatched := errors.AsType[*core.LoopVersionConflictError](err)
		if !conflictMatched {
			t.Fatalf("PatchLoop(stale) error = %v, want LoopVersionConflictError", err)
		}
		if conflict.CurrentVersion != 2 {
			t.Fatalf("PatchLoop(stale) current version = %d, want 2", conflict.CurrentVersion)
		}

		expected = 2
		_, err = service.PatchLoop(ctx, "ws-1", store.DefaultProfileID, "alpha", contract.PatchLoopRequest{
			ExpectedVersion: &expected,
			Definition:      loopAPITestDocument(t, "alpha", 1, "mismatched client version"),
		})
		if !errors.Is(err, looppkg.ErrValidation) {
			t.Fatalf("PatchLoop(mismatched definition version) error = %v, want ErrValidation", err)
		}
	})

	t.Run("Should return created loops before asynchronous catalog projection runs", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		db := openDaemonTestGlobalDB(t)
		homePaths := testHomePaths(t)
		workspaceRoot := filepath.Join(t.TempDir(), "workspace")
		if err := os.MkdirAll(workspaceRoot, 0o755); err != nil {
			t.Fatalf("MkdirAll(workspaceRoot) error = %v", err)
		}
		now := time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)
		if err := db.InsertWorkspace(ctx, workspacepkg.Workspace{
			ID:        "ws-create",
			Name:      "workspace-create",
			RootDir:   workspaceRoot,
			CreatedAt: now,
			UpdatedAt: now,
		}); err != nil {
			t.Fatalf("InsertWorkspace() error = %v", err)
		}
		resolver, err := workspacepkg.NewResolver(
			db,
			workspacepkg.WithHomePaths(homePaths),
			workspacepkg.WithLogger(discardLogger()),
		)
		if err != nil {
			t.Fatalf("workspace.NewResolver() error = %v", err)
		}

		catalog := newResourceCatalog(looppkg.CloneResourceSpec)
		service := &daemonLoopAPIService{
			catalog:           catalog,
			publisher:         &loopAPITestPublisher{},
			workspaceResolver: resolver,
			now:               func() time.Time { return now },
		}
		def := loopAPITestDocument(t, "alpha", 999, "created publish")

		// The same empty catalog owns the missing-fork and fresh-create boundaries.
		_, err = service.CreateLoop(
			ctx, "ws-create", store.DefaultProfileID, contract.CreateLoopRequest{ForkFromName: "missing-loop"},
		)
		if !errors.Is(err, looppkg.ErrDefinitionNotFound) {
			t.Fatalf("CreateLoop(fork missing) error = %v, want ErrDefinitionNotFound", err)
		}

		response, err := service.CreateLoop(
			ctx, "ws-create", store.DefaultProfileID, contract.CreateLoopRequest{Definition: &def},
		)
		if err != nil {
			t.Fatalf("CreateLoop() error = %v", err)
		}
		if response.Loop.Name != "alpha" || response.Loop.Version != 1 {
			t.Fatalf("CreateLoop() payload = %#v, want alpha version 1", response.Loop)
		}

		getResponse, err := service.GetLoop(ctx, "ws-create", store.DefaultProfileID, "alpha")
		if err != nil {
			t.Fatalf("GetLoop(created) error = %v", err)
		}
		if getResponse.Loop.Name != "alpha" || getResponse.Loop.Version != 1 {
			t.Fatalf("GetLoop(created) payload = %#v, want alpha version 1", getResponse.Loop)
		}

		_, err = service.CreateLoop(
			ctx, "ws-create", store.DefaultProfileID, contract.CreateLoopRequest{Definition: &def},
		)
		if !errors.Is(err, looppkg.ErrDefinitionExists) {
			t.Fatalf("CreateLoop(duplicate) error = %v, want ErrDefinitionExists", err)
		}
	})

	t.Run("Should fork a file-backed extension Loop into the workspace", func(t *testing.T) {
		t.Parallel()

		fixture := newLoopAPIForkFixture(t)

		// Rejected source deletion leaves the same source available for a workspace fork.
		before, err := os.ReadFile(fixture.sourcePath)
		if err != nil {
			t.Fatalf("ReadFile(source before delete) error = %v", err)
		}

		err = fixture.service.DeleteLoop(
			fixture.ctx, fixture.workspaceID, store.DefaultProfileID, "implement-tasks",
		)
		if !errors.Is(err, looppkg.ErrDefinitionReadOnly) {
			t.Fatalf("DeleteLoop(read-only) error = %v, want ErrDefinitionReadOnly", err)
		}
		after, err := os.ReadFile(fixture.sourcePath)
		if err != nil {
			t.Fatalf("ReadFile(source after delete) error = %v", err)
		}
		if !bytes.Equal(after, before) {
			t.Fatal("read-only definition changed after rejected deletion")
		}
		if _, err := fixture.service.GetLoop(
			fixture.ctx,
			fixture.workspaceID,
			store.DefaultProfileID,
			"implement-tasks",
		); err != nil {
			t.Fatalf("GetLoop(after rejected delete) error = %v", err)
		}

		response, err := fixture.service.CreateLoop(
			fixture.ctx, fixture.workspaceID, store.DefaultProfileID, contract.CreateLoopRequest{
				ForkFromName: "implement-tasks",
			})
		if err != nil {
			t.Fatalf("CreateLoop(fork extension) error = %v", err)
		}
		if got, want := response.Loop.Source, contract.LoopSourceWorkspace; got != want {
			t.Fatalf("CreateLoop(fork extension) source = %q, want %q", got, want)
		}
		if _, _, err := looppkg.ParseResourceFile(fixture.forkPath, looppkg.ResourceParseOptions{
			Source: looppkg.SourceWorkspace,
			Linter: newLoopLinterWithSchemaSource(newLoopToolSchemaSource(fixture.ctx, fixture.registry)),
		}); err != nil {
			t.Fatalf("ParseResourceFile(fork) error = %v", err)
		}
		if fixture.sourcePath == fixture.forkPath {
			t.Fatalf("fork path = source path %q, want a workspace-owned copy", fixture.forkPath)
		}

		definition := response.Loop.Definition
		definition.Meta.Version = response.Loop.Version
		definition.Meta.Description = "first workspace edit"
		_, err = fixture.service.PatchLoop(
			fixture.ctx,
			fixture.workspaceID,
			store.DefaultProfileID,
			response.Loop.Name,
			contract.PatchLoopRequest{Definition: definition},
		)
		if !errors.Is(err, looppkg.ErrValidation) || !strings.Contains(err.Error(), "expected_version is required") {
			t.Fatalf("PatchLoop(fork without CAS) error = %v, want required expected_version validation", err)
		}

		expectedVersion := 0
		published, err := fixture.service.PatchLoop(
			fixture.ctx,
			fixture.workspaceID,
			store.DefaultProfileID,
			response.Loop.Name,
			contract.PatchLoopRequest{
				ExpectedVersion: &expectedVersion,
				Definition:      definition,
			},
		)
		if err != nil {
			t.Fatalf("PatchLoop(fork version zero) error = %v", err)
		}
		if got, want := published.Loop.Version, 1; got != want {
			t.Fatalf("PatchLoop(fork version zero) version = %d, want %d", got, want)
		}
	})

	t.Run("Should delete definition sidecars before recreating the same name", func(t *testing.T) {
		t.Parallel()

		fixture := newLoopAPIForkFixture(t)
		fixture.service.publisher = &loopAPITestPublisher{syncFn: func(context.Context) error {
			if _, err := os.Stat(fixture.forkPath); errors.Is(err, os.ErrNotExist) {
				removeLoopAPIFixtureWorkspaceRecord(&fixture)
				return nil
			} else if err != nil {
				return fmt.Errorf("inspect workspace loop: %w", err)
			}
			return nil
		}}
		created, err := fixture.service.CreateLoop(
			fixture.ctx,
			fixture.workspaceID,
			store.DefaultProfileID,
			contract.CreateLoopRequest{ForkFromName: "implement-tasks"},
		)
		if err != nil {
			t.Fatalf("CreateLoop(first) error = %v", err)
		}
		if err := fixture.service.persistence.UpsertLoopConfig(
			fixture.ctx,
			looppkg.WorkspaceID(fixture.workspaceID), store.DefaultProfileID, created.Loop.Name,
			looppkg.LoopConfig{IterationCap: new(7)},
		); err != nil {
			t.Fatalf("UpsertLoopConfig() error = %v", err)
		}
		if _, err := fixture.service.PutLoopAnnotations(
			fixture.ctx,
			fixture.workspaceID,
			store.DefaultProfileID,
			created.Loop.Name,
			contract.PutLoopAnnotationsRequest{Annotations: []contract.LoopAnnotationPayload{{
				NodeID: "target_input",
				X:      10,
				Y:      20,
			}}},
		); err != nil {
			t.Fatalf("PutLoopAnnotations() error = %v", err)
		}

		if err := fixture.service.DeleteLoop(
			fixture.ctx, fixture.workspaceID, store.DefaultProfileID, created.Loop.Name,
		); err != nil {
			t.Fatalf("DeleteLoop() error = %v", err)
		}
		if _, err := fixture.service.CreateLoop(
			fixture.ctx,
			fixture.workspaceID,
			store.DefaultProfileID,
			contract.CreateLoopRequest{ForkFromName: "implement-tasks"},
		); err != nil {
			t.Fatalf("CreateLoop(recreate) error = %v", err)
		}
		if _, err := fixture.service.persistence.GetLoopConfig(
			fixture.ctx,
			looppkg.WorkspaceID(fixture.workspaceID), store.DefaultProfileID, created.Loop.Name,
		); !errors.Is(err, looppkg.ErrConfigNotFound) {
			t.Fatalf("GetLoopConfig(after recreate) error = %v, want ErrConfigNotFound", err)
		}
		annotations, err := fixture.service.persistence.ListLoopUIAnnotations(
			fixture.ctx,
			looppkg.WorkspaceID(fixture.workspaceID), store.DefaultProfileID, created.Loop.Name,
		)
		if err != nil {
			t.Fatalf("ListLoopUIAnnotations(after recreate) error = %v", err)
		}
		if len(annotations) != 0 {
			t.Fatalf("annotations after recreate = %#v, want empty", annotations)
		}
	})

	t.Run("Should restore definition and sidecars when catalog sync fails", func(t *testing.T) {
		t.Parallel()

		fixture := newLoopAPIForkFixture(t)
		created, err := fixture.service.CreateLoop(
			fixture.ctx,
			fixture.workspaceID,
			store.DefaultProfileID,
			contract.CreateLoopRequest{ForkFromName: "implement-tasks"},
		)
		if err != nil {
			t.Fatalf("CreateLoop() error = %v", err)
		}
		if err := fixture.service.persistence.UpsertLoopConfig(
			fixture.ctx,
			looppkg.WorkspaceID(fixture.workspaceID), store.DefaultProfileID, created.Loop.Name,
			looppkg.LoopConfig{IterationCap: new(7)},
		); err != nil {
			t.Fatalf("UpsertLoopConfig() error = %v", err)
		}
		if _, err := fixture.service.PutLoopAnnotations(
			fixture.ctx,
			fixture.workspaceID,
			store.DefaultProfileID,
			created.Loop.Name,
			contract.PutLoopAnnotationsRequest{Annotations: []contract.LoopAnnotationPayload{{
				NodeID: "target_input",
				X:      10,
				Y:      20,
			}}},
		); err != nil {
			t.Fatalf("PutLoopAnnotations() error = %v", err)
		}

		requestCtx, cancel := context.WithCancel(fixture.ctx)
		defer cancel()
		syncErr := errors.New("sync deleted loop resources")
		firstSync := true
		publisher := &loopAPITestPublisher{syncFn: func(ctx context.Context) error {
			if firstSync {
				firstSync = false
				cancel()
				return syncErr
			}
			return ctx.Err()
		}}
		fixture.service.publisher = publisher

		err = fixture.service.DeleteLoop(
			requestCtx, fixture.workspaceID, store.DefaultProfileID, created.Loop.Name,
		)
		if !errors.Is(err, syncErr) {
			t.Fatalf("DeleteLoop(sync failure) error = %v, want injected sync error", err)
		}
		if got, want := publisher.calls, 2; got != want {
			t.Fatalf("publisher.Sync() calls = %d, want %d including rollback reconcile", got, want)
		}
		if _, err := os.Stat(fixture.forkPath); err != nil {
			t.Fatalf("Stat(restored definition) error = %v", err)
		}
		config, err := fixture.service.persistence.GetLoopConfig(
			fixture.ctx,
			looppkg.WorkspaceID(fixture.workspaceID), store.DefaultProfileID, created.Loop.Name,
		)
		if err != nil {
			t.Fatalf("GetLoopConfig(after rollback) error = %v", err)
		}
		if config.IterationCap == nil || *config.IterationCap != 7 {
			t.Fatalf("config after rollback = %#v, want iteration cap 7", config)
		}
		annotations, err := fixture.service.persistence.ListLoopUIAnnotations(
			fixture.ctx,
			looppkg.WorkspaceID(fixture.workspaceID), store.DefaultProfileID, created.Loop.Name,
		)
		if err != nil {
			t.Fatalf("ListLoopUIAnnotations(after rollback) error = %v", err)
		}
		if len(annotations) != 1 || annotations[0].NodeID != "target_input" {
			t.Fatalf("annotations after rollback = %#v, want preserved target_input", annotations)
		}
	})

	t.Run("Should remove the workspace fork after post-copy failures", func(t *testing.T) {
		t.Parallel()

		syncErr := errors.New("sync fork resources")
		tests := []struct {
			name      string
			configure func(*loopAPIForkFixture)
			matches   func(error) bool
		}{
			{
				name: "Should roll back after resource sync fails",
				configure: func(fixture *loopAPIForkFixture) {
					requestCtx, cancel := context.WithCancel(fixture.ctx)
					fixture.ctx = requestCtx
					firstSync := true
					fixture.service.publisher = &loopAPITestPublisher{syncFn: func(ctx context.Context) error {
						if firstSync {
							firstSync = false
							cancel()
							return syncErr
						}
						return ctx.Err()
					}}
				},
				matches: func(err error) bool { return errors.Is(err, syncErr) },
			},
			{
				name: "Should roll back after response projection fails",
				configure: func(fixture *loopAPIForkFixture) {
					fixture.service.publisher = &loopAPITestPublisher{syncFn: func(context.Context) error {
						if _, err := os.Stat(fixture.forkPath); errors.Is(err, os.ErrNotExist) {
							removeLoopAPIFixtureWorkspaceRecord(fixture)
							return nil
						} else if err != nil {
							return fmt.Errorf("inspect copied fork: %w", err)
						}
						if _, _, err := fixture.service.refreshCatalogLoopRecordFromFile(
							fixture.ctx,
							fixture.forkPath,
							looppkg.WorkspaceID(fixture.workspaceID),
							store.DefaultProfileID,
							"implement-tasks",
						); err != nil {
							return fmt.Errorf("project copied fork: %w", err)
						}
						data, err := os.ReadFile(fixture.forkPath)
						if err != nil {
							return fmt.Errorf("read copied fork: %w", err)
						}
						data = []byte(strings.Replace(string(data), "name: implement-tasks", "name: other", 1))
						if err := os.WriteFile(fixture.forkPath, data, 0o600); err != nil {
							return fmt.Errorf("corrupt copied fork: %w", err)
						}
						return nil
					}}
				},
				matches: func(err error) bool { return errors.Is(err, looppkg.ErrValidation) },
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				fixture := newLoopAPIForkFixture(t)
				tt.configure(&fixture)
				_, err := fixture.service.CreateLoop(
					fixture.ctx,
					fixture.workspaceID,
					store.DefaultProfileID,
					contract.CreateLoopRequest{ForkFromName: "implement-tasks"},
				)
				if !tt.matches(err) {
					t.Fatalf("CreateLoop(fork failure) error = %v, want injected post-copy failure", err)
				}
				if _, statErr := os.Stat(filepath.Dir(fixture.forkPath)); !errors.Is(statErr, os.ErrNotExist) {
					t.Fatalf("Stat(fork directory) error = %v, want os.ErrNotExist", statErr)
				}
				publisher, ok := fixture.service.publisher.(*loopAPITestPublisher)
				if !ok {
					t.Fatalf("publisher type = %T, want *loopAPITestPublisher", fixture.service.publisher)
				}
				if got, want := publisher.calls, 2; got != want {
					t.Fatalf("publisher.Sync() calls = %d, want %d after cleanup reconciliation", got, want)
				}
				resolved := looppkg.ResolveEffectiveResources(
					fixture.service.catalog.Snapshot(),
					looppkg.ResourceLens{
						WorkspaceID: fixture.workspaceID,
						ProfileID:   store.DefaultProfileID,
						ProfileName: "default",
					},
				)
				if got, want := len(resolved), 1; got != want {
					t.Fatalf("len(resolved loops after rollback) = %d, want %d", got, want)
				}
				if got, want := resolved[0].Spec.Source, looppkg.SourceMarketplace; got != want {
					t.Fatalf("resolved source after rollback = %q, want %q", got, want)
				}
			})
		}
	})

	t.Run("Should upsert published record without dropping existing catalog records", func(t *testing.T) {
		t.Parallel()

		catalog := newResourceCatalog(looppkg.CloneResourceSpec)
		otherSpec := testLoopSpec(t, "other", looppkg.SourceMarketplace)
		oldSpec := testLoopSpec(t, "alpha", looppkg.SourceWorkspace)
		scope := resources.ResourceScope{Kind: resources.ResourceScopeKindWorkspace, ID: "ws-1"}
		catalog.Replace(1, []resources.Record[looppkg.ResourceSpec]{
			{ID: "loop:ext:other", Version: 1, Scope: resources.ResourceScope{}, Spec: otherSpec},
			{ID: "loop:ws-1:alpha:old", Version: 1, Scope: scope, Spec: oldSpec},
		})
		service := &daemonLoopAPIService{catalog: catalog}

		nextSpec := testLoopSpec(t, "alpha", looppkg.SourceWorkspace)
		nextSpec.Description = "updated"
		service.upsertPublishedLoopRecord(resources.Record[looppkg.ResourceSpec]{
			ID:      "loop:ws-1:alpha:new",
			Version: 2,
			Scope:   scope,
			Spec:    nextSpec,
		})

		records := catalog.Snapshot()
		if got, want := len(records), 2; got != want {
			t.Fatalf("len(catalog.Snapshot()) = %d, want %d: %#v", got, want, records)
		}
		if got, want := catalog.Revision(), int64(2); got != want {
			t.Fatalf("catalog.Revision() = %d, want %d", got, want)
		}
		if got, want := records[0].Spec.Name, "other"; got != want {
			t.Fatalf("records[0].Spec.Name = %q, want %q", got, want)
		}
		if got, want := records[1].ID, "loop:ws-1:alpha:new"; got != want {
			t.Fatalf("records[1].ID = %q, want %q", got, want)
		}
		if got, want := records[1].Spec.Description, "updated"; got != want {
			t.Fatalf("records[1].Spec.Description = %q, want %q", got, want)
		}
	})

	t.Run("Should classify absent definitions as not found", func(t *testing.T) {
		t.Parallel()

		service := &daemonLoopAPIService{catalog: newResourceCatalog(looppkg.CloneResourceSpec)}
		if _, err := service.GetLoop(
			testutil.Context(t),
			"ws-1",
			store.DefaultProfileID,
			"missing",
		); !errors.Is(err, looppkg.ErrDefinitionNotFound) {
			t.Fatalf("GetLoop(missing) error = %v, want ErrDefinitionNotFound", err)
		}
		if _, err := service.GetLoop(
			testutil.Context(t),
			"ws-1",
			store.DefaultProfileID,
			"MyLoop",
		); !errors.Is(err, looppkg.ErrValidation) {
			t.Fatalf("GetLoop(malformed name) error = %v, want ErrValidation", err)
		}
	})
}

func TestLoopSourceSyncerShouldProjectAndDeleteManagedRecords(t *testing.T) {
	t.Parallel()

	t.Run("Should write desired loops and delete stale managed loops", func(t *testing.T) {
		t.Parallel()

		db := openDaemonTestGlobalDB(t)
		kernel, err := resources.NewKernel(db.DB())
		if err != nil {
			t.Fatalf("resources.NewKernel() error = %v", err)
		}
		codec, err := looppkg.NewResourceCodec()
		if err != nil {
			t.Fatalf("looppkg.NewResourceCodec() error = %v", err)
		}
		store, err := resources.NewStore[looppkg.ResourceSpec](kernel, codec)
		if err != nil {
			t.Fatalf("resources.NewStore() error = %v", err)
		}

		providerItems := []loopPublicationInput{
			{
				sourceKey: "test/global/loop-a",
				scope:     resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
				spec:      testLoopSpec(t, "loop-a", looppkg.SourceUser),
			},
		}
		syncer := newLoopSourceSyncer(
			store,
			codec,
			loopSyncActor(),
			discardLogger(),
			nil,
			func(context.Context) (loopDeclarations, error) {
				return loopDeclarations{loops: slices.Clone(providerItems)}, nil
			},
		)

		if err := syncer.Sync(t.Context()); err != nil {
			t.Fatalf("Sync(first) error = %v", err)
		}
		records, err := store.List(
			t.Context(),
			loopSyncActor(),
			resources.ResourceFilter{Kind: looppkg.ResourceKind},
		)
		if err != nil {
			t.Fatalf("store.List(first) error = %v", err)
		}
		if got, want := len(records), 1; got != want {
			t.Fatalf("len(records first) = %d, want %d", got, want)
		}
		if got, want := records[0].Spec.Name, "loop-a"; got != want {
			t.Fatalf("records[0].Spec.Name = %q, want %q", got, want)
		}

		providerItems = nil
		if err := syncer.Sync(t.Context()); err != nil {
			t.Fatalf("Sync(second) error = %v", err)
		}
		records, err = store.List(
			t.Context(),
			loopSyncActor(),
			resources.ResourceFilter{Kind: looppkg.ResourceKind},
		)
		if err != nil {
			t.Fatalf("store.List(second) error = %v", err)
		}
		if got := len(records); got != 0 {
			t.Fatalf("len(records second) = %d, want 0", got)
		}
	})

	// Invariant: a Loop file that does not load keeps its published version and never stops the other Loops.
	t.Run("Should keep the published version of a broken loop and publish the others", func(t *testing.T) {
		t.Parallel()

		db := openDaemonTestGlobalDB(t)
		kernel, err := resources.NewKernel(db.DB())
		if err != nil {
			t.Fatalf("resources.NewKernel() error = %v", err)
		}
		codec, err := looppkg.NewResourceCodec()
		if err != nil {
			t.Fatalf("looppkg.NewResourceCodec() error = %v", err)
		}
		store, err := resources.NewStore[looppkg.ResourceSpec](kernel, codec)
		if err != nil {
			t.Fatalf("resources.NewStore() error = %v", err)
		}
		homePaths := testHomePaths(t)
		writeLoop := func(name string, description string) string {
			t.Helper()
			path := filepath.Join(homePaths.LoopsDir, name, looppkg.DefinitionFileName)
			writeDaemonFile(t, path, testLoopYAML(name, description))
			return path
		}
		syncer, ok := newLoopSourceSyncer(
			store, codec, loopSyncActor(), discardLogger(), nil,
			daemonLoopDeclarationProvider(homePaths, nil, nil, discardLogger()),
		).(*loopSourceSyncer)
		if !ok {
			t.Fatal("newLoopSourceSyncer() did not return a loop syncer")
		}
		syncer.held = newHeldSourceTracker(discardLogger(), nil)
		requirePublished := func(want map[string]string) {
			t.Helper()
			if err := syncer.Sync(t.Context()); err != nil {
				t.Fatalf("Sync() error = %v", err)
			}
			records, err := store.List(
				t.Context(), loopSyncActor(), resources.ResourceFilter{Kind: looppkg.ResourceKind},
			)
			if err != nil {
				t.Fatalf("store.List() error = %v", err)
			}
			got := make(map[string]string, len(records))
			for idx := range records {
				got[records[idx].Spec.Name] = records[idx].Spec.Description
			}
			if !maps.Equal(got, want) {
				t.Fatalf("published loops = %v, want %v", got, want)
			}
		}

		brokenPath := writeLoop("guarded", "first")
		writeLoop("healthy", "first")
		requirePublished(map[string]string{"guarded": "first", "healthy": "first"})

		writeDaemonFile(t, brokenPath, "meta: [\n")
		writeLoop("healthy", "second")
		requirePublished(map[string]string{"guarded": "first", "healthy": "second"})
		held := syncer.held.HeldSourceDiagnostics()
		if len(held) != 1 || held[0].Path != brokenPath || !strings.Contains(held[0].Message, "guarded") {
			t.Fatalf("held sources = %#v, want the broken loop file", held)
		}

		if err := os.RemoveAll(filepath.Dir(brokenPath)); err != nil {
			t.Fatal(err)
		}
		requirePublished(map[string]string{"healthy": "second"})
		if held := syncer.held.HeldSourceDiagnostics(); len(held) != 0 {
			t.Fatalf("held sources = %#v, want none after the removal", held)
		}
	})
}

func TestLoopSourceSyncerShouldSerializeConvergence(t *testing.T) {
	t.Parallel()

	t.Run("Should serialize concurrent Sync calls into ordered convergence passes", func(t *testing.T) {
		t.Parallel()

		db := openDaemonTestGlobalDB(t)
		kernel, err := resources.NewKernel(db.DB())
		if err != nil {
			t.Fatalf("resources.NewKernel() error = %v", err)
		}
		codec, err := looppkg.NewResourceCodec()
		if err != nil {
			t.Fatalf("looppkg.NewResourceCodec() error = %v", err)
		}
		store, err := resources.NewStore[looppkg.ResourceSpec](kernel, codec)
		if err != nil {
			t.Fatalf("resources.NewStore() error = %v", err)
		}

		entered := make(chan int, 2)
		release := make(chan struct{})
		releaseOnce := sync.OnceFunc(func() { close(release) })
		defer releaseOnce()
		wantErr := errors.New("stop after provider")
		var calls atomic.Int32
		syncer := newLoopSourceSyncer(
			store,
			codec,
			loopSyncActor(),
			discardLogger(),
			nil,
			func(context.Context) (loopDeclarations, error) {
				entered <- int(calls.Add(1))
				<-release
				return loopDeclarations{}, wantErr
			},
		)

		firstDone := make(chan error, 1)
		go func() {
			firstDone <- syncer.Sync(t.Context())
		}()
		if call := <-entered; call != 1 {
			t.Fatalf("first provider call = %d, want 1", call)
		}

		secondDone := make(chan error, 1)
		go func() {
			secondDone <- syncer.Sync(t.Context())
		}()
		select {
		case call := <-entered:
			t.Fatalf("provider call %d entered before the first convergence pass released", call)
		case <-time.After(25 * time.Millisecond):
		}

		releaseOnce()
		if err := <-firstDone; !errors.Is(err, wantErr) {
			t.Fatalf("first Sync() error = %v, want %v", err, wantErr)
		}
		if call := <-entered; call != 2 {
			t.Fatalf("second provider call = %d, want 2", call)
		}
		if err := <-secondDone; !errors.Is(err, wantErr) {
			t.Fatalf("second Sync() error = %v, want %v", err, wantErr)
		}
	})
}

func testLoopSpec(t *testing.T, name string, source looppkg.Source) looppkg.ResourceSpec {
	t.Helper()

	opts := looppkg.ResourceParseOptions{
		Source:   source,
		FilePath: "/tmp/" + name + "/loop.yaml",
	}
	spec, _, err := looppkg.ParseResource([]byte(testLoopYAML(name, "test")), opts)
	if err != nil {
		t.Fatalf("looppkg.ParseResource(%q) error = %v", name, err)
	}
	return spec
}

func testLoopYAML(name string, description string) string {
	return `apiVersion: compozy.loop/v1
kind: Loop
meta:
  name: ` + name + `
  version: 1
  description: ` + description + `
  catalog:
    use_when: Test daemon projection
    keywords: [projection]
    category: test
concurrency: queue
inputs:
  target:
    type: string
    required: true
contract:
  goal: Test daemon projection
  definition_of_done: Projection works
  terminal_states: [done, failed]
  iteration_cap: 3
  no_progress:
    window: 2
  budget:
    tokens: 0
    wall_clock_sec: 0
    on_exceeded: halt
start:
  - kind: cli
graph:
  nodes:
    - id: target_input
      class: source
      kind: input
      input_ref: target
    - id: normalize_target
      class: action
      kind: transform
      params:
        map:
          target:
            value: ok
  edges:
    - from: target_input
      to: normalize_target
`
}

type loopAPITestPublisher struct {
	calls  int
	syncFn func(context.Context) error
}

func (p *loopAPITestPublisher) Sync(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("loop api test publisher: %w", err)
	}
	p.calls++
	if p.syncFn != nil {
		return p.syncFn(ctx)
	}
	return nil
}

type loopAPIForkFixture struct {
	ctx         context.Context
	service     *daemonLoopAPIService
	workspaceID string
	registry    toolspkg.Registry
	sourcePath  string
	forkPath    string
}

func newLoopAPIForkFixture(t *testing.T) loopAPIForkFixture {
	t.Helper()

	ctx := testutil.Context(t)
	db := openDaemonTestGlobalDB(t)
	homePaths := testHomePaths(t)
	workspaceID := "ws-fork-extension"
	workspaceRoot := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(workspaceRoot, 0o755); err != nil {
		t.Fatalf("MkdirAll(workspaceRoot) error = %v", err)
	}
	now := time.Date(2026, 7, 13, 12, 0, 0, 0, time.UTC)
	if err := db.InsertWorkspace(ctx, workspacepkg.Workspace{
		ID:        workspaceID,
		Name:      "workspace-fork-extension",
		RootDir:   workspaceRoot,
		CreatedAt: now,
		UpdatedAt: now,
	}); err != nil {
		t.Fatalf("InsertWorkspace() error = %v", err)
	}
	resolver, err := workspacepkg.NewResolver(
		db,
		workspacepkg.WithHomePaths(homePaths),
		workspacepkg.WithLogger(discardLogger()),
	)
	if err != nil {
		t.Fatalf("workspace.NewResolver() error = %v", err)
	}
	descriptor := loopToolSchemaDescriptor(t)
	registry := loopToolSchemaRegistry{views: map[toolspkg.ToolID]toolspkg.ToolView{
		descriptor.ID: {Descriptor: descriptor},
	}}
	definition := strings.Replace(
		testLoopYAML("implement-tasks", "extension source"),
		"version: 1",
		"version: 0",
		1,
	)
	definition = strings.Replace(
		definition,
		"kind: transform",
		"kind: "+descriptor.ID.String(),
		1,
	)
	sourceSpec, sourcePath, err := looppkg.WriteDefinition(
		t.TempDir(),
		[]byte(definition),
		looppkg.WriteDefinitionOptions{
			Source: looppkg.SourceMarketplace,
			Linter: newLoopLinterWithSchemaSource(newLoopToolSchemaSource(ctx, registry)),
		},
	)
	if err != nil {
		t.Fatalf("WriteDefinition(source) error = %v", err)
	}
	catalog := newResourceCatalog(looppkg.CloneResourceSpec)
	catalog.Replace(1, []resources.Record[looppkg.ResourceSpec]{
		{
			ID:      "loop:extension:implement-tasks",
			Version: 1,
			Scope:   resources.ResourceScope{Kind: resources.ResourceScopeKindUser},
			Spec:    sourceSpec,
		},
	})
	return loopAPIForkFixture{
		ctx:         ctx,
		workspaceID: workspaceID,
		registry:    registry,
		sourcePath:  sourcePath,
		forkPath: filepath.Join(
			workspaceRoot,
			compozyconfig.DirName,
			compozyconfig.LoopsDirName,
			"implement-tasks",
			looppkg.DefinitionFileName,
		),
		service: &daemonLoopAPIService{
			persistence:       db,
			catalog:           catalog,
			publisher:         &loopAPITestPublisher{},
			toolRegistry:      registry,
			workspaceResolver: resolver,
			now:               func() time.Time { return now },
		},
	}
}

func removeLoopAPIFixtureWorkspaceRecord(fixture *loopAPIForkFixture) {
	fixture.service.catalog.Update(func(
		records []resources.Record[looppkg.ResourceSpec],
	) []resources.Record[looppkg.ResourceSpec] {
		filtered := make([]resources.Record[looppkg.ResourceSpec], 0, len(records))
		for _, record := range records {
			scope := record.Scope.Normalize()
			if scope.Kind == resources.ResourceScopeKindWorkspace &&
				scope.ID == fixture.workspaceID &&
				record.Spec.Name == "implement-tasks" {
				continue
			}
			filtered = append(filtered, record)
		}
		return filtered
	})
}

func loopAPITestDefinition(t *testing.T, name string, version int, description string) dsl.Definition {
	t.Helper()

	raw := strings.Replace(testLoopYAML(name, description), "version: 1", fmt.Sprintf("version: %d", version), 1)
	def, err := dsl.Parse([]byte(raw))
	if err != nil {
		t.Fatalf("dsl.Parse(%q) error = %v", name, err)
	}
	def.Normalize()
	return def
}

func loopAPITestDocument(t *testing.T, name string, version int, description string) contract.LoopDefinitionDocument {
	t.Helper()

	document, err := contract.NewLoopDefinitionDocument(loopAPITestDefinition(t, name, version, description))
	if err != nil {
		t.Fatalf("NewLoopDefinitionDocument(%q) error = %v", name, err)
	}
	return document
}

func readLoopDefinitionFile(t *testing.T, path string) dsl.Definition {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%q) error = %v", path, err)
	}
	def, err := dsl.Parse(data)
	if err != nil {
		t.Fatalf("dsl.Parse(%q) error = %v", path, err)
	}
	return def
}
