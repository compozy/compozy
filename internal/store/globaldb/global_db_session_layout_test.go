package globaldb

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/workspaceaccess"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func TestSessionLayoutFolders(t *testing.T) {
	t.Parallel()

	t.Run("Should create folders at the top, rename, and reorder them", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db, scope := openSessionLayoutTestDB(t, "folders")

		first := createLayoutFolder(ctx, t, db, scope, "sfold-a", "Alpha")
		createLayoutFolder(ctx, t, db, scope, "sfold-b", "Beta")
		if first.Position != 0 || first.Name != "Alpha" {
			t.Fatalf("first folder = %#v, want position 0 named Alpha", first)
		}
		assertFolderOrder(ctx, t, db, scope, "sfold-b", "sfold-a")

		renamed, err := db.RenameSessionFolder(ctx, scope, "sfold-a", "  Release  ")
		if err != nil {
			t.Fatalf("RenameSessionFolder() error = %v", err)
		}
		if renamed.Name != "Release" {
			t.Fatalf("renamed folder name = %q, want Release", renamed.Name)
		}

		reordered, err := db.ReorderSessionFolders(ctx, scope, []string{"sfold-a", "sfold-b"})
		if err != nil {
			t.Fatalf("ReorderSessionFolders() error = %v", err)
		}
		if got := folderIDs(reordered); !reflect.DeepEqual(got, []string{"sfold-a", "sfold-b"}) {
			t.Fatalf("reordered folders = %v", got)
		}
		_, err = db.ReorderSessionFolders(ctx, scope, []string{"sfold-a"})
		if !errors.Is(err, store.ErrSessionLayoutConflict) {
			t.Fatalf("partial folder order error = %v, want ErrSessionLayoutConflict", err)
		}
	})

	t.Run("Should reject blank and oversized folder names", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db, scope := openSessionLayoutTestDB(t, "names")
		multibyte := strings.Repeat("é", store.MaxSessionFolderNameLength)
		if _, err := db.CreateSessionFolder(ctx, scope, "sfold-wide", multibyte); err != nil {
			t.Fatalf("CreateSessionFolder(%d multibyte characters) error = %v", store.MaxSessionFolderNameLength, err)
		}
		for _, name := range []string{"   ", strings.Repeat("x", store.MaxSessionFolderNameLength+1)} {
			if _, err := db.CreateSessionFolder(ctx, scope, "sfold-bad", name); !errors.Is(
				err,
				store.ErrSessionLayoutInvalid,
			) {
				t.Fatalf("CreateSessionFolder(%q) error = %v, want ErrSessionLayoutInvalid", name, err)
			}
		}
	})

	t.Run("Should return member sessions to the root when a folder is deleted", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db, scope := openSessionLayoutTestDB(t, "delete")
		registerLayoutSession(ctx, t, db, scope.WorkspaceID, "sess-a")
		createLayoutFolder(ctx, t, db, scope, "sfold-a", "Alpha")
		if err := db.MoveSession(ctx, scope, "sess-a", "sfold-a"); err != nil {
			t.Fatalf("MoveSession() error = %v", err)
		}

		if err := db.DeleteSessionFolder(ctx, scope, "sfold-a"); err != nil {
			t.Fatalf("DeleteSessionFolder() error = %v", err)
		}
		placements := readPlacements(ctx, t, db, "sess-a")
		if _, ok := placements["sess-a"]; ok {
			t.Fatalf("placement after folder delete = %#v, want root (no placement)", placements["sess-a"])
		}
		page := pageManual(ctx, t, db, scope.WorkspaceID, nil)
		if len(page.Sessions) != 1 || page.Sessions[0].ID != "sess-a" || page.Sessions[0].ArchivedAt != nil {
			t.Fatalf("sessions after folder delete = %#v, want sess-a kept unarchived", page.Sessions)
		}
		if err := db.DeleteSessionFolder(ctx, scope, "sfold-a"); !errors.Is(err, store.ErrSessionFolderNotFound) {
			t.Fatalf("second delete error = %v, want ErrSessionFolderNotFound", err)
		}
	})
}

