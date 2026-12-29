package session

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type reparentHarness struct {
	*harness
	db *globaldb.GlobalDB
}

func newReparentHarness(t *testing.T) *reparentHarness {
	t.Helper()
	return newReparentHarnessFrom(t, newHarness(t))
}

// newSpawnReparentHarness supports governed spawns, whose tool narrowing needs hosted MCP.
func newSpawnReparentHarness(t *testing.T) *reparentHarness {
	t.Helper()
	return newReparentHarnessFrom(t, newHostedMCPHarness(t))
}

// failingLineageCatalog pauses a take-over at the transaction boundary before refusing it.
type failingLineageCatalog struct {
	*globaldb.GlobalDB
	cancel  context.CancelFunc
	entered chan struct{}
	release chan struct{}
}

// SetSessionMessageCommitSignal is empty because the harness supplies the database after the manager.
func (*failingLineageCatalog) SetSessionMessageCommitSignal(func(string, store.SessionMessageReceipt)) {
}

func (c *failingLineageCatalog) UpdateSessionLineages(
	ctx context.Context, workspace string, updates []store.SessionLineageUpdate,
) error {
	if c.cancel == nil {
		return c.GlobalDB.UpdateSessionLineages(ctx, workspace, updates)
	}
	close(c.entered)
	select {
	case <-c.release:
	case <-ctx.Done():
		return ctx.Err()
	}
	c.cancel()
	return errors.New("lineage transaction unavailable")
}

func newReparentHarnessFrom(t *testing.T, h *harness, catalog ...store.SessionCatalog) *reparentHarness {
	t.Helper()
	db := openManagerInputQueueStore(t)
	registerManagerInputQueueWorkspace(t, db, h)
	var sessionCatalog store.SessionCatalog = db
	if len(catalog) > 0 {
		sessionCatalog = catalog[0]
	}
	h.manager = newManagerWithHarness(
		t, h, WithSessionCatalog(sessionCatalog), WithHostedMCPLauncher(h.manager.hostedMCP),
	)
	cleanupTestManager(t, h.manager)
	return &reparentHarness{harness: h, db: db}
}

func (h *reparentHarness) create(t *testing.T, parentID string) *Session {
	t.Helper()
	opts := CreateOpts{AgentName: "coder", Name: "reparent", Workspace: h.workspaceID}
	if parentID != "" {
		opts.Lineage = &store.SessionLineage{ParentSessionID: parentID}
	}
	created, err := h.manager.Create(testutil.Context(t), &(opts))
	if err != nil {
		t.Fatalf("Create(parent=%q) error = %v", parentID, err)
	}
	return created
}

func (h *reparentHarness) createStopped(t *testing.T, parentID string) *Session {
	t.Helper()
	created := h.create(t, parentID)
	if err := h.manager.Stop(testutil.Context(t), created.ID); err != nil {
		t.Fatalf("Stop(%q) error = %v", created.ID, err)
	}
	return created
}

func (h *reparentHarness) spawnParent(t *testing.T) *Session {
	t.Helper()
	parent, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
		AgentName: "coder", Name: "orchestrator", Workspace: h.workspaceID, Type: SessionTypeUser,
		Lineage: &store.SessionLineage{
			SpawnBudget: store.SessionSpawnBudget{MaxChildren: 2, MaxDepth: 1},
			PermissionPolicy: store.FreezePermissionPolicy(
				store.SessionPermissionPolicy{Tools: []string{testToolRead}},
			),
		},
	}))
	if err != nil {
		t.Fatalf("Create(spawn parent) error = %v", err)
	}
	return parent
}

func (h *reparentHarness) catalogLineage(t *testing.T, sessionID string) store.SessionLineage {
	t.Helper()
	rows, err := h.db.ListSessions(testutil.Context(t), store.SessionListQuery{
		ReadScope: store.ReadScope{AllProfiles: true},
		ID:        sessionID,
	})
	if err != nil || len(rows) != 1 || rows[0].Lineage == nil {
		t.Fatalf("ListSessions(%q) = %#v, %v; want one row with lineage", sessionID, rows, err)
	}
	return *store.NormalizeSessionLineage(sessionID, rows[0].Lineage)
}

type wantLineage struct {
	parent string
	root   string
	depth  int
	kind   store.LineageKind
}

func assertReparentLineage(t *testing.T, h *reparentHarness, session *Session, want wantLineage) {
	t.Helper()
	meta := readMeta(t, session.MetaPath())
	sources := map[string]store.SessionLineage{
		"meta":    *store.NormalizeSessionLineage(session.ID, meta.Lineage),
		"catalog": h.catalogLineage(t, session.ID),
	}
	if live, ok := h.manager.Get(session.ID); ok {
		sources["memory"] = *live.Info().Lineage
	}
	for source, got := range sources {
		if got.ParentSessionID != want.parent || got.RootSessionID != want.root ||
			got.SpawnDepth != want.depth || got.Kind != want.kind {
			t.Fatalf("%s lineage of %s = %#v, want %+v", source, session.ID, got, want)
		}
	}
}

