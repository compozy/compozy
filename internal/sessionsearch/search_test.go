package sessionsearch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/searchtext"
	"github.com/compozy/compozy/internal/store/searchdb"
	"github.com/compozy/compozy/internal/transcript"
)

// fixedScope permits its sessions and marks no other one.
type fixedScope []SessionRef

func (s fixedScope) SearchableSessions(context.Context, string) (Population, error) {
	return Population{Sessions: slices.Clone(s), Agents: []string{"coder", "reviewer"}}, nil
}

// topLevel permits sessions that are not under another one.
func topLevel(ids ...string) fixedScope {
	scope := make(fixedScope, len(ids))
	for index, id := range ids {
		title := "Session " + id
		scope[index] = SessionRef{ID: id, Title: title, AgentName: "coder", RootID: id, RootTitle: title}
	}
	return scope
}

// Invariant: a better kind of match always comes first, and count, author and age decide only between
// matches of the same kind. Owner: the search engine.
func TestSearchOrder(t *testing.T) {
	t.Parallel()
	now := time.Now()
	type post struct {
		kind transcript.EntryKind
		age  time.Duration
		text string
	}
	const oneDay = 24 * time.Hour
	for _, tc := range []struct {
		name          string
		better, worse post
	}{
		{
			name:   "Should put the exact phrase before whole words",
			better: post{transcript.EntryKindAssistant, 300 * oneDay, "the flaky playwright run"},
			worse: post{
				transcript.EntryKindUser, 0,
				"playwright is flaky, playwright was flaky, playwright stays flaky",
			},
		},
		{
			name:   "Should put whole words before parts of words",
			better: post{transcript.EntryKindAssistant, 300 * oneDay, "playwright is flaky"},
			worse: post{
				transcript.EntryKindUser, 0,
				"playwrights and flakyness, playwrights and flakyness, playwrights and flakyness",
			},
		},
		{
			name:   "Should put more matches first",
			better: post{transcript.EntryKindUser, time.Hour, "playwright is flaky and playwright stays flaky"},
			worse:  post{transcript.EntryKindUser, 0, "playwright is flaky"},
		},
		{
			name:   "Should put the operator before the agent",
			better: post{transcript.EntryKindUser, time.Hour, "playwright is flaky"},
			worse:  post{transcript.EntryKindAssistant, 0, "playwright is flaky"},
		},
		{
			name:   "Should put the newer message first",
			better: post{transcript.EntryKindUser, 0, "playwright is flaky"},
			worse:  post{transcript.EntryKindUser, 60 * oneDay, "playwright is flaky"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			library := newLibrary()
			library.post("sess-worse", tc.worse.kind, now.Add(-tc.worse.age), tc.worse.text)
			library.post("sess-better", tc.better.kind, now.Add(-tc.better.age), tc.better.text)
			x := startIndexer(t, searchPath(t), library)
			waitForState(t, x, StateReady)
			result, err := x.Search(t.Context(), Request{
				Text: "flaky playwright", Limit: DefaultLimit, Scope: topLevel("sess-worse", "sess-better"),
			})
			if err != nil {
				t.Fatalf("Search() error = %v", err)
			}
			if got := messageRows(&result); !slices.Equal(got, []string{"sess-better", "sess-worse"}) {
				t.Fatalf("rows = %v, want the better match first: %+v", got, result.Messages)
			}
		})
	}
}

