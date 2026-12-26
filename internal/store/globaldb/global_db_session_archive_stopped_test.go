package globaldb

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// archiveStoppedThreadBlocks classifies every listed thread by its first blocking rule.
func archiveStoppedThreadBlocks(members []store.ArchiveStoppedMember) map[string]store.ArchiveStoppedBlock {
	byRoot := map[string][]store.ArchiveStoppedMember{}
	for _, member := range members {
		byRoot[member.RootID] = append(byRoot[member.RootID], member)
	}
	blocks := make(map[string]store.ArchiveStoppedBlock, len(byRoot))
	for root, thread := range byRoot {
		blocks[root] = store.ArchiveStoppedThreadBlock(thread)
	}
	return blocks
}

func execArchiveStoppedFixture(ctx context.Context, t *testing.T, db *GlobalDB, statements ...string) {
	t.Helper()
	for _, statement := range statements {
		if _, err := db.db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
}

func insertArchiveStoppedInput(ctx context.Context, t *testing.T, db *GlobalDB, id, sessionID, status string) {
	t.Helper()
	now := store.FormatTimestamp(time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC))
	if _, err := db.db.ExecContext(ctx, `INSERT INTO session_input_queue (
		id, session_id, status, mode, text, enqueued_at, updated_at
	) VALUES (?, ?, ?, ?, 'hello', ?, ?)`, id, sessionID, status, store.SessionInputQueueModeQueue, now, now); err != nil {
		t.Fatal(err)
	}
}

