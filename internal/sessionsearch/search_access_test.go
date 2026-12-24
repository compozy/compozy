package sessionsearch_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/core"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionsearch"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/searchdb"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/toolmeta"
	"github.com/compozy/compozy/internal/transcript"
	compozyworkspace "github.com/compozy/compozy/internal/workspace"
)

const (
	editorialProfile = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
	projectAlpha     = "ws-alpha"
	projectBeta      = "ws-beta"
	// outsideMatches is more than one search reads.
	outsideMatches = 10_001
	buildBudget    = 30 * time.Second
)

// Invariant: a session outside the scope of the caller gives no result and no count, and does not push
// a permitted session out of the candidates. Owner: the search engine with the session catalog.
func TestSearchStaysInsideTheScope(t *testing.T) {
	t.Parallel()
	h := newStoredSearch(t)
	h.addSession(
		t,
		storedSession{id: "sess-mine", project: projectAlpha, title: "Plan"},
		turn("the zanzibar plan", "done"),
	)
	h.addSession(t,
		storedSession{id: "sess-project", project: projectBeta, title: "Zanzibar project"},
		turn("zanzibar in another project", "zanzibar answer"),
	)
	h.addSession(t,
		storedSession{id: "sess-profile", profile: editorialProfile, project: projectAlpha, title: "Zanzibar profile"},
		turn("zanzibar in another profile", "zanzibar answer"),
	)
	h.addSession(t, storedSession{id: "sess-many", profile: editorialProfile, project: projectAlpha, title: "Many"})
	h.source.generated = "sess-many"
	h.start(t)

	t.Run("Should give only the session of one profile and one project", func(t *testing.T) {
		t.Parallel()
		answer := h.search(t, &session.ListQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: projectAlpha,
		}, "zanzibar")
		result := &answer.Result
		if len(result.Sessions) != 0 || !slices.Equal(messageSessions(result), []string{"sess-mine"}) ||
			result.Messages[0].MatchCount != 1 || result.MessagesTruncated || result.SessionsTruncated {
			t.Fatalf("result = %+v / %+v, want only sess-mine with one match", result.Sessions, result.Messages)
		}
		if len(answer.Page.Sessions) != 1 || answer.Page.Sessions[0].ID != "sess-mine" {
			t.Fatalf("catalog rows = %+v, want only sess-mine", answer.Page.Sessions)
		}
		all, err := h.index.Status(t.Context())
		if err != nil || all.TotalSessions != 4 || all.IndexedSessions != 4 {
			t.Fatalf("Status() = %+v, %v, want every session of the computer", all, err)
		}
		if result.Index.TotalSessions != 1 || result.Index.IndexedSessions != 1 {
			t.Fatalf("index of the answer = %+v, want only the session of the scope", result.Index)
		}
	})

	t.Run("Should keep the profile when the caller asks for every project", func(t *testing.T) {
		t.Parallel()
		answer := h.search(t, &session.ListQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, AllWorkspaces: true,
		}, "zanzibar")
		if got := titleSessions(&answer.Result); !slices.Equal(got, []string{"sess-project"}) {
			t.Fatalf("title rows = %v, want the session of the other project", got)
		}
		if got := messageSessions(&answer.Result); !slices.Equal(got, []string{"sess-mine"}) {
			t.Fatalf("message rows = %v, want no session of the other profile", got)
		}
	})

	t.Run("Should reach the candidate limit when the scope includes the other sessions", func(t *testing.T) {
		t.Parallel()
		answer := h.search(t, &session.ListQuery{
			ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true,
		}, "zanzibar")
		if !answer.Result.MessagesTruncated || slices.Contains(messageSessions(&answer.Result), "sess-mine") {
			t.Fatalf("message rows = %+v, want the newer matches to fill the limit", answer.Result.Messages)
		}
	})
}