// Invariant: a top-level session is in one row of one group, with its best message and the count of
// its complete thread. Owner: the search engine.
func TestSearchGroups(t *testing.T) {
	t.Parallel()
	now := time.Now()

	newThreads := func(t *testing.T) (*Indexer, fixedScope) {
		t.Helper()
		library := newLibrary()
		library.post("sess-root", transcript.EntryKindAssistant, now, "the needle of the parent")
		library.post("sess-root", transcript.EntryKindAssistant, now, "no match in this message")
		library.post("sess-child", transcript.EntryKindUser, now, "a needle near a needle")
		library.post("sess-child", transcript.EntryKindAssistant, now, "one more needle")
		library.post("sess-titled", transcript.EntryKindUser, now, "a needle under a title match")
		library.post("sess-other", transcript.EntryKindAssistant, now, "the last needle")
		x := startIndexer(t, searchPath(t), library)
		waitForState(t, x, StateReady)
		scope := topLevel("sess-root", "sess-titled", "sess-other")
		scope[1].TitleMatch = true
		scope[1].Title, scope[1].RootTitle = "Needle work", "Needle work"
		return x, append(scope, SessionRef{
			ID:        "sess-child",
			Title:     "Child work",
			AgentName: "reviewer",
			RootID:    "sess-root",
			RootTitle: "Session sess-root",
			Ancestors: []string{"sess-root"},
		})
	}

	t.Run("Should give one row for each thread and no second row for a title match", func(t *testing.T) {
		t.Parallel()
		x, scope := newThreads(t)
		result, err := x.Search(t.Context(), Request{Text: "needle", Limit: DefaultLimit, Scope: scope})
		if err != nil {
			t.Fatalf("Search() error = %v", err)
		}
		if len(result.Sessions) != 1 || result.Sessions[0].SessionID != "sess-titled" ||
			result.Sessions[0].Child != nil || result.Sessions[0].MatchCount != 1 {
			t.Fatalf("title rows = %+v, want sess-titled with one message", result.Sessions)
		}
		if got := messageRows(&result); !slices.Equal(got, []string{"sess-root", "sess-other"}) {
			t.Fatalf("message rows = %v, want each other thread one time", got)
		}
		row := result.Messages[0]
		if row.MatchCount != 3 || row.Match.SessionID != "sess-child" || row.Match.SessionTitle != "Child work" ||
			row.Match.AgentName != "reviewer" || row.Match.Sequence != 1 || row.Match.Author != searchdb.AuthorOperator ||
			row.Match.Snippet != "a needle near a needle" {
			t.Fatalf("row = %+v, want the best message of the thread", row)
		}
		wantSegments := []searchtext.Segment{
			{Text: "a "}, {Text: "needle", Hit: true}, {Text: " near a "}, {Text: "needle", Hit: true},
		}
		if !slices.Equal(row.Match.Segments, wantSegments) {
			t.Fatalf("segments = %+v, want %+v", row.Match.Segments, wantSegments)
		}
		if result.SessionsTruncated || result.MessagesTruncated {
			t.Fatalf("result = %+v, want a complete answer", result)
		}
	})

	t.Run("Should give a title row the best message of its session, or else of a child", func(t *testing.T) {
		t.Parallel()
		x, scope := newThreads(t)
		scope[0].TitleMatch = true
		for _, tc := range []struct {
			text  string
			count int
			match string
		}{
			// The child has a better message, but the row names the parent.
			{text: "needle", count: 3, match: "sess-root  1 the needle of the parent"},
			{text: "more needle", count: 1, match: "sess-child Child work 2 one more needle"},
			{text: "absent"},
		} {
			result, err := x.Search(t.Context(), Request{Text: tc.text, Limit: DefaultLimit, Scope: scope})
			if err != nil || len(result.Sessions) == 0 {
				t.Fatalf("Search(%q) = %+v, %v, want title rows", tc.text, result.Sessions, err)
			}
			position := slices.IndexFunc(
				result.Sessions,
				func(hit SessionHit) bool { return hit.SessionID == "sess-root" },
			)
			if position < 0 || slices.Contains(messageRows(&result), "sess-root") {
				t.Fatalf("Search(%q) = %+v, want sess-root only as a title row", tc.text, result)
			}
			row, match := result.Sessions[position], ""
			if row.Match != nil {
				match = fmt.Sprintf("%s %s %d %s",
					row.Match.SessionID, row.Match.SessionTitle, row.Match.Sequence, row.Match.Snippet)
			}
			if row.MatchCount != tc.count || match != tc.match {
				t.Errorf(
					"Search(%q) = %d matches with %q, want %d with %q",
					tc.text,
					row.MatchCount,
					match,
					tc.count,
					tc.match,
				)
			}
		}
	})

	t.Run("Should show the parent when only a child matches by its title", func(t *testing.T) {
		t.Parallel()
		x, scope := newThreads(t)
		scope[1].TitleMatch, scope[3].TitleMatch = false, true
		result, err := x.Search(t.Context(), Request{Text: "work", Limit: DefaultLimit, Scope: scope})
		if err != nil {
			t.Fatalf("Search() error = %v", err)
		}
		if len(result.Sessions) != 1 || result.Sessions[0].SessionID != "sess-root" ||
			result.Sessions[0].Child == nil || result.Sessions[0].Child.SessionID != "sess-child" {
			t.Fatalf("title rows = %+v, want the parent with its child", result.Sessions)
		}
	})

	t.Run("Should cut each group at the limit and report it", func(t *testing.T) {
		t.Parallel()
		x, scope := newThreads(t)
		result, err := x.Search(t.Context(), Request{Text: "needle", Limit: 1, Scope: scope})
		if err != nil {
			t.Fatalf("Search() error = %v", err)
		}
		if len(result.Messages) != 1 || !result.MessagesTruncated || result.SessionsTruncated {
			t.Fatalf("result = %+v, want one message row of two", result)
		}
	})

	t.Run("Should leave out the caller and the sessions under it", func(t *testing.T) {
		t.Parallel()
		x, scope := newThreads(t)
		result, err := x.Search(t.Context(), Request{
			Text: "needle", Limit: DefaultLimit, Scope: scope, ExcludeSessionID: "sess-root",
		})
		if err != nil {
			t.Fatalf("Search() error = %v", err)
		}
		if result.Index.TotalSessions != 2 || result.Index.IndexedSessions != 2 {
			t.Fatalf("index progress = %+v, want only the two permitted sessions", result.Index)
		}
		if got := messageRows(&result); !slices.Equal(got, []string{"sess-other"}) {
			t.Fatalf("message rows = %v, want no row of the caller", got)
		}
	})

	t.Run("Should apply a filter to each group and give nothing for a value that it does not know", func(t *testing.T) {
		t.Parallel()
		x, scope := newThreads(t)
		for _, tc := range []struct {
			text             string
			status           FilterStatus
			titles, messages []string
		}{
			// A title has no author, so the session with a title match shows its message.
			{text: "needle from:me", status: FilterApplied, messages: []string{"sess-root", "sess-titled"}},
			{text: "needle agent:review", status: FilterApplied, messages: []string{"sess-root"}},
			{text: "needle before:1d", status: FilterApplied, titles: []string{"sess-titled"}},
			{text: "needle agent:nobody", status: FilterUnknownValue},
			{text: "needle before:yesterdayish", status: FilterInvalidValue},
		} {
			result, err := x.Search(t.Context(), Request{Text: tc.text, Limit: DefaultLimit, Scope: scope})
			if err != nil {
				t.Fatalf("Search(%q) error = %v", tc.text, err)
			}
			var titles []string
			for index := range result.Sessions {
				titles = append(titles, result.Sessions[index].SessionID)
			}
			if result.Index.TotalSessions != int64(len(scope)) || result.Index.IndexedSessions != int64(len(scope)) {
				t.Fatalf("Search(%q) index progress = %+v, want all permitted sessions", tc.text, result.Index)
			}
			if len(result.Filters) != 1 || result.Filters[0].Status != tc.status || !slices.Equal(titles, tc.titles) ||
				!slices.Equal(messageRows(&result), tc.messages) {
				t.Errorf("Search(%q) = %+v, want %s with %v and %v", tc.text, result, tc.status, tc.titles, tc.messages)
			}
		}
	})

	t.Run("Should refuse a request without a usable text or limit", func(t *testing.T) {
		t.Parallel()
		x, scope := newThreads(t)
		for _, tc := range []struct {
			request Request
			want    error
		}{
			{Request{Text: "  ", Limit: 1, Scope: scope}, ErrQueryRequired},
			{Request{Text: "from:me", Limit: 1, Scope: scope}, ErrQueryRequired},
			{Request{Text: strings.Repeat("a", MaxQueryBytes+1), Limit: 1, Scope: scope}, ErrQueryTooLong},
			{Request{Text: "a\x00b", Limit: 1, Scope: scope}, ErrQueryInvalid},
			{Request{Text: "needle", Scope: scope}, ErrLimitInvalid},
			{Request{Text: "needle", Limit: MaxLimit + 1, Scope: scope}, ErrLimitInvalid},
		} {
			if _, err := x.Search(t.Context(), tc.request); !errors.Is(err, tc.want) {
				t.Fatalf("Search(limit %d) error = %v, want %v", tc.request.Limit, err, tc.want)
			}
		}
	})
}