func insertArchiveStoppedInteraction(ctx context.Context, t *testing.T, db *GlobalDB, id, sessionID, status string) {
	t.Helper()
	if _, err := db.db.ExecContext(ctx, `INSERT INTO session_pending_interactions (
		interaction_id, session_id, kind, provider_request_id, status, created_at
	) VALUES (?, ?, 'permission', ?, ?, ?)`, id, sessionID, id, status,
		store.FormatTimestamp(time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC))); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveStoppedMembers(t *testing.T) {
	t.Parallel()

	// Invariant: a thread is a candidate only when no unarchived member breaks a
	// rule, and it is classified by the first rule in skip-reason order.
	t.Run("Should classify each thread by its first blocking fact", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, _, now := subagentFixture(t)
		for _, root := range []string{
			"clean", "running", "pending", "orphaned", "queued", "dispatching", "pinned", "later", "main", "mixed",
		} {
			registerSubagentSession(t, db, workspace, root, "", "", now)
			registerSubagentSession(t, db, workspace, root+"-child", root, "worker", now)
		}
		registerSubagentSession(t, db, workspace, "archived", "", "", now)
		registerSubagentSession(t, db, workspace, "clean-old-child", "clean", "worker", now)
		execArchiveStoppedFixture(
			ctx,
			t,
			db,
			`UPDATE sessions SET state='active' WHERE id='running-child'`,
			`UPDATE sessions SET pinned_at='2026-11-21T12:00:00Z' WHERE id='pinned-child'`,
			`UPDATE sessions SET parked_at='2026-11-21T12:00:00Z' WHERE id='later-child'`,
			`UPDATE sessions SET archived_at='2026-11-20T12:00:00Z' WHERE id IN ('archived','clean-old-child')`,
			// Pinned and later together classify as pinned, the earlier reason.
			`UPDATE sessions SET pinned_at='2026-11-21T12:00:00Z', parked_at='2026-11-21T12:00:00Z' WHERE id='mixed-child'`,
			`INSERT INTO agent_instances (id, profile_id, agent_name, workspace_id, state, created_by_kind,
				created_by_id, created_at, updated_at, main_session_id) VALUES ('inst', '`+store.DefaultProfileID+`',
				'writer', '`+workspace+`', 'active', 'human', 'operator', '2026-11-21T12:00:00Z',
				'2026-11-21T12:00:00Z', 'main')`,
		)
		insertArchiveStoppedInteraction(ctx, t, db, "perm-pending", "pending-child", "pending")
		insertArchiveStoppedInteraction(ctx, t, db, "perm-orphaned", "orphaned-child", "orphaned")
		insertArchiveStoppedInteraction(ctx, t, db, "perm-resolved", "clean-child", "resolved")
		insertArchiveStoppedInput(ctx, t, db, "in-queued", "queued-child", store.SessionInputQueueStatusQueued)
		insertArchiveStoppedInput(ctx, t, db, "in-dispatching", "dispatching-child", "dispatching")
		insertArchiveStoppedInput(ctx, t, db, "in-sent", "clean-child", "sent")

		members, err := db.ListArchiveStoppedMembers(ctx, store.ArchiveStoppedQuery{
			ProfileID: store.DefaultProfileID, WorkspaceID: workspace,
		})
		if err != nil {
			t.Fatal(err)
		}
		got := archiveStoppedThreadBlocks(members)
		want := map[string]store.ArchiveStoppedBlock{
			"parent":      store.ArchiveStoppedBlockNone,
			"clean":       store.ArchiveStoppedBlockNone,
			"running":     store.ArchiveStoppedBlockRunning,
			"pending":     store.ArchiveStoppedBlockWaitingOnYou,
			"orphaned":    store.ArchiveStoppedBlockWaitingOnYou,
			"queued":      store.ArchiveStoppedBlockQueuedInput,
			"dispatching": store.ArchiveStoppedBlockQueuedInput,
			"pinned":      store.ArchiveStoppedBlockPinned,
			"later":       store.ArchiveStoppedBlockLater,
			"main":        store.ArchiveStoppedBlockInstanceMain,
			"mixed":       store.ArchiveStoppedBlockPinned,
		}
		if len(got) != len(want) {
			t.Fatalf("thread blocks = %v, want %v", got, want)
		}
		for root, block := range want {
			if got[root] != block {
				t.Fatalf("thread %s block = %q, want %q (all: %v)", root, got[root], block, got)
			}
		}
		var clean []string
		for _, member := range members {
			if member.RootID == "clean" {
				clean = append(clean, member.SessionID)
			}
		}
		if want := []string{"clean", "clean-child"}; !slices.Equal(clean, want) {
			t.Fatalf("clean thread members = %v, want %v root first without archived members", clean, want)
		}
	})

	t.Run("Should scope all workspaces to unarchived workspaces of one profile", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, _, now := subagentFixture(t)
		other := registerWorkspaceForGlobalTests(t, db, "archive-stopped-other", filepath.Join(t.TempDir(), "o"))
		closed := registerWorkspaceForGlobalTests(t, db, "archive-stopped-closed", filepath.Join(t.TempDir(), "c"))
		registerSubagentSession(t, db, other, "other-root", "", "", now)
		registerSubagentSession(t, db, closed, "closed-root", "", "", now)
		theirs := store.SessionInfo{
			ID: "theirs", ProfileID: insertLayoutTestProfile(ctx, t, db), AgentName: "coder", Provider: "claude",
			WorkspaceID: workspace, RuntimeStatus: store.SessionRuntimeUnbound, SessionType: defaultSessionType,
			State: "stopped", CreatedAt: now, UpdatedAt: now,
		}
		if err := db.RegisterSession(ctx, &theirs); err != nil {
			t.Fatal(err)
		}
		execArchiveStoppedFixture(ctx, t, db,
			`UPDATE workspaces SET archived_at='2026-11-21T12:00:00Z' WHERE id='`+closed+`'`)
		roots := func(query store.ArchiveStoppedQuery) []string {
			t.Helper()
			members, err := db.ListArchiveStoppedMembers(ctx, query)
			if err != nil {
				t.Fatal(err)
			}
			ids := make([]string, 0, len(members))
			for _, member := range members {
				ids = append(ids, member.RootID)
			}
			return ids
		}
		if got := roots(store.ArchiveStoppedQuery{ProfileID: store.DefaultProfileID}); !slices.Equal(
			got, []string{"other-root", "parent"},
		) {
			t.Fatalf("all workspaces roots = %v, want other-root and parent only", got)
		}
		if got := roots(store.ArchiveStoppedQuery{
			ProfileID: store.DefaultProfileID, WorkspaceID: workspace,
		}); !slices.Equal(got, []string{"parent"}) {
			t.Fatalf("workspace roots = %v, want parent only", got)
		}
	})
}