// Invariant: a stored conversation gives one row for its thread, and private or internal text gives
// nothing. Owner: the search engine with the session catalog.
func TestSearchStoredConversations(t *testing.T) {
	t.Parallel()
	h := newStoredSearch(t)
	h.addSession(t, storedSession{id: "sess-root", project: projectAlpha, title: "Handler work"},
		[]acp.AgentEvent{
			{Type: acp.EventTypeUserMessage, Text: "please fix the payments handler"},
			{Type: acp.EventTypeThought, Text: "quagga reasoning"},
			{Type: acp.EventTypeToolCall, Title: "read", ToolCallID: "call-1",
				Raw: json.RawMessage(`{"rawInput":{"path":"ibex-input"}}`)},
			{Type: acp.EventTypeToolResult, ToolCallID: "call-1",
				Raw: json.RawMessage(`{"status":"completed","rawOutput":{"stdout":"okapi output"}}`)},
			{Type: acp.EventTypeAgentMessage, Text: "the payments handler is fixed"},
		})
	child := func(kind store.LineageKind, role string) *store.SessionLineage {
		lineage := &store.SessionLineage{
			ParentSessionID: "sess-root", RootSessionID: "sess-root", SpawnDepth: 1, Kind: kind, SpawnRole: role,
		}
		if kind == store.LineageKindFork || kind == store.LineageKindSide {
			lineage.OriginAgentName = "coder"
		}
		return lineage
	}
	for _, stored := range []storedSession{
		{id: "sess-child", title: "Review", lineage: child(store.LineageKindProvenance, "")},
		{id: "sess-fork", title: "Second try", lineage: child(store.LineageKindFork, "")},
		{id: "sess-archived", title: "Old work", archived: true},
		{id: "sess-side", title: "Side chat", lineage: child(store.LineageKindSide, "")},
		{id: "sess-title", title: "Title", lineage: child(store.LineageKindSpawn, session.SpawnRoleAutoTitle)},
		{id: "sess-judge", title: "Check", judge: true},
	} {
		stored.project = projectAlpha
		h.addSession(t, stored, turn("payments with "+stored.id+"-wombat", "done"))
	}
	h.addSession(t, storedSession{id: "sess-top", project: projectAlpha, title: "Top"}, turn("kestrel-top", "done"))
	for depth, nested := range []struct{ id, parent string }{{"middle", "sess-top"}, {"deep", "sess-middle"}} {
		h.addSession(t, storedSession{
			id: "sess-" + nested.id, project: projectAlpha, title: "Nested",
			lineage: &store.SessionLineage{
				ParentSessionID: nested.parent, RootSessionID: "sess-top", SpawnDepth: depth + 1,
				Kind: store.LineageKindProvenance,
			},
		}, turn("kestrel-"+nested.id, "done"))
	}
	h.start(t)
	scope := session.ListQuery{
		ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: projectAlpha,
	}

	t.Run("Should group a child under its parent and keep a fork on its own row", func(t *testing.T) {
		t.Parallel()
		query := scope
		answer := h.search(t, &query, "payments")
		counts := make(map[string]int)
		for index := range answer.Result.Messages {
			counts[answer.Result.Messages[index].SessionID] = answer.Result.Messages[index].MatchCount
		}
		want := map[string]int{"sess-root": 3, "sess-fork": 1, "sess-archived": 1}
		if !maps.Equal(counts, want) || len(answer.Result.Messages) != len(want) {
			t.Fatalf("matches by session = %v, want %v", counts, want)
		}
		if len(answer.Page.Sessions) != len(want) {
			t.Fatalf("catalog rows = %d, want %d", len(answer.Page.Sessions), len(want))
		}
	})

	t.Run("Should leave out an archived session when the caller excludes the archive", func(t *testing.T) {
		t.Parallel()
		query := scope
		query.Archive = session.ArchiveExclude
		answer := h.search(t, &query, "payments")
		got := messageSessions(&answer.Result)
		slices.Sort(got)
		if !slices.Equal(got, []string{"sess-fork", "sess-root"}) {
			t.Fatalf("message rows = %v, want no archived session", got)
		}
	})

	t.Run("Should name the child that has the text and open its message", func(t *testing.T) {
		t.Parallel()
		query := scope
		answer := h.search(t, &query, "child-wombat")
		if len(answer.Result.Messages) != 1 {
			t.Fatalf("message rows = %+v, want one", answer.Result.Messages)
		}
		row := answer.Result.Messages[0]
		if row.SessionID != "sess-root" || row.Match.SessionID != "sess-child" || row.Match.SessionTitle != "Review" {
			t.Fatalf("row = %+v, want the parent with the message of its child", row)
		}
		preview, err := h.index.Preview(t.Context(), sessionsearch.PreviewRequest{
			SessionID: row.Match.SessionID, Sequence: &row.Match.Sequence, Text: "child-wombat",
		})
		if err != nil || preview.MatchCount != 1 || !preview.Messages[0].Selected {
			t.Fatalf("Preview() = %+v, %v, want the message of the row", preview, err)
		}
	})

	t.Run("Should leave out a nested caller with its children and keep the rest of the thread", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			caller string
			want   []string
		}{
			{want: []string{"sess-deep", "sess-middle", "sess-top"}},
			{caller: "sess-middle", want: []string{"sess-top"}},
			{caller: "sess-deep", want: []string{"sess-middle", "sess-top"}},
			{caller: "sess-top"},
		} {
			var found []string
			for _, text := range []string{"kestrel-deep", "kestrel-middle", "kestrel-top"} {
				query := scope
				answer := h.searchAs(t, &query, text, tc.caller)
				for index := range answer.Result.Messages {
					found = append(found, answer.Result.Messages[index].Match.SessionID)
				}
			}
			if !slices.Equal(found, tc.want) {
				t.Errorf("sessions for the caller %q = %v, want %v", tc.caller, found, tc.want)
			}
		}
	})

	t.Run("Should give nothing for reasoning, tool input or tool output", func(t *testing.T) {
		t.Parallel()
		for _, text := range []string{"quagga", "ibex", "okapi"} {
			query := scope
			answer := h.search(t, &query, text)
			if len(answer.Result.Sessions)+len(answer.Result.Messages) != 0 {
				t.Fatalf("search %q = %+v, want no result", text, answer.Result)
			}
		}
	})
}