// Invariant: the values of one key are alternatives, different keys must all be true, and a name that is
// not in the population is unknown. Owner: the search engine.
func TestSearchFilters(t *testing.T) {
	t.Parallel()
	population := Population{
		Sessions: []SessionRef{
			{ID: "plan", AgentName: "Maestro", WorkspaceID: "ws-a"},
			{ID: "later", AgentName: "coder", WorkspaceID: "ws-a", Later: true},
			{ID: "archived", AgentName: "coder", WorkspaceID: "ws-b", Archived: true, Later: true},
			{ID: "outside", AgentName: "coder"},
		},
		Projects: map[string]string{"ws-a": "Compozy", "ws-b": "Ação web"},
		Agents:   []string{"Maestro", "coder"},
	}
	// This moment is already the next day in UTC.
	now := time.Date(2026, time.December, 22, 22, 30, 0, 0, time.FixedZone("local", -3*60*60))
	resolve := func(t *testing.T, text string) ([]FilterStatus, filterSet) {
		t.Helper()
		query, err := searchtext.Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		filters, set := resolveFilters(query.Filters, &population, now)
		statuses := make([]FilterStatus, len(filters))
		for index := range filters {
			statuses[index] = filters[index].Status
		}
		return statuses, set
	}

	t.Run("Should combine the filters of the sessions", func(t *testing.T) {
		t.Parallel()
		for text, want := range map[string][]string{
			"project:compo":                       {"plan", "later"},
			"project:acao":                        {"archived"},
			"project:compozy project:acao":        {"plan", "later", "archived"},
			"project:compozy agent:coder":         {"later"},
			"project:user":                        {"outside"},
			"project:user project:acao":           {"archived", "outside"},
			"agent:MAEST":                         {"plan"},
			"is:active":                           {"plan", "outside"},
			"is:later":                            {"later"},
			"is:archived is:later":                {"later", "archived"},
			"is:archived agent:coder project:com": nil,
		} {
			statuses, set := resolve(t, text)
			for _, status := range statuses {
				if status != FilterApplied {
					t.Errorf("status of %q = %v, want every filter applied", text, statuses)
				}
			}
			var got []string
			for _, ref := range set.narrow(population.Sessions) {
				got = append(got, ref.ID)
			}
			if !slices.Equal(got, want) {
				t.Errorf("sessions of %q = %v, want %v", text, got, want)
			}
		}
	})

	t.Run("Should tell an unknown name from a value that no filter can use", func(t *testing.T) {
		t.Parallel()
		for text, want := range map[string][]FilterStatus{
			"project:nope":              {FilterUnknownValue},
			"agent:nope":                {FilterUnknownValue},
			"agent:coder project:nope":  {FilterApplied, FilterUnknownValue},
			"project:":                  {FilterInvalidValue},
			"from:them":                 {FilterInvalidValue},
			"is:open":                   {FilterInvalidValue},
			"before:yesterdayish":       {FilterInvalidValue},
			"after:2026-13-01":          {FilterInvalidValue},
			"after:-3d":                 {FilterInvalidValue},
			"after:7m":                  {FilterInvalidValue},
			"after:":                    {FilterInvalidValue},
			"file:":                     {FilterInvalidValue},
			"from:ME from:agent file:a": {FilterApplied, FilterApplied, FilterApplied},
		} {
			if got, _ := resolve(t, text); !slices.Equal(got, want) {
				t.Errorf("status of %q = %v, want %v", text, got, want)
			}
		}
	})

	t.Run("Should read dates in the time zone of the computer", func(t *testing.T) {
		t.Parallel()
		local := func(day, hour, minute int) time.Time {
			return time.Date(2026, time.December, day, hour, minute, 0, 0, now.Location())
		}
		for text, want := range map[string]searchdb.Period{
			"after:2026-12-22":                    {From: local(22, 0, 0)},
			"before:2026-12-22":                   {Before: local(22, 0, 0)},
			"after:7d before:2d":                  {From: local(15, 22, 30), Before: local(20, 22, 30)},
			"after:2w":                            {From: local(8, 22, 30)},
			"after:2026-12-10 after:2026-12-05":   {From: local(5, 0, 0)},
			"before:2026-12-10 before:2026-12-15": {Before: local(15, 0, 0)},
		} {
			_, set := resolve(t, text)
			if !set.period.From.Equal(want.From) || !set.period.Before.Equal(want.Before) {
				t.Errorf("period of %q = %+v, want %+v", text, set.period, want)
			}
		}
	})
}