func TestSessionLayoutPlacements(t *testing.T) {
	t.Parallel()

	t.Run("Should pin listed sessions first and keep unlisted members after them", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db, scope := openSessionLayoutTestDB(t, "reorder")
		for _, id := range []string{"sess-a", "sess-b", "sess-c"} {
			registerLayoutSession(ctx, t, db, scope.WorkspaceID, id)
		}
		createLayoutFolder(ctx, t, db, scope, "sfold-a", "Alpha")
		if err := db.ReorderSessions(ctx, scope, "sfold-a", []string{"sess-a", "sess-b", "sess-c"}); err != nil {
			t.Fatalf("ReorderSessions(full) error = %v", err)
		}
		if err := db.ReorderSessions(ctx, scope, "sfold-a", []string{"sess-c"}); err != nil {
			t.Fatalf("ReorderSessions(partial) error = %v", err)
		}
		placements := readPlacements(ctx, t, db, "sess-a", "sess-b", "sess-c")
		got := map[string]int{}
		for id, placement := range placements {
			if placement.FolderID != "sfold-a" {
				t.Fatalf("placement %s folder = %q, want sfold-a", id, placement.FolderID)
			}
			got[id] = placement.Position
		}
		want := map[string]int{"sess-c": 0, "sess-a": 1, "sess-b": 2}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("positions = %v, want %v", got, want)
		}
	})

	t.Run("Should keep an unlisted pinned member at its slot when the visible rows reorder", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db, scope := openSessionLayoutTestDB(t, "reorder-pinned")
		for _, id := range []string{"sess-a", "sess-b", "sess-c", "sess-d"} {
			registerLayoutSession(ctx, t, db, scope.WorkspaceID, id)
		}
		createLayoutFolder(ctx, t, db, scope, "sfold-a", "Alpha")
		if err := db.ReorderSessions(
			ctx,
			scope,
			"sfold-a",
			[]string{"sess-a", "sess-b", "sess-c", "sess-d"},
		); err != nil {
			t.Fatalf("ReorderSessions(full) error = %v", err)
		}
		if _, err := db.PinSession(ctx, scope.WorkspaceID, "sess-b"); err != nil {
			t.Fatalf("PinSession(sess-b) error = %v", err)
		}
		// The folder shows a, c, d while b sits in Pinned; reversing them keeps b second.
		if err := db.ReorderSessions(ctx, scope, "sfold-a", []string{"sess-d", "sess-c", "sess-a"}); err != nil {
			t.Fatalf("ReorderSessions(visible) error = %v", err)
		}
		got := map[string]int{}
		for id, placement := range readPlacements(ctx, t, db, "sess-a", "sess-b", "sess-c", "sess-d") {
			got[id] = placement.Position
		}
		want := map[string]int{"sess-d": 0, "sess-b": 1, "sess-c": 2, "sess-a": 3}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("positions = %v, want %v", got, want)
		}
	})

	t.Run("Should append moves to a folder and unplace moves to the root", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db, scope := openSessionLayoutTestDB(t, "move")
		registerLayoutSession(ctx, t, db, scope.WorkspaceID, "sess-a")
		registerLayoutSession(ctx, t, db, scope.WorkspaceID, "sess-b")
		createLayoutFolder(ctx, t, db, scope, "sfold-a", "Alpha")
		for _, id := range []string{"sess-a", "sess-b", "sess-a"} {
			if err := db.MoveSession(ctx, scope, id, "sfold-a"); err != nil {
				t.Fatalf("MoveSession(%s) error = %v", id, err)
			}
		}
		placements := readPlacements(ctx, t, db, "sess-a", "sess-b")
		if placements["sess-a"].Position != 0 || placements["sess-b"].Position != 1 {
			t.Fatalf("placements = %#v, want sess-a=0 sess-b=1", placements)
		}
		if err := db.MoveSession(ctx, scope, "sess-a", ""); err != nil {
			t.Fatalf("MoveSession(root) error = %v", err)
		}
		if _, ok := readPlacements(ctx, t, db, "sess-a")["sess-a"]; ok {
			t.Fatal("sess-a placement survived a move to the root")
		}
	})

	t.Run("Should append after the last member when earlier moves left gaps", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db, scope := openSessionLayoutTestDB(t, "gaps")
		for _, id := range []string{"sess-a", "sess-b", "sess-c", "sess-d"} {
			registerLayoutSession(ctx, t, db, scope.WorkspaceID, id)
		}
		createLayoutFolder(ctx, t, db, scope, "sfold-a", "Alpha")
		for _, id := range []string{"sess-a", "sess-b", "sess-c"} {
			if err := db.MoveSession(ctx, scope, id, "sfold-a"); err != nil {
				t.Fatalf("MoveSession(%s) error = %v", id, err)
			}
		}
		if err := db.MoveSession(ctx, scope, "sess-b", ""); err != nil {
			t.Fatalf("MoveSession(sess-b, root) error = %v", err)
		}
		if err := db.MoveSession(ctx, scope, "sess-d", "sfold-a"); err != nil {
			t.Fatalf("MoveSession(sess-d) error = %v", err)
		}
		placements := readPlacements(ctx, t, db, "sess-a", "sess-c", "sess-d")
		if placements["sess-d"].Position <= placements["sess-c"].Position {
			t.Fatalf("placements = %#v, want sess-d after sess-c", placements)
		}
	})

	t.Run("Should isolate workspaces, profiles, and subagent sessions", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db, scope := openSessionLayoutTestDB(t, "isolation")
		other := registerWorkspaceForGlobalTests(t, db, "isolation-other", filepath.Join(t.TempDir(), "other"))
		otherScope := store.SessionLayoutScope{ProfileID: scope.ProfileID, WorkspaceID: other}
		registerLayoutSession(ctx, t, db, scope.WorkspaceID, "sess-here")
		registerLayoutSession(ctx, t, db, other, "sess-there")
		registerSubagentSession(t, db, scope.WorkspaceID, "sess-sub", "sess-here", store.SubagentSpawnRole, time.Now())
		createLayoutFolder(ctx, t, db, scope, "sfold-here", "Here")
		createLayoutFolder(ctx, t, db, otherScope, "sfold-there", "There")

		if err := db.MoveSession(ctx, scope, "sess-there", "sfold-here"); !errors.Is(err, store.ErrSessionNotFound) {
			t.Fatalf("cross-workspace session move error = %v, want ErrSessionNotFound", err)
		}
		if err := db.MoveSession(ctx, scope, "sess-here", "sfold-there"); !errors.Is(
			err,
			store.ErrSessionFolderNotFound,
		) {
			t.Fatalf("cross-workspace folder move error = %v, want ErrSessionFolderNotFound", err)
		}
		if err := db.MoveSession(
			ctx,
			scope,
			"sess-sub",
			"sfold-here",
		); !errors.Is(
			err,
			store.ErrSessionLayoutSubagent,
		) {
			t.Fatalf("subagent move error = %v, want ErrSessionLayoutSubagent", err)
		}

		secondProfile := insertLayoutTestProfile(ctx, t, db)
		profileScope := store.SessionLayoutScope{ProfileID: secondProfile, WorkspaceID: scope.WorkspaceID}
		if err := db.MoveSession(ctx, profileScope, "sess-here", ""); !errors.Is(err, store.ErrSessionNotFound) {
			t.Fatalf("cross-profile session move error = %v, want ErrSessionNotFound", err)
		}
		folders, err := db.ListSessionFolders(ctx, profileScope)
		if err != nil || len(folders) != 0 {
			t.Fatalf("other profile folders = %v, %v; want none", folders, err)
		}
	})

	t.Run("Should keep membership across archive and drop it when the session is deleted", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db, scope := openSessionLayoutTestDB(t, "archive")
		registerLayoutSession(ctx, t, db, scope.WorkspaceID, "sess-a")
		createLayoutFolder(ctx, t, db, scope, "sfold-a", "Alpha")
		if err := db.MoveSession(ctx, scope, "sess-a", "sfold-a"); err != nil {
			t.Fatalf("MoveSession() error = %v", err)
		}
		if _, err := db.SetSessionArchived(ctx, scope.WorkspaceID, "sess-a", true); err != nil {
			t.Fatalf("archive error = %v", err)
		}
		assertFolderCount(ctx, t, db, scope, 0)
		if _, err := db.SetSessionArchived(ctx, scope.WorkspaceID, "sess-a", false); err != nil {
			t.Fatalf("unarchive error = %v", err)
		}
		assertFolderCount(ctx, t, db, scope, 1)
		if readPlacements(ctx, t, db, "sess-a")["sess-a"].FolderID != "sfold-a" {
			t.Fatal("unarchived session lost its folder membership")
		}
		if err := db.DeleteSession(ctx, "sess-a"); err != nil {
			t.Fatalf("DeleteSession() error = %v", err)
		}
		if len(readPlacements(ctx, t, db, "sess-a")) != 0 {
			t.Fatal("placement survived session delete")
		}
		assertFolderCount(ctx, t, db, scope, 0)
	})
}