// Invariant: a file, a command, a date and a name only narrow what the caller can read, and a project
// outside the scope is equal to one that does not exist. Owner: the search engine with the session catalog.
func TestSearchStoredFilters(t *testing.T) {
	t.Parallel()
	h := newStoredSearch(t)
	yesterday := h.at
	edit := func(call string) []acp.AgentEvent { return toolCall(call, toolmeta.CategoryEdit, "web/tokens.css") }
	h.at = yesterday.Add(-9 * 24 * time.Hour)
	h.addSession(t, storedSession{id: "sess-edit", project: projectAlpha, title: "Styles"}, slices.Concat(
		turn("fix the contrast", "I change the file"), edit("call-1"), edit("call-2"),
		toolCall("call-3", toolmeta.CategoryExecute, "make gate"),
	))
	h.at = yesterday
	h.addSession(t, storedSession{id: "sess-read", project: projectAlpha, title: "Reader"}, slices.Concat(
		turn("look at the colors", "I read the file"), toolCall("call-1", toolmeta.CategoryRead, "web/tokens.css"),
	))
	h.addSession(t, storedSession{id: "sess-words", project: projectAlpha, title: "Contrast plan"},
		turn("contrast of the buttons", "done"))
	h.addSession(
		t,
		storedSession{id: "sess-archived", project: projectAlpha, title: "Contrast archive", archived: true},
		turn("old work", "done"),
	)
	h.addSession(t,
		storedSession{id: "sess-profile", profile: editorialProfile, project: projectBeta, title: "Contrast beta"},
		slices.Concat(turn("contrast in another profile", "done"), edit("call-1")))
	h.start(t)
	search := func(t *testing.T, scope store.ReadScope, text string) *sessionsearch.Result {
		t.Helper()
		answer := h.search(t, &session.ListQuery{ReadScope: scope, AllWorkspaces: true}, text)
		if want := len(answer.Result.Sessions) + len(answer.Result.Messages) + len(answer.Result.Targets); len(
			answer.Page.Sessions) != want {
			t.Errorf("catalog rows of %q = %d, want %d", text, len(answer.Page.Sessions), want)
		}
		return &answer.Result
	}
	mine := store.ReadScope{ProfileID: store.DefaultProfileID}

	t.Run("Should narrow each group inside the scope", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			text                      string
			titles, messages, targets []string
		}{
			// A change comes before a newer read.
			{
				text:    "file:TOKENS.css",
				targets: []string{"sess-edit edit web/tokens.css 2", "sess-read read web/tokens.css 1"},
			},
			{text: `cmd:"make gate"`, targets: []string{"sess-edit execute make gate 1"}},
			// The full-text index cannot find two characters.
			{text: "cmd:ma", targets: []string{"sess-edit execute make gate 1"}},
			{text: `file:tokens.css cmd:"make gate"`, targets: []string{"sess-edit edit web/tokens.css 2"}},
			{text: "file:tokens.css after:3d", targets: []string{"sess-read read web/tokens.css 1"}},
			{text: "file:tokens.css from:me"},
			{text: "file:tokens.css contrast", messages: []string{"sess-edit"}},
			{text: "file:to contrast", messages: []string{"sess-edit"}},
			{text: "file:tokens.css reader", titles: []string{"sess-read"}},
			{text: "contrast from:me", messages: []string{"sess-edit", "sess-words"}},
			{text: "contrast from:agent"},
			{text: "contrast before:3d", messages: []string{"sess-edit"}},
			{text: "contrast after:3d", titles: []string{"sess-archived", "sess-words"}},
			{text: "contrast is:archived", titles: []string{"sess-archived"}},
			{text: "contrast project:alpha is:active", titles: []string{"sess-words"}, messages: []string{"sess-edit"}},
		} {
			result := search(t, mine, tc.text)
			titles, messages := titleSessions(result), messageSessions(result)
			slices.Sort(titles)
			slices.Sort(messages)
			targets := make([]string, len(result.Targets))
			for index := range result.Targets {
				match := &result.Targets[index].Match
				targets[index] = fmt.Sprintf("%s %s %s %d", match.SessionID, match.Action, match.Target, match.Uses)
			}
			if !slices.Equal(titles, tc.titles) || !slices.Equal(messages, tc.messages) ||
				!slices.Equal(targets, tc.targets) {
				t.Errorf("search %q = %v / %v / %v, want %v / %v / %v",
					tc.text, titles, messages, targets, tc.titles, tc.messages, tc.targets)
			}
		}
	})

	t.Run("Should give one answer for a project outside the scope and for no project", func(t *testing.T) {
		t.Parallel()
		if got := titleSessions(search(t, store.ReadScope{AllProfiles: true}, "contrast project:beta")); !slices.Equal(
			got, []string{"sess-profile"}) {
			t.Fatalf("title rows = %v, want the session of the other profile", got)
		}
		for _, words := range []string{"contrast ", "file:tokens.css "} {
			outside, absent := search(t, mine, words+"project:beta"), search(t, mine, words+"project:nope")
			last := len(outside.Filters) - 1
			if outside.Filters[last].Status != sessionsearch.FilterUnknownValue {
				t.Fatalf("filters = %+v, want an unknown project", outside.Filters)
			}
			absent.Filters[last].Value, absent.Index = outside.Filters[last].Value, outside.Index
			if !reflect.DeepEqual(outside, absent) ||
				len(outside.Sessions)+len(outside.Messages)+len(outside.Targets) != 0 {
				t.Fatalf("answers = %+v and %+v, want the same empty answer", outside, absent)
			}
		}
	})
}

