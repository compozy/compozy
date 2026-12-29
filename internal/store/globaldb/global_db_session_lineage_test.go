package globaldb

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func TestGlobalDBSessionLineagePersistsAfterReopenAndFilters(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve delegated permissions when a coordinator row predates intent fields", func(t *testing.T) {
		t.Parallel()

		db := openTestGlobalDB(t)
		const id = "legacy-coordinator"
		registerSessionForGlobalTests(t, db, id)
		_, err := db.db.ExecContext(t.Context(), `UPDATE sessions SET session_type = 'coordinator',
			permission_policy_json = '{"tools":[" compozy__skill_view ","compozy__skill_view"],"ancestor_mcp_ceiling":[]}'
			WHERE id = ?`, id)
		if err != nil {
			t.Fatal(err)
		}
		query := SessionListQuery{ID: id, ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}}
		rows, err := db.ListSessions(t.Context(), query)
		if err != nil || len(rows) != 1 || rows[0].Lineage == nil {
			t.Fatalf("ListSessions() = %+v, %v", rows, err)
		}
		policy := rows[0].Lineage.PermissionPolicy.Thaw()
		if policy.ToolsMode != store.PermissionList || policy.MCPServersMode != store.PermissionList ||
			len(policy.Tools) != 1 || policy.Tools[0] != "compozy__skill_view" ||
			policy.AncestorMCPCeiling == nil || len(*policy.AncestorMCPCeiling) != 0 {
			t.Fatalf("coordinator policy = %+v", policy)
		}
	})

	t.Run("Should persist lineage after reopen and filter by parent root and role", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		dbPath := filepath.Join(t.TempDir(), GlobalDatabaseName)
		globalDB, err := OpenGlobalDB(ctx, dbPath)
		if err != nil {
			t.Fatalf("OpenGlobalDB(initial) error = %v", err)
		}
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"lineage-workspace",
			filepath.Join(t.TempDir(), "workspace-lineage"),
		)
		now := time.Date(2026, 4, 26, 12, 0, 0, 0, time.UTC)
		ttl := now.Add(90 * time.Minute)

		if err := globalDB.RegisterSession(ctx, new(SessionInfo{
			ProfileID:     store.DefaultProfileID,
			ID:            "sess-root",
			AgentName:     "coder",
			Provider:      "claude",
			RuntimeStatus: store.SessionRuntimeUnbound,
			WorkspaceID:   workspaceID,
			SessionType:   "user",
			State:         "active",
			CreatedAt:     now,
			UpdatedAt:     now,
		})); err != nil {
			t.Fatalf("RegisterSession(root) error = %v", err)
		}
		if err := globalDB.RegisterSession(ctx, new(SessionInfo{
			ProfileID:     store.DefaultProfileID,
			ID:            "sess-child",
			AgentName:     "coder",
			Provider:      "claude",
			RuntimeStatus: store.SessionRuntimeUnbound,
			WorkspaceID:   workspaceID,
			SessionType:   "spawned",
			Lineage: &store.SessionLineage{
				ParentSessionID:  "sess-root",
				RootSessionID:    "sess-root",
				SpawnDepth:       1,
				SpawnRole:        "worker",
				Kind:             store.LineageKindSpawn,
				TTLExpiresAt:     &ttl,
				AutoStopOnParent: true,
				NotifyCreator:    true,
				SpawnBudget: store.SessionSpawnBudget{
					MaxChildren:           2,
					MaxDepth:              1,
					TTLSeconds:            int64(ttl.Sub(now).Seconds()),
					MaxActivePerWorkspace: 3,
				},
				PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{
					Tools:          []string{"compozy__task_update", "compozy__skill_view"},
					Skills:         []string{"go"},
					MCPServers:     []string{"memory"},
					WorkspacePaths: []string{"/repo"},
				}),
			},
			State:     "active",
			CreatedAt: now.Add(time.Minute),
			UpdatedAt: now.Add(time.Minute),
		})); err != nil {
			t.Fatalf("RegisterSession(child) error = %v", err)
		}
		if err := globalDB.Close(ctx); err != nil {
			t.Fatalf("Close(initial) error = %v", err)
		}

		reopened, err := OpenGlobalDB(ctx, dbPath)
		if err != nil {
			t.Fatalf("OpenGlobalDB(reopen) error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := reopened.Close(testutil.Context(t)); closeErr != nil {
				t.Fatalf("Close(reopened) error = %v", closeErr)
			}
		})

		spawned, err := reopened.ListSessions(ctx, SessionListQuery{
			ReadScope:       store.ReadScope{ProfileID: store.DefaultProfileID},
			SessionType:     "spawned",
			RootSessionID:   "sess-root",
			ParentSessionID: "sess-root",
			SpawnRole:       "worker",
			LineageKind:     store.LineageKindSpawn,
		})
		if err != nil {
			t.Fatalf("ListSessions(spawned filters) error = %v", err)
		}
		if got, want := len(spawned), 1; got != want {
			t.Fatalf("len(spawned) = %d, want %d", got, want)
		}
		lineage := spawned[0].Lineage
		if lineage == nil {
			t.Fatal("spawned[0].Lineage = nil, want metadata")
		}
		if lineage.ParentSessionID != "sess-root" ||
			lineage.RootSessionID != "sess-root" ||
			lineage.SpawnDepth != 1 ||
			lineage.SpawnRole != "worker" ||
			lineage.Kind != store.LineageKindSpawn ||
			!lineage.AutoStopOnParent ||
			!lineage.NotifyCreator {
			t.Fatalf("lineage = %#v", lineage)
		}
		if lineage.TTLExpiresAt == nil || !lineage.TTLExpiresAt.Equal(ttl) {
			t.Fatalf("TTLExpiresAt = %#v, want %s", lineage.TTLExpiresAt, ttl)
		}
		if lineage.SpawnBudget.MaxChildren != 2 ||
			lineage.SpawnBudget.MaxDepth != 1 ||
			lineage.SpawnBudget.MaxActivePerWorkspace != 3 {
			t.Fatalf("spawn budget = %#v", lineage.SpawnBudget)
		}
		if got := lineage.PermissionPolicy.Thaw().Tools; len(got) != 2 ||
			got[0] != "compozy__skill_view" ||
			got[1] != "compozy__task_update" {
			t.Fatalf("policy tools = %#v, want stable policy atoms", got)
		}

		roots, err := reopened.ListSessions(ctx, SessionListQuery{
			ReadScope:     store.ReadScope{ProfileID: store.DefaultProfileID},
			SessionType:   "user",
			RootSessionID: "sess-root",
		})
		if err != nil {
			t.Fatalf("ListSessions(root filter) error = %v", err)
		}
		if len(roots) != 1 || roots[0].Lineage == nil || roots[0].Lineage.ParentSessionID != "" ||
			roots[0].Lineage.RootSessionID != "sess-root" || roots[0].Lineage.SpawnDepth != 0 {
			t.Fatalf("root sessions = %#v", roots)
		}
	})
}