// Invariant: a preview shows the selected message with its neighbors, and every match of the session.
// Owner: the search engine.
func TestSearchPreview(t *testing.T) {
	t.Parallel()
	t.Run("Should show the messages around a command that has no message", func(t *testing.T) {
		t.Parallel()
		library := newLibrary()
		library.say("sess-a", "one", "two", "three")
		library.change("sess-a", func(c *conversation) {
			c.add(transcript.EntryKindAssistant, time.Unix(4, 0), "")
			c.entries[len(c.entries)-1].Message.Parts = []transcript.UIMessagePart{toolPart("execute", "make gate")}
		})
		library.say("sess-a", "five", "six", "seven")
		x := startIndexer(t, searchPath(t), library)
		waitForState(t, x, StateReady)
		result, err := x.Search(t.Context(), Request{
			Text: `cmd:"make gate"`, Limit: DefaultLimit, Scope: topLevel("sess-a"),
		})
		if err != nil || len(result.Targets) != 1 || result.Targets[0].Match.Sequence != 4 {
			t.Fatalf("Search() = %+v, %v, want the command at sequence 4", result.Targets, err)
		}
		reads := library.reads("sess-a")
		preview, err := x.Preview(t.Context(), PreviewRequest{
			SessionID: "sess-a", Sequence: &result.Targets[0].Match.Sequence,
		})
		if err != nil {
			t.Fatalf("Preview() error = %v", err)
		}
		if got := library.reads("sess-a"); got != reads {
			t.Fatalf("Preview() made %d extra transcript reads for an indexed command", got-reads)
		}
		// An indexer that did not start reads the session itself, as during a rebuild.
		fallback, err := newTestIndexer(searchPath(t), library).Preview(t.Context(), PreviewRequest{
			SessionID: "sess-a", Sequence: &result.Targets[0].Match.Sequence,
		})
		if err != nil {
			t.Fatalf("Preview() without the index error = %v", err)
		}
		for _, answer := range []*Preview{&preview, &fallback} {
			if got := previewSequences(answer.Messages); !slices.Equal(got, []int64{1, 2, 3, 5, 6}) {
				t.Fatalf("messages = %v, want the messages around the command", got)
			}
		}
	})

	for _, tc := range []struct {
		name string
		// indexed is false for a session that only its own database can serve.
		indexed bool
	}{
		{"Should read the messages from the index", true},
		{"Should read the session before the index has it", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			library := newLibrary()
			for index := range 9 {
				text := fmt.Sprintf("message %d", index+1)
				if index == 1 || index == 5 {
					text += " with a needle"
				}
				library.say("sess-a", text)
			}
			// An indexer that did not start has no database, as in the first moments of a daemon.
			x := newTestIndexer(searchPath(t), library)
			if tc.indexed {
				x.Start(t.Context())
				t.Cleanup(func() { closeIndexer(t, x) })
				waitForState(t, x, StateReady)
			}
			selected := int64(6)
			preview, err := x.Preview(t.Context(), PreviewRequest{
				SessionID: "sess-a", Sequence: &selected, Text: "needle from:me",
			})
			if err != nil {
				t.Fatalf("Preview() error = %v", err)
			}
			if got := previewSequences(preview.Messages); !slices.Equal(got, []int64{4, 5, 6, 7, 8}) {
				t.Fatalf("messages = %v, want the selected message in the middle", got)
			}
			if !preview.Messages[2].Selected || preview.Messages[1].Selected {
				t.Fatalf("messages = %+v, want only message 6 selected", preview.Messages)
			}
			if got := previewSequences(preview.Matches); !slices.Equal(got, []int64{2, 6}) || preview.MatchCount != 2 {
				t.Fatalf("matches = %v of %d, want both matches of the session", got, preview.MatchCount)
			}
			missing := int64(99)
			_, err = x.Preview(t.Context(), PreviewRequest{SessionID: "sess-a", Sequence: &missing, Text: "needle"})
			if !errors.Is(err, ErrMatchGone) {
				t.Fatalf("Preview() error = %v, want %v", err, ErrMatchGone)
			}
			reads := library.reads("sess-a")
			last, err := x.Preview(t.Context(), PreviewRequest{SessionID: "sess-a"})
			if err != nil || !slices.Equal(previewSequences(last.Messages), []int64{5, 6, 7, 8, 9}) {
				t.Fatalf("Preview() = %+v, %v, want the last five messages", last.Messages, err)
			}
			first, err := x.Preview(t.Context(), PreviewRequest{
				SessionID: "sess-a", Sequence: new(int64(1)), Text: "from:me",
			})
			if err != nil || first.MatchCount != 0 ||
				!slices.Equal(previewSequences(first.Messages), []int64{1, 2, 3, 4, 5}) ||
				!first.Messages[0].Selected {
				t.Fatalf("Preview() = %+v, %v, want the first message selected and no matches", first, err)
			}
			if got := library.reads("sess-a"); tc.indexed && got != reads {
				t.Fatalf("Preview() made %d extra transcript reads for indexed messages", got-reads)
			}
			// A selected message can arrive before the index receives the update.
			library.say("sess-a", "newer")
			fresh, err := x.Preview(t.Context(), PreviewRequest{SessionID: "sess-a", Sequence: new(int64(10))})
			if err != nil || !slices.Equal(previewSequences(fresh.Messages), []int64{6, 7, 8, 9, 10}) ||
				!fresh.Messages[4].Selected {
				t.Fatalf("Preview() = %+v, %v, want the new message selected", fresh, err)
			}
		})
	}
}