// toolCall gives the events of one finished tool call.
func toolCall(id string, category toolmeta.ToolCategory, target string) []acp.AgentEvent {
	call := acp.AgentEvent{Type: acp.EventTypeToolCall, Title: string(category), ToolCallID: id}
	return []acp.AgentEvent{
		call.WithToolIdentity(toolmeta.ToolIdentity{
			CanonicalToolID: string(category), Category: category, Target: target, Strength: 4,
			Visibility: toolmeta.VisibilityVisible,
		}, nil),
		{
			Type: acp.EventTypeToolResult, ToolCallID: id,
			Raw: json.RawMessage(`{"status":"completed","rawOutput":{"stdout":"ok"}}`),
		},
	}
}

// storedSearch is an index over real session databases and the real session catalog.
type storedSearch struct {
	db      *globaldb.GlobalDB
	manager *session.Manager
	source  *storedSource
	index   *sessionsearch.Indexer
	at      time.Time
}

type storedSession struct {
	id, profile, project, title string
	lineage                     *store.SessionLineage
	archived                    bool
	// judge is a session that checks other work and has only a verdict.
	judge bool
}

func turn(question, answer string) []acp.AgentEvent {
	return []acp.AgentEvent{
		{Type: acp.EventTypeUserMessage, Text: question}, {Type: acp.EventTypeAgentMessage, Text: answer},
	}
}