func TestGlobalDBUpdateSessionLineages(t *testing.T) {
	t.Parallel()

	register := func(t *testing.T, globalDB *GlobalDB, workspaceID string, id string, lineage *store.SessionLineage) {
		t.Helper()
		now := time.Date(2026, 10, 22, 9, 0, 0, 0, time.UTC)
		if err := globalDB.RegisterSession(testutil.Context(t), new(SessionInfo{
			ProfileID:     store.DefaultProfileID,
			ID:            id,
			AgentName:     "coder",
			Provider:      "claude",
			RuntimeStatus: store.SessionRuntimeUnbound,
			WorkspaceID:   workspaceID,
			SessionType:   "user",
			State:         "stopped",
			Lineage:       lineage,
			CreatedAt:     now,
			UpdatedAt:     now,
		})); err != nil {
			t.Fatalf("RegisterSession(%s) error = %v", id, err)
		}
	}
	lineageOf := func(t *testing.T, globalDB *GlobalDB, id string) store.SessionLineage {
		t.Helper()
		rows, err := globalDB.ListSessions(testutil.Context(t), SessionListQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
			ID:        id,
		})
		if err != nil || len(rows) != 1 || rows[0].Lineage == nil {
			t.Fatalf("ListSessions(%s) = %#v, %v", id, rows, err)
		}
		return *rows[0].Lineage
	}
	setup := func(t *testing.T) (*GlobalDB, string) {
		t.Helper()
		globalDB := openTestGlobalDB(t)
		workspaceID := registerWorkspaceForGlobalTests(
			t, globalDB, "lineage-update", filepath.Join(t.TempDir(), "workspace-lineage-update"),
		)
		register(t, globalDB, workspaceID, "sess-parent", nil)
		register(t, globalDB, workspaceID, "sess-source", nil)
		register(t, globalDB, workspaceID, "sess-child", &store.SessionLineage{
			ParentSessionID: "sess-source", RootSessionID: "sess-source", SpawnDepth: 1,
			Kind: store.LineageKindProvenance,
		})
		return globalDB, workspaceID
	}

	t.Run("Should rewrite hierarchy columns for every session in the batch", func(t *testing.T) {
		t.Parallel()

		globalDB, workspaceID := setup(t)
		updatedAt := time.Date(2026, 10, 22, 10, 0, 0, 0, time.UTC)
		err := globalDB.UpdateSessionLineages(testutil.Context(t), workspaceID, []store.SessionLineageUpdate{
			{SessionID: "sess-source", UpdatedAt: updatedAt, Lineage: store.SessionLineage{
				ParentSessionID: "sess-parent", RootSessionID: "sess-parent", SpawnDepth: 1,
				Kind: store.LineageKindProvenance, NotifyCreator: true,
			}},
			{SessionID: "sess-child", UpdatedAt: updatedAt, Lineage: store.SessionLineage{
				ParentSessionID: "sess-source", RootSessionID: "sess-parent", SpawnDepth: 2,
				Kind: store.LineageKindProvenance,
			}},
		})
		if err != nil {
			t.Fatalf("UpdateSessionLineages() error = %v", err)
		}
		source := lineageOf(t, globalDB, "sess-source")
		if source.ParentSessionID != "sess-parent" || source.RootSessionID != "sess-parent" ||
			source.SpawnDepth != 1 || source.Kind != store.LineageKindProvenance {
			t.Fatalf("source lineage = %#v, want adopted by sess-parent", source)
		}
		child := lineageOf(t, globalDB, "sess-child")
		if child.ParentSessionID != "sess-source" || child.RootSessionID != "sess-parent" || child.SpawnDepth != 2 {
			t.Fatalf("child lineage = %#v, want re-rooted at sess-parent depth 2", child)
		}
	})

	// Invariant: the lineage transaction refuses either role of a replaced session and leaves the batch intact.
	// Owner: session repository. Suite: TestGlobalDBUpdateSessionLineages.
	t.Run("Should refuse a lineage batch that moves or targets a replaced source", func(t *testing.T) {
		t.Parallel()
		globalDB, workspaceID := setup(t)
		ctx := t.Context()
		register(t, globalDB, workspaceID, "sess-successor", nil)
		if _, err := globalDB.DB().ExecContext(ctx,
			"INSERT INTO session_replacements VALUES ('sess-source', 'sess-successor')"); err != nil {
			t.Fatal(err)
		}
		adopt := func(id, parent string) store.SessionLineageUpdate {
			return store.SessionLineageUpdate{SessionID: id, Lineage: store.SessionLineage{
				ParentSessionID: parent, RootSessionID: parent, SpawnDepth: 1, Kind: store.LineageKindProvenance,
			}}
		}
		for _, refused := range []store.SessionLineageUpdate{
			adopt("sess-source", "sess-parent"),
			adopt("sess-parent", "sess-source"),
		} {
			err := globalDB.UpdateSessionLineages(ctx, workspaceID, []store.SessionLineageUpdate{
				adopt("sess-child", "sess-parent"), refused,
			})
			replacement, ok := errors.AsType[*store.SessionReplacedError](err)
			if !ok || replacement.SuccessorID != "sess-successor" {
				t.Fatalf("UpdateSessionLineages(%+v) = %v, want sess-successor", refused, err)
			}
			if child := lineageOf(t, globalDB, "sess-child"); child.ParentSessionID != "sess-source" {
				t.Fatalf("lineage after refusal = %+v, want original parent", child)
			}
		}
	})

	t.Run("Should refuse new children under a promoted session's replaced side", func(t *testing.T) {
		t.Parallel()
		db, workspaceID := setup(t)
		ctx := t.Context()
		side := store.SessionLineage{
			ParentSessionID: "sess-source", RootSessionID: "sess-source", SpawnDepth: 1,
			Kind: store.LineageKindSide, OriginAgentName: "coder",
		}
		register(t, db, workspaceID, "sess-previous", &side)
		if _, err := db.DB().ExecContext(ctx,
			"INSERT INTO session_replacements VALUES ('sess-previous', 'sess-source')"); err != nil {
			t.Fatal(err)
		}
		side.RootSessionID, side.SpawnDepth = "sess-parent", 2
		owner := store.SessionLineageUpdate{SessionID: "sess-source", Lineage: store.SessionLineage{
			Kind:            store.LineageKindProvenance,
			ParentSessionID: "sess-parent",
			RootSessionID:   "sess-parent",
			SpawnDepth:      1,
		}}
		previous := store.SessionLineageUpdate{SessionID: "sess-previous", Lineage: side}
		child := store.SessionLineageUpdate{SessionID: "sess-child", Lineage: store.SessionLineage{
			Kind:            store.LineageKindProvenance,
			ParentSessionID: "sess-previous",
			RootSessionID:   "sess-parent",
			SpawnDepth:      3,
		}}
		for _, batch := range [][]store.SessionLineageUpdate{{previous}, {owner, previous, child}} {
			err := db.UpdateSessionLineages(ctx, workspaceID, batch)
			refusal, ok := errors.AsType[*store.SessionReplacedError](err)
			if !ok || refusal.SuccessorID != "sess-source" {
				t.Fatalf("lineage update = %v, want replacement refusal", err)
			}
			if got := lineageOf(t, db, "sess-previous"); got.RootSessionID != "sess-source" || got.SpawnDepth != 1 {
				t.Fatalf("predecessor changed after refusal: %+v", got)
			}
		}
	})

	t.Run("Should leave every row unchanged when one session is missing or invalid", func(t *testing.T) {
		t.Parallel()

		globalDB, workspaceID := setup(t)
		adopt := store.SessionLineageUpdate{SessionID: "sess-source", Lineage: store.SessionLineage{
			ParentSessionID: "sess-parent", RootSessionID: "sess-parent", SpawnDepth: 1,
			Kind: store.LineageKindProvenance,
		}}
		err := globalDB.UpdateSessionLineages(testutil.Context(t), workspaceID, []store.SessionLineageUpdate{
			adopt,
			{SessionID: "sess-missing", Lineage: store.SessionLineage{RootSessionID: "sess-missing"}},
		})
		if !errors.Is(err, store.ErrSessionNotFound) {
			t.Fatalf("UpdateSessionLineages(missing) error = %v, want %v", err, store.ErrSessionNotFound)
		}
		err = globalDB.UpdateSessionLineages(testutil.Context(t), "ws-foreign", []store.SessionLineageUpdate{adopt})
		if !errors.Is(err, store.ErrSessionNotFound) {
			t.Fatalf("UpdateSessionLineages(foreign workspace) error = %v, want %v", err, store.ErrSessionNotFound)
		}
		err = globalDB.UpdateSessionLineages(testutil.Context(t), workspaceID, []store.SessionLineageUpdate{
			{SessionID: "sess-source", Lineage: store.SessionLineage{ParentSessionID: "sess-parent"}},
		})
		if err == nil {
			t.Fatal("UpdateSessionLineages(invalid lineage) error = nil, want validation failure")
		}
		if source := lineageOf(t, globalDB, "sess-source"); source.ParentSessionID != "" {
			t.Fatalf("source lineage after failed batches = %#v, want unchanged root", source)
		}
	})
}