// Invariant: an answer never has the text that a clear or a rewind removed while the answer was read.
// Owner: the search engine.
func TestSearchDuringRemoval(t *testing.T) {
	t.Parallel()
	const kept, removed = "remaining sentence", "zebra crossing"

	for _, tc := range []struct {
		name   string
		change func(*library)
		want   []int64
	}{
		{"Should read a preview again after a clear", func(l *library) { l.clear("sess-a") }, []int64{}},
		{"Should read a preview again after a rewind", func(l *library) { l.rewind("sess-a", 1) }, []int64{1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			library := newLibrary()
			library.say("sess-a", kept, removed)
			x := newTestIndexer(searchPath(t), library)
			var once sync.Once
			library.afterRead = func(id string) {
				once.Do(func() {
					removeText(t, x, id)
					tc.change(library)
					x.MarkPending(context.Background(), id)
				})
			}
			preview, err := x.Preview(t.Context(), PreviewRequest{SessionID: "sess-a", Text: removed})
			if err != nil || preview.MatchCount != 0 || !slices.Equal(previewSequences(preview.Messages), tc.want) {
				t.Fatalf("Preview() = %+v, %v, want only the messages %v", preview, err, tc.want)
			}
		})
	}

	t.Run("Should give no message when a session changes during each read", func(t *testing.T) {
		t.Parallel()
		library := newLibrary()
		library.say("sess-a", removed)
		x := newTestIndexer(searchPath(t), library)
		library.afterRead = func(id string) { removeText(t, x, id) }
		preview, err := x.Preview(t.Context(), PreviewRequest{SessionID: "sess-a", Text: removed})
		if err != nil || preview.MatchCount != 0 || len(preview.Messages) != 0 {
			t.Fatalf("Preview() = %+v, %v, want an empty preview", preview, err)
		}
		selected := int64(1)
		_, err = x.Preview(t.Context(), PreviewRequest{SessionID: "sess-a", Sequence: &selected})
		if !errors.Is(err, ErrMatchGone) {
			t.Fatalf("Preview() error = %v, want %v", err, ErrMatchGone)
		}
	})

	t.Run("Should drop the rows that were read before a removal", func(t *testing.T) {
		t.Parallel()
		library := newLibrary()
		for _, id := range []string{"sess-a", "sess-b", "sess-child"} {
			library.post(id, transcript.EntryKindAssistant, time.Now(), removed)
			library.change(id, func(c *conversation) {
				c.entries[0].Message.Parts = append(c.entries[0].Message.Parts, toolPart("execute", "make gate"))
			})
		}
		x := startIndexer(t, searchPath(t), library)
		waitForState(t, x, StateReady)
		scope := append(topLevel("sess-a", "sess-b", "sess-parent"), SessionRef{
			ID: "sess-child", RootID: "sess-parent", Ancestors: []string{"sess-parent"},
		})
		var results []Result
		for _, text := range []string{removed, `cmd:"make gate"`} {
			result, err := x.Search(t.Context(), Request{Text: text, Limit: DefaultLimit, Scope: scope})
			if err != nil || len(result.Messages)+len(result.Targets) != 3 {
				t.Fatalf("Search(%q) = %+v, %v, want every thread", text, result, err)
			}
			results = append(results, result)
		}
		removeText(t, x, "sess-a")
		removeText(t, x, "sess-child")
		for index := range results {
			x.DropRemoved(&results[index])
		}
		messages, targets := results[0].Messages, results[1].Targets
		if len(messages) != 1 || messages[0].SessionID != "sess-b" ||
			len(targets) != 1 || targets[0].SessionID != "sess-b" {
			t.Fatalf("rows after the removal = %+v and %+v, want only sess-b", messages, targets)
		}
	})

	t.Run("Should leave out a session that lost its text during the search", func(t *testing.T) {
		t.Parallel()
		library := newLibrary()
		library.say("sess-a", removed)
		x := startIndexer(t, searchPath(t), library)
		waitForState(t, x, StateReady)
		scope := topLevel("sess-a", "sess-b")
		scope[0].TitleMatch, scope[1].TitleMatch = true, true
		result, err := x.Search(t.Context(), Request{
			Text: "session", Limit: DefaultLimit, Scope: removingScope{fixedScope: scope, t: t, index: x},
		})
		if err != nil || len(result.Sessions) != 1 || result.Sessions[0].SessionID != "sess-b" {
			t.Fatalf("Search() = %+v, %v, want only sess-b", result.Sessions, err)
		}
	})
}