func TestManagerAdoptSession(t *testing.T) {
	t.Parallel()

	// Invariant: adopted or detached lineage cannot mutate a replaced source or attach a child to it.
	// Owner: daemon reparenting. Suite: TestManagerAdoptSession.
	t.Run("Should refuse lineage changes involving a replaced source", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		ctx := t.Context()
		source := h.newDeriveSource(t)
		other := h.newDeriveSource(t)
		opts := h.continueOpts(source, "reparent-replaced")
		opts.ReplaceSource = true
		result, err := h.manager.ContinueSession(ctx, opts)
		if err != nil {
			t.Fatal(err)
		}
		successor := result.ChildSessionID
		before := make(map[string]store.SessionLineage)
		for _, id := range []string{source.ID, other.ID, successor} {
			meta, err := h.manager.readMetaWithContext(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			before[id] = *store.NormalizeSessionLineage(id, meta.Lineage)
		}
		_, moveErr := h.manager.AdoptSession(ctx, h.workspaceID, source.ID, other.ID)
		_, parentErr := h.manager.AdoptSession(ctx, h.workspaceID, other.ID, source.ID)
		_, detachErr := h.manager.DetachSession(ctx, h.workspaceID, source.ID)
		for _, err := range []error{moveErr, parentErr, detachErr} {
			refusal, ok := errors.AsType[*store.SessionReplacedError](err)
			if !ok || refusal.SuccessorID != successor {
				t.Fatalf("lineage mutation = %v, want successor %s", err, successor)
			}
		}
		for id, want := range before {
			meta, err := h.manager.readMetaWithContext(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			actual := store.NormalizeSessionLineage(id, meta.Lineage)
			if actual.ParentSessionID != want.ParentSessionID || actual.RootSessionID != want.RootSessionID ||
				actual.SpawnDepth != want.SpawnDepth || actual.Kind != want.Kind {
				t.Fatalf("lineage of %s after refusal = %+v, want %+v", id, actual, want)
			}
		}
	})

	t.Run(
		"Should move a promoted side with its hidden predecessors and delete them atomically after adoption",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			h := newDeriveHarness(t, func(db *globaldb.GlobalDB) Option {
				return WithSessionCatalog(&sideArchiveGuardCatalog{GlobalDB: db})
			})
			tree := &reparentHarness{harness: h.harness, db: h.db}
			main, parent := h.newDeriveSource(t), h.newDeriveSource(t)
			first := h.openSide(t, main, "adopt-switched")
			delegate := h.archivedSideDelegate(t, first)
			middle := h.switchSide(t, first, "b")
			tip := h.switchSide(t, middle, "coder")
			h.promote(t, tip)
			adopt := func() {
				t.Helper()
				if _, err := h.manager.AdoptSession(ctx, h.workspaceID, tip.ID, parent.ID); err != nil {
					t.Fatal(err)
				}
				assertReparentLineage(t, tree, tip, wantLineage{
					parent: parent.ID, root: parent.ID, depth: 1, kind: store.LineageKindProvenance,
				})
				for _, previous := range []*Session{first, middle} {
					assertReparentLineage(t, tree, previous, wantLineage{
						parent: tip.ID, root: parent.ID, depth: 2, kind: store.LineageKindSide,
					})
				}
				assertReparentLineage(t, tree, delegate, wantLineage{
					parent: first.ID, root: parent.ID, depth: 3, kind: store.LineageKindSpawn,
				})
			}
			adopt()
			if _, err := h.manager.DetachSession(ctx, h.workspaceID, tip.ID); err != nil {
				t.Fatal(err)
			}
			assertReparentLineage(t, tree, first, wantLineage{
				parent: tip.ID, root: tip.ID, depth: 1, kind: store.LineageKindSide,
			})
			adopt()

			if err := h.manager.Delete(ctx, tip.ID); !errors.Is(err, store.ErrSessionNotArchived) {
				t.Fatalf("delete without archive = %v, want a rolled back chain", err)
			}
			if err := h.manager.Shutdown(ctx); err != nil {
				t.Fatal(err)
			}
			h.restartManager(t)
			chain, err := h.db.OwnedSideChain(ctx, h.workspaceID, tip.ID)
			if err != nil || len(chain.Predecessors) != 2 || len(chain.Subagents) != 1 {
				t.Fatalf("chain after rollback = %+v, %v", chain, err)
			}
			if err := h.manager.Delete(ctx, tip.ID); err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{first.ID, middle.ID, tip.ID, delegate.ID} {
				if _, err := h.manager.Status(ctx, id); !errors.Is(err, ErrSessionNotFound) {
					t.Fatalf("deleted member %s status = %v", id, err)
				}
			}
			for _, id := range []string{main.ID, parent.ID} {
				if _, err := h.manager.Status(ctx, id); err != nil {
					t.Fatalf("lost parent %s: %v", id, err)
				}
			}
		},
	)

	t.Run("Should retain remote creator limits across adoption, detachment and resume", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, source, creator := newRemoteCreatorSession(t)
		h.promptSource(t, source.ID, "Review this change")
		parent, err := h.manager.Create(ctx, &CreateOpts{
			AgentName: "coder",
			Workspace: h.workspaceID,
			Origin:    workspaceaccess.Origin{Kind: workspaceaccess.ActorHuman},
		})
		if err != nil {
			t.Fatal(err)
		}
		if info := parent.Info(); info.EffectivePermissions != "approve-all" ||
			info.EffectiveWorkspaceAccess != workspaceaccess.Unrestricted {
			t.Fatalf("expected a wider parent, got %+v", info)
		}
		allowed := []string{toolspkg.ToolIDSkillView.String()}
		adopted, err := h.manager.AdoptSession(ctx, h.workspaceID, source.ID, parent.ID)
		if err != nil {
			t.Fatal(err)
		}
		requireCreatorCeiling(t, h, adopted, parent.ID, creator.StartedBy, allowed)
		detached, err := h.manager.DetachSession(ctx, h.workspaceID, source.ID)
		if err != nil {
			t.Fatal(err)
		}
		requireCreatorCeiling(t, h, detached, "", creator.StartedBy, allowed)
		if err := h.manager.Stop(ctx, source.ID); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Stop(ctx, parent.ID); err != nil {
			t.Fatal(err)
		}
		h.restartManager(t, creatorTestTools, creatorTestLauncher)
		resumed, err := h.manager.Resume(ctx, source.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := waitForSessionStartRun(ctx, h.manager.sessionStartRun(source.ID)); err != nil {
			t.Fatal(err)
		}
		if resumed.Info().State != StateActive {
			t.Fatalf("resumed session state = %s", resumed.Info().State)
		}
		requireCreatorCeiling(t, h, resumed.Info(), "", creator.StartedBy, allowed)
	})

	t.Run("Should adopt a parentless session and re-root its subtree", func(t *testing.T) {
		t.Parallel()

		h := newReparentHarness(t)
		top := h.createStopped(t, "")
		target := h.create(t, top.ID)
		t.Cleanup(func() { reportSessionStop(t, h.harness, target.ID) })
		source := h.createStopped(t, "")
		child := h.create(t, source.ID)
		t.Cleanup(func() { reportSessionStop(t, h.harness, child.ID) })
		grandchild := h.createStopped(t, child.ID)

		events, cancel, err := h.manager.SubscribeSessionCatalogEvents(
			testutil.Context(t),
			CatalogScope{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true},
		)
		if err != nil {
			t.Fatalf("SubscribeSessionCatalogEvents() error = %v", err)
		}
		defer cancel()

		info, err := h.manager.AdoptSession(testutil.Context(t), h.workspaceID, source.ID, target.ID)
		if err != nil {
			t.Fatalf("AdoptSession() error = %v", err)
		}
		if info.ID != source.ID || info.Lineage == nil || info.Lineage.ParentSessionID != target.ID {
			t.Fatalf("AdoptSession() info = %#v, want source adopted by %s", info, target.ID)
		}
		assertReparentLineage(t, h, source, wantLineage{
			parent: target.ID, root: top.ID, depth: 2, kind: store.LineageKindProvenance,
		})
		assertReparentLineage(t, h, child, wantLineage{
			parent: source.ID, root: top.ID, depth: 3, kind: store.LineageKindProvenance,
		})
		assertReparentLineage(t, h, grandchild, wantLineage{
			parent: child.ID, root: top.ID, depth: 4, kind: store.LineageKindProvenance,
		})

		seen := map[string]bool{}
		deadline := time.After(2 * time.Second)
		for len(seen) < 3 {
			select {
			case event := <-events:
				if event.Kind == CatalogEventUpserted {
					seen[event.SessionID] = true
				}
			case <-deadline:
				t.Fatalf("catalog upserts = %v, want source, child, and grandchild", seen)
			}
		}
		if !seen[source.ID] || !seen[child.ID] || !seen[grandchild.ID] {
			t.Fatalf("catalog upserts = %v, want source, child, and grandchild", seen)
		}
	})

	t.Run("Should detach an adopted session and restore its subtree root", func(t *testing.T) {
		t.Parallel()

		h := newReparentHarness(t)
		target := h.createStopped(t, "")
		source := h.create(t, "")
		t.Cleanup(func() { reportSessionStop(t, h.harness, source.ID) })
		child := h.createStopped(t, source.ID)
		if _, err := h.manager.AdoptSession(testutil.Context(t), h.workspaceID, source.ID, target.ID); err != nil {
			t.Fatalf("AdoptSession() error = %v", err)
		}

		info, err := h.manager.DetachSession(testutil.Context(t), h.workspaceID, source.ID)
		if err != nil {
			t.Fatalf("DetachSession() error = %v", err)
		}
		if info.Lineage == nil || info.Lineage.ParentSessionID != "" {
			t.Fatalf("DetachSession() info = %#v, want top-level", info)
		}
		assertReparentLineage(t, h, source, wantLineage{root: source.ID, kind: store.LineageKindRoot})
		assertReparentLineage(t, h, child, wantLineage{
			parent: source.ID, root: source.ID, depth: 1, kind: store.LineageKindProvenance,
		})
	})

	t.Run("Should take over a stopped spawned worker as a resumable root user session", func(t *testing.T) {
		t.Parallel()

		h := newSpawnReparentHarness(t)
		ctx := testutil.Context(t)
		parent := h.spawnParent(t)
		worker, err := h.manager.Spawn(ctx, &SpawnOpts{
			ParentSessionID:  parent.ID,
			AgentName:        "coder",
			Name:             "worker",
			TTL:              time.Hour,
			AutoStopOnParent: true,
			NotifyCreator:    true,
			PermissionPolicy: store.SessionPermissionPolicy{Tools: []string{testToolRead}},
		})
		if err != nil {
			t.Fatalf("Spawn(worker) error = %v", err)
		}
		for _, id := range []string{worker.ID, parent.ID} {
			if err := h.manager.Stop(ctx, id); err != nil {
				t.Fatalf("Stop(%q) error = %v", id, err)
			}
		}
		// Current releases persist an interrupted launch as a canceled stop.
		metaPath := worker.MetaPath()
		meta := readMeta(t, metaPath)
		meta.Failure = &store.SessionFailure{
			Kind:    store.FailureCanceled,
			Summary: `session: startup canceled for "` + worker.ID + `": spawn_reaper:parent_stopped`,
		}
		if err := store.WriteSessionMeta(metaPath, &meta); err != nil {
			t.Fatal(err)
		}

		info, err := h.manager.DetachSession(ctx, h.workspaceID, worker.ID)
		if err != nil {
			t.Fatalf("DetachSession(spawned worker) error = %v", err)
		}
		if info.Type != SessionTypeUser {
			t.Fatalf("DetachSession() type = %q, want user", info.Type)
		}
		assertReparentLineage(t, h, worker, wantLineage{root: worker.ID, kind: store.LineageKindRoot})
		selection, err := h.manager.RootLabels(
			ctx,
			store.LabelOwner{SessionID: worker.ID, WorkspaceID: h.workspaceID, ProfileID: store.DefaultProfileID},
		)
		if err != nil || selection.RootID != worker.ID || len(selection.LabelIDs) != 0 {
			t.Fatalf("worker selection %+v %v", selection, err)
		}
		meta = readMeta(t, metaPath)
		if meta.SessionType != string(SessionTypeUser) || meta.Failure == nil ||
			meta.Failure.Kind != store.FailureCanceled {
			t.Fatalf(
				"taken-over meta type=%q failure=%#v, want user with a canceled stop",
				meta.SessionType, meta.Failure,
			)
		}
		lineage := store.NormalizeSessionLineage(worker.ID, meta.Lineage)
		if lineage.SpawnRole != "" || lineage.TTLExpiresAt != nil || lineage.AutoStopOnParent ||
			lineage.NotifyCreator || lineage.SpawnBudget != (store.SessionSpawnBudget{}) ||
			len(lineage.PermissionPolicy.Thaw().Tools) != 0 {
			t.Fatalf("taken-over lineage kept spawn governance: %#v", lineage)
		}
		rows, err := h.db.ListSessions(ctx, store.SessionListQuery{
			ReadScope: store.ReadScope{AllProfiles: true}, ID: worker.ID,
		})
		if err != nil || len(rows) != 1 || rows[0].SessionType != string(SessionTypeUser) ||
			rows[0].Lineage == nil || rows[0].Lineage.TTLExpiresAt != nil || rows[0].Lineage.SpawnRole != "" {
			t.Fatalf("catalog row after take-over = %#v, %v", rows, err)
		}

		resumed, err := h.manager.Resume(ctx, worker.ID)
		if err != nil {
			t.Fatalf("Resume(taken-over worker) error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h.harness, resumed.ID) })
		if got := resumed.Info().Type; got != SessionTypeUser {
			t.Fatalf("resumed type = %q, want user", got)
		}
	})

	t.Run("Should leave a worker unchanged when the take-over projection fails", func(t *testing.T) {
		t.Parallel()

		h := newSpawnReparentHarness(t)
		ctx := testutil.Context(t)
		parent := h.spawnParent(t)
		worker, err := h.manager.Spawn(ctx, &SpawnOpts{
			ParentSessionID: parent.ID, AgentName: "coder", TTL: time.Hour, AutoStopOnParent: true,
		})
		if err != nil {
			t.Fatalf("Spawn(worker) error = %v", err)
		}
		for _, id := range []string{worker.ID, parent.ID} {
			if err := h.manager.Stop(ctx, id); err != nil {
				t.Fatalf("Stop(%q) error = %v", id, err)
			}
		}

		// Fail both the row update and the later revision write. The latter must
		// roll back the user row even though its upsert already succeeded.
		for _, trigger := range []string{
			`BEFORE UPDATE OF session_type ON sessions WHEN OLD.session_type='spawned' AND NEW.session_type='user'`,
			`BEFORE INSERT ON session_label_state`,
		} {
			execSessionListFixture(ctx, t, h.db, "CREATE TRIGGER refuse_worker_projection "+trigger+
				" BEGIN SELECT RAISE(ABORT, 'catalog unavailable'); END")
			if _, err := h.manager.DetachSession(ctx, h.workspaceID, worker.ID); err == nil ||
				!strings.Contains(err.Error(), "catalog unavailable") {
				t.Fatalf("DetachSession() error = %v, want the injected projection failure", err)
			}
			meta := readMeta(t, worker.MetaPath())
			if meta.SessionType != string(SessionTypeSpawned) || meta.Lineage == nil ||
				meta.Lineage.ParentSessionID != parent.ID || !meta.Lineage.AutoStopOnParent {
				t.Fatalf(
					"meta after failed take-over = type %q lineage %#v, want unchanged",
					meta.SessionType, meta.Lineage,
				)
			}
			if got := h.catalogLineage(t, worker.ID); got.ParentSessionID != parent.ID {
				t.Fatalf("catalog lineage after failed take-over = %#v, want unchanged", got)
			}

			execSessionListFixture(ctx, t, h.db, "DROP TRIGGER refuse_worker_projection")
		}
		info, err := h.manager.DetachSession(ctx, h.workspaceID, worker.ID)
		if err != nil || info.Type != SessionTypeUser {
			t.Fatalf("retry DetachSession() = %#v, %v; want the take-over", info, err)
		}
	})

	t.Run("Should restore the catalog row when a canceled take-over fails its lineage update", func(t *testing.T) {
		t.Parallel()

		hostedHarness := newHostedMCPHarness(t)
		catalog := &failingLineageCatalog{}
		h := newReparentHarnessFrom(t, hostedHarness, catalog)
		catalog.GlobalDB = h.db
		ctx := testutil.Context(t)
		parent := h.spawnParent(t)
		worker, err := h.manager.Spawn(ctx, &SpawnOpts{
			ParentSessionID: parent.ID, AgentName: "coder", TTL: time.Hour, AutoStopOnParent: true,
		})
		if err != nil {
			t.Fatalf("Spawn(worker) error = %v", err)
		}
		for _, id := range []string{worker.ID, parent.ID} {
			if err := h.manager.Stop(ctx, id); err != nil {
				t.Fatalf("Stop(%q) error = %v", id, err)
			}
		}

		label, err := h.manager.EditLabelCatalog(ctx, store.DefaultProfileID, store.SessionLabelEdit{
			Op: "create_label", Name: new("Release"), ExpectedRevision: "c0",
		})
		if err != nil {
			t.Fatal(err)
		}
		owner := store.LabelOwner{SessionID: worker.ID, WorkspaceID: h.workspaceID, ProfileID: store.DefaultProfileID}
		requestCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		catalog.cancel = cancel
		catalog.entered = make(chan struct{})
		catalog.release = make(chan struct{})
		detached := make(chan error, 1)
		go func() {
			_, err := h.manager.DetachSession(requestCtx, h.workspaceID, worker.ID)
			detached <- err
		}()
		select {
		case <-catalog.entered:
		case err := <-detached:
			t.Fatalf("detach ended before lineage update: %v", err)
		case <-requestCtx.Done():
			t.Fatal(requestCtx.Err())
		}
		_, editErr := h.manager.ChangeRootLabels(requestCtx, owner, store.RootLabelChange{
			ExpectedRevision: "r0", CatalogRevision: label.Revision, Add: []string{label.Label.ID},
		})
		close(catalog.release)
		if err := <-detached; err == nil || !strings.Contains(err.Error(), "lineage transaction unavailable") {
			t.Fatalf("DetachSession() error = %v, want the lineage failure", err)
		}
		refusal, refused := errors.AsType[*store.LabelError](editErr)
		if !refused || refusal.Code != "session_label_root_required" || refusal.Details["root_id"] != parent.ID {
			t.Errorf("concurrent worker edit = %v, want refusal directing the caller to the parent", editErr)
		}
		if meta := readMeta(t, worker.MetaPath()); meta.SessionType != string(SessionTypeSpawned) {
			t.Fatalf("meta type after failed take-over = %q, want spawned", meta.SessionType)
		}
		rows, err := h.db.ListSessions(ctx, store.SessionListQuery{
			ReadScope: store.ReadScope{AllProfiles: true}, ID: worker.ID,
		})
		if err != nil || len(rows) != 1 || rows[0].SessionType != string(SessionTypeSpawned) ||
			rows[0].Lineage == nil || rows[0].Lineage.ParentSessionID != parent.ID {
			t.Fatalf("catalog row after failed take-over = %#v, %v; want the spawned worker restored", rows, err)
		}
		catalog.cancel = nil
		if _, err := h.manager.DetachSession(ctx, h.workspaceID, worker.ID); err != nil {
			t.Fatal(err)
		}
		selection, err := h.manager.RootLabels(ctx, owner)
		if err != nil || selection.RootID != worker.ID || len(selection.LabelIDs) != 0 || selection.Revision != "r1" {
			t.Fatalf("selection after retry = %+v, %v, want one transition to an empty root", selection, err)
		}
	})

	t.Run("Should refuse taking over a running spawned worker without changing it", func(t *testing.T) {
		t.Parallel()

		h := newSpawnReparentHarness(t)
		ctx := testutil.Context(t)
		parent := h.spawnParent(t)
		t.Cleanup(func() { reportSessionStop(t, h.harness, parent.ID) })
		worker, err := h.manager.Spawn(ctx, &SpawnOpts{
			ParentSessionID: parent.ID, AgentName: "coder", TTL: time.Hour, AutoStopOnParent: true,
		})
		if err != nil {
			t.Fatalf("Spawn(worker) error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h.harness, worker.ID) })

		_, err = h.manager.DetachSession(ctx, h.workspaceID, worker.ID)
		refusal, ok := errors.AsType[*ReparentError](err)
		if !ok || refusal.Reason != ReparentRefusalSourceRunning {
			t.Fatalf("DetachSession(running worker) error = %v, want %q", err, ReparentRefusalSourceRunning)
		}
		if got := worker.Info(); got.Type != SessionTypeSpawned || got.Lineage.ParentSessionID != parent.ID {
			t.Fatalf("running worker changed after refusal: %#v", got)
		}
	})

	t.Run("Should refuse a subtree crossing workspaces without changing any lineage", func(t *testing.T) {
		t.Parallel()
		h := newReparentHarness(t)
		source := h.createStopped(t, "")
		target := h.createStopped(t, "")
		child := store.SessionInfo{
			ID: "sess-user-child", ProfileID: store.DefaultProfileID, AgentName: "coder",
			SessionType: "user", State: "stopped", RuntimeStatus: store.SessionRuntimeUnbound,
			CreatedAt: source.CreatedAt, UpdatedAt: source.CreatedAt,
			Lineage: &store.SessionLineage{ParentSessionID: source.ID, RootSessionID: source.ID,
				SpawnDepth: 1, Kind: store.LineageKindProvenance},
		}
		if err := h.db.RegisterSession(t.Context(), &(child)); err != nil {
			t.Fatal(err)
		}
		_, err := h.manager.AdoptSession(t.Context(), h.workspaceID, source.ID, target.ID)
		refusal, ok := errors.AsType[*ReparentError](err)
		if !ok || refusal.Reason != ReparentRefusalCrossWorkspace {
			t.Fatalf("AdoptSession() = %v", err)
		}
		assertReparentLineage(t, h, source, wantLineage{root: source.ID, kind: store.LineageKindRoot})
		if got := h.catalogLineage(t, child.ID); got.RootSessionID != source.ID || got.SpawnDepth != 1 {
			t.Fatalf("foreign descendant lineage changed: %+v", got)
		}
	})

	t.Run("Should refuse invalid reparent requests without changing lineage", func(t *testing.T) {
		t.Parallel()

		h := newReparentHarness(t)
		root := h.createStopped(t, "")
		child := h.createStopped(t, root.ID)
		archived := h.createStopped(t, "")
		if _, err := h.manager.Archive(testutil.Context(t), h.workspaceID, archived.ID); err != nil {
			t.Fatalf("Archive() error = %v", err)
		}
		system, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, Type: SessionTypeSystem,
		}))
		if err != nil {
			t.Fatalf("Create(system) error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h.harness, system.ID) })

		for _, test := range []struct {
			name        string
			workspaceID string
			sessionID   string
			parentID    string
			detach      bool
			wantErr     error
			wantReason  ReparentRefusal
		}{
			{name: "self", sessionID: root.ID, parentID: root.ID, wantReason: ReparentRefusalCycle},
			{name: "descendant parent", sessionID: root.ID, parentID: child.ID, wantReason: ReparentRefusalCycle},
			{name: "source with parent", sessionID: child.ID, parentID: archived.ID, wantReason: ReparentRefusalSourceHasParent},
			{name: "archived parent", sessionID: root.ID, parentID: archived.ID, wantReason: ReparentRefusalArchived},
			{name: "archived source", sessionID: archived.ID, parentID: root.ID, wantReason: ReparentRefusalArchived},
			{name: "managed parent", sessionID: root.ID, parentID: system.ID, wantReason: ReparentRefusalParentIneligible},
			{name: "managed source", sessionID: system.ID, parentID: root.ID, wantReason: ReparentRefusalSourceNotUser},
			{name: "missing parent id", sessionID: root.ID, wantErr: ErrValidation},
			{name: "unknown parent", sessionID: root.ID, parentID: "sess-missing", wantErr: ErrSessionNotFound},
			{
				name: "foreign workspace", workspaceID: "ws-foreign", sessionID: root.ID, parentID: archived.ID,
				wantErr: ErrSessionNotFound,
			},
			{name: "detach root", sessionID: root.ID, detach: true, wantReason: ReparentRefusalNotDetachable},
		} {
			t.Run("Should refuse "+test.name, func(t *testing.T) {
				workspaceID := test.workspaceID
				if workspaceID == "" {
					workspaceID = h.workspaceID
				}
				var err error
				if test.detach {
					_, err = h.manager.DetachSession(testutil.Context(t), workspaceID, test.sessionID)
				} else {
					_, err = h.manager.AdoptSession(testutil.Context(t), workspaceID, test.sessionID, test.parentID)
				}
				if test.wantReason != "" {
					refusal, ok := errors.AsType[*ReparentError](err)
					if !ok || refusal.Reason != test.wantReason || !errors.Is(err, ErrSessionReparentRefused) {
						t.Fatalf("reparent error = %v, want refusal %q", err, test.wantReason)
					}
					return
				}
				if !errors.Is(err, test.wantErr) {
					t.Fatalf("reparent error = %v, want %v", err, test.wantErr)
				}
			})
		}
		assertReparentLineage(t, h, root, wantLineage{root: root.ID, kind: store.LineageKindRoot})
		assertReparentLineage(t, h, child, wantLineage{
			parent: root.ID, root: root.ID, depth: 1, kind: store.LineageKindProvenance,
		})
	})
}

func TestReparentDuringStartPreparation(t *testing.T) {
	t.Parallel()
	for _, resume := range []bool{false, true} {
		name := "Should refresh a prepared child after its parent is adopted"
		if resume {
			name = "Should refresh a prepared resume after its session is adopted"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newReparentHarness(t)
			target := h.createStopped(t, "")
			source := h.createStopped(t, "")
			var spec sessionStartSpec
			var err error
			if resume {
				meta := readMeta(t, source.MetaPath())
				spec, err = h.manager.prepareResumeStart(t.Context(), &meta)
			} else {
				spec, err = h.manager.prepareCreateStart(t.Context(), &CreateOpts{
					AgentName: "coder", Workspace: h.workspaceID,
					Lineage: &store.SessionLineage{ParentSessionID: source.ID},
				})
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := h.manager.AdoptSession(t.Context(), h.workspaceID, source.ID, target.ID); err != nil {
				t.Fatal(err)
			}
			started, err := h.manager.startSession(t.Context(), &spec)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { reportSessionStop(t, h.harness, started.ID) })
			want := wantLineage{parent: source.ID, root: target.ID, depth: 2, kind: store.LineageKindProvenance}
			if resume {
				want.parent = target.ID
				want.depth = 1
			}
			assertReparentLineage(t, h, started, want)
		})
	}
}

func TestValidateReparentNodes(t *testing.T) {
	t.Parallel()

	user := func(lineage store.SessionLineage) reparentNode {
		return reparentNode{id: "sess-a", profileID: "default", sessionType: SessionTypeUser, lineage: lineage}
	}
	t.Run("Should refuse adopting sessions that already carry lineage or are not user sessions", func(t *testing.T) {
		t.Parallel()
		for _, test := range []struct {
			name   string
			node   reparentNode
			want   ReparentRefusal
			detail string
		}{
			{
				name: "subagent",
				node: reparentNode{id: "sess-a", sessionType: SessionTypeSpawned, lineage: store.SessionLineage{
					ParentSessionID: "sess-p", SpawnRole: store.SubagentSpawnRole, Kind: store.LineageKindSpawn,
				}},
				want: ReparentRefusalSourceNotUser,
			},
			{
				name: "spawn role user session",
				node: user(store.SessionLineage{SpawnRole: "worker", Kind: store.LineageKindSpawn}),
				want: ReparentRefusalSourceNotUser,
			},
			{
				name:   "continued session",
				node:   user(store.SessionLineage{ParentSessionID: "sess-p", Kind: store.LineageKindContinue}),
				want:   ReparentRefusalSourceHasParent,
				detail: "continued and forked sessions stay linked to the session they came from",
			},
			{
				name:   "forked session",
				node:   user(store.SessionLineage{ParentSessionID: "sess-p", Kind: store.LineageKindFork}),
				want:   ReparentRefusalSourceHasParent,
				detail: "continued and forked sessions stay linked to the session they came from",
			},
			{
				name:   "adopted child",
				node:   user(store.SessionLineage{ParentSessionID: "sess-p", Kind: store.LineageKindProvenance}),
				want:   ReparentRefusalSourceHasParent,
				detail: "session already has a parent; make it top-level first",
			},
			{
				name: "recovery session",
				node: user(store.SessionLineage{ParentSessionID: "sess-p", Kind: store.LineageKindRecovery}),
				want: ReparentRefusalSourceHasParent,
			},
		} {
			t.Run("Should refuse "+test.name, func(t *testing.T) {
				t.Parallel()
				refusal, ok := errors.AsType[*ReparentError](validateAdoptSource(&test.node))
				if !ok || refusal.Reason != test.want {
					t.Fatalf("validateAdoptSource(%s) refusal = %#v, want %q", test.name, refusal, test.want)
				}
				if test.detail != "" && refusal.Detail != test.detail {
					t.Fatalf("validateAdoptSource(%s) detail = %q, want %q", test.name, refusal.Detail, test.detail)
				}
			})
		}
	})

	t.Run("Should refuse a parent from another profile as not found", func(t *testing.T) {
		t.Parallel()
		source := user(store.SessionLineage{})
		parent := reparentNode{id: "sess-p", profileID: "work", sessionType: SessionTypeUser}
		if err := validateAdoptParent(&source, &parent); !errors.Is(err, ErrSessionNotFound) {
			t.Fatalf("validateAdoptParent(cross-profile) error = %v, want %v", err, ErrSessionNotFound)
		}
	})

	t.Run("Should admit only stopped, exited spawned workers for take-over", func(t *testing.T) {
		t.Parallel()
		spawned := func(role string, state State) reparentNode {
			return reparentNode{
				id: "sess-a", sessionType: SessionTypeSpawned,
				lineage: store.SessionLineage{ParentSessionID: "sess-p", SpawnRole: role, Kind: store.LineageKindSpawn},
				meta:    store.SessionMeta{ID: "sess-a", State: string(state)},
			}
		}
		for _, test := range []struct {
			name string
			node reparentNode
			want ReparentRefusal
		}{
			{name: "subagent", node: spawned(store.SubagentSpawnRole, StateStopped), want: ReparentRefusalSourceNotUser},
			{name: "daemon auto-title role", node: spawned(SpawnRoleAutoTitle, StateStopped), want: ReparentRefusalSourceNotUser},
			// After a daemon restart a stopping worker is absent from the manager.
			{name: "stopping worker without a run", node: spawned("worker", StateStopping), want: ReparentRefusalSourceRunning},
			{name: "stopped worker with an unverifiable process", node: func() reparentNode {
				node := spawned("worker", StateStopped)
				// A recorded PID without its start time cannot prove the process exited.
				node.meta.Liveness = &store.SessionLivenessMeta{SubprocessPID: 4242}
				return node
			}(), want: ReparentRefusalSourceRunning},
			{name: "stopped worker whose process still runs", node: func() reparentNode {
				node := spawned("worker", StateStopped)
				started, err := procutil.StartedAt(os.Getpid())
				if err != nil {
					t.Fatal(err)
				}
				node.meta.Liveness = &store.SessionLivenessMeta{
					SubprocessPID: os.Getpid(), SubprocessStartedAt: &started,
				}
				return node
			}(), want: ReparentRefusalSourceRunning},
			{name: "stopped worker", node: spawned("worker", StateStopped)},
			{name: "stopped custom role", node: spawned("reviewer", StateStopped)},
		} {
			t.Run("Should classify "+test.name, func(t *testing.T) {
				t.Parallel()
				takeOver, err := validateDetachSource(&test.node)
				if !takeOver {
					t.Fatalf("validateDetachSource(%s) takeOver = false, want a take-over request", test.name)
				}
				if test.want == "" {
					if err != nil {
						t.Fatalf("validateDetachSource(%s) error = %v, want admitted", test.name, err)
					}
					return
				}
				if refusal, ok := errors.AsType[*ReparentError](err); !ok || refusal.Reason != test.want {
					t.Fatalf("validateDetachSource(%s) error = %v, want %q", test.name, err, test.want)
				}
			})
		}
	})

	t.Run("Should refuse detaching continued, forked, and spawned sessions", func(t *testing.T) {
		t.Parallel()
		for _, kind := range []store.LineageKind{
			store.LineageKindContinue, store.LineageKindFork, store.LineageKindRecovery, store.LineageKindSpawn,
		} {
			node := user(store.SessionLineage{ParentSessionID: "sess-p", Kind: kind})
			if _, err := validateDetachSource(&node); !errors.Is(err, ErrSessionReparentRefused) {
				t.Fatalf("validateDetachSource(%s) error = %v, want refusal", kind, err)
			}
		}
	})
}

func (h *harness) spawnBoundWorker(t *testing.T, parent *Session) *Session {
	t.Helper()
	worker, err := h.manager.Spawn(testutil.Context(t), &SpawnOpts{
		ParentSessionID:  parent.ID,
		AgentName:        "coder",
		Name:             "worker",
		TTL:              time.Hour,
		AutoStopOnParent: true,
		PermissionPolicy: store.SessionPermissionPolicy{Tools: []string{testToolRead}},
	})
	if err != nil {
		t.Fatalf("Spawn(worker) error = %v", err)
	}
	return worker
}

func (h *harness) mustStop(t *testing.T, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if err := h.manager.Stop(testutil.Context(t), id); err != nil {
			t.Fatalf("Stop(%q) error = %v", id, err)
		}
	}
}

func (h *harness) assertRunning(t *testing.T, id string) {
	t.Helper()
	info, err := h.manager.Status(testutil.Context(t), id)
	if err != nil || info.State != StateActive {
		t.Fatalf("Status(%q) = %#v, %v; want a running session", id, info, err)
	}
}

// joinSignalContext reports the first wait on it. A stop request waits on its
// context first when it joins a run another caller already claimed.
type joinSignalContext struct {
	context.Context
	joined chan struct{}
	once   sync.Once
}

func (c *joinSignalContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.joined) })
	return c.Context.Done()
}