func TestGlobalDBSessionDerivationReceipts(t *testing.T) {
	t.Parallel()

	t.Run("Should skip side recovery and refuse family changes before the catalog opens", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		chain := store.OwnedSideChain{WorkspaceID: "workspace", OwnerID: "side"}
		for _, db := range []*GlobalDB{nil, {}} {
			catalog := struct{ *GlobalDB }{db}
			if rows, err := catalog.SessionSidePromotions(ctx, ""); err != nil || len(rows) != 0 {
				t.Fatalf("SessionSidePromotions() = %v, %v", rows, err)
			}
			sides, err := catalog.ListSessionSides(ctx, chain.WorkspaceID, "main", false)
			if err != nil || len(sides) != 0 {
				t.Fatalf("ListSessionSides() = %v, %v", sides, err)
			}
			family, err := catalog.ListSessionSidesForLifecycle(ctx, chain.WorkspaceID, "main")
			if err != nil || len(family) != 0 {
				t.Fatalf("ListSessionSidesForLifecycle() = %v, %v", family, err)
			}
			_, err = catalog.OwnedSideChain(ctx, chain.WorkspaceID, chain.OwnerID)
			if !errors.Is(err, store.ErrSessionSideUnavailable) {
				t.Fatalf("OwnedSideChain() error = %v", err)
			}
			_, err = catalog.PromoteSessionSideTx(ctx, chain, 1)
			if !errors.Is(err, store.ErrSessionSideUnavailable) {
				t.Fatalf("PromoteSessionSideTx() error = %v", err)
			}
			err = catalog.DeleteOwnedSideChainTx(ctx, chain, false)
			if !errors.Is(err, store.ErrSessionSideUnavailable) {
				t.Fatalf("DeleteOwnedSideChainTx() error = %v", err)
			}
		}
	})

	t.Run("Should report a closed database during side recovery", func(t *testing.T) {
		t.Parallel()

		db := openTestGlobalDB(t)
		if err := db.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		if _, err := db.SessionSidePromotions(t.Context(), ""); !errors.Is(err, store.ErrClosed) {
			t.Fatalf("SessionSidePromotions() error = %v, want ErrClosed", err)
		}
	})

	t.Run("Should register a derived child with its receipt atomically and tombstone it on delete", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB, err := OpenGlobalDB(ctx, filepath.Join(t.TempDir(), GlobalDatabaseName))
		if err != nil {
			t.Fatalf("OpenGlobalDB() error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := globalDB.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("Close() error = %v", closeErr)
			}
		})
		workspaceID := registerWorkspaceForGlobalTests(
			t,
			globalDB,
			"derive-workspace",
			filepath.Join(t.TempDir(), "workspace-derive"),
		)
		now := time.Date(2026, 9, 28, 12, 0, 0, 0, time.UTC)
		derivedInfo := func(id string) SessionInfo {
			return SessionInfo{
				ProfileID: store.DefaultProfileID, ID: id, AgentName: "claude-code", Provider: "claude",
				RuntimeStatus: store.SessionRuntimeUnbound, WorkspaceID: workspaceID, SessionType: "user",
				Lineage: &store.SessionLineage{
					ParentSessionID: "sess-source", RootSessionID: "sess-source", SpawnDepth: 1,
					Kind: store.LineageKindContinue, OriginAgentName: "codex",
				},
				State: "active", CreatedAt: now, UpdatedAt: now,
			}
		}
		identity := store.SessionCreationIdentity{
			CreationProfileRef: "profile:sha256:derive",
			PolicySpecDigest:   "policy:sha256:derive",
			CreationDigest:     "creation:sha256:derive",
		}
		receiptFor := func(childID string) store.SessionDerivationReceipt {
			return store.SessionDerivationReceipt{
				WorkspaceID: workspaceID, ProfileID: store.DefaultProfileID, IdempotencyKey: "idem-derive",
				RequestFingerprint: "sha256:request", SourceSessionID: "sess-source", ChildSessionID: childID,
				Kind: store.LineageKindContinue,
				Outcome: store.SessionDerivationOutcome{
					Seed: store.SessionDerivationSeedReplay, ThroughTurnID: "turn-1", ReplayMessageCount: 4,
					ReplayBytes: 512, SourceEpoch: 1, SourceGeneration: 2, SourceMaxSequence: 9,
					FirstPrompt: store.SessionDerivationFirstPromptStaged,
				},
				CreatedAt: now,
			}
		}
		if err := globalDB.RegisterSession(ctx, new(SessionInfo{
			ProfileID: store.DefaultProfileID, ID: "sess-source", AgentName: "codex", Provider: "codex",
			Name:          "Original source",
			RuntimeStatus: store.SessionRuntimeUnbound, WorkspaceID: workspaceID, SessionType: "user",
			State: "active", CreatedAt: now, UpdatedAt: now,
		})); err != nil {
			t.Fatalf("RegisterSession(source) error = %v", err)
		}

		if err := globalDB.RegisterDerivedSession(
			ctx, new(derivedInfo("sess-child")), identity, receiptFor("sess-child"),
		); err != nil {
			t.Fatalf("RegisterDerivedSession(first) error = %v", err)
		}
		receipt, found, err := globalDB.SessionDerivationReceipt(
			ctx,
			workspaceID,
			"idem-derive",
			store.DefaultProfileID,
		)
		if err != nil || !found {
			t.Fatalf("SessionDerivationReceipt() = found %v, error %v; want recorded receipt", found, err)
		}
		if receipt.ChildSessionID != "sess-child" || receipt.Kind != store.LineageKindContinue ||
			receipt.Outcome != receiptFor("sess-child").Outcome || receipt.ChildDeletedAt != nil {
			t.Fatalf("SessionDerivationReceipt() = %#v, want the recorded continue outcome", receipt)
		}
		gotIdentity, err := globalDB.GetSessionCreationIdentity(ctx, "sess-child")
		if err != nil || gotIdentity != identity {
			t.Fatalf("GetSessionCreationIdentity(child) = %#v, %v; want committed identity", gotIdentity, err)
		}

		err = globalDB.RegisterDerivedSession(ctx, new(derivedInfo("sess-racer")), identity, receiptFor("sess-racer"))
		if !errors.Is(err, store.ErrSessionDerivationExists) {
			t.Fatalf("RegisterDerivedSession(duplicate key) error = %v, want ErrSessionDerivationExists", err)
		}
		racers, err := globalDB.ListSessions(ctx, SessionListQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, ID: "sess-racer",
		})
		if err != nil || len(racers) != 0 {
			t.Fatalf("ListSessions(racer) = %#v, %v; want no catalog row for the losing registration", racers, err)
		}

		if err := globalDB.DeleteSession(ctx, "sess-child"); err != nil {
			t.Fatalf("DeleteSession(child) error = %v", err)
		}
		tombstoned, found, err := globalDB.SessionDerivationReceipt(
			ctx,
			workspaceID,
			"idem-derive",
			store.DefaultProfileID,
		)
		if err != nil || !found || tombstoned.ChildDeletedAt == nil ||
			tombstoned.Outcome != receiptFor("sess-child").Outcome {
			t.Fatalf("SessionDerivationReceipt(after child delete) = %#v, found %v, error %v", tombstoned, found, err)
		}
		if _, found, err := globalDB.SessionDerivationReceipt(
			ctx,
			workspaceID,
			"idem-missing",
			store.DefaultProfileID,
		); err != nil ||
			found {
			t.Fatalf("SessionDerivationReceipt(missing) = found %v, error %v; want not found", found, err)
		}

		// Invariant: replacement takes the source's placement and pin in the receipt transaction.
		// Owner: global store derivation. Suite: TestGlobalDBSessionDerivationReceipts.
		if _, err := globalDB.PinSession(ctx, workspaceID, "sess-source"); err != nil {
			t.Fatal(err)
		}
		layout := store.SessionLayoutScope{ProfileID: store.DefaultProfileID, WorkspaceID: workspaceID}
		folder, err := globalDB.CreateSessionFolder(ctx, layout, "replacement-folder", "Migration")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := globalDB.db.ExecContext(ctx, `INSERT INTO session_placements
		    (session_id, profile_id, workspace_id, folder_id, position, updated_at) VALUES (?, ?, ?, ?, 3, ?)`,
			"sess-source", store.DefaultProfileID, workspaceID, folder.ID, store.FormatTimestamp(now)); err != nil {
			t.Fatal(err)
		}
		replacement := receiptFor("sess-replacement")
		replacement.IdempotencyKey = "idem-replace"
		replacement.Outcome.ReplaceSource = true
		first := promptAdmissionRequest(workspaceID, replacement.ChildSessionID, "replacement-first", now)
		replacement.Outcome.FirstAdmissionKey = first.IdempotencyKey
		registerReplacement := func() error {
			return globalDB.RegisterDerivedSession(
				ctx,
				new(derivedInfo(replacement.ChildSessionID)),
				identity,
				replacement,
			)
		}
		// Invariant: each new-work writer and replacement exclude one another in commit order.
		// Owner: durable session registration. Suite: TestGlobalDBSessionDerivationReceipts.
		expectBusy := func(work string) {
			t.Helper()
			err := registerReplacement()
			if blocked, ok := errors.AsType[*store.SessionReplacementBlockedError](err); !ok || blocked.Work != work {
				t.Fatalf("RegisterDerivedSession() = %v, want busy kind %s", err, work)
			}
		}
		record := monitor.Record{
			Monitor: monitor.Monitor{
				ID:          "mon-replacement",
				SessionID:   replacement.SourceSessionID,
				Kind:        monitor.KindTimer,
				Description: "Replacement fence",
				Status:      monitor.StatusActive,
				CreatedAt:   now,
				DeadlineAt:  now.Add(time.Hour),
			},
			ProfileID: store.DefaultProfileID, WorkspaceID: workspaceID, Version: 1,
		}
		if err := globalDB.SaveMonitor(ctx, record); err != nil {
			t.Fatal(err)
		}
		expectBusy("monitors")
		record.Monitor.Status, record.Version = monitor.StatusCanceled, 2
		if err := globalDB.SaveMonitor(ctx, record); err != nil {
			t.Fatal(err)
		}

		spawn := derivedInfo("sess-spawn")
		spawn.SessionType = "spawned"
		spawn.Lineage = &store.SessionLineage{
			Kind: store.LineageKindSpawn, SpawnDepth: 1,
			ParentSessionID: replacement.SourceSessionID, RootSessionID: replacement.SourceSessionID,
		}
		if err := globalDB.RegisterSession(ctx, &spawn); err != nil {
			t.Fatal(err)
		}
		expectBusy("children")
		// A plain continuation is independent. Its replacement is projected under the worker's parent.
		stopped := spawn
		stopped.State = "stopped"
		if err := globalDB.RegisterSession(ctx, &stopped); err != nil {
			t.Fatal(err)
		}
		plain := derivedInfo("worker-continue")
		plain.Lineage.ParentSessionID = spawn.ID
		plain.State = "stopped"
		if err := globalDB.RegisterSession(ctx, &plain); err != nil {
			t.Fatal(err)
		}
		worker := derivedInfo("worker-successor")
		worker.Lineage.ParentSessionID = plain.ID
		switchWorker := receiptFor(worker.ID)
		switchWorker.IdempotencyKey = "switch-worker"
		switchWorker.SourceSessionID = plain.ID
		switchWorker.Outcome.ReplaceSource = true
		if err := globalDB.RegisterDerivedSession(ctx, &worker, identity, switchWorker); err != nil {
			t.Fatal(err)
		}
		expectBusy("children")
		for _, id := range []string{worker.ID, plain.ID} {
			if err := globalDB.DeleteSession(ctx, id); err != nil {
				t.Fatal(err)
			}
		}
		if err := globalDB.DeleteSession(ctx, spawn.ID); err != nil {
			t.Fatal(err)
		}

		reserved := reserveSubagent(
			t,
			globalDB,
			workspaceID,
			replacement.SourceSessionID,
			"subagent-before-replacement",
			now,
		)
		expectBusy("children")
		finalizeSubagent(t, globalDB, reserved.ID, now)

		target := derivedInfo("sess-watch-target")
		target.Lineage = nil
		if err := globalDB.RegisterSession(ctx, &target); err != nil {
			t.Fatal(err)
		}
		watchRequest := func(key string) store.SessionPromptAdmissionRequest {
			request := promptAdmissionRequest(workspaceID, target.ID, key, now)
			request.FingerprintVersion = "session-prompt/v5"
			request.Origin = json.RawMessage(
				`{"kind":"session","session_id":"sess-source","workspace_id":"` + workspaceID +
					`","hop":1,"notify_on_complete":true}`,
			)
			return request
		}
		previous := watchRequest("before-replacement")
		if _, _, err := globalDB.ClaimSessionPromptAdmission(ctx, previous); err != nil {
			t.Fatal(err)
		}
		expectBusy("replies")
		if _, err := globalDB.AbandonReplyWatch(
			ctx,
			store.ReplyWatchID(target.ID, previous.MessageID),
			"send_failed",
		); err != nil {
			t.Fatal(err)
		}
		owed := promptAdmissionRequest(workspaceID, replacement.SourceSessionID, "reply-owed", now)
		owed.FingerprintVersion = "session-prompt/v5"
		owed.Origin = json.RawMessage(
			`{"kind":"session","session_id":"sess-watch-target","workspace_id":"` + workspaceID +
				`","hop":1,"notify_on_complete":true}`,
		)
		if _, _, err := globalDB.ClaimSessionPromptAdmission(ctx, owed); err != nil {
			t.Fatal(err)
		}
		if _, err := globalDB.DB().ExecContext(ctx,
			`UPDATE session_prompt_admissions SET state='completed' WHERE id=?`, owed.ID,
		); err != nil {
			t.Fatal(err)
		}
		expectBusy("reply_owed")
		if _, err := globalDB.AbandonReplyWatch(
			ctx,
			store.ReplyWatchID(owed.SessionID, owed.MessageID),
			"send_failed",
		); err != nil {
			t.Fatal(err)
		}
		// A plain continuation must not block the switch or count as a projected worker.
		unrelated := derivedInfo("independent-continue")
		if err := globalDB.RegisterSession(ctx, &unrelated); err != nil {
			t.Fatal(err)
		}
		if err := registerReplacement(); err != nil {
			t.Fatal(err)
		}
		if err := globalDB.DeleteSession(ctx, unrelated.ID); err != nil {
			t.Fatal(err)
		}
		expectReplaced := func(err error) {
			t.Helper()
			if refused, ok := errors.AsType[*store.SessionReplacedError](
				err,
			); !ok ||
				refused.SuccessorID != replacement.ChildSessionID {
				t.Fatalf("new work after replacement error = %v, want successor %s", err, replacement.ChildSessionID)
			}
		}
		// Invariant: a replaced source accepts state refreshes and refuses name and binding changes.
		// Owner: catalog write transactions. Suite: TestGlobalDBSessionDerivationReceipts.
		source, err := sessionInWorkspace(ctx, globalDB.db, workspaceID, replacement.SourceSessionID)
		if err != nil {
			t.Fatal(err)
		}
		source.State = "stopped"
		if err := globalDB.RegisterSession(ctx, &source); err != nil {
			t.Fatalf("RegisterSession(stopped source) error = %v", err)
		}
		source.Name = "Changed source"
		expectReplaced(globalDB.RegisterSession(ctx, &source))
		expectReplaced(globalDB.UpdateSessionWorktreeBinding(ctx, store.SessionWorktreeBindingUpdate{
			SessionID: source.ID, WorkspaceID: workspaceID, ProfileID: source.ProfileID, UpdatedAt: now,
		}))
		record.Monitor.ID, record.Monitor.Status = "mon-after-replacement", monitor.StatusActive
		expectReplaced(globalDB.SaveMonitor(ctx, record))
		expectReplaced(globalDB.RegisterSession(ctx, &spawn))
		// Invariant: side registration and its receipt roll back if the source was replaced.
		// Owner: catalog write transactions. Suite: TestGlobalDBSessionDerivationReceipts.
		side := receiptFor("side-after-replacement")
		side.IdempotencyKey, side.Kind = "side-after-replacement", store.LineageKindSide
		sideInfo := derivedInfo(side.ChildSessionID)
		sideInfo.Lineage.Kind = store.LineageKindSide
		expectReplaced(globalDB.RegisterDerivedSession(ctx, &sideInfo, identity, side))
		if _, found, err := globalDB.SessionDerivationReceipt(
			ctx,
			workspaceID,
			side.IdempotencyKey,
			source.ProfileID,
		); err != nil ||
			found {
			t.Fatalf("refused side receipt = %t, %v, want no receipt", found, err)
		}
		if receipt, created, err := globalDB.ReserveSubagent(
			ctx,
			&reserved,
		); err != nil || created ||
			receipt.ID != reserved.ID {
			t.Fatalf("ReserveSubagent(replay) = %+v, %t, %v", receipt, created, err)
		}
		reserved.ID, reserved.IdempotencyKey = "subagent-after-replacement", "subagent-after-replacement"
		_, _, err = globalDB.ReserveSubagent(ctx, &reserved)
		expectReplaced(err)
		_, _, err = globalDB.ClaimSessionPromptAdmission(ctx, watchRequest("after-replacement"))
		expectReplaced(err)
		if receipt, found, err := globalDB.ReplaySessionPromptAdmission(
			ctx,
			previous,
		); err != nil || !found ||
			receipt.ID != previous.ID {
			t.Fatalf("ReplaySessionPromptAdmission(existing) = %+v, %t, %v", receipt, found, err)
		}
		if err := globalDB.DeleteSession(ctx, target.ID); err != nil {
			t.Fatal(err)
		}
		scope := store.ReadScope{ProfileID: store.DefaultProfileID}
		list, err := globalDB.ListSessions(
			ctx,
			SessionListQuery{ReadScope: scope, WorkspaceID: workspaceID, ExcludeReplaced: true},
		)
		if err != nil || len(list) != 1 || list[0].ID != replacement.ChildSessionID || list[0].PinnedAt == nil {
			t.Fatalf("ListSessions(after replacement) = %+v, %v, want only the pinned replacement", list, err)
		}
		placements, err := globalDB.SessionPlacements(ctx, []string{replacement.ChildSessionID})
		placement := placements[replacement.ChildSessionID]
		if err != nil || placement.FolderID != folder.ID || placement.Position != 3 {
			t.Fatalf("replacement placement = %+v, %v, want %q at position 3", placement, err, folder.ID)
		}
		folders, err := globalDB.ListSessionFolders(ctx, layout)
		if err != nil || len(folders) != 1 || folders[0].SessionCount != 1 {
			t.Fatalf("ListSessionFolders(after replacement) = %+v, %v, want one member", folders, err)
		}
		loser := replacement
		loser.IdempotencyKey = "idem-racing-replacement"
		loser.ChildSessionID = "sess-loser"
		if err := globalDB.RegisterDerivedSession(
			ctx,
			new(derivedInfo(loser.ChildSessionID)),
			identity,
			loser,
		); !errors.Is(
			err,
			store.ErrSessionNotReplaceable,
		) {
			t.Fatalf("RegisterDerivedSession(second replacement) error = %v, want ErrSessionNotReplaceable", err)
		}
		if _, found, err := globalDB.SessionDerivationReceipt(
			ctx,
			workspaceID,
			loser.IdempotencyKey,
			store.DefaultProfileID,
		); err != nil ||
			found {
			t.Fatalf("losing replacement receipt = %t, %v, want no receipt", found, err)
		}
		inventory, err := globalDB.ListSessions(ctx, SessionListQuery{ReadScope: scope, WorkspaceID: workspaceID})
		if err != nil || len(inventory) != 2 {
			t.Fatalf("ListSessions(inventory) = %+v, %v, want both durable rows", inventory, err)
		}
		// A middle or first session cannot be removed while the current child survives.
		current := replacement
		current.IdempotencyKey = "idem-current"
		current.SourceSessionID = replacement.ChildSessionID
		current.ChildSessionID = "sess-current"
		current.Outcome.FirstAdmissionKey = ""
		info := derivedInfo(current.ChildSessionID)
		info.Lineage.ParentSessionID = current.SourceSessionID
		if eligible, err := globalDB.ReplacementStopEligible(
			ctx,
			replacement.SourceSessionID,
			replacement.ChildSessionID,
		); err != nil ||
			eligible {
			t.Fatalf("source stop before admission = %t, %v", eligible, err)
		}
		err = globalDB.RegisterDerivedSession(ctx, &info, identity, current)
		if blocked, ok := errors.AsType[*store.SessionReplacementBlockedError](err); !ok || blocked.Work != "messages" {
			t.Fatalf("second switch before first admission = %v, want pending messages", err)
		}
		if _, _, err := globalDB.ClaimSessionPromptAdmission(ctx, first); err != nil {
			t.Fatal(err)
		}
		if _, err := globalDB.DB().ExecContext(ctx,
			`UPDATE session_prompt_admissions SET state='completed' WHERE id=?`, first.ID,
		); err != nil {
			t.Fatal(err)
		}
		if eligible, err := globalDB.ReplacementStopEligible(
			ctx,
			replacement.SourceSessionID,
			replacement.ChildSessionID,
		); err != nil ||
			!eligible {
			t.Fatalf("source stop after admission = %t, %v", eligible, err)
		}
		if err := globalDB.RegisterDerivedSession(ctx, &info, identity, current); err != nil {
			t.Fatal(err)
		}
		// Older releases could commit this chain without admitting the middle prompt.
		if _, err := globalDB.DB().
			ExecContext(ctx, `DELETE FROM session_prompt_admissions WHERE id = ?`, first.ID); err != nil {
			t.Fatal(err)
		}
		if eligible, err := globalDB.ReplacementStopEligible(
			ctx,
			replacement.SourceSessionID,
			replacement.ChildSessionID,
		); err != nil ||
			!eligible {
			t.Fatalf("stranded predecessor stop = %t, %v", eligible, err)
		}
		for _, id := range []string{replacement.SourceSessionID, replacement.ChildSessionID} {
			err := globalDB.DeleteSession(ctx, id)
			if replaced, ok := errors.AsType[*store.SessionReplacedError](
				err,
			); !ok ||
				replaced.SuccessorID != current.ChildSessionID {
				t.Fatalf("DeleteSession(%s) = %v, want refusal naming %s", id, err, current.ChildSessionID)
			}
		}
		if err := globalDB.DeleteSession(ctx, current.ChildSessionID); err != nil {
			t.Fatal(err)
		}
		if restored, err := globalDB.CurrentSessionReplacement(
			ctx,
			replacement.SourceSessionID,
		); err != nil ||
			restored != replacement.ChildSessionID {
			t.Fatalf("successor after deleting current = %q, %v, want %s", restored, err, replacement.ChildSessionID)
		}
		if err := globalDB.DeleteSession(ctx, replacement.ChildSessionID); err != nil {
			t.Fatal(err)
		}
		list, err = globalDB.ListSessions(
			ctx,
			SessionListQuery{ReadScope: scope, WorkspaceID: workspaceID, ExcludeReplaced: true},
		)
		if err != nil || len(list) != 1 || list[0].ID != replacement.SourceSessionID || list[0].PinnedAt == nil ||
			list[0].Name != "Original source" {
			t.Fatalf("ListSessions(after delete) = %+v, %v, want the source with its original name and pin", list, err)
		}
	})
}