// removingScope removes the text of sess-a after the search started.
type removingScope struct {
	fixedScope
	t     *testing.T
	index *Indexer
}

func (s removingScope) SearchableSessions(ctx context.Context, words string) (Population, error) {
	removeText(s.t, s.index, "sess-a")
	return s.fixedScope.SearchableSessions(ctx, words)
}

func removeText(t *testing.T, x *Indexer, sessionID string) {
	t.Helper()
	if err := x.Remove(context.Background(), sessionID); err != nil {
		t.Errorf("Remove() error = %v", err)
	}
}

// Invariant: a reader can step through every match of a long conversation, one window after another, and
// the matches of the other authors are not in the way. Owner: the search engine.
func TestSearchPreviewMatchWindow(t *testing.T) {
	t.Parallel()
	const exchanges = 130
	library := newLibrary()
	for index := range exchanges {
		at := time.Unix(int64(index), 0)
		library.post("sess-a", transcript.EntryKindUser, at, "a needle from the operator")
		library.post("sess-a", transcript.EntryKindAssistant, at, "a needle from the agent")
	}
	said := 2 * exchanges
	library.post("sess-a", transcript.EntryKindUser, time.Unix(exchanges, 0), "a needle from an automation")
	library.change("sess-a", func(session *conversation) {
		session.entries[said].Message.Metadata = json.RawMessage(`{"synthetic":{"reason":"goal"}}`)
	})
	x := startIndexer(t, searchPath(t), library)
	waitForState(t, x, StateReady)
	all := make([]int64, said+1)
	for index := range all {
		all[index] = int64(index) + 1
	}
	var operator []int64
	for index := range exchanges {
		operator = append(operator, all[2*index])
	}
	for _, tc := range []struct {
		name    string
		authors []searchdb.Author
		want    []int64
	}{
		{name: "Should reach every match", want: all},
		{
			name: "Should reach every match of one author", want: operator,
			authors: []searchdb.Author{searchdb.AuthorOperator},
		},
		{
			name: "Should reach only the matches of two authors", want: all[:said],
			authors: []searchdb.Author{searchdb.AuthorOperator, searchdb.AuthorAgent},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			request := PreviewRequest{SessionID: "sess-a", Text: "needle", Authors: tc.authors}
			for reached := 0; reached < len(tc.want); {
				preview, err := x.Preview(t.Context(), request)
				if err != nil {
					t.Fatalf("Preview() error = %v", err)
				}
				end := preview.MatchOffset + len(preview.Matches)
				if preview.MatchCount != len(tc.want) || len(preview.Matches) != 50 || end <= reached ||
					end > len(tc.want) ||
					!slices.Equal(previewSequences(preview.Matches), tc.want[preview.MatchOffset:end]) {
					t.Fatalf("window after %d = %v at %d of %d, want the next matches",
						reached, previewSequences(preview.Matches), preview.MatchOffset, preview.MatchCount)
				}
				reached = end
				request.Sequence = &tc.want[end-1]
			}
		})
	}

	t.Run("Should keep the selected match inside its window", func(t *testing.T) {
		t.Parallel()
		// Message 100 is from the agent, so it is between two matches of the operator.
		selected := int64(100)
		preview, err := x.Preview(t.Context(), PreviewRequest{
			SessionID: "sess-a", Text: "needle", Sequence: &selected,
			Authors: []searchdb.Author{searchdb.AuthorOperator},
		})
		if err != nil || preview.MatchOffset != 25 ||
			!slices.Equal(previewSequences(preview.Matches), operator[25:75]) {
			t.Fatalf("Preview() = %v at %d, %v, want 25 matches on each side",
				previewSequences(preview.Matches), preview.MatchOffset, err)
		}
	})
}