func TestSessionLayoutCatalogPartitions(t *testing.T) {
	t.Parallel()

	t.Run("Should cut and count the folder and unfoldered pages independently", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db, scope := openSessionLayoutTestDB(t, "folder-pages")
		older := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
		for index, id := range []string{"root", "folder-first", "folder-second", "child"} {
			info := sessionInfoForWorkspaceStateIndexTest(
				id, scope.WorkspaceID, globalDBSessionStateStopped, older.Add(time.Duration(index)*time.Minute),
			)
			if id == "child" {
				info.Lineage = &store.SessionLineage{
					ParentSessionID: "folder-first", RootSessionID: "folder-first",
					SpawnDepth: 1, Kind: store.LineageKindSpawn,
				}
			}
			if err := db.RegisterSession(ctx, &info); err != nil {
				t.Fatalf("RegisterSession(%q): %v", id, err)
			}
		}
		createLayoutFolder(ctx, t, db, scope, "sfold-a", "Alpha")
		if err := db.ReorderSessions(ctx, scope, "sfold-a", []string{"folder-first", "folder-second"}); err != nil {
			t.Fatalf("ReorderSessions(): %v", err)
		}
		query := store.SessionCatalogPageQuery{
			ReadScope: store.ReadScope{ProfileID: scope.ProfileID}, WorkspaceID: scope.WorkspaceID,
			Sort: sessionCatalogSortCreated, Limit: 1,
		}
		for _, tc := range []struct {
			name, folder, first string
			total               int
		}{
			{"Should keep the full-catalog default", "", "child", 4},
			{"Should keep the older unfoldered row on page one", store.SessionCatalogRootFolder, "root", 1},
			{"Should count and serve only folder members", "sfold-a", "child", 3},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				scoped := query
				scoped.Folder = tc.folder
				page, err := db.PageSessions(t.Context(), scoped)
				if err != nil || page.Total != tc.total || len(page.Sessions) != 1 || page.Sessions[0].ID != tc.first {
					t.Fatalf(
						"PageSessions(folder=%q) = %+v, %v; want %q and total %d",
						tc.folder, page, err, tc.first, tc.total,
					)
				}
			})
		}

		// An active snapshot replaces its durable row, but keeps the same partition.
		overlay := query
		overlay.Folder = "sfold-a"
		overlay.ExcludeIDs = []string{"child", "root"}
		page, err := db.PageSessions(ctx, overlay)
		if err != nil {
			t.Fatalf("PageSessions(overlay): %v", err)
		}
		if _, ok := page.FolderMemberIDs["child"]; !ok || len(page.FolderMemberIDs) != 1 || page.Total != 2 {
			t.Fatalf(
				"PageSessions(overlay) = %+v; want child to be the only folder overlay, with two durable rows",
				page,
			)
		}
	})
}

func openSessionLayoutTestDB(t *testing.T, name string) (*GlobalDB, store.SessionLayoutScope) {
	t.Helper()
	db := openTestGlobalDB(t)
	workspace := registerWorkspaceForGlobalTests(t, db, "layout-"+name, filepath.Join(t.TempDir(), "workspace"))
	return db, store.SessionLayoutScope{ProfileID: store.DefaultProfileID, WorkspaceID: workspace}
}

func registerLayoutSession(ctx context.Context, t *testing.T, db *GlobalDB, workspace string, id string) {
	t.Helper()
	info := sessionInfoForWorkspaceStateIndexTest(
		id,
		workspace,
		globalDBSessionStateStopped,
		time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC),
	)
	if err := db.RegisterSession(ctx, &(info)); err != nil {
		t.Fatalf("RegisterSession(%s) error = %v", id, err)
	}
}