var errCatalogStateRefused = errors.New("test: catalog state refused")

// failingStateCatalog refuses lifecycle state writes while armed.
type failingStateCatalog struct {
	*globaldb.GlobalDB
	failing atomic.Bool
}

// SetSessionMessageCommitSignal is empty because the harness supplies the database after the manager.
func (*failingStateCatalog) SetSessionMessageCommitSignal(func(string, store.SessionMessageReceipt)) {
}

func (c *failingStateCatalog) UpdateSessionState(ctx context.Context, update store.SessionStateUpdate) error {
	if c.failing.Load() {
		return errCatalogStateRefused
	}
	return c.GlobalDB.UpdateSessionState(ctx, update)
}

// Invariant: a parent-stop reap commits only while its condition holds, decided
// atomically with the move to stopping; owner: the session manager's stop path.
func TestStopIfParentStopped(t *testing.T) {
	t.Parallel()

	const detail = "spawn_reaper:parent_stopped"

	t.Run("Should stop the child resumably, running effects before termination", func(t *testing.T) {
		t.Parallel()
		h := newSpawnReparentHarness(t)
		ctx := testutil.Context(t)
		parent := h.spawnParent(t)
		worker := h.spawnBoundWorker(t, parent)
		h.mustStop(t, parent.ID)

		stateAtCommit := State("")
		outcome, err := h.manager.StopIfParentStopped(ctx, worker.ID, detail, func() {
			stateAtCommit = worker.Info().State
			// The commit already happened, and no lock is held: this parent resume
			// must finish, and must not save the child.
			if _, resumeErr := h.manager.Resume(ctx, parent.ID); resumeErr != nil {
				t.Errorf("Resume(parent) during commit error = %v", resumeErr)
			}
		})
		if err != nil || outcome != ParentStopCommitted {
			t.Fatalf("StopIfParentStopped() = %v, %v; want committed", outcome, err)
		}
		if stateAtCommit != StateStopping {
			t.Fatalf("state when effects ran = %q, want stopping", stateAtCommit)
		}
		meta := readMeta(t, worker.MetaPath())
		if meta.State != string(StateStopped) || (meta.Failure != nil && meta.Failure.Kind != store.FailureCanceled) ||
			meta.StopReason == nil || *meta.StopReason != store.StopUserCanceled || meta.StopDetail != detail {
			t.Fatalf("stopped meta state=%s failure=%#v reason=%v detail=%q, want a resumable reap",
				meta.State, meta.Failure, meta.StopReason, meta.StopDetail)
		}
		h.assertRunning(t, parent.ID)
		if _, err := h.manager.Resume(ctx, worker.ID); err != nil {
			t.Fatalf("Resume(reaped worker) error = %v", err)
		}
	})

	t.Run("Should keep the child when the parent resumes during the stop", func(t *testing.T) {
		t.Parallel()
		dispatcher := &spyHookDispatcher{}
		h := newHostedMCPHarness(t, WithHookSet(fullHookSet(dispatcher)))
		ctx := testutil.Context(t)
		parent, err := h.manager.Create(ctx, new(CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, Type: SessionTypeUser,
			Lineage: &store.SessionLineage{
				SpawnBudget: store.SessionSpawnBudget{MaxChildren: 2, MaxDepth: 1},
				PermissionPolicy: store.FreezePermissionPolicy(
					store.SessionPermissionPolicy{Tools: []string{testToolRead}},
				),
			},
		}))
		if err != nil {
			t.Fatalf("Create(parent) error = %v", err)
		}
		worker := h.spawnBoundWorker(t, parent)
		h.mustStop(t, parent.ID)

		// session.pre_stop runs past every check and before the commit.
		dispatcher.dispatchSessionPreStopFn = func(
			_ context.Context,
			payload hookspkg.SessionPreStopPayload,
		) (hookspkg.SessionPreStopPayload, error) {
			if payload.SessionID == worker.ID {
				if _, resumeErr := h.manager.Resume(ctx, parent.ID); resumeErr != nil {
					t.Errorf("Resume(parent) error = %v", resumeErr)
				}
			}
			return payload, nil
		}
		commits := 0
		outcome, err := h.manager.StopIfParentStopped(ctx, worker.ID, detail, func() { commits++ })
		if err != nil || outcome != ParentStopSuperseded || commits != 0 {
			t.Fatalf("StopIfParentStopped() = %v, %v, commits %d; want quietly superseded", outcome, err, commits)
		}
		h.assertRunning(t, worker.ID)
		if readMeta(t, worker.MetaPath()).StopReason != nil {
			t.Fatal("a declined stop recorded a stop reason")
		}
		dispatcher.dispatchSessionPreStopFn = nil
		h.mustStop(t, worker.ID)
	})

	t.Run("Should let a stop that joined a declined one stop the child", func(t *testing.T) {
		t.Parallel()
		dispatcher := &spyHookDispatcher{}
		h := newHostedMCPHarness(t, WithHookSet(fullHookSet(dispatcher)))
		ctx := testutil.Context(t)
		parent, err := h.manager.Create(ctx, new(CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, Type: SessionTypeUser,
			Lineage: &store.SessionLineage{
				SpawnBudget: store.SessionSpawnBudget{MaxChildren: 2, MaxDepth: 1},
				PermissionPolicy: store.FreezePermissionPolicy(
					store.SessionPermissionPolicy{Tools: []string{testToolRead}},
				),
			},
		}))
		if err != nil {
			t.Fatalf("Create(parent) error = %v", err)
		}
		worker := h.spawnBoundWorker(t, parent)

		// The child's parent stays live, so the guard declines once the operator's
		// Stop has joined: its first ctx.Done() is the wait on this run.
		joinCtx := &joinSignalContext{Context: ctx, joined: make(chan struct{})}
		joined := make(chan error, 1)
		var once sync.Once
		dispatcher.dispatchSessionPreStopFn = func(
			_ context.Context,
			payload hookspkg.SessionPreStopPayload,
		) (hookspkg.SessionPreStopPayload, error) {
			once.Do(func() {
				go func() { joined <- h.manager.Stop(joinCtx, worker.ID) }()
				<-joinCtx.joined
			})
			return payload, nil
		}
		outcome, err := h.manager.StopIfParentStopped(ctx, worker.ID, detail, nil)
		if err != nil || outcome != ParentStopSuperseded {
			t.Fatalf("StopIfParentStopped() = %v, %v; want quietly superseded", outcome, err)
		}
		if err := <-joined; err != nil {
			t.Fatalf("Stop() after a declined stop error = %v", err)
		}
		if got := readMeta(t, worker.MetaPath()).State; got != string(StateStopped) {
			t.Fatalf("child state = %q, want stopped by the operator request", got)
		}
	})

	for _, tc := range []struct {
		name   string
		change func(t *testing.T, h *reparentHarness, worker *Session)
	}{
		{name: "taken over", change: func(t *testing.T, h *reparentHarness, worker *Session) {
			t.Helper()
			ctx := testutil.Context(t)
			h.mustStop(t, worker.ID)
			if _, err := h.manager.DetachSession(ctx, h.workspaceID, worker.ID); err != nil {
				t.Fatalf("DetachSession() error = %v", err)
			}
			if _, err := h.manager.Resume(ctx, worker.ID); err != nil {
				t.Fatalf("Resume(taken over) error = %v", err)
			}
		}},
		{name: "resumed by the user", change: func(t *testing.T, h *reparentHarness, worker *Session) {
			t.Helper()
			h.mustStop(t, worker.ID)
			if _, err := h.manager.Resume(testutil.Context(t), worker.ID); err != nil {
				t.Fatalf("Resume(worker) error = %v", err)
			}
		}},
	} {
		t.Run("Should keep a child "+tc.name+" after the reaper reread it", func(t *testing.T) {
			t.Parallel()
			h := newSpawnReparentHarness(t)
			ctx := testutil.Context(t)
			parent := h.spawnParent(t)
			worker := h.spawnBoundWorker(t, parent)
			h.mustStop(t, parent.ID)

			// The reread: this is everything the reaper knows when it asks for the stop.
			reread, err := h.manager.Status(ctx, worker.ID)
			if err != nil || reread.State != StateActive || !reread.Lineage.AutoStopOnParent {
				t.Fatalf("Status(worker) = %#v, %v; want a reapable child", reread, err)
			}
			tc.change(t, h, worker)

			commits := 0
			outcome, err := h.manager.StopIfParentStopped(ctx, worker.ID, detail, func() { commits++ })
			if err != nil || outcome != ParentStopSuperseded || commits != 0 {
				t.Fatalf("StopIfParentStopped() = %v, %v, commits %d; want quietly superseded", outcome, err, commits)
			}
			h.assertRunning(t, worker.ID)
		})
	}

	t.Run("Should report a child that already stopped as ended", func(t *testing.T) {
		t.Parallel()
		h := newSpawnReparentHarness(t)
		parent := h.spawnParent(t)
		worker := h.spawnBoundWorker(t, parent)
		h.mustStop(t, worker.ID, parent.ID)

		commits := 0
		outcome, err := h.manager.StopIfParentStopped(testutil.Context(t), worker.ID, detail, func() { commits++ })
		if err != nil || outcome != ParentStopEnded || commits != 0 {
			t.Fatalf("StopIfParentStopped() = %v, %v, commits %d; want ended", outcome, err, commits)
		}
	})

	t.Run("Should guard a child a previous daemon left stopping", func(t *testing.T) {
		t.Parallel()
		h := newSpawnReparentHarness(t)
		ctx := testutil.Context(t)
		parent := h.spawnParent(t)
		worker := h.spawnBoundWorker(t, parent)
		h.mustStop(t, worker.ID)
		seedRecoveredStoppingProcess(t, h.harness, worker)

		commits := 0
		outcome, err := h.manager.StopIfParentStopped(ctx, worker.ID, detail, func() { commits++ })
		if err != nil || outcome != ParentStopSuperseded || commits != 0 {
			t.Fatalf("StopIfParentStopped(live parent) = %v, %v, commits %d; want superseded", outcome, err, commits)
		}
		if got := readMeta(t, worker.MetaPath()).State; got != string(StateStopping) {
			t.Fatalf("state after a declined recovered stop = %q, want stopping", got)
		}
		h.mustStop(t, parent.ID)
		outcome, err = h.manager.StopIfParentStopped(ctx, worker.ID, detail, func() { commits++ })
		if err != nil || outcome != ParentStopCommitted || commits != 1 {
			t.Fatalf("StopIfParentStopped(stopped parent) = %v, %v, commits %d; want committed", outcome, err, commits)
		}
	})

	t.Run("Should run the effects of a committed stop whose persistence fails", func(t *testing.T) {
		t.Parallel()
		catalog := &failingStateCatalog{}
		h := newReparentHarnessFrom(t, newHostedMCPHarness(t), catalog)
		catalog.GlobalDB = h.db
		parent := h.spawnParent(t)
		worker := h.spawnBoundWorker(t, parent)
		h.mustStop(t, parent.ID)

		catalog.failing.Store(true)
		commits := 0
		outcome, err := h.manager.StopIfParentStopped(testutil.Context(t), worker.ID, detail, func() { commits++ })
		catalog.failing.Store(false)
		if !errors.Is(err, errCatalogStateRefused) || outcome != ParentStopCommitted || commits != 1 {
			t.Fatalf("StopIfParentStopped() = %v, %v, commits %d; want a committed stop with its error",
				outcome, err, commits)
		}

		outcome, err = h.manager.StopIfParentStopped(testutil.Context(t), worker.ID, detail, func() { commits++ })
		if err != nil || outcome != ParentStopEnded || commits != 1 {
			t.Fatalf("StopIfParentStopped(retry) = %v, %v, commits %d; want it ended without new effects",
				outcome, err, commits)
		}
		if got := readMeta(t, worker.MetaPath()).State; got != string(StateStopped) {
			t.Fatalf("child state after retry = %q, want stopped", got)
		}
	})

	t.Run("Should run no effects for a child already finalizing", func(t *testing.T) {
		t.Parallel()
		h := newSpawnReparentHarness(t)
		parent := h.spawnParent(t)
		worker := h.spawnBoundWorker(t, parent)

		h.manager.mu.Lock()
		h.manager.finalizing[worker.ID] = &sessionFinalization{done: closedSignalChan()}
		h.manager.mu.Unlock()
		commits := 0
		outcome, err := h.manager.StopIfParentStopped(testutil.Context(t), worker.ID, detail, func() { commits++ })
		h.manager.mu.Lock()
		delete(h.manager.finalizing, worker.ID)
		h.manager.mu.Unlock()
		if err != nil || outcome != ParentStopEnded || commits != 0 {
			t.Fatalf("StopIfParentStopped() = %v, %v, commits %d; want ended without effects", outcome, err, commits)
		}
	})

	t.Run("Should let an operator stop past a guard that could not decide", func(t *testing.T) {
		t.Parallel()
		h := newSpawnReparentHarness(t)
		ctx := testutil.Context(t)
		parent := h.spawnParent(t)
		worker := h.spawnBoundWorker(t, parent)
		failure := errors.New("parent read failed")

		joinCtx := &joinSignalContext{Context: ctx, joined: make(chan struct{})}
		joined := make(chan error, 1)
		run, owned := h.manager.claimSessionStopRun(worker.ID)
		if !owned {
			t.Fatal("claimSessionStopRun() did not own the run")
		}
		run.guard = &stopGuard{check: func(context.Context, *Info) error { return failure }}
		go func() { joined <- h.manager.Stop(joinCtx, worker.ID) }()
		<-joinCtx.joined
		h.manager.prepareSessionStopRun(ctx, run, CauseUserRequested, detail)
		if !errors.Is(run.prepareErr, failure) {
			t.Fatalf("guarded run error = %v, want the guard failure", run.prepareErr)
		}
		if err := <-joined; err != nil {
			t.Fatalf("Stop() after a failed guard error = %v", err)
		}
		if got := readMeta(t, worker.MetaPath()).State; got != string(StateStopped) {
			t.Fatalf("child state = %q, want stopped by the operator request", got)
		}
	})

	t.Run("Should return a completed guarded settlement to a later stop", func(t *testing.T) {
		t.Parallel()
		h := newSpawnReparentHarness(t)
		parent := h.spawnParent(t)
		worker := h.spawnBoundWorker(t, parent)
		h.mustStop(t, worker.ID)

		settled := &sessionStopRun{
			ready:   closedSignalChan(),
			done:    closedSignalChan(),
			guard:   &stopGuard{check: h.manager.parentStopGuard},
			outcome: StopOutcome{FinalState: StateStopped, Verified: true},
		}
		h.manager.mu.Lock()
		h.manager.stopRuns[worker.ID] = settled
		h.manager.mu.Unlock()

		// Treating the settled run as failed would spin until this context expires.
		ctx, cancel := context.WithTimeout(testutil.Context(t), time.Second)
		defer cancel()
		if err := h.manager.Stop(ctx, worker.ID); err != nil {
			t.Fatalf("Stop() after a guarded settlement error = %v", err)
		}
	})

	t.Run("Should guard a child still starting", func(t *testing.T) {
		t.Parallel()
		h := newSpawnReparentHarness(t)
		ctx := testutil.Context(t)
		parent := h.spawnParent(t)
		worker := h.spawnBoundWorker(t, parent)
		// The parent is live, so this resume keeps the binding.
		h.mustStop(t, worker.ID)
		entered := make(chan struct{})
		release := make(chan struct{})
		var launchContext atomic.Pointer[context.Context]
		h.driver.mu.Lock()
		h.driver.startContextHook = func(ctx context.Context, _ acp.StartOpts, _ int) (*fakeProcess, error) {
			launchContext.Store(&ctx)
			close(entered)
			// The fake driver holds its lock across this hook; stopping the parent needs it.
			h.driver.mu.Unlock()
			defer h.driver.mu.Lock()
			select {
			case <-release:
				return nil, errors.New("launch released")
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		h.driver.mu.Unlock()
		resumed := make(chan error, 1)
		go func() {
			_, err := h.manager.Resume(ctx, worker.ID)
			resumed <- err
		}()
		<-entered

		commits := 0
		outcome, err := h.manager.StopIfParentStopped(ctx, worker.ID, detail, func() { commits++ })
		if err != nil || outcome != ParentStopSuperseded || commits != 0 {
			t.Fatalf("StopIfParentStopped(live parent) = %v, %v; want superseded", outcome, err)
		}
		if info, err := h.manager.Status(ctx, worker.ID); err != nil || info.State != StateStarting {
			t.Fatalf("Status after a declined stop = %#v, %v; want the launch undisturbed", info, err)
		}
		h.mustStop(t, parent.ID)
		outcome, err = h.manager.StopIfParentStopped(ctx, worker.ID, detail, func() {
			commits++
			if err := (*launchContext.Load()).Err(); err != nil {
				t.Errorf("launch context when effects ran = %v, want a launch not yet canceled", err)
			}
		})
		if err != nil || outcome != ParentStopCommitted || commits != 1 {
			t.Fatalf("StopIfParentStopped(stopped parent) = %v, %v; want committed", outcome, err)
		}
		close(release)
		<-resumed
		if got := readMeta(t, worker.MetaPath()).State; got != string(StateStopped) {
			t.Fatalf("child state = %q, want stopped", got)
		}
	})
}

func TestSideOperationRefusals(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should refuse derivation relocation and worktree changes through their owning operations",
		func(t *testing.T) {
			t.Parallel()
			h := newDeriveHarness(t)
			source := h.newDeriveSource(t)
			side := h.openSide(t, source, "structural")
			// UT-019
			refusals := []struct {
				name string
				want error
				run  func() error
			}{
				{
					"fork",
					ErrSideNotDerivable,
					func() error { _, err := h.manager.ForkSession(t.Context(), h.forkOpts(side, "side-fork")); return err },
				},
				{"continue", ErrSideNotDerivable, func() error {
					_, err := h.manager.ContinueSession(t.Context(), h.continueOpts(side, "side-continue"))
					return err
				}},
				{"worktree fork", ErrSideNotDerivable, func() error {
					_, err := h.manager.CreateWorktreeForkAccepted(t.Context(), side.ID, new(CreateAcceptedOpts))
					return err
				}},
				{
					"detach",
					ErrSideFixedParent,
					func() error { _, err := h.manager.DetachSession(t.Context(), h.workspaceID, side.ID); return err },
				},
				{"profile move", ErrSideFixedParent, func() error {
					_, err := h.manager.MoveToProfile(
						t.Context(),
						MoveToProfileOpts{SessionID: side.ID, TargetProfileID: "target"},
					)
					return err
				}},
				{
					"pin",
					ErrSideFixedParent,
					func() error { _, err := h.manager.Pin(t.Context(), h.workspaceID, side.ID); return err },
				},
				{"folder move", ErrSideFixedParent, func() error {
					return h.manager.MoveSession(
						t.Context(),
						store.SessionLayoutScope{ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID},
						side.ID,
						"",
					)
				}},
				{"bind", ErrSideWorktreeFixed, func() error {
					_, err := h.manager.ChangeWorktreeBinding(t.Context(), side.ID, "another", nil)
					return err
				}},
				{
					"unbind",
					ErrSideWorktreeFixed,
					func() error { _, err := h.manager.ChangeWorktreeBinding(t.Context(), side.ID, "", nil); return err },
				},
			}
			for _, op := range refusals {
				t.Run("Should refuse "+op.name, func(t *testing.T) {
					if err := op.run(); !errors.Is(err, op.want) {
						t.Fatalf("%s=%v want %v", op.name, err, op.want)
					}
				})
			}
		},
	)
	t.Run("Should refuse adoption under a side", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t)
		source := h.newDeriveSource(t)
		side := h.openSide(t, source, "adoption-refusal")
		// UT-091
		other := h.newDeriveSource(t)
		if _, err := h.manager.AdoptSession(
			t.Context(),
			h.workspaceID,
			other.ID,
			side.ID,
		); !errors.Is(
			err,
			ErrSideFixedParent,
		) {
			t.Fatalf("adopt under side=%v", err)
		}
		if other.Info().Lineage.ParentSessionID != "" {
			t.Fatal("failed adoption changed source lineage")
		}
		page, err := h.manager.ListPage(
			t.Context(),
			ListQuery{ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: h.workspaceID},
		)
		if err != nil {
			t.Fatal(err)
		}
		listed := false
		for _, info := range page.Sessions {
			listed = listed || info.ID == other.ID
		}
		if !listed {
			t.Fatal("failed adoption removed the ordinary session from the list")
		}
	})
}
