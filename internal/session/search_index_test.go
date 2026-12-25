package session

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/sessionsearch"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/searchdb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

const searchIndexBudget = 30 * time.Second

// searchIndexChanges are the operations that take stored text away from a user.
var searchIndexChanges = []struct {
	name   string
	change func(t *testing.T, h *deriveHarness, sessionID string)
	keeps  bool
}{
	{name: "delete", change: func(t *testing.T, h *deriveHarness, sessionID string) {
		t.Helper()
		if err := h.manager.Delete(testutil.Context(t), sessionID); err != nil {
			t.Fatalf("Delete() error = %v", err)
		}
	}},
	{name: "clear", change: func(t *testing.T, h *deriveHarness, sessionID string) {
		t.Helper()
		cleared, err := h.manager.ClearConversation(testutil.Context(t), sessionID)
		if err != nil {
			t.Fatalf("ClearConversation() error = %v", err)
		}
		if err := waitForSessionStartRun(t.Context(), h.manager.sessionStartRun(cleared.ID)); err != nil {
			t.Fatal(err)
		}
	}},
	{name: "workspace removal", change: func(t *testing.T, h *deriveHarness, sessionID string) {
		t.Helper()
		if err := h.manager.Stop(testutil.Context(t), sessionID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		resolver, err := workspacepkg.NewResolver(
			h.db, workspacepkg.WithHomePaths(h.homePaths),
			workspacepkg.WithConfigLoader(func(string) (compozyconfig.Config, error) { return h.cfg, nil }),
		)
		if err != nil {
			t.Fatalf("NewResolver() error = %v", err)
		}
		resolver.SetUnregisterPreparer(
			func(ctx context.Context, workspace workspacepkg.Workspace) (workspacepkg.UnregisterPreparation, error) {
				return h.manager.PrepareWorkspaceRemoval(ctx, workspace.ID)
			},
		)
		if err := resolver.Unregister(testutil.Context(t), h.workspaceID); err != nil {
			t.Fatalf("Unregister() error = %v", err)
		}
	}},
	{name: "rewind", keeps: true, change: func(t *testing.T, h *deriveHarness, sessionID string) {
		t.Helper()
		page := checkpointPage(t, h.manager, sessionID, 2)
		preview := checkpointPreviewFor(t, h.manager, sessionID, page.Checkpoints[0].MessageID)
		request := checkpointRequest(preview, "search-index-rewind")
		if _, err := h.manager.RewindConversation(testutil.Context(t), sessionID, request); err != nil {
			t.Fatalf("RewindConversation() error = %v", err)
		}
	}},
}

// Invariant: text that a user removes is not in the search index when the operation reports success,
// and does not come back after a restart.
func TestManagerSearchIndex(t *testing.T) {
	t.Parallel()

	for _, tc := range searchIndexChanges {
		t.Run("Should remove the text from search before "+tc.name+" succeeds", func(t *testing.T) {
			t.Parallel()
			h := newDeriveHarness(t)
			source := searchIndexSource{GlobalDB: h.db, manager: h.manager}
			path := searchdb.Path(filepath.Join(t.TempDir(), "global.db"))
			first := startSearchIndex(t, path, source)
			h.manager.SetSearchIndexNotifier(first)
			created := createSession(t, h.harness)
			checkpointPrompts(t, h.harness, created.ID, "kept words", "removed words")
			testutil.Eventually(t, "both turns in the index", searchIndexBudget, func() bool {
				text := indexedText(t, path, created.ID)
				return strings.Contains(text, "kept words") && strings.Contains(text, "removed words")
			})

			tc.change(t, h, created.ID)
			if text := indexedText(t, path, created.ID); first.Serves(created.ID) &&
				strings.Contains(text, "removed words") {
				t.Fatalf("indexed text after %s = %q", tc.name, text)
			}

			closeSearchIndex(t, first)
			second := startSearchIndex(t, path, source)
			h.manager.SetSearchIndexNotifier(second)
			testutil.Eventually(t, "index after a restart", searchIndexBudget, func() bool {
				status, err := second.Status(t.Context())
				return err == nil && status.State == sessionsearch.StateReady &&
					strings.Contains(indexedText(t, path, created.ID), "kept words") == tc.keeps
			})
			if text := indexedText(t, path, created.ID); strings.Contains(text, "removed words") {
				t.Fatalf("indexed text after %s and a restart = %q", tc.name, text)
			}
		})

		t.Run("Should complete "+tc.name+" when search refuses the removal", func(t *testing.T) {
			t.Parallel()
			h := newDeriveHarness(t)
			notifier := &recordingSearchIndex{removeErr: errors.New("search database is locked")}
			h.manager.SetSearchIndexNotifier(notifier)
			created := createSession(t, h.harness)
			checkpointPrompts(t, h.harness, created.ID, "kept words", "removed words")
			tc.change(t, h, created.ID)
			if _, removed := notifier.calls(); !slices.Contains(removed, created.ID) {
				t.Fatalf("removed sessions = %v, want %s", removed, created.ID)
			}
		})
	}

	t.Run("Should plan a read of both sessions after a profile move", func(t *testing.T) {
		t.Parallel()
		h := newProfileMoveHarness(t)
		source := h.stoppedSource(t, "", "")
		notifier := &recordingSearchIndex{}
		h.manager.SetSearchIndexNotifier(notifier)
		result, err := h.move(testutil.Context(t), source.ID)
		if err != nil || result.Copy == nil {
			t.Fatalf("MoveToProfile() = %+v, %v", result, err)
		}
		marked, _ := notifier.calls()
		for _, id := range []string{source.ID, result.Copy.ID} {
			if !slices.Contains(marked, id) {
				t.Fatalf("marked sessions = %v, want %s", marked, id)
			}
		}
	})
}

// Invariant: after a profile move each profile finds and reads only its own session. The source stays
// in its profile as an archived session, and the copy has only the messages that came after the move.
func TestManagerSearchIndexProfileMove(t *testing.T) {
	t.Parallel()

	t.Run("Should keep the text of each profile apart after a move and a restart", func(t *testing.T) {
		t.Parallel()
		const inherited, own = "start the migration", "zanzibar follows the move"
		h := newProfileMoveHarness(t)
		original := h.stoppedSource(t, "", "")
		source := searchIndexSource{GlobalDB: h.db, manager: h.manager}
		path := searchdb.Path(filepath.Join(t.TempDir(), "global.db"))
		first := startSearchIndex(t, path, source)
		h.manager.SetSearchIndexNotifier(first)
		result, err := h.move(testutil.Context(t), original.ID)
		if err != nil || result.Copy == nil {
			t.Fatalf("MoveToProfile() = %+v, %v", result, err)
		}
		moved := result.Copy.ID
		sendDeriveChildPrompt(
			t, &deriveHarness{harness: h.harness, db: h.db}, moved, own, "msg_search_move", "idem_search_move",
		)
		testutil.Eventually(t, "message of the copy in the index", searchIndexBudget, func() bool {
			return strings.Contains(indexedText(t, path, moved), own)
		})

		check := func(t *testing.T, index *sessionsearch.Indexer) {
			t.Helper()
			for _, tc := range []struct {
				profile string
				archive store.SessionArchiveFilter
				text    string
				want    []string
			}{
				{store.DefaultProfileID, ArchiveInclude, inherited, []string{original.ID}},
				{store.DefaultProfileID, store.SessionArchiveExclude, inherited, nil},
				{store.DefaultProfileID, ArchiveInclude, own, nil},
				{profileMoveTargetID, ArchiveInclude, inherited, nil},
				{profileMoveTargetID, ArchiveInclude, own, []string{moved}},
			} {
				scope := managerSearchScope{manager: h.manager, query: &ListQuery{
					WorkspaceID: h.workspaceID, ReadScope: store.ReadScope{ProfileID: tc.profile}, Archive: tc.archive,
				}}
				result, err := index.Search(t.Context(), sessionsearch.Request{
					Text: tc.text, Limit: sessionsearch.DefaultLimit, Scope: scope,
				})
				if err != nil {
					t.Fatalf("Search(%q) error = %v", tc.text, err)
				}
				var got []string
				for row := range result.Messages {
					got = append(got, result.Messages[row].Match.SessionID)
				}
				if !slices.Equal(got, tc.want) {
					t.Errorf("Search(%q) in profile %s with archive %q = %v, want %v",
						tc.text, tc.profile, tc.archive, got, tc.want)
				}
			}
			for _, tc := range []struct {
				sessionID, text string
				want            int
			}{
				{original.ID, inherited, 1}, {original.ID, own, 0}, {moved, inherited, 0}, {moved, own, 1},
			} {
				preview, err := index.Preview(t.Context(), sessionsearch.PreviewRequest{
					SessionID: tc.sessionID, Text: tc.text,
				})
				if err != nil || preview.MatchCount != tc.want {
					t.Errorf("Preview(%s, %q) = %+v, %v, want %d matches", tc.sessionID, tc.text, preview, err, tc.want)
				}
			}
		}
		check(t, first)
		closeSearchIndex(t, first)
		second := startSearchIndex(t, path, source)
		h.manager.SetSearchIndexNotifier(second)
		check(t, second)
	})
}

// managerSearchScope gives a search the sessions of one list query, as the API does.
type managerSearchScope struct {
	manager *Manager
	query   *ListQuery
}

func (s managerSearchScope) SearchableSessions(
	ctx context.Context, words string,
) (sessionsearch.Population, error) {
	query := *s.query
	query.Search = words
	catalog, err := s.manager.SearchableSessions(ctx, query)
	if err != nil {
		return sessionsearch.Population{}, err
	}
	refs := make([]sessionsearch.SessionRef, len(catalog.Sessions))
	for index := range catalog.Sessions {
		refs[index] = sessionsearch.SessionRef(catalog.Sessions[index])
	}
	return sessionsearch.Population{Sessions: refs, Projects: catalog.Projects, Agents: catalog.Agents}, nil
}

// recordingSearchIndex keeps the calls of the manager.
type recordingSearchIndex struct {
	removeErr error

	mu      sync.Mutex
	marked  []string
	removed []string
}

func (r *recordingSearchIndex) MarkPending(_ context.Context, sessionID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.marked = append(r.marked, sessionID)
}

func (r *recordingSearchIndex) Remove(_ context.Context, sessionID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.removed = append(r.removed, sessionID)
	return r.removeErr
}

func (r *recordingSearchIndex) calls() (marked, removed []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.marked), slices.Clone(r.removed)
}