func createLayoutFolder(
	ctx context.Context,
	t *testing.T,
	db *GlobalDB,
	scope store.SessionLayoutScope,
	id string,
	name string,
) store.SessionFolder {
	t.Helper()
	folder, err := db.CreateSessionFolder(ctx, scope, id, name)
	if err != nil {
		t.Fatalf("CreateSessionFolder(%s) error = %v", id, err)
	}
	return folder
}

func assertFolderOrder(
	ctx context.Context,
	t *testing.T,
	db *GlobalDB,
	scope store.SessionLayoutScope,
	want ...string,
) {
	t.Helper()
	folders, err := db.ListSessionFolders(ctx, scope)
	if err != nil {
		t.Fatalf("ListSessionFolders() error = %v", err)
	}
	if got := folderIDs(folders); !reflect.DeepEqual(got, want) {
		t.Fatalf("folder order = %v, want %v", got, want)
	}
}

func assertFolderCount(ctx context.Context, t *testing.T, db *GlobalDB, scope store.SessionLayoutScope, want int) {
	t.Helper()
	folders, err := db.ListSessionFolders(ctx, scope)
	if err != nil || len(folders) != 1 {
		t.Fatalf("ListSessionFolders() = %v, %v; want one folder", folders, err)
	}
	if folders[0].SessionCount != want {
		t.Fatalf("folder session_count = %d, want %d", folders[0].SessionCount, want)
	}
}

func folderIDs(folders []store.SessionFolder) []string {
	ids := make([]string, 0, len(folders))
	for _, folder := range folders {
		ids = append(ids, folder.ID)
	}
	return ids
}

func readPlacements(
	ctx context.Context,
	t *testing.T,
	db *GlobalDB,
	ids ...string,
) map[string]store.SessionPlacement {
	t.Helper()
	placements, err := db.SessionPlacements(ctx, ids)
	if err != nil {
		t.Fatalf("SessionPlacements() error = %v", err)
	}
	return placements
}

func pageManual(
	ctx context.Context,
	t *testing.T,
	db *GlobalDB,
	workspace string,
	after *store.SessionCatalogPosition,
) store.SessionCatalogPage {
	t.Helper()
	page, err := db.PageSessions(ctx, store.SessionCatalogPageQuery{
		ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
		WorkspaceID: workspace,
		Archive:     store.SessionArchiveInclude,
		Sort:        "manual",
		Limit:       50,
		After:       after,
	})
	if err != nil {
		t.Fatalf("PageSessions(manual) error = %v", err)
	}
	return page
}