func TestGlobalDBUserDerivationReceipts(t *testing.T) {
	t.Run("Should isolate identical User idempotency keys by profile", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := t.Context()
		profiles := []string{store.DefaultProfileID, insertLayoutTestProfile(ctx, t, db)}
		for _, profile := range profiles {
			childID := "child-" + profile
			now := time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC)
			info := SessionInfo{
				ID:            childID,
				ProfileID:     profile,
				AgentName:     "coder",
				Provider:      "codex",
				RuntimeStatus: store.SessionRuntimeUnbound,
				SessionType:   "user",
				State:         "active",
				CreatedAt:     now,
				UpdatedAt:     now,
			}
			identity := store.SessionCreationIdentity{
				CreationProfileRef: "profile:sha256:derive",
				PolicySpecDigest:   "policy:sha256:derive",
				CreationDigest:     "creation:sha256:derive",
			}
			receipt := store.SessionDerivationReceipt{
				ProfileID:          profile,
				IdempotencyKey:     "same-key",
				RequestFingerprint: "sha256:request",
				SourceSessionID:    "source-" + profile,
				ChildSessionID:     childID,
				Kind:               store.LineageKindFork,
				CreatedAt:          now,
				Outcome: store.SessionDerivationOutcome{
					Seed:        store.SessionDerivationSeedReplay,
					FirstPrompt: store.SessionDerivationFirstPromptStaged,
				},
			}
			if err := db.RegisterDerivedSession(ctx, &(info), identity, receipt); err != nil {
				t.Fatal(err)
			}
		}
		for _, profile := range profiles {
			receipt, found, err := db.SessionDerivationReceipt(ctx, "", "same-key", profile)
			if err != nil || !found || receipt.ChildSessionID != "child-"+profile {
				t.Fatalf("receipt=%+v found=%t err=%v", receipt, found, err)
			}
		}
	})
}