// searchIndexSource connects the real stores to the indexer, as the daemon does.
type searchIndexSource struct {
	*globaldb.GlobalDB
	manager *Manager
}

func (s searchIndexSource) SearchIndexSessions(ctx context.Context) ([]sessionsearch.CatalogSession, error) {
	rows, err := s.SessionUpdateTimes(ctx)
	if err != nil {
		return nil, err
	}
	sessions := make([]sessionsearch.CatalogSession, len(rows))
	for index, row := range rows {
		sessions[index] = sessionsearch.CatalogSession{ID: row.ID, UpdatedAt: row.UpdatedAt}
	}
	return sessions, nil
}

func (s searchIndexSource) SearchIndexSessionExists(ctx context.Context, sessionID string) (bool, error) {
	return s.SessionExists(ctx, sessionID)
}

func (s searchIndexSource) CountSearchIndexSessions(ctx context.Context) (int64, error) {
	return s.CountSessions(ctx)
}

func (s searchIndexSource) TranscriptFinished(
	ctx context.Context, sessionID string, query transcript.FinishedQuery,
) (transcript.FinishedPage, error) {
	page, err := s.manager.TranscriptFinished(ctx, sessionID, query)
	if errors.Is(err, ErrSessionNotFound) {
		return transcript.FinishedPage{}, sessionsearch.ErrNoTranscript
	}
	return page, err
}