func TestArchiveStoppedSessionTree(t *testing.T) {
	t.Parallel()

	// Invariant: a replaced member keeps readable history through bulk and single archive.
	// Owner: archive selection and transaction. Suite: TestArchiveStoppedSessionTree.
	t.Run("Should skip replaced roots and members and refuse direct archive", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, now := subagentFixture(t)
		for _, id := range []string{"former-member", "former-root", "successor", "current"} {
			registerSubagentSession(t, db, workspace, id, parent, "worker", now)
		}
		execArchiveStoppedFixture(
			ctx,
			t,
			db,
			`UPDATE sessions SET lineage_kind='continue', origin_agent_name='worker' WHERE id IN ('former-root','successor','current')`,
		)
		execArchiveStoppedFixture(ctx, t, db,
			`INSERT INTO session_replacements VALUES ('former-member','successor'), ('former-root','current')`)
		members, err := db.ListArchiveStoppedMembers(ctx, store.ArchiveStoppedQuery{
			ProfileID: store.DefaultProfileID, WorkspaceID: workspace,
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, member := range members {
			if member.SessionID == "former-member" || member.SessionID == "former-root" {
				t.Fatalf("replaced member %s selected for archive", member.SessionID)
			}
		}
		_, err = db.SetSessionArchived(ctx, workspace, "former-root", true)
		if replaced, ok := errors.AsType[*store.SessionReplacedError](err); !ok || replaced.SuccessorID != "current" {
			t.Fatalf("archive predecessor error = %v, want current successor", err)
		}
		if _, err := db.ArchiveStoppedSessionTree(ctx, workspace, parent); err != nil {
			t.Fatal(err)
		}
		if at, err := db.SessionArchivedAt(ctx, workspace, "former-member"); err != nil || at != nil {
			t.Fatalf("replaced member archive state = %v, %v", at, err)
		}
		if _, err := db.SetSessionArchived(ctx, workspace, "current", true); err != nil {
			t.Fatal(err)
		}
		binding, err := db.CurrentSessionReplacement(ctx, "former-root")
		if err != nil || binding != "current" {
			t.Fatalf("archive successor changed replacement to %q, %v", binding, err)
		}
	})

	// Invariant: bulk and explicit tree archive carry a predecessor's children to its successor.
	// Owner: archive tree selection and commit. Suite: TestArchiveStoppedSessionTree.
	for _, explicit := range []bool{false, true} {
		name := "Should archive the worker carried by a replaced root"
		if explicit {
			name = "Should archive a nested replacement and its worker without touching the predecessor"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db, workspace, parent, now := subagentFixture(t)
			origin, archiveRoot := parent, "successor"
			if explicit {
				origin, archiveRoot = "predecessor", parent
				registerSubagentSession(t, db, workspace, origin, parent, "worker", now)
			}
			registerSubagentSession(t, db, workspace, "worker", origin, "worker", now)
			registerSubagentSession(t, db, workspace, "successor", origin, "worker", now)
			execArchiveStoppedFixture(
				ctx,
				t,
				db,
				`UPDATE sessions SET lineage_kind='continue', origin_agent_name='worker' WHERE id='successor'`,
			)
			if _, err := db.DB().
				ExecContext(ctx, `INSERT INTO session_replacements VALUES (?, 'successor')`, origin); err != nil {
				t.Fatal(err)
			}
			selected, err := db.ListArchiveStoppedMembers(ctx, store.ArchiveStoppedQuery{
				ProfileID: store.DefaultProfileID, WorkspaceID: workspace,
			})
			if err != nil {
				t.Fatal(err)
			}
			associated := map[string]string{}
			for _, member := range selected {
				associated[member.SessionID] = member.RootID
			}
			if associated[origin] != "" || associated["worker"] != archiveRoot ||
				associated["successor"] != archiveRoot {
				t.Fatalf("Archive stopped membership = %v, want worker and successor under %s", associated, archiveRoot)
			}
			// The preview and commit consume the same projected membership.
			preview, err := db.ListProjectedSessionDescendants(ctx, workspace, archiveRoot)
			if err != nil {
				t.Fatal(err)
			}
			var archived store.SessionTreeArchive
			if explicit {
				archived, err = db.ArchiveSessionTree(ctx, workspace, archiveRoot)
			} else {
				archived, err = db.ArchiveStoppedSessionTree(ctx, workspace, archiveRoot)
			}
			if err != nil {
				t.Fatal(err)
			}
			if !slices.EqualFunc(
				preview,
				archived.Descendants,
				func(a, b store.SessionInfo) bool { return a.ID == b.ID },
			) {
				t.Fatalf("preview ids differ from the archive: %+v vs %+v", preview, archived.Descendants)
			}
			for _, member := range []string{"worker", "successor"} {
				if at, err := db.SessionArchivedAt(ctx, workspace, member); err != nil || at == nil {
					t.Fatalf("Archive state of %s = %v, %v, want archived", member, at, err)
				}
			}
			if at, err := db.SessionArchivedAt(ctx, workspace, origin); err != nil || at != nil {
				t.Fatalf("Archive state of predecessor = %v, %v, want unarchived", at, err)
			}
		})
	}

	// Invariant: the thread read and the candidate read apply the same tree rules.
	// Owner: archive tree selection. Suite: TestArchiveStoppedSessionTree.
	t.Run("Should read one thread with the members of the candidate read", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, now := subagentFixture(t)
		for _, member := range []struct{ id, parent, role string }{
			{"child", parent, "worker"},
			{"grandchild", "child", "worker"},
			{"title", parent, "auto-title"},
			{"forked", parent, "worker"},
			{"side", parent, "worker"},
			{"side-title", "side", " Auto-Title "},
			{"first", parent, "worker"},
			{"second", "first", "worker"},
			{"third", "second", "worker"},
			{"worker-a", "first", "worker"},
			{"worker-b", "second", "worker"},
			{"unrelated", "", ""},
			{"unrelated-child", "unrelated", "worker"},
		} {
			registerSubagentSession(t, db, workspace, member.id, member.parent, member.role, now)
		}
		execArchiveStoppedFixture(ctx, t, db,
			`UPDATE sessions SET lineage_kind='fork', origin_agent_name='worker' WHERE id='forked'`,
			`UPDATE sessions SET lineage_kind='side', origin_agent_name='worker' WHERE id='side'`,
			`UPDATE sessions SET lineage_kind='continue', origin_agent_name='worker' WHERE id IN ('second','third')`,
			`UPDATE sessions SET archived_at='2026-11-20T12:00:00Z' WHERE id='child'`,
			`INSERT INTO session_replacements VALUES ('first','second'), ('second','third')`)
		readTree := func() []string {
			t.Helper()
			descendants, err := db.ListProjectedSessionDescendants(ctx, workspace, parent)
			if err != nil {
				t.Fatal(err)
			}
			got := make([]string, 0, len(descendants))
			for i := range descendants {
				got = append(got, descendants[i].ID+" under "+descendants[i].TreeParentID)
			}
			return got
		}
		want := []string{
			"child under parent", "side under parent", "third under parent", "grandchild under child",
			"side-title under side", "worker-a under third", "worker-b under third",
		}
		if got := readTree(); !slices.Equal(got, want) {
			t.Fatalf("thread = %v, want %v", got, want)
		}
		candidates, err := db.ListArchiveStoppedMembers(ctx, store.ArchiveStoppedQuery{
			ProfileID: store.DefaultProfileID, WorkspaceID: workspace,
		})
		if err != nil {
			t.Fatal(err)
		}
		var members []string
		for i := range candidates {
			if candidates[i].RootID == parent {
				members = append(members, candidates[i].SessionID)
			}
		}
		if want := []string{
			parent, "side", "third", "grandchild", "side-title", "worker-a", "worker-b",
		}; !slices.Equal(members, want) {
			t.Fatalf("candidate members = %v, want %v without the archived child", members, want)
		}

		// A corrupt parent cycle ends at the root, and a session with a parent is no candidate.
		execArchiveStoppedFixture(ctx, t, db, `UPDATE sessions SET parent_session_id='grandchild',
			root_session_id='unrelated', lineage_kind='spawn', spawn_depth=1 WHERE id='parent'`)
		if got := readTree(); !slices.Equal(got, want) {
			t.Fatalf("thread with a parent cycle = %v, want %v", got, want)
		}
		if _, err := db.ArchiveStoppedSessionTree(ctx, workspace, parent); !errors.Is(
			err, store.ErrArchiveStoppedNotCandidate,
		) {
			t.Fatalf("archive of a nested thread error = %v, want not a candidate", err)
		}
	})

	// Invariant: statistics from a one-session table do not make the archive reads quadratic.
	// Owner: archive tree selection. Suite: TestArchiveStoppedSessionTree.
	t.Run("Should keep indexed plans with statistics from one session", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, _ := subagentFixture(t)
		execArchiveStoppedFixture(ctx, t, db, `ANALYZE`)
		tree := explainQueryPlan(t, db.db, archiveTreeMembersQuery, parent, store.DefaultProfileID, workspace)
		for _, table := range []string{"root", "parent", "child", "member"} {
			if strings.Contains(tree, "SCAN "+table) || !strings.Contains(tree, "SEARCH "+table) {
				t.Fatalf("thread plan does not search %s by index:\n%s", table, tree)
			}
		}
		recorder := &sessionFamilyQueryRecorder{DB: db.db}
		if _, err := sqlcgen.New(recorder).ListArchiveStoppedMembers(ctx, sqlcgen.ListArchiveStoppedMembersParams{
			ProfileID: store.DefaultProfileID, WorkspaceID: workspace,
		}); err != nil {
			t.Fatal(err)
		}
		candidates := explainQueryPlan(t, db.db, recorder.query, store.DefaultProfileID, workspace)
		if !strings.Contains(candidates, "MATERIALIZE archive_edges") ||
			!strings.Contains(candidates, "SEARCH member") {
			t.Fatalf("candidate plan reads the edges or members again for each session:\n%s", candidates)
		}
	})

	// Invariant: the archive transaction re-checks every rule, so a thread that
	// changed after the candidate read is refused whole.
	t.Run("Should keep a stopped thread with a pending password request", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, now := subagentFixture(t)
		registerSubagentSession(t, db, workspace, "child", parent, "worker", now)
		execArchiveStoppedFixture(ctx, t, db,
			`UPDATE sessions SET stop_reason='agent_crashed', pending_credential_count=1 WHERE id='child'`)
		members, err := db.ListArchiveStoppedMembers(ctx, store.ArchiveStoppedQuery{
			ProfileID: store.DefaultProfileID, WorkspaceID: workspace,
		})
		if err != nil || store.ArchiveStoppedThreadBlock(members) != store.ArchiveStoppedBlockWaitingOnYou {
			t.Fatalf("candidate read = %v, %v, want waiting_on_you", members, err)
		}
		_, err = db.ArchiveStoppedSessionTree(ctx, workspace, parent)
		ineligible, ok := errors.AsType[*store.ArchiveStoppedIneligibleError](err)
		if !ok || ineligible.Block != store.ArchiveStoppedBlockWaitingOnYou {
			t.Fatalf("ArchiveStoppedSessionTree() error = %v, want waiting_on_you", err)
		}
	})

	t.Run("Should refuse a thread that gained queued input after the read", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, now := subagentFixture(t)
		registerSubagentSession(t, db, workspace, "child", parent, "worker", now)
		members, err := db.ListArchiveStoppedMembers(ctx, store.ArchiveStoppedQuery{
			ProfileID: store.DefaultProfileID, WorkspaceID: workspace,
		})
		if err != nil || store.ArchiveStoppedThreadBlock(members) != store.ArchiveStoppedBlockNone {
			t.Fatalf("candidate read = %v, %v, want an eligible thread", members, err)
		}
		insertArchiveStoppedInput(ctx, t, db, "in-late", "child", store.SessionInputQueueStatusQueued)

		_, err = db.ArchiveStoppedSessionTree(ctx, workspace, parent)
		ineligible, ok := errors.AsType[*store.ArchiveStoppedIneligibleError](err)
		if !ok || ineligible.Block != store.ArchiveStoppedBlockQueuedInput {
			t.Fatalf("ArchiveStoppedSessionTree() error = %v, want queued_input refusal", err)
		}
		for _, id := range []string{parent, "child"} {
			if at, err := db.SessionArchivedAt(ctx, workspace, id); err != nil || at != nil {
				t.Fatalf("member %s archived_at = %v, %v, want unarchived", id, at, err)
			}
		}
	})

	t.Run("Should return only the members this archive archived", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, now := subagentFixture(t)
		registerSubagentSession(t, db, workspace, "child", parent, "worker", now)
		registerSubagentSession(t, db, workspace, "earlier", parent, "worker", now)
		execArchiveStoppedFixture(ctx, t, db,
			`UPDATE sessions SET archived_at='2026-11-20T12:00:00Z' WHERE id='earlier'`)

		tree, err := db.ArchiveStoppedSessionTree(ctx, workspace, parent)
		if err != nil || tree.Root.ArchivedAt == nil || len(tree.Descendants) != 1 ||
			tree.Descendants[0].ID != "child" {
			t.Fatalf("ArchiveStoppedSessionTree() = %#v, %v, want parent and child only", tree, err)
		}
		if _, err := db.ArchiveStoppedSessionTree(ctx, workspace, parent); !errors.Is(
			err, store.ErrArchiveStoppedNotCandidate,
		) {
			t.Fatalf("second archive error = %v, want not a candidate", err)
		}
	})
}