func TestGlobalDBSessionProfileMoves(t *testing.T) {
	t.Parallel()

	t.Run("Should journal one open move per session until it closes or the session is deleted", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		sessionID := "session-profile-move"
		workspaceID := registerSessionForGlobalTests(t, globalDB, sessionID)
		move := store.SessionProfileMove{
			SessionID: sessionID, WorkspaceID: workspaceID, ProfileID: store.DefaultProfileID,
			TargetProfileID: "profile-work", CopyKey: "profile-move:key", SourceWorktreeID: "wt_source",
			Branch: "feat/move", HeadSHA: "abc123", TargetWorktreeID: "wt_target", RestoreWorktreeID: "wt_restore",
		}
		if err := globalDB.InsertSessionProfileMove(ctx, move); err != nil {
			t.Fatalf("InsertSessionProfileMove() error = %v", err)
		}
		if err := globalDB.InsertSessionProfileMove(ctx, move); !errors.Is(err, store.ErrSessionProfileMoveExists) {
			t.Fatalf("InsertSessionProfileMove(second) error = %v, want ErrSessionProfileMoveExists", err)
		}
		if err := globalDB.SetSessionProfileMoveRestoreWorktree(ctx, sessionID, "wt_restore_2"); err != nil {
			t.Fatalf("SetSessionProfileMoveRestoreWorktree() error = %v", err)
		}
		stored, found, err := globalDB.SessionProfileMove(ctx, sessionID)
		want := move
		want.RestoreWorktreeID = "wt_restore_2"
		want.CreatedAt, want.UpdatedAt = stored.CreatedAt, stored.UpdatedAt
		if err != nil || !found || stored != want || stored.CreatedAt.IsZero() {
			t.Fatalf("SessionProfileMove() = %#v, %t, %v; want %#v", stored, found, err, want)
		}
		listed, err := globalDB.ListSessionProfileMoves(ctx)
		if err != nil || len(listed) != 1 || listed[0] != stored {
			t.Fatalf("ListSessionProfileMoves() = %#v, %v", listed, err)
		}
		if err := globalDB.DeleteSessionProfileMove(ctx, sessionID); err != nil {
			t.Fatalf("DeleteSessionProfileMove() error = %v", err)
		}
		if _, found, err := globalDB.SessionProfileMove(ctx, sessionID); err != nil || found {
			t.Fatalf("SessionProfileMove(closed) found = %t, %v; want none", found, err)
		}

		if err := globalDB.InsertSessionProfileMove(ctx, move); err != nil {
			t.Fatalf("InsertSessionProfileMove(reopened) error = %v", err)
		}
		if _, err := globalDB.db.ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, sessionID); err != nil {
			t.Fatalf("delete session: %v", err)
		}
		if listed, err := globalDB.ListSessionProfileMoves(ctx); err != nil || len(listed) != 0 {
			t.Fatalf("ListSessionProfileMoves() after the session was deleted = %#v, %v; want none", listed, err)
		}
	})
}