func messageRows(result *Result) []string {
	rows := make([]string, len(result.Messages))
	for index := range result.Messages {
		rows[index] = result.Messages[index].SessionID
	}
	return rows
}

func previewSequences(messages []PreviewMessage) []int64 {
	sequences := make([]int64, len(messages))
	for index := range messages {
		sequences[index] = messages[index].Sequence
	}
	return sequences
}

// assertFinds searches every session of the library, and sess-a also after its removal.
func assertFinds(t *testing.T, x *Indexer, library *library, text string, want ...string) {
	t.Helper()
	sessions, err := library.SearchIndexSessions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{"sess-a"}
	for _, session := range sessions {
		if session.ID != "sess-a" {
			ids = append(ids, session.ID)
		}
	}
	result, err := x.Search(t.Context(), Request{Text: text, Limit: DefaultLimit, Scope: topLevel(ids...)})
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if got := messageRows(&result); !slices.Equal(got, want) {
		t.Fatalf("Search(%q) = %v, want %v", text, got, want)
	}
}

// assertNoPreview reads sess-a after the change that removed its text.
func assertNoPreview(t *testing.T, x *Indexer, text string) {
	t.Helper()
	preview, err := x.Preview(t.Context(), PreviewRequest{SessionID: "sess-a", Text: text})
	if err != nil {
		t.Fatalf("Preview() error = %v", err)
	}
	if preview.MatchCount != 0 {
		t.Fatalf("Preview() = %+v, want no match of %q", preview, text)
	}
}

const (
	benchmarkSessions = 20_000
	benchmarkMessages = 250_000
	benchmarkProject  = benchmarkSessions / 100
)