func (s searchIndexSource) IsPrompting(sessionID string) bool {
	return s.manager.IsPrompting(sessionID)
}

func (searchIndexSource) SearchIndexReset(context.Context, string) {}

func (searchIndexSource) SearchIndexReady(context.Context, sessionsearch.BuildResult) {}

func startSearchIndex(t *testing.T, path string, source searchIndexSource) *sessionsearch.Indexer {
	t.Helper()
	index := sessionsearch.New(path, source, source, source)
	index.Start(t.Context())
	t.Cleanup(func() { closeSearchIndex(t, index) })
	testutil.Eventually(t, "search index start", searchIndexBudget, func() bool {
		status, err := index.Status(t.Context())
		return err == nil && status.State != sessionsearch.StateUnavailable &&
			status.State != sessionsearch.StateBuilding
	})
	return index
}

func closeSearchIndex(t *testing.T, index *sessionsearch.Indexer) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), searchIndexBudget)
	defer cancel()
	if err := index.Close(ctx); err != nil {
		t.Errorf("Close() error = %v", err)
	}
}

// indexedText reads the file beside the running indexer, so it must not open a second writer.
func indexedText(t *testing.T, path, sessionID string) string {
	t.Helper()
	database, err := store.OpenSQLiteReadPool(t.Context(), path)
	if err != nil {
		t.Fatalf("OpenSQLiteReadPool() error = %v", err)
	}
	defer func() {
		if closeErr := database.Close(); closeErr != nil {
			t.Errorf("Close() error = %v", closeErr)
		}
	}()
	var text string
	if err := database.QueryRowContext(
		t.Context(),
		`SELECT COALESCE(group_concat(content, char(10)), '') FROM messages WHERE session_id = ?`,
		sessionID,
	).Scan(&text); err != nil {
		t.Fatalf("read indexed text: %v", err)
	}
	return text
}