// Invariant: an explicit empty ancestor ceiling survives real persistence, reopen and ancestor deletion.
// Owner: global session storage; canonical suite: session lineage (UT-111).
func TestGlobalDBEmptyMCPCeilingPersists(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), GlobalDatabaseName)
	db, err := OpenGlobalDB(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if db != nil {
			if err := db.Close(testutil.Context(t)); err != nil {
				t.Error(err)
			}
		}
	})
	workspaceID := registerWorkspaceForGlobalTests(t, db, "empty-ceiling", t.TempDir())
	now := time.Now().UTC()
	ttl := now.Add(time.Hour)
	for _, id := range []string{"ancestor-root", "ancestor-parent"} {
		if err := db.RegisterSession(ctx, &store.SessionInfo{
			ID:            id,
			ProfileID:     store.DefaultProfileID,
			AgentName:     "coder",
			Provider:      "claude",
			WorkspaceID:   workspaceID,
			SessionType:   "user",
			State:         "stopped",
			RuntimeStatus: store.SessionRuntimeUnbound,
			CreatedAt:     now,
			UpdatedAt:     now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	ceiling := store.IntersectMCPCeiling(new([]string{"linear"}), []string{"sentry"})
	if err := db.RegisterSession(ctx, &store.SessionInfo{
		ID:            "bounded-child",
		ProfileID:     store.DefaultProfileID,
		AgentName:     "coder",
		Provider:      "claude",
		WorkspaceID:   workspaceID,
		SessionType:   "spawned",
		State:         "stopped",
		RuntimeStatus: store.SessionRuntimeUnbound,
		CreatedAt:     now,
		UpdatedAt:     now,
		Lineage: &store.SessionLineage{
			Kind:            store.LineageKindSpawn,
			ParentSessionID: "ancestor-parent",
			RootSessionID:   "ancestor-root",
			SpawnDepth:      2,
			TTLExpiresAt:    &ttl,
			PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{
				MCPServersMode:     store.PermissionInherit,
				ToolsMode:          store.PermissionInherit,
				AncestorMCPCeiling: ceiling,
			}),
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(ctx); err != nil {
		t.Fatal(err)
	}
	db, err = OpenGlobalDB(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	assertEmpty := func() {
		t.Helper()
		rows, err := db.ListSessions(
			ctx,
			store.SessionListQuery{ID: "bounded-child", ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}},
		)
		if err != nil || len(rows) != 1 {
			t.Fatalf("read child: %+v, %v", rows, err)
		}
		policy := rows[0].Lineage.PermissionPolicy.Thaw()
		if policy.AncestorMCPCeiling == nil || len(*policy.AncestorMCPCeiling) != 0 ||
			len(store.BoundMCPServers(policy, []string{"linear", "sentry", "new-server"})) != 0 {
			t.Fatalf("empty ceiling widened: %+v", policy)
		}
	}
	assertEmpty()
	for _, id := range []string{"ancestor-parent", "ancestor-root"} {
		if err := db.DeleteSession(ctx, id); err != nil {
			t.Fatal(err)
		}
		assertEmpty()
	}
}

func TestSessionLabelDormantRoots(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should keep nested selections dormant through reopen and roll back a failed restoration",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			f := newSessionLabelFixture(t)
			a, b, c := f.label("Release", nil), f.label("Web", nil), f.label("API", nil)
			outer, middle, inner := f.seed("outer", a), f.seed("middle", b), f.seed("inner", c)
			move := func(owner store.LabelOwner, parent, root string, depth int) error {
				l := store.SessionLineage{ParentSessionID: parent, RootSessionID: root, SpawnDepth: depth}
				if parent != "" {
					l.Kind = store.LineageKindProvenance
				}
				return f.db.UpdateSessionLineages(
					ctx,
					owner.WorkspaceID,
					[]store.SessionLineageUpdate{{SessionID: owner.SessionID, Lineage: l}},
				)
			}
			if err := move(inner, middle.SessionID, middle.SessionID, 1); err != nil {
				t.Fatal(err)
			}
			if err := move(middle, outer.SessionID, outer.SessionID, 1); err != nil {
				t.Fatal(err)
			}
			f.edit(store.SessionLabelEdit{Op: "update_label", LabelID: b, Name: new("Website")})
			f.edit(store.SessionLabelEdit{Op: "archive_label", LabelID: b})
			if _, err := f.db.ChangeRootLabels(
				ctx,
				outer,
				store.RootLabelChange{
					ExpectedRevision: "r1",
					CatalogRevision:  f.revision,
					Add:              []string{c},
					Remove:           []string{a},
				},
			); err != nil {
				t.Fatal(err)
			}
			var seq int
			var name, path string
			if err := f.db.DB().QueryRowContext(ctx, "PRAGMA database_list").Scan(&seq, &name, &path); err != nil {
				t.Fatal(err)
			}
			if err := f.db.Close(ctx); err != nil {
				t.Fatal(err)
			}
			f.db = openGlobalDBForTest(t, path)
			for _, owner := range []store.LabelOwner{middle, inner} {
				_, err := f.db.RootLabels(ctx, owner)
				if got := assertLabelFailure(t, err, "root_required"); got.Details["root_id"] != outer.SessionID {
					t.Fatalf("dormant %v", got)
				}
			}
			if _, err := f.db.DB().
				ExecContext(ctx, `CREATE TRIGGER reject_label_restore BEFORE INSERT ON session_label_assignments BEGIN SELECT RAISE(ABORT,'restore blocked'); END`); err != nil {
				t.Fatal(err)
			}
			if err := move(middle, "", middle.SessionID, 0); err == nil {
				t.Fatal("injected failure committed")
			}
			_, err := f.db.RootLabels(ctx, middle)
			assertLabelFailure(t, err, "root_required")
			if _, err := f.db.DB().ExecContext(ctx, "DROP TRIGGER reject_label_restore"); err != nil {
				t.Fatal(err)
			}
			if err := move(middle, "", middle.SessionID, 0); err != nil {
				t.Fatal(err)
			}
			_, err = f.db.RootLabels(ctx, inner)
			if got := assertLabelFailure(t, err, "root_required"); got.Details["root_id"] != middle.SessionID {
				t.Fatalf("inner %v", got)
			}
			if err := move(inner, "", inner.SessionID, 0); err != nil {
				t.Fatal(err)
			}
			for owner, want := range map[store.LabelOwner]string{middle: b, inner: c, outer: c} {
				got, err := f.db.RootLabels(ctx, owner)
				if err != nil || len(got.LabelIDs) != 1 || got.LabelIDs[0] != want {
					t.Fatalf("restored %+v %v", got, err)
				}
			}
			page, err := f.db.PageSessions(
				ctx,
				store.SessionCatalogPageQuery{
					ReadScope:   store.ReadScope{ProfileID: outer.ProfileID},
					WorkspaceID: outer.WorkspaceID,
					Sort:        "created",
					Limit:       1,
					Labels:      &store.LabelQuery{View: "threads", Positive: []string{b}},
				},
			)
			if err != nil || page.Total != 1 {
				t.Fatalf("restored matches %+v %v", page, err)
			}
			labels := page.Labels.Members[middle.SessionID].Labels
			if len(labels) != 1 || !labels[0].Archived || labels[0].Name != "Website" {
				t.Fatalf("restored definition %+v", labels)
			}
		},
	)
}