func newStoredSearch(t *testing.T) *storedSearch {
	t.Helper()
	ctx := testutil.Context(t)
	home, err := compozyconfig.ResolveHomePathsFrom(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	if err := compozyconfig.EnsureHomeLayout(home); err != nil {
		t.Fatal(err)
	}
	db, err := globaldb.OpenGlobalDB(ctx, home.DatabaseFile)
	if err != nil {
		t.Fatalf("OpenGlobalDB() error = %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(testutil.Context(t)); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})
	at := time.Now().UTC().Add(-24 * time.Hour).Truncate(time.Second)
	if _, err := db.DB().ExecContext(ctx,
		`INSERT INTO profiles (id, name, color, icon, state, created_at)
		 VALUES (?, 'editorial', '#8E8EB5', 'circle', 'active', ?)`,
		editorialProfile, store.FormatTimestamp(at)); err != nil {
		t.Fatalf("insert profile: %v", err)
	}
	for _, id := range []string{projectAlpha, projectBeta} {
		if err := db.InsertWorkspace(ctx, compozyworkspace.Workspace{
			ID: id, RootDir: filepath.Join(t.TempDir(), id), Name: id, CreatedAt: at, UpdatedAt: at,
		}); err != nil {
			t.Fatalf("InsertWorkspace(%s) error = %v", id, err)
		}
	}
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	manager, err := session.NewManager(
		session.WithHomePaths(home), session.WithSessionCatalog(db), session.WithLogger(quiet),
	)
	if err != nil {
		t.Fatalf("NewManager() error = %v", err)
	}
	t.Cleanup(func() {
		if err := manager.Shutdown(testutil.Context(t)); err != nil {
			t.Errorf("Shutdown() error = %v", err)
		}
	})
	source := &storedSource{GlobalDB: db, sessions: make(map[string]*sessiondb.SessionDB)}
	return &storedSearch{
		db: db, manager: manager, source: source, at: at,
		index: sessionsearch.New(
			searchdb.Path(home.DatabaseFile), source, source, source, sessionsearch.WithLogger(quiet),
		),
	}
}

func (h *storedSearch) addSession(t *testing.T, stored storedSession, turns ...[]acp.AgentEvent) {
	t.Helper()
	ctx := testutil.Context(t)
	info := store.SessionInfo{
		ID: stored.id, ProfileID: stored.profile, Name: stored.title, AgentName: "coder", Provider: "claude",
		RuntimeStatus: store.SessionRuntimeUnbound, WorkspaceID: stored.project, SessionType: "user",
		State: "stopped", Lineage: stored.lineage, CreatedAt: h.at, UpdatedAt: h.at,
	}
	if info.ProfileID == "" {
		info.ProfileID = store.DefaultProfileID
	}
	if stored.lineage != nil && stored.lineage.Kind == store.LineageKindSpawn {
		info.SessionType = "spawned"
	}
	if stored.judge {
		h.registerJudge(t, &info)
	} else if err := h.db.RegisterSession(ctx, &info); err != nil {
		t.Fatalf("RegisterSession(%s) error = %v", stored.id, err)
	}
	if stored.archived {
		if _, err := h.db.SetSessionArchived(ctx, stored.project, stored.id, true); err != nil {
			t.Fatalf("SetSessionArchived(%s) error = %v", stored.id, err)
		}
	}
	if len(turns) == 0 {
		return
	}
	owner := store.SessionDBOwner{SessionID: stored.id, WorkspaceID: stored.project}
	database, err := sessiondb.OpenSessionDB(ctx, owner, filepath.Join(t.TempDir(), "events.db"))
	if err != nil {
		t.Fatalf("OpenSessionDB(%s) error = %v", stored.id, err)
	}
	t.Cleanup(func() {
		if err := database.Close(testutil.Context(t)); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})
	h.source.sessions[stored.id] = database
	var events []store.SessionEvent
	for index, messages := range turns {
		done := acp.AgentEvent{Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonEndTurn}
		for _, event := range append(slices.Clone(messages), done) {
			event.SessionID, event.TurnID = stored.id, fmt.Sprintf("turn-%d", index)
			event.Timestamp = h.at.Add(time.Duration(len(events)) * time.Second)
			content, err := transcript.MarshalAgentEvent(event)
			if err != nil {
				t.Fatalf("MarshalAgentEvent(%s) error = %v", event.Type, err)
			}
			events = append(events, store.SessionEvent{
				TurnID:    event.TurnID,
				Type:      event.Type,
				AgentName: "coder",
				Content:   content,
				Timestamp: event.Timestamp,
			})
		}
	}
	if _, err := database.RecordPersistedBatch(ctx, events); err != nil {
		t.Fatalf("RecordPersistedBatch(%s) error = %v", stored.id, err)
	}
}

func (h *storedSearch) registerJudge(t *testing.T, info *store.SessionInfo) {
	t.Helper()
	ctx := testutil.Context(t)
	info.SessionType = "system"
	profile := store.SessionCreationProfile{
		Version: store.SessionCreationProfileVersion, AgentName: info.AgentName, Provider: info.Provider,
		ProfileID: info.ProfileID, WorkspaceID: info.WorkspaceID, CWD: t.TempDir(), RuntimeMode: "verdict-only",
	}
	ref, err := h.db.PutSessionCreationProfile(ctx, profile)
	if err != nil {
		t.Fatal(err)
	}
	policy, err := profile.PolicySpecDigest()
	if err != nil {
		t.Fatal(err)
	}
	digest, err := profile.CreationDigest(
		store.SessionCreationOptions{SessionID: info.ID, SessionType: info.SessionType},
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.RegisterSessionWithCreationIdentity(ctx, info, store.SessionCreationIdentity{
		CreationProfileRef: ref, PolicySpecDigest: policy, CreationDigest: digest,
	}); err != nil {
		t.Fatalf("RegisterSessionWithCreationIdentity(%s) error = %v", info.ID, err)
	}
}

func (h *storedSearch) start(t *testing.T) {
	t.Helper()
	h.index.Start(t.Context())
	t.Cleanup(func() {
		if err := h.index.Close(testutil.Context(t)); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})
	testutil.Eventually(t, "index of every session", buildBudget, func() bool {
		status, err := h.index.Status(t.Context())
		return err == nil && status.State == sessionsearch.StateReady
	})
}

func (h *storedSearch) search(t *testing.T, query *session.ListQuery, text string) core.SessionSearchAnswer {
	t.Helper()
	return h.searchAs(t, query, text, "")
}

// searchAs leaves out caller, as the tool of an agent does.
func (h *storedSearch) searchAs(
	t *testing.T, query *session.ListQuery, text, caller string,
) core.SessionSearchAnswer {
	t.Helper()
	core.ApplySessionSearchDefaults(query)
	answer, err := core.RunSessionSearch(t.Context(), h.index, h.manager, nil, query, sessionsearch.Request{
		Text: text, Limit: sessionsearch.DefaultLimit, ExcludeSessionID: caller,
	})
	if err != nil {
		t.Fatalf("RunSessionSearch(%q) error = %v", text, err)
	}
	return answer
}

func titleSessions(result *sessionsearch.Result) []string {
	ids := make([]string, len(result.Sessions))
	for index := range result.Sessions {
		ids[index] = result.Sessions[index].SessionID
	}
	return ids
}

func messageSessions(result *sessionsearch.Result) []string {
	ids := make([]string, len(result.Messages))
	for index := range result.Messages {
		ids[index] = result.Messages[index].SessionID
	}
	return ids
}

// storedSource connects the real databases to the indexer, as the daemon does.
type storedSource struct {
	*globaldb.GlobalDB
	sessions map[string]*sessiondb.SessionDB
	// generated is a session with outsideMatches new messages, which would be slow to record.
	generated string
}

func (s *storedSource) SearchIndexSessions(ctx context.Context) ([]sessionsearch.CatalogSession, error) {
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

func (s *storedSource) SearchIndexSessionExists(ctx context.Context, sessionID string) (bool, error) {
	return s.SessionExists(ctx, sessionID)
}

func (s *storedSource) CountSearchIndexSessions(ctx context.Context) (int64, error) {
	return s.CountSessions(ctx)
}

func (s *storedSource) TranscriptFinished(
	ctx context.Context, sessionID string, query transcript.FinishedQuery,
) (transcript.FinishedPage, error) {
	if sessionID == s.generated {
		return generatedPage(query), nil
	}
	if database := s.sessions[sessionID]; database != nil {
		return database.TranscriptFinished(ctx, query)
	}
	return transcript.FinishedPage{}, sessionsearch.ErrNoTranscript
}

func generatedPage(query transcript.FinishedQuery) transcript.FinishedPage {
	page := transcript.FinishedPage{Generation: 1, LastSequence: outsideMatches, Next: query.AfterUpdated}
	now := time.Now()
	for page.Next < outsideMatches && len(page.Entries) < query.Limit {
		page.Next++
		page.Entries = append(page.Entries, transcript.FinishedEntry{
			Key: fmt.Sprintf("entry-%d", page.Next), StartSequence: page.Next, UpdatedSequence: page.Next,
			Kind: transcript.EntryKindUser, At: now,
			Message: &transcript.UIMessage{Parts: []transcript.UIMessagePart{{Type: "text", Text: "a zanzibar note"}}},
		})
	}
	page.More = page.Next < outsideMatches
	return page
}

func (*storedSource) IsPrompting(string) bool { return false }

func (*storedSource) SearchIndexReset(context.Context, string) {}

func (*storedSource) SearchIndexReady(context.Context, sessionsearch.BuildResult) {}