func insertLayoutTestProfile(ctx context.Context, t *testing.T, db *GlobalDB) string {
	t.Helper()
	id := strings.Repeat("c", 26)
	if _, err := db.db.ExecContext(
		ctx,
		`INSERT INTO profiles (id, name, color, icon, state, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		id, "layout-secondary", "#8E8EB5", "circle", "active",
		store.FormatTimestamp(time.Date(2026, 10, 17, 9, 0, 0, 0, time.UTC)),
	); err != nil {
		t.Fatalf("insert secondary profile: %v", err)
	}
	return id
}

func TestSessionLayoutUserScope(t *testing.T) {
	t.Run("Should keep User folders placements and catalog isolated by profile", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := t.Context()
		other := insertLayoutTestProfile(ctx, t, db)
		scope := store.SessionLayoutScope{ProfileID: store.DefaultProfileID}
		projectID := registerWorkspaceForGlobalTests(t, db, "project", filepath.Join(t.TempDir(), "project"))
		registerLayoutSession(ctx, t, db, projectID, "sess-project")
		registerLayoutSession(ctx, t, db, "", "sess-user")
		folder := createLayoutFolder(ctx, t, db, scope, "folder-user", "Personal")
		if err := db.MoveSession(ctx, scope, "sess-user", folder.ID); err != nil {
			t.Fatal(err)
		}
		foreign := sessionInfoForWorkspaceStateIndexTest(
			"sess-user-other",
			"",
			globalDBSessionStateStopped,
			time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC),
		)
		foreign.ProfileID = other
		if err := db.RegisterSession(ctx, &(foreign)); err != nil {
			t.Fatal(err)
		}
		sessions, err := db.ListSessions(
			ctx,
			store.SessionListQuery{
				ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID: workspaceaccess.UserSelector,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		if len(sessions) != 1 || sessions[0].ID != "sess-user" {
			t.Fatalf("sessions=%+v", sessions)
		}
		folders, err := db.ListSessionFolders(ctx, store.SessionLayoutScope{ProfileID: other})
		if err != nil || len(folders) != 0 {
			t.Fatalf("foreign folders=%+v err=%v", folders, err)
		}
		all, err := db.ListSessions(
			ctx,
			store.SessionListQuery{
				ReadScope:   store.ReadScope{AllProfiles: true},
				WorkspaceID: workspaceaccess.UserSelector,
			},
		)
		if err != nil || len(all) != 2 {
			t.Fatalf("all profiles=%+v err=%v", all, err)
		}
	})
}

func TestWorkspaceLayout(t *testing.T) {
	t.Parallel()

	t.Run("Should order folders and placements and keep unlisted members after a partial reorder", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openTestGlobalDB(t)
		profile := store.DefaultProfileID
		alpha := registerWorkspaceForGlobalTests(t, db, "alpha", filepath.Join(t.TempDir(), "alpha"))
		beta := registerWorkspaceForGlobalTests(t, db, "beta", filepath.Join(t.TempDir(), "beta"))
		gamma := registerWorkspaceForGlobalTests(t, db, "gamma", filepath.Join(t.TempDir(), "gamma"))

		createWorkspaceLayoutFolder(ctx, t, db, profile, "wfold-a", "Clients")
		createWorkspaceLayoutFolder(ctx, t, db, profile, "wfold-b", "Internal")
		for _, move := range []struct{ workspace, folder string }{
			{alpha, "wfold-a"}, {beta, "wfold-a"}, {gamma, ""}, {"", ""},
		} {
			if err := db.MoveWorkspace(ctx, profile, move.workspace, move.folder); err != nil {
				t.Fatalf("MoveWorkspace(%q, %q) error = %v", move.workspace, move.folder, err)
			}
		}
		if err := db.ReorderWorkspaces(ctx, profile, "wfold-a", []string{beta}); err != nil {
			t.Fatalf("ReorderWorkspaces() error = %v", err)
		}
		if err := db.ReorderWorkspaceFolders(ctx, profile, []string{"wfold-a", "wfold-b"}); err != nil {
			t.Fatalf("ReorderWorkspaceFolders() error = %v", err)
		}
		err := db.ReorderWorkspaceFolders(ctx, profile, []string{"wfold-a"})
		if !errors.Is(err, store.ErrWorkspaceLayoutConflict) {
			t.Fatalf("partial folder order error = %v, want ErrWorkspaceLayoutConflict", err)
		}

		layout := readWorkspaceLayoutForTest(ctx, t, db, profile)
		if got := workspaceFolderIDs(layout.Folders); !reflect.DeepEqual(got, []string{"wfold-a", "wfold-b"}) {
			t.Fatalf("folders = %v", got)
		}
		if layout.Folders[0].WorkspaceCount != 2 || layout.Folders[1].WorkspaceCount != 0 {
			t.Fatalf("folder counts = %+v", layout.Folders)
		}
		want := []store.WorkspacePlacement{
			{WorkspaceID: beta, FolderID: "wfold-a", Position: 0},
			{WorkspaceID: alpha, FolderID: "wfold-a", Position: 1},
			{WorkspaceID: gamma, Position: 0},
			{WorkspaceID: "", Position: 1},
		}
		if !reflect.DeepEqual(layout.Placements, want) {
			t.Fatalf("placements = %+v, want %+v", layout.Placements, want)
		}
	})

	t.Run("Should return workspaces to the root when their folder or workspace is deleted", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openTestGlobalDB(t)
		profile := store.DefaultProfileID
		alpha := registerWorkspaceForGlobalTests(t, db, "alpha", filepath.Join(t.TempDir(), "alpha"))
		beta := registerWorkspaceForGlobalTests(t, db, "beta", filepath.Join(t.TempDir(), "beta"))
		createWorkspaceLayoutFolder(ctx, t, db, profile, "wfold-a", "Clients")
		for _, workspace := range []string{alpha, beta} {
			if err := db.MoveWorkspace(ctx, profile, workspace, "wfold-a"); err != nil {
				t.Fatalf("MoveWorkspace(%s) error = %v", workspace, err)
			}
		}
		if err := db.DeleteWorkspace(ctx, beta); err != nil {
			t.Fatalf("DeleteWorkspace() error = %v", err)
		}
		if got := readWorkspaceLayoutForTest(
			ctx,
			t,
			db,
			profile,
		).Placements; len(got) != 1 ||
			got[0].WorkspaceID != alpha {
			t.Fatalf("placements after workspace delete = %+v", got)
		}
		if err := db.DeleteWorkspaceFolder(ctx, profile, "wfold-a"); err != nil {
			t.Fatalf("DeleteWorkspaceFolder() error = %v", err)
		}
		layout := readWorkspaceLayoutForTest(ctx, t, db, profile)
		if len(layout.Folders) != 0 || len(layout.Placements) != 0 {
			t.Fatalf("layout after folder delete = %+v", layout)
		}
		if _, err := db.GetWorkspace(ctx, alpha); err != nil {
			t.Fatalf("GetWorkspace(alpha) after folder delete error = %v", err)
		}
		if err := db.DeleteWorkspaceFolder(ctx, profile, "wfold-a"); !errors.Is(err, store.ErrWorkspaceFolderNotFound) {
			t.Fatalf("second delete error = %v, want ErrWorkspaceFolderNotFound", err)
		}
	})

	t.Run("Should isolate folders by profile and reject unknown targets", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openTestGlobalDB(t)
		other := insertLayoutTestProfile(ctx, t, db)
		alpha := registerWorkspaceForGlobalTests(t, db, "alpha", filepath.Join(t.TempDir(), "alpha"))
		createWorkspaceLayoutFolder(ctx, t, db, store.DefaultProfileID, "wfold-a", "Clients")

		if err := db.MoveWorkspace(ctx, other, alpha, "wfold-a"); !errors.Is(err, store.ErrWorkspaceFolderNotFound) {
			t.Fatalf("foreign folder move error = %v, want ErrWorkspaceFolderNotFound", err)
		}
		if _, err := db.RenameWorkspaceFolder(ctx, other, "wfold-a", "Mine"); !errors.Is(
			err,
			store.ErrWorkspaceFolderNotFound,
		) {
			t.Fatalf("foreign rename error = %v, want ErrWorkspaceFolderNotFound", err)
		}
		if err := db.MoveWorkspace(ctx, other, "ws-missing", ""); !errors.Is(
			err,
			store.ErrWorkspaceLayoutTargetNotFound,
		) {
			t.Fatalf("unknown workspace move error = %v, want ErrWorkspaceLayoutTargetNotFound", err)
		}
		if _, err := db.CreateWorkspaceFolder(ctx, other, "wfold-x", "   "); !errors.Is(
			err,
			store.ErrWorkspaceLayoutInvalid,
		) {
			t.Fatalf("blank name error = %v, want ErrWorkspaceLayoutInvalid", err)
		}
		if layout := readWorkspaceLayoutForTest(ctx, t, db, other); len(layout.Folders) != 0 {
			t.Fatalf("foreign profile layout = %+v", layout)
		}
	})
}

func createWorkspaceLayoutFolder(
	ctx context.Context,
	t *testing.T,
	db *GlobalDB,
	profile string,
	id string,
	name string,
) {
	t.Helper()
	if _, err := db.CreateWorkspaceFolder(ctx, profile, id, name); err != nil {
		t.Fatalf("CreateWorkspaceFolder(%s) error = %v", id, err)
	}
}

func readWorkspaceLayoutForTest(ctx context.Context, t *testing.T, db *GlobalDB, profile string) store.WorkspaceLayout {
	t.Helper()
	layout, err := db.WorkspaceLayout(ctx, profile)
	if err != nil {
		t.Fatalf("WorkspaceLayout() error = %v", err)
	}
	return layout
}

func workspaceFolderIDs(folders []store.WorkspaceFolder) []string {
	ids := make([]string, 0, len(folders))
	for _, folder := range folders {
		ids = append(ids, folder.ID)
	}
	return ids
}

func TestSessionLabels(t *testing.T) {
	t.Parallel()
	t.Run("Should retain a suspended selection through archive and block conflicting edits", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db, scope := openSessionLayoutTestDB(t, "labels")
		registerLayoutSession(ctx, t, db, scope.WorkspaceID, "outer")
		registerLayoutSession(ctx, t, db, scope.WorkspaceID, "inner")
		o := store.LabelOwner{ProfileID: scope.ProfileID, WorkspaceID: scope.WorkspaceID, SessionID: "inner"}
		revision := "c0"
		edit := func(e store.SessionLabelEdit) store.SessionLabelResult {
			t.Helper()
			e.ExpectedRevision = revision
			r, err := db.EditLabelCatalog(ctx, o.ProfileID, e)
			if err != nil {
				t.Fatal(err)
			}
			revision = r.Revision
			return r
		}
		group := edit(store.SessionLabelEdit{Op: "create_group", Name: new("Area"), Mode: new("multiple")}).Group
		a := edit(store.SessionLabelEdit{Op: "create_label", GroupID: &group.ID, Name: new("  Wéb ")}).Label
		b := edit(store.SessionLabelEdit{Op: "create_label", GroupID: &group.ID, Name: new("API")}).Label
		if a.NameKey != "wéb" || a.Color != "#64748B" {
			t.Fatalf("label = %+v", a)
		}
		_, err := db.EditLabelCatalog(
			ctx,
			o.ProfileID,
			store.SessionLabelEdit{Op: "create_label", Name: new("WE\u0301B"), ExpectedRevision: revision},
		)
		assertLabelFailure(t, err, "conflict")
		change := store.RootLabelChange{CatalogRevision: revision, ExpectedRevision: "r0", Add: []string{a.ID, b.ID}}
		first, err := db.ChangeRootLabels(ctx, o, change)
		if err != nil || first.Revision != "r1" {
			t.Fatalf("assign: %+v %v", first, err)
		}
		_, err = db.ChangeRootLabels(ctx, o, change)
		assertLabelFailure(t, err, "stale")
		change.ExpectedRevision = first.Revision
		same, err := db.ChangeRootLabels(ctx, o, change)
		if err != nil || same.Revision != first.Revision {
			t.Fatalf("no-op: %+v %v", same, err)
		}
		move := func(l store.SessionLineage) {
			t.Helper()
			if err := db.UpdateSessionLineages(
				ctx,
				o.WorkspaceID,
				[]store.SessionLineageUpdate{{SessionID: o.SessionID, Lineage: l}},
			); err != nil {
				t.Fatal(err)
			}
		}
		move(
			store.SessionLineage{
				ParentSessionID: "outer",
				RootSessionID:   "outer",
				SpawnDepth:      1,
				Kind:            store.LineageKindProvenance,
			},
		)
		_, err = db.RootLabels(ctx, o)
		assertLabelFailure(t, err, "root_required")
		_, err = db.ChangeRootLabels(ctx, o, change)
		assertLabelFailure(t, err, "root_required")
		edit(store.SessionLabelEdit{Op: "archive_label", LabelID: b.ID})
		_, err = db.EditLabelCatalog(
			ctx,
			o.ProfileID,
			store.SessionLabelEdit{
				Op:               "update_group",
				GroupID:          &group.ID,
				Mode:             new("single"),
				ExpectedRevision: revision,
			},
		)
		conflict := assertLabelFailure(t, err, "conflict")
		if conflict.Details["count"] != "1" || conflict.Details["session_1"] != "inner" {
			t.Fatalf("details = %v", conflict.Details)
		}
		move(store.SessionLineage{RootSessionID: "inner"})
		restored, err := db.RootLabels(ctx, o)
		if err != nil || restored.Revision != "r3" || !reflect.DeepEqual(restored.LabelIDs, first.LabelIDs) {
			t.Fatalf("restored %+v %v", restored, err)
		}
		change.CatalogRevision = revision
		_, err = db.ChangeRootLabels(ctx, o, change)
		assertLabelFailure(t, err, "stale")
		change.ExpectedRevision = restored.Revision
		_, err = db.ChangeRootLabels(ctx, o, change)
		assertLabelFailure(t, err, "archived")
		result := edit(store.SessionLabelEdit{Op: "delete_group", GroupID: &group.ID})
		if result.Ungrouped == nil || *result.Ungrouped != 2 {
			t.Fatalf("delete %+v", result)
		}
		archived, err := db.ReadLabelCatalog(ctx, o.ProfileID, true, 1, "")
		if err != nil || len(archived.Labels) != 1 || archived.Labels[0].GroupID != nil {
			t.Fatalf("archive %+v %v", archived, err)
		}
	})
}
func assertLabelFailure(t *testing.T, err error, kind string) *store.LabelError {
	t.Helper()
	e, ok := errors.AsType[*store.LabelError](err)
	if !ok || e.Code != "session_label_"+kind {
		t.Fatalf("expected label %s, got %v", kind, err)
	}
	return e
}

type sessionLabelFixture struct {
	t        *testing.T
	db       *GlobalDB
	scope    store.SessionLayoutScope
	revision string
}

func newSessionLabelFixture(t *testing.T) *sessionLabelFixture {
	t.Helper()
	db, scope := openSessionLayoutTestDB(t, "selection")
	return &sessionLabelFixture{t: t, db: db, scope: scope, revision: "c0"}
}
func (f *sessionLabelFixture) edit(e store.SessionLabelEdit) store.SessionLabelResult {
	f.t.Helper()
	e.ExpectedRevision = f.revision
	result, err := f.db.EditLabelCatalog(f.t.Context(), f.scope.ProfileID, e)
	if err != nil {
		f.t.Fatalf("edit %s: %v", e.Op, err)
	}
	f.revision = result.Revision
	return result
}
func (f *sessionLabelFixture) label(name string, group *string) string {
	f.t.Helper()
	return f.edit(store.SessionLabelEdit{Op: "create_label", Name: &name, GroupID: group}).Label.ID
}
func (f *sessionLabelFixture) owner(id string) store.LabelOwner {
	return store.LabelOwner{ProfileID: f.scope.ProfileID, WorkspaceID: f.scope.WorkspaceID, SessionID: id}
}
func (f *sessionLabelFixture) seed(id string, labels ...string) store.LabelOwner {
	f.t.Helper()
	ctx := f.t.Context()
	registerLayoutSession(ctx, f.t, f.db, f.scope.WorkspaceID, id)
	o := f.owner(id)
	if len(labels) > 0 {
		if _, err := f.db.ChangeRootLabels(
			ctx,
			o,
			store.RootLabelChange{ExpectedRevision: "r0", CatalogRevision: f.revision, Add: labels},
		); err != nil {
			f.t.Fatal(err)
		}
	}
	return o
}
func TestSessionLabelTransactions(t *testing.T) {
	t.Parallel()
	t.Run("Should serialize competing edits across projects without altering unrelated selections", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := newSessionLabelFixture(t)
		g := f.edit(store.SessionLabelEdit{Op: "create_group", Name: new("Priority"), Mode: new("single")}).Group
		area := f.edit(store.SessionLabelEdit{Op: "create_group", Name: new("Area"), Mode: new("multiple")}).Group
		high, urgent, normal := f.label("High", &g.ID), f.label("Urgent", &g.ID), f.label("Normal", &g.ID)
		web, api, release := f.label("Web", &area.ID), f.label("API", &area.ID), f.label("Release", nil)
		root := f.seed("root", urgent, web, api, release)
		other := root
		other.WorkspaceID = registerWorkspaceForGlobalTests(t, f.db, "second", t.TempDir())
		other.SessionID = "other"
		registerLayoutSession(ctx, t, f.db, other.WorkspaceID, other.SessionID)
		if _, err := f.db.ChangeRootLabels(
			ctx,
			other,
			store.RootLabelChange{ExpectedRevision: "r0", CatalogRevision: f.revision, Add: []string{high}},
		); err != nil {
			t.Fatal(err)
		}
		_, err := f.db.ChangeRootLabels(
			ctx,
			root,
			store.RootLabelChange{
				ExpectedRevision: "r1",
				CatalogRevision:  f.revision,
				Add:              []string{high, normal},
				Remove:           []string{release},
			},
		)
		assertLabelFailure(t, err, "invalid")
		results := make(chan error, 2)
		for _, id := range []string{high, normal} {
			go func() {
				_, err := f.db.ChangeRootLabels(
					ctx,
					root,
					store.RootLabelChange{ExpectedRevision: "r1", CatalogRevision: f.revision, Add: []string{id}},
				)
				results <- err
			}()
		}
		a, b := <-results, <-results
		if a == nil {
			a, b = b, a
		}
		if b != nil {
			t.Fatalf("neither writer won %v %v", a, b)
		}
		assertLabelFailure(t, a, "stale")
		v, err := f.db.RootLabels(ctx, root)
		if err != nil || v.Revision != "r2" || len(v.LabelIDs) != 4 ||
			!slices.Equal(v.LabelIDs[1:], []string{web, api, release}) ||
			v.LabelIDs[0] == urgent {
			t.Fatalf("winner %+v %v", v, err)
		}
	})
	t.Run("Should serialize a mode switch against a second connection adding another value", func(t *testing.T) {
		t.Parallel()
		f := newSessionLabelFixture(t)
		ctx := t.Context()
		group := f.edit(store.SessionLabelEdit{Op: "create_group", Name: new("Area"), Mode: new("multiple")}).Group
		a, b := f.label("Web", &group.ID), f.label("API", &group.ID)
		root := f.seed("root", a)
		other := openGlobalDBForTest(t, f.db.Path())
		start := make(chan struct{})
		applied := make(chan error, 1)
		go func() {
			<-start
			_, err := other.ChangeRootLabels(
				ctx,
				root,
				store.RootLabelChange{ExpectedRevision: "r1", CatalogRevision: f.revision, Add: []string{b}},
			)
			applied <- err
		}()
		close(start)
		_, modeErr := f.db.EditLabelCatalog(
			ctx,
			root.ProfileID,
			store.SessionLabelEdit{
				Op:               "update_group",
				GroupID:          &group.ID,
				Mode:             new("single"),
				ExpectedRevision: f.revision,
			},
		)
		addErr := <-applied
		selection, err := f.db.RootLabels(ctx, root)
		if err != nil {
			t.Fatal(err)
		}
		catalog, err := other.ReadLabelCatalog(ctx, root.ProfileID, false, 0, "")
		if err != nil || len(catalog.Groups) != 1 {
			t.Fatalf("catalog %+v %v", catalog, err)
		}
		if modeErr == nil {
			assertLabelFailure(t, addErr, "stale")
			if catalog.Groups[0].Mode != "single" || !slices.Equal(selection.LabelIDs, []string{a}) {
				t.Fatalf("incompatible state %+v %+v", catalog, selection)
			}
		} else {
			assertLabelFailure(t, modeErr, "conflict")
			if addErr != nil || catalog.Groups[0].Mode != "multiple" ||
				!slices.Equal(selection.LabelIDs, []string{a, b}) {
				t.Fatalf("assignment %+v %+v %v", catalog, selection, addErr)
			}
		}
	})
	t.Run("Should enforce definition limits and exact order before changing the catalog", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := newSessionLabelFixture(t)
		refuse := func(e store.SessionLabelEdit, kind string) {
			t.Helper()
			e.ExpectedRevision = f.revision
			_, err := f.db.EditLabelCatalog(ctx, f.scope.ProfileID, e)
			assertLabelFailure(t, err, kind)
		}
		for _, name := range []string{"  ", strings.Repeat("界", 41), "control\nname"} {
			refuse(store.SessionLabelEdit{Op: "create_label", Name: &name}, "invalid")
		}
		refuse(store.SessionLabelEdit{Op: "create_label", Name: new("Red"), Color: new("red")}, "invalid")
		a := f.label(strings.Repeat("界", 40), nil)
		b := f.label("Beta", nil)
		refuse(store.SessionLabelEdit{Op: "order_labels", ChangeGroup: true, LabelIDs: []string{a, a}}, "invalid")
		f.edit(store.SessionLabelEdit{Op: "order_labels", ChangeGroup: true, LabelIDs: []string{b, a}})
		f.edit(store.SessionLabelEdit{Op: "archive_label", LabelID: b})
		f.label("BETA", nil)
		refuse(store.SessionLabelEdit{Op: "restore_label", LabelID: b}, "conflict")
		for i := range 98 {
			f.label(fmt.Sprintf("Value %d", i), nil)
		}
		refuse(store.SessionLabelEdit{Op: "create_label", Name: new("Overflow")}, "limit")
		for i := range 20 {
			f.edit(
				store.SessionLabelEdit{
					Op:   "create_group",
					Name: new(fmt.Sprintf("Group %d", i)),
					Mode: new("multiple"),
				},
			)
		}
		refuse(store.SessionLabelEdit{Op: "create_group", Name: new("Overflow"), Mode: new("single")}, "limit")
		c, err := f.db.ReadLabelCatalog(ctx, f.scope.ProfileID, false, 0, "")
		if err != nil || c.Revision != f.revision || len(c.Groups) != 20 || len(c.Labels) != 100 ||
			c.Labels[0].ID != a {
			t.Fatalf("catalog %v %d %d", err, len(c.Groups), len(c.Labels))
		}
	})
	t.Run("Should bound conflicting session examples and reject moving a conflicting value", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := newSessionLabelFixture(t)
		g := f.edit(store.SessionLabelEdit{Op: "create_group", Name: new("Area"), Mode: new("multiple")}).Group
		a, b := f.label("Web", &g.ID), f.label("API", &g.ID)
		for i := range 7 {
			f.seed(fmt.Sprintf("root-%d", i), a, b)
		}
		if _, err := f.db.SetSessionArchived(ctx, f.scope.WorkspaceID, "root-6", true); err != nil {
			t.Fatal(err)
		}
		_, err := f.db.EditLabelCatalog(
			ctx,
			f.scope.ProfileID,
			store.SessionLabelEdit{
				Op:               "update_group",
				GroupID:          &g.ID,
				Mode:             new("single"),
				ExpectedRevision: f.revision,
			},
		)
		conflict := assertLabelFailure(t, err, "conflict")
		if conflict.Details["count"] != "7" || len(conflict.Details) != 6 {
			t.Fatalf("conflicts %+v", conflict)
		}
		f.edit(store.SessionLabelEdit{Op: "update_label", LabelID: b, ChangeGroup: true})
		f.edit(store.SessionLabelEdit{Op: "update_group", GroupID: &g.ID, Mode: new("single")})
		_, err = f.db.EditLabelCatalog(
			ctx,
			f.scope.ProfileID,
			store.SessionLabelEdit{Op: "update_label", LabelID: b, GroupID: &g.ID, ExpectedRevision: f.revision},
		)
		assertLabelFailure(t, err, "conflict")
		c, err := f.db.ReadLabelCatalog(ctx, f.scope.ProfileID, false, 0, "")
		if err != nil || c.Labels[1].GroupID != nil || c.Revision != f.revision {
			t.Fatalf("rollback %+v %v", c, err)
		}
	})
}