// BenchmarkSearch measures one search over a large library. The target is 100 ms at p95, which the
// benchmark reports as p95-ms.
func BenchmarkSearch(b *testing.B) {
	path := searchdb.Path(filepath.Join(b.TempDir(), "compozy.db"))
	x := newTestIndexer(path, newLibrary())
	x.Start(b.Context())
	b.Cleanup(func() {
		if err := x.Close(context.Background()); err != nil {
			b.Errorf("Close() error = %v", err)
		}
	})
	scope := fillBenchmarkIndex(b, x)
	// The first sessions have the newest message of all, and the last ones have none of the newest.
	newest, oldest := scope[:benchmarkProject], scope[benchmarkSessions-benchmarkProject:]
	for _, tc := range []struct {
		name, text string
		scope      fixedScope
	}{
		{"common", "session", scope},
		{"common-in-newest-project", "session", newest},
		{"common-in-oldest-project", "session", oldest},
		{"frequent", "release", scope},
		{"rare", "zanzibar", scope},
		{"two-words", "deploy zanzibar", scope},
	} {
		b.Run(tc.name, func(b *testing.B) {
			durations := make([]time.Duration, 0, b.N)
			for b.Loop() {
				started := time.Now()
				result, err := x.Search(b.Context(), Request{Text: tc.text, Limit: DefaultLimit, Scope: tc.scope})
				if err != nil {
					b.Fatal(err)
				}
				if len(result.Messages) == 0 {
					b.Fatal("the search has no result")
				}
				durations = append(durations, time.Since(started))
			}
			slices.Sort(durations)
			p95 := durations[len(durations)*95/100]
			b.ReportMetric(float64(p95.Microseconds())/1000, "p95-ms")
		})
	}
}

// fillBenchmarkIndex writes the rows without a transcript, because only the search is measured. The
// worker compares the catalog one time for each file, so it does not remove these rows.
func fillBenchmarkIndex(b *testing.B, x *Indexer) fixedScope {
	b.Helper()
	deadline := time.Now().Add(waitBudget)
	for {
		status, err := x.Status(b.Context())
		if err != nil {
			b.Fatal(err)
		}
		if status.State == StateReady {
			break
		}
		if time.Now().After(deadline) {
			b.Fatalf("index state = %q, want %q", status.State, StateReady)
		}
		time.Sleep(time.Millisecond)
	}
	x.mu.Lock()
	database := x.store
	x.mu.Unlock()
	now := time.Now()
	scope := make(fixedScope, benchmarkSessions)
	for session := range scope {
		id := fmt.Sprintf("sess-%05d", session)
		scope[session] = SessionRef{ID: id, Title: id, RootID: id, RootTitle: id}
		page := searchdb.Page{Session: searchdb.Session{
			ID: id, Generation: 1, Format: indexFormat, State: searchdb.StateReady, CheckedAt: now.UnixMilli(),
		}}
		for message := session; message < benchmarkMessages; message += benchmarkSessions {
			page.Session.Sequence++
			author := searchdb.AuthorAgent
			if page.Session.Sequence%2 == 1 {
				author = searchdb.AuthorOperator
			}
			page.Entries = append(page.Entries, searchdb.Entry{
				Key: fmt.Sprintf("entry-%d", message), Sequence: page.Session.Sequence, Author: author,
				OccurredAt: now.Add(-time.Duration(message) * time.Minute).UnixMilli(),
				Content:    benchmarkText(message),
			})
		}
		if err := database.ApplyPage(b.Context(), page, func() error { return nil }); err != nil {
			b.Fatal(err)
		}
	}
	return scope
}

func benchmarkText(message int) string {
	text := fmt.Sprintf("The session %d changed the handler, the store and the tests of the search index. ", message)
	if message%10 == 0 {
		text += "Then read the release notes. "
	}
	if message%5_000 == 0 {
		text += "Then deploy zanzibar to the staging computer. "
	}
	return text + strings.Repeat("Each step of this work has a check and a note for the reader. ", 6)
}

// The routine extractor can read only operator text inside the current catalog and date range.
func TestRoutineOperatorMessages(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC().Truncate(time.Millisecond)
	library := newLibrary()
	library.post("sess-a", transcript.EntryKindUser, now.Add(-31*24*time.Hour), "old")
	library.post("sess-a", transcript.EntryKindUser, now.Add(-30*24*time.Hour), "first")
	library.post("sess-b", transcript.EntryKindUser, now.Add(-time.Hour), "second")
	library.post("sess-b", transcript.EntryKindAssistant, now.Add(-time.Minute), "agent reply")
	library.post("sess-c", transcript.EntryKindUser, now.Add(-time.Minute), "other workspace")
	library.post("sess-a", transcript.EntryKindUser, now, "after cutoff")
	x := startIndexer(t, searchPath(t), library)
	waitForState(t, x, StateReady)
	rows, err := x.OperatorMessages(
		t.Context(),
		topLevel("sess-a", "sess-b"),
		searchdb.Period{From: now.Add(-30 * 24 * time.Hour), Before: now},
	)
	if err != nil || len(rows) != 2 || rows[0].Content != "second" || rows[1].Content != "first" ||
		rows[0].EntryKey == "" ||
		rows[1].SessionID != "sess-a" {
		t.Fatalf("operator messages = %+v, error = %v", rows, err)
	}
}
