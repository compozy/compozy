package searchdb

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/searchtext"
	"github.com/compozy/compozy/internal/store"
)

// Suite: search database.
// Invariant: each FTS table finds exactly the rows of its source table, and removed text leaves the
// files. Owning layer: internal/store/searchdb.

const testFormat = 1

func TestSearchDatabaseText(t *testing.T) {
	t.Parallel()

	t.Run("Should find text without its accents in any alphabet", func(t *testing.T) {
		t.Parallel()
		database, _ := openTestStore(t)
		apply(t, database, "sess-a",
			message("pt", 1, "A Configuração do índice"), message("el", 2, "Ψυχής"), message("ru", 3, "Какой йод"))
		for term, want := range map[string]int{
			"configuracao": 1, "CONFIGURAÇÃO": 1, "figura": 1, "ψυχησ": 1, "йод": 1, "иод": 1, "absent": 0,
		} {
			if got := countMatches(t, database, "messages_fts", term); got != want {
				t.Errorf("matches of %q = %d, want %d", term, got, want)
			}
		}
	})

	t.Run("Should keep words that are too short for a trigram readable", func(t *testing.T) {
		t.Parallel()
		database, _ := openTestStore(t)
		apply(t, database, "sess-a", message("pt", 1, "Só no CI"))
		if got := countMatches(t, database, "messages_fts", "ci"); got != 0 {
			t.Fatalf("trigram matches of a short word = %d, want 0", got)
		}
		if got := countRows(t, database,
			`SELECT COUNT(*) FROM messages WHERE instr(compozy_search_key(content), ?) > 0`, "so"); got != 1 {
			t.Fatalf("stored matches of a short word = %d, want 1", got)
		}
	})

	t.Run("Should keep memory matches current across edits, archive and deletion", func(t *testing.T) {
		t.Parallel()
		database, _ := openTestStore(t)
		for _, step := range []struct {
			statement     string
			before, after int
		}{
			{`INSERT INTO memory_notes (profile_id, origin, agent_name, entry_digest, archived, content)
				VALUES ('one', 'local', 'agent', 'a', 0, 'Café'), ('two', 'local', 'agent', 'a', 0, 'Café')`, 2, 0},
			{`UPDATE memory_notes SET entry_digest = 'b', content = 'Tea' WHERE profile_id = 'one'`, 1, 1},
			{`UPDATE memory_notes SET archived = 1 WHERE profile_id = 'one'`, 1, 1},
			{`DELETE FROM memory_notes WHERE profile_id = 'one'`, 1, 0},
		} {
			if _, err := database.db.ExecContext(t.Context(), step.statement); err != nil {
				t.Fatal(err)
			}
			for term, want := range map[string]int{"cafe": step.before, "tea": step.after} {
				if got := countMatches(t, database, "memory_notes_fts", term); got != want {
					t.Fatalf("after %q, matches of %q = %d, want %d", step.statement, term, got, want)
				}
			}
		}
	})

	t.Run("Should keep both tables equal after insert, change and removal", func(t *testing.T) {
		t.Parallel()
		database, _ := openTestStore(t)
		read := ToolUse{Kind: TargetFile, Action: "read", Target: "docs/résumé.md", Uses: 1}
		first := message("one", 1, "first sentence")
		first.Uses = []ToolUse{read, {Kind: TargetCommand, Action: "execute", Target: "make verify", Uses: 1}}
		apply(t, database, "sess-a", first, message("two", 2, "second paragraph"))
		assertMatches(t, database, map[string]int{"first": 1, "paragraph": 1}, map[string]int{"resume": 1, "verify": 1})

		first.Content, first.Uses = "changed wording", []ToolUse{read}
		apply(t, database, "sess-a", first, Entry{Key: "two", Sequence: 2, Author: AuthorAgent})
		assertMatches(t, database,
			map[string]int{"first": 0, "wording": 1, "paragraph": 0}, map[string]int{"resume": 1, "verify": 0})

		if err := database.Remove(t.Context(), "sess-a"); err != nil {
			t.Fatalf("Remove() error = %v", err)
		}
		assertMatches(t, database, map[string]int{"wording": 0}, map[string]int{"resume": 0})
	})

	t.Run("Should give the newest candidates of the permitted sessions only", func(t *testing.T) {
		t.Parallel()
		database, _ := openTestStore(t)
		var entries []Entry
		for index, content := range []string{"flaky one", "flaky two", "flaky three"} {
			entry := message(content, int64(index+1), content)
			entry.OccurredAt = int64(index + 1)
			entries = append(entries, entry)
		}
		apply(t, database, "sess-in", entries...)
		outside := message("outside", 1, "flaky outside")
		outside.OccurredAt = 100
		apply(t, database, "sess-out", outside)
		for _, tc := range []struct {
			name    string
			phrases []string
			limit   int
			want    []string
			more    bool
		}{
			{name: "text", phrases: []string{"flaky"}, limit: 2, want: []string{"flaky three", "flaky two"}, more: true},
			{name: "every phrase", phrases: []string{"flaky", "one"}, limit: 2, want: []string{"flaky one"}},
			{name: "syntax as text", phrases: []string{`flaky" OR "one`}, limit: 2},
			{name: "newest", limit: 3, want: []string{"flaky three", "flaky two", "flaky one"}},
		} {
			var got []string
			more, err := database.SearchMessages(t.Context(),
				TextQuery{SessionIDs: []string{"sess-in"}, Phrases: tc.phrases, Limit: tc.limit},
				func(found *Candidate) { got = append(got, found.Key) })
			if err != nil || more != tc.more || !reflect.DeepEqual(got, tc.want) {
				t.Errorf(
					"%s: candidates = %q, more = %t, error = %v, want %q, %t",
					tc.name,
					got,
					more,
					err,
					tc.want,
					tc.more,
				)
			}
		}
	})

	t.Run("Should resume after a prefix, author or session outside the scope", func(t *testing.T) {
		t.Parallel()
		database, _ := openTestStore(t)
		entries := []Entry{
			message("first", 1, "release one"),
			message("second", 2, "release two"),
			message("partial", 3, "reliable"),
			message("other-author", 4, "release agent"),
		}
		entries[3].Author = AuthorAgent
		// The time sample has two complete matches. The next three postings must not use
		// the candidate limit, even when the continuation starts at a tied timestamp.
		for index := range readBlock {
			content := "other text"
			if index == 0 || index == readBlock-1 {
				content = "release recent"
			}
			entries = append(entries, message(fmt.Sprintf("recent-%d", index), int64(index+5), content))
		}
		apply(t, database, "visible", entries...)
		apply(t, database, "hidden", message("hidden", 4, "release private"))
		check := func(sessions []string, authors []Author, limit int) {
			t.Helper()
			query := TextQuery{SessionIDs: sessions, Authors: authors, Phrases: []string{"release"}, Limit: limit}
			var got []int64
			more, err := database.SearchMessages(t.Context(), query, func(found *Candidate) {
				got = append(got, found.ID)
			})
			want, wantMore := indexCandidates(t, database, &query)
			if err != nil || more != wantMore || !slices.Equal(got, want) {
				t.Fatalf(
					"query %+v: candidates = %v, more = %t, %v, want %v, %t",
					query,
					got,
					more,
					err,
					want,
					wantMore,
				)
			}
		}
		for _, limit := range []int{2, 3, 4, 5} {
			check([]string{"visible"}, []Author{AuthorOperator}, limit)
		}
		// Both tied rows after the sample now qualify. The extra match must
		// set the truncation flag without reaching the visitor.
		check([]string{"visible", "hidden"}, everyAuthor, 3)
	})

	t.Run("Should give the candidates of the full-text index for a word of any frequency", func(t *testing.T) {
		t.Parallel()
		database, _ := openTestStore(t)
		// The old session has no message in the first block of a read by time.
		const stored, old = 1300, "sess-old"
		spellings := []string{
			"session",
			"\u017fe\u017f\u017fion",
			"SESSI\u00d3N",
			"ses\x00sion",
			"\u00b5-meter",
			"\u03bc-meter",
		}
		pages := make(map[string][]Entry)
		for index := range stored {
			content := "always " + spellings[index%len(spellings)]
			// Only older rows have a prefix of "seldom" without the word. Those rows must
			// neither count toward the limit nor hide older complete matches.
			if index < 600 {
				content += " selected"
			}
			for word, present := range map[string]bool{
				"often": index%2 == 0, "seldom": index%97 == 0, "recent": index >= stored-600, "older": index < 600,
			} {
				if present {
					content += " " + word
				}
			}
			entry := message(fmt.Sprintf("entry-%d", index), int64(index+1), content)
			// Three messages have the same time, so that a read must also keep the order of their IDs.
			entry.OccurredAt = int64(index / 3)
			if index%5 == 0 {
				entry.Author = AuthorAgent
			}
			id := fmt.Sprintf("sess-%d", index%7)
			if index < 600 && index%2 == 0 {
				id = old
			}
			pages[id] = append(pages[id], entry)
		}
		every := slices.Sorted(maps.Keys(pages))
		for _, id := range every {
			apply(t, database, id, pages[id]...)
		}
		for _, sessions := range [][]string{
			every, {"sess-0"}, {old}, {old, "sess-0", "sess-1", "sess-2", "sess-3"},
		} {
			for _, authors := range [][]Author{everyAuthor, {AuthorOperator}} {
				for _, phrases := range [][]string{
					{"always"}, {"often"}, {"seldom"}, {"recent"}, {"older"}, {"always", "recent"}, {"absent"},
					{"session"}, {"\u00b5-meter"}, {"\u03bc-meter"},
				} {
					for _, limit := range []int{5, 100, 700, 5000} {
						query := TextQuery{
							SessionIDs: sessions, Phrases: phrases, Authors: authors, Limit: limit,
							Period: Period{From: time.UnixMilli(10), Before: time.UnixMilli(430)},
						}
						var got []int64
						more, err := database.SearchMessages(t.Context(), query, func(found *Candidate) {
							got = append(got, found.ID)
						})
						want, wantMore := indexCandidates(t, database, &query)
						if err != nil || more != wantMore || !slices.Equal(got, want) {
							t.Fatalf("%q by %q in %d sessions, limit %d: %d candidates, more = %t, %v, want %d, %t",
								phrases, authors, len(sessions), limit, len(got), more, err, len(want), wantMore)
						}
					}
				}
			}
		}
	})

	t.Run("Should not collect the messages of a large scope", func(t *testing.T) {
		t.Parallel()
		database, _ := openTestStore(t)
		apply(t, database, "sess-a", message("first", 1, "old note"))
		add := func(from, to int) {
			t.Helper()
			if _, err := database.db.ExecContext(t.Context(), `WITH RECURSIVE place(n) AS (
	SELECT ? UNION ALL SELECT n + 1 FROM place WHERE n < ?
)
INSERT INTO messages (session_id, entry_key, sequence, author, occurred_at, content)
SELECT 'sess-a', 'entry-' || n, n, 'operator', n, 'old note' FROM place`, from, to); err != nil {
				t.Fatal(err)
			}
		}
		// The index looks as expensive as it can be, so only the size of the scope decides.
		readBySession := func() (done bool) {
			t.Helper()
			reader := messageReader{
				query:   &TextQuery{SessionIDs: []string{"sess-a"}, Authors: everyAuthor},
				phrases: []string{"absent"}, visit: func(*Candidate) {},
				from: math.MinInt64, at: math.MaxInt64, id: math.MinInt64, left: 1, indexCost: math.MaxInt64,
			}
			err := database.snapshot(t.Context(), func(tx *sql.Tx) (err error) {
				done, err = reader.readBySession(t.Context(), tx)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			return done
		}
		add(2, scopeMessages)
		if !readBySession() {
			t.Fatalf("a scope of %d messages went to the full-text index", scopeMessages)
		}
		add(scopeMessages+1, scopeMessages+1)
		if readBySession() {
			t.Fatalf("a scope of %d messages was collected", scopeMessages+1)
		}
	})

	t.Run("Should give the messages of one author and one period only", func(t *testing.T) {
		t.Parallel()
		database, _ := openTestStore(t)
		reply := message("reply", 2, "flaky reply")
		reply.Author = AuthorAgent
		apply(t, database, "sess-a", message("one", 1, "flaky one"), reply, message("three", 3, "flaky three"))
		// Each message is one second after the message before it.
		at := func(second int64) time.Time { return time.Unix(second, 0) }
		operator := []Author{AuthorOperator}
		for _, tc := range []struct {
			name    string
			authors []Author
			period  Period
			want    []string
		}{
			{name: "author", authors: operator, want: []string{"flaky three", "flaky one"}},
			{name: "start included", period: Period{From: at(2)}, want: []string{"flaky three", "flaky reply"}},
			{name: "end left out", period: Period{Before: at(2)}, want: []string{"flaky one"}},
			{name: "both", authors: operator, period: Period{From: at(2), Before: at(3)}},
		} {
			// The full-text read and the newest read must apply the same limits.
			for _, phrases := range [][]string{{"flaky"}, nil} {
				var got []string
				_, err := database.SearchMessages(t.Context(), TextQuery{
					SessionIDs: []string{"sess-a"}, Phrases: phrases, Authors: tc.authors, Period: tc.period, Limit: 5,
				}, func(found *Candidate) { got = append(got, found.Key) })
				if err != nil || !reflect.DeepEqual(got, tc.want) {
					t.Errorf("%s with %q: candidates = %q, %v, want %q", tc.name, phrases, got, err, tc.want)
				}
			}
		}
	})

	t.Run("Should give the targets of the permitted sessions and keep changes at the limit", func(t *testing.T) {
		t.Parallel()
		database, _ := openTestStore(t)
		use := func(sequence int64, uses ...ToolUse) Entry {
			entry := message(fmt.Sprintf("entry-%d", sequence), sequence, "work")
			entry.Uses = uses
			return entry
		}
		file := func(action, target string) ToolUse {
			return ToolUse{Kind: TargetFile, Action: action, Target: target, Uses: 1}
		}
		run := ToolUse{Kind: TargetCommand, Action: "execute", Target: "cat tokens.css", Uses: 1}
		apply(t, database, "sess-in",
			use(1, file("edit", "ui/Tokens.css")), use(2, file("edit", "ui/Tokens.css"), run),
			use(3, file("read", "ui/tokens.css")), use(4, file("read", "docs/index.md")))
		apply(t, database, "sess-out", use(9, file("edit", "other/tokens.css")))
		for _, tc := range []struct {
			name    string
			phrases []string
			kind    TargetKind
			period  Period
			limit   int
			want    []string
			more    bool
		}{
			{
				name: "a change before a newer read", phrases: []string{"tokens.css"}, limit: 1, more: true,
				want: []string{"edit ui/Tokens.css 2 at 2"},
			},
			{
				name: "one of the phrases", phrases: []string{"index.md", "tokens.css"}, limit: 9,
				want: []string{"edit ui/Tokens.css 2 at 2", "read docs/index.md 1 at 4", "read ui/tokens.css 1 at 3"},
			},
			{
				name: "the uses of the period", phrases: []string{"tokens.css"}, limit: 9,
				period: Period{Before: time.Unix(2, 0)}, want: []string{"edit ui/Tokens.css 1 at 1"},
			},
			{name: "the newest", limit: 1, want: []string{"read docs/index.md 1 at 4"}, more: true},
			{
				name: "a command", phrases: []string{"tokens.css"}, kind: TargetCommand, limit: 9,
				want: []string{"execute cat tokens.css 1 at 2"},
			},
		} {
			query := TargetQuery{
				SessionIDs: []string{"sess-in"}, Kind: cmp.Or(tc.kind, TargetFile), Phrases: tc.phrases,
				Period: tc.period, Limit: tc.limit,
			}
			var got []string
			more, err := database.SearchTargets(t.Context(), query, func(found *FoundTarget) {
				got = append(
					got,
					fmt.Sprintf("%s %s %d at %d", found.Action, found.Target, found.Uses, found.LastSequence),
				)
			})
			slices.Sort(got)
			if err != nil || more != tc.more || !slices.Equal(got, tc.want) {
				t.Errorf("%s: targets = %q, more = %t, %v, want %q, %t", tc.name, got, more, err, tc.want, tc.more)
			}
		}
		sessions, err := database.TargetSessions(t.Context(), TargetQuery{
			SessionIDs: []string{"sess-in"}, Kind: TargetFile, Phrases: []string{"tokens.css"},
		})
		if _, found := sessions["sess-in"]; err != nil || !found || len(sessions) != 1 {
			t.Errorf("TargetSessions() = %v, %v, want only the permitted session", sessions, err)
		}
	})

	t.Run("Should have no copy of removed text in the files", func(t *testing.T) {
		t.Parallel()
		database, path := openTestStore(t)
		const removed, target = "xylophone quartz ", "secret-directory/zebra.go"
		entry := message("one", 1, strings.Repeat(removed, 2000))
		entry.Uses = []ToolUse{{Kind: TargetFile, Action: "edit", Target: target, Uses: 1}}
		apply(t, database, "sess-removed", entry)
		apply(t, database, "sess-kept", message("one", 1, "text that stays"))
		if err := database.Scrub(t.Context()); err != nil {
			t.Fatalf("Scrub() error = %v", err)
		}
		if !filesContain(t, path, removed) {
			t.Fatal("the test text did not reach the file, so its removal proves nothing")
		}
		if err := database.Remove(t.Context(), "sess-removed"); err != nil {
			t.Fatalf("Remove() error = %v", err)
		}
		if err := database.Scrub(t.Context()); err != nil {
			t.Fatalf("Scrub() error = %v", err)
		}
		for _, text := range []string{removed, target} {
			if filesContain(t, path, text) {
				t.Errorf("the files have a copy of %q after its removal", text)
			}
		}
		assertMatches(t, database, map[string]int{"xylophone": 0, "stays": 1}, map[string]int{"zebra": 0})
	})
}

func TestSearchDatabaseSessions(t *testing.T) {
	t.Parallel()

	t.Run("Should limit conversation windows within one session and preserve sequence ties", func(t *testing.T) {
		t.Parallel()
		database := openConversation(t, "sess-a", 512)
		apply(t, database, "sess-a", message("selected", 256, "second"), message("last", 512, "extra"))
		apply(t, database, "sess-b", message("foreign", 256, "other"), message("outside", 513, "other"))
		for _, tc := range []struct {
			name   string
			anchor *int64
			limit  int
			want   []string
		}{
			{"Should keep both entries at the last sequence", nil, 5, []string{"m509", "m510", "m511", "m512", "last"}},
			{
				"Should select the last entry at the anchor and two neighbors on each side",
				new(int64(256)), 2, []string{"m254", "m255", "selected", "m257", "m258"},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var got []string
				err := database.VisitConversationWindow(t.Context(), "sess-a", tc.anchor, tc.limit, func(row *Message) {
					got = append(got, row.EntryKey)
				})
				if err != nil || !slices.Equal(got, tc.want) {
					t.Fatalf("VisitConversationWindow() = %v, %v, want %v", got, err, tc.want)
				}
			})
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		err := database.VisitConversationWindow(ctx, "sess-a", nil, 5, func(*Message) {
			t.Fatal("The canceled read returned a message")
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("VisitConversationWindow() error = %v, want cancellation", err)
		}
	})

	t.Run("Should count the uses of a target one time for each entry", func(t *testing.T) {
		t.Parallel()
		database, _ := openTestStore(t)
		use := func(count int64) []ToolUse {
			return []ToolUse{{Kind: TargetFile, Action: "read", Target: "a.go", Uses: count}}
		}
		one, two := message("one", 1, "one"), message("two", 2, "two")
		one.Uses, two.Uses = use(2), use(1)
		apply(t, database, "sess-a", one, two)
		one.Uses = use(3)
		apply(t, database, "sess-a", one)
		targets, err := database.ToolTargets(t.Context(), "sess-a")
		if err != nil {
			t.Fatalf("ToolTargets() error = %v", err)
		}
		want := []ToolTarget{{
			Kind: TargetFile, Action: "read", Target: "a.go", Uses: 4, LastSequence: 2, LastAt: 2000,
		}}
		if !reflect.DeepEqual(targets, want) {
			t.Fatalf("ToolTargets() = %#v, want %#v", targets, want)
		}
	})

	t.Run("Should write nothing when the caller refuses the page", func(t *testing.T) {
		t.Parallel()
		database, _ := openTestStore(t)
		refused := errors.New("removed during the read")
		page := Page{Session: indexed("sess-a", 1), Entries: []Entry{message("one", 1, "late text")}}
		if err := database.ApplyPage(t.Context(), page, func() error { return refused }); !errors.Is(err, refused) {
			t.Fatalf("ApplyPage() error = %v, want the refusal", err)
		}
		if _, found, err := database.Session(t.Context(), "sess-a"); err != nil || found {
			t.Fatalf("Session() found = %t, %v, want no row", found, err)
		}
		assertMatches(t, database, map[string]int{"late": 0}, nil)
	})

	t.Run("Should replace the older rows of a session that starts again", func(t *testing.T) {
		t.Parallel()
		database, _ := openTestStore(t)
		apply(t, database, "sess-a", message("old", 4, "older text"))
		page := Page{Session: indexed("sess-a", 1), Reset: true, Entries: []Entry{message("new", 1, "newer text")}}
		if err := database.ApplyPage(t.Context(), page, admitAll); err != nil {
			t.Fatalf("ApplyPage() error = %v", err)
		}
		assertMatches(t, database, map[string]int{"older": 0, "newer": 1}, nil)
	})

	t.Run("Should keep marks and rows after a reopen", func(t *testing.T) {
		t.Parallel()
		database, path := openTestStore(t)
		apply(t, database, "sess-a", message("one", 1, "stored text"))
		if err := database.MarkPending(t.Context(), []string{"sess-a", "sess-new"}, testFormat); err != nil {
			t.Fatalf("MarkPending() error = %v", err)
		}
		admit := func() error { return nil }
		if err := database.MarkFailed(t.Context(), "sess-bad", testFormat, "damaged", admit); err != nil {
			t.Fatalf("MarkFailed() error = %v", err)
		}
		closeStore(t, database)
		reopened, err := Open(t.Context(), path)
		if err != nil {
			t.Fatalf("Open() error = %v", err)
		}
		t.Cleanup(func() { closeStore(t, reopened) })
		session, found, err := reopened.Session(t.Context(), "sess-a")
		if err != nil || !found || session.State != StatePending || session.Sequence != 1 {
			t.Fatalf("Session() = %#v, %t, %v, want pending work after sequence 1", session, found, err)
		}
		counts, err := reopened.Counts(t.Context(), testFormat)
		if err != nil || counts != (Counts{Searchable: 1, Failed: 1}) {
			t.Fatalf("Counts() = %#v, %v, want one searchable and one failed session", counts, err)
		}
		assertMatches(t, reopened, map[string]int{"stored": 1}, nil)
	})
}

func TestSearchDatabaseFile(t *testing.T) {
	t.Parallel()

	t.Run("Should be private to its owner", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("Windows does not use POSIX modes")
		}
		database, path := openTestStore(t)
		apply(t, database, "sess-a", message("one", 1, "private text"))
		for _, suffix := range []string{"", "-wal", "-shm"} {
			info, err := os.Stat(path + suffix)
			if err != nil {
				t.Fatal(err)
			}
			if mode := info.Mode().Perm(); mode != 0o600 {
				t.Errorf("mode of %s = %o, want 600", filepath.Base(path+suffix), mode)
			}
		}
	})

	t.Run("Should ask for a new file only when this one cannot serve", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "damaged.db")
		if err := os.WriteFile(path, []byte(strings.Repeat("not a database ", 1024)), 0o600); err != nil {
			t.Fatal(err)
		}
		database, err := Open(t.Context(), path)
		if err == nil {
			closeStore(t, database)
			t.Fatal("Open() accepted a damaged file")
		}
		if reason := ResetReason(err); reason != ResetDamaged {
			t.Fatalf("ResetReason(%v) = %q, want %q", err, reason, ResetDamaged)
		}
		if reason := ResetReason(store.ErrSchemaAhead); reason != ResetNewerSchema {
			t.Fatalf("ResetReason(newer schema) = %q, want %q", reason, ResetNewerSchema)
		}
		if reason := ResetReason(context.DeadlineExceeded); reason != "" {
			t.Fatalf("ResetReason(timeout) = %q, want none", reason)
		}
		if err := Delete(path); err != nil {
			t.Fatalf("Delete() error = %v", err)
		}
		if size, err := Size(path); err != nil || size != 0 {
			t.Fatalf("Size() = %d, %v after the removal, want 0", size, err)
		}
	})
}

func BenchmarkConversationWindow(b *testing.B) {
	database := openConversation(b, "sess-a", 4000)
	for _, tc := range []struct {
		name   string
		anchor *int64
		limit  int
	}{
		{"full", nil, 0},
		{"tail", nil, 5},
		{"anchor", new(int64(2000)), 5},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			visited := 0
			visit := func(*Message) { visited++ }
			for b.Loop() {
				var err error
				if tc.limit == 0 {
					err = database.VisitConversation(b.Context(), "sess-a", visit)
				} else {
					err = database.VisitConversationWindow(b.Context(), "sess-a", tc.anchor, tc.limit, visit)
				}
				if err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(visited)/float64(b.N), "rows/op")
		})
	}
}

func openConversation(t testing.TB, sessionID string, count int) *Store {
	t.Helper()
	database, _ := openTestStore(t)
	entries := make([]Entry, count)
	for i := range entries {
		entries[i] = message(fmt.Sprintf("m%d", i+1), int64(i+1), "A conversation message")
	}
	apply(t, database, sessionID, entries...)
	return database
}

func openTestStore(t testing.TB) (*Store, string) {
	t.Helper()
	path := Path(filepath.Join(t.TempDir(), "compozy.db"))
	database, err := Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(func() { closeStore(t, database) })
	return database, path
}

func closeStore(t testing.TB, database *Store) {
	t.Helper()
	if err := database.Close(context.Background()); err != nil {
		t.Errorf("Close() error = %v", err)
	}
}

func admitAll() error { return nil }

func indexed(id string, sequence int64) Session {
	return Session{
		ID: id, Generation: 1, Sequence: sequence, Format: testFormat, State: StateReady, CheckedAt: 1,
	}
}

func message(key string, sequence int64, content string) Entry {
	return Entry{
		Key: key, Sequence: sequence, Author: AuthorOperator, OccurredAt: sequence * 1000, Content: content,
	}
}

func apply(t testing.TB, database *Store, sessionID string, entries ...Entry) {
	t.Helper()
	page := Page{Session: indexed(sessionID, entries[len(entries)-1].Sequence), Entries: entries}
	if err := database.ApplyPage(t.Context(), page, admitAll); err != nil {
		t.Fatalf("ApplyPage() error = %v", err)
	}
}

func assertMatches(t *testing.T, database *Store, messages, targets map[string]int) {
	t.Helper()
	for table, terms := range map[string]map[string]int{"messages_fts": messages, "tool_targets_fts": targets} {
		for term, want := range terms {
			if got := countMatches(t, database, table, term); got != want {
				t.Errorf("%s matches of %q = %d, want %d", table, term, got, want)
			}
		}
	}
	for table, source := range map[string]string{
		"messages_fts_docsize": "messages", "tool_targets_fts_docsize": "tool_targets",
	} {
		got := countRows(t, database, "SELECT COUNT(*) FROM "+table)
		if want := countRows(t, database, "SELECT COUNT(*) FROM "+source); got != want {
			t.Errorf("%s has %d rows, want %d as in %s", table, got, want, source)
		}
	}
}

// indexCandidates asks only the full-text index, which knows each match before it applies the limit.
func indexCandidates(t *testing.T, database *Store, query *TextQuery) (ids []int64, more bool) {
	t.Helper()
	sessions, err := jsonList(query.SessionIDs)
	if err != nil {
		t.Fatal(err)
	}
	authors, err := jsonList(query.Authors)
	if err != nil {
		t.Fatal(err)
	}
	from, before := query.Period.bounds()
	err = readRows(t.Context(), database.readDB, `SELECT id FROM messages
WHERE id IN (SELECT rowid FROM messages_fts WHERE messages_fts MATCH ?)
	AND session_id IN (SELECT value FROM json_each(?)) AND author IN (SELECT value FROM json_each(?))
	AND occurred_at >= ? AND occurred_at < ?
ORDER BY occurred_at DESC, id DESC`,
		[]any{matchExpression(query.Phrases, " AND "), sessions, authors, from, before},
		func(rows *sql.Rows) error {
			var id int64
			err := rows.Scan(&id)
			ids = append(ids, id)
			return err
		})
	if err != nil {
		t.Fatal(err)
	}
	return ids[:min(query.Limit, len(ids))], len(ids) > query.Limit
}

func countMatches(t *testing.T, database *Store, table, term string) int {
	t.Helper()
	return countRows(t, database,
		"SELECT COUNT(*) FROM "+table+" WHERE "+table+" MATCH ?", `"`+searchtext.MatchKey(term)+`"`)
}

func countRows(t *testing.T, database *Store, query string, args ...any) int {
	t.Helper()
	var count int
	if err := database.readDB.QueryRowContext(t.Context(), query, args...).Scan(&count); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	return count
}

func filesContain(t *testing.T, path, text string) bool {
	t.Helper()
	for _, suffix := range fileSuffixes {
		contents, err := os.ReadFile(path + suffix)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(contents), text) {
			return true
		}
	}
	return false
}

func TestSearchPageWrites(t *testing.T) {
	t.Parallel()
	t.Run("Should add one segment per index for two hundred entries", func(t *testing.T) {
		t.Parallel()
		database, _ := openTestStore(t)
		tables := []string{"messages_fts", "tool_targets_fts"}
		before := map[string]int{}
		for _, table := range tables {
			before[table] = ftsSegments(t, database, table)
		}
		entries := make([]Entry, 200)
		for i := range entries {
			key := fmt.Sprintf("entry-%03d", i)
			entries[i] = message(key, int64(i+1), "content "+key)
			entries[i].Uses = []ToolUse{{Kind: TargetFile, Action: "read", Target: "source/" + key + ".go", Uses: 1}}
		}
		apply(t, database, "session", entries...)
		for _, table := range tables {
			if delta := ftsSegments(t, database, table) - before[table]; delta != 1 {
				t.Fatalf("%s gained %d segments, want 1", table, delta)
			}
		}
		assertMatches(t, database, map[string]int{"content": 200}, map[string]int{"source": 200})
		checkSearchIndexes(t, database)
		entries[0].Content = "revised content"
		entries[0].Uses[0].Target = "revised.go"
		apply(t, database, "session", entries[0])
		checkSearchIndexes(t, database)
		entries[0].Content = ""
		entries[1].Uses = nil
		apply(t, database, "session", entries[:2]...)
		checkSearchIndexes(t, database)
		assertMatches(t, database, map[string]int{"revised": 0}, map[string]int{"revised": 1, "source": 198})
		if err := database.ApplyPage(
			t.Context(),
			Page{Session: indexed("session", 0), Reset: true},
			admitAll,
		); err != nil {
			t.Fatal(err)
		}
		checkSearchIndexes(t, database)
		assertMatches(t, database, map[string]int{"content": 0}, map[string]int{"source": 0, "revised": 0})
	})

	t.Run("Should match individual row writes across replacements and resets", func(t *testing.T) {
		t.Parallel()
		batch, _ := openTestStore(t)
		rows, _ := openTestStore(t)
		entry := func(key string, seq int64, content, target string) Entry {
			e := message(key, seq, content)
			e.SenderTitle = "sender " + key
			if target != "" {
				e.Uses = []ToolUse{{Kind: TargetFile, Action: "read", Target: target, Uses: seq%3 + 1}}
			}
			return e
		}
		pages := [][]Entry{
			{entry("a", 1, "first", "alpha"), entry("b", 2, "second", "alpha")},
			{entry("a", 1, "replaced", "beta"), entry("b", 2, "", "")},
			{entry("a", 1, "duplicate", "alpha"), entry("a", 1, "", "beta")},
			{entry("c", 3, "moved", "gamma"), entry("c", 4, "different sequence", "delta")},
			{entry("d", 3, "different key", "alpha"), entry("e", 3, "", "beta")},
			{entry("c", 4, "", ""), entry("d", 3, "", "")},
		}
		for n := range 6 {
			var page []Entry
			for i := range 25 {
				seq := int64((i*7+n*3)%19 + 1)
				content := fmt.Sprintf("message %d %d", n, i)
				target := fmt.Sprintf("target-%d", (n+i)%4)
				if i%5 == 0 {
					content = ""
				}
				if i%6 == 0 {
					target = ""
				}
				page = append(page, entry(fmt.Sprintf("row-%02d", seq), seq, content, target))
			}
			pages = append(pages, page)
		}
		for i, entries := range pages {
			page := Page{Session: indexed("session", int64(i+1)), Reset: i == 6 || i == 10, Entries: entries}
			if err := batch.ApplyPage(t.Context(), page, admitAll); err != nil {
				t.Fatalf("page %d: %v", i, err)
			}
			writeReferenceRows(t, rows, page)
			compareIndexRows(t, batch, rows)
			checkSearchIndexes(t, batch)
		}
	})

	t.Run("Should roll back progress, messages and uses on initial and replacement refusals", func(t *testing.T) {
		t.Parallel()
		database, _ := openTestStore(t)
		baseline, _ := openTestStore(t)
		refused := errors.New("refused")
		old := message("old", 1, "original")
		old.Uses = []ToolUse{{Kind: TargetFile, Action: "read", Target: "original.go", Uses: 3}}
		fresh := message("new", 2, "replacement")
		fresh.Uses = []ToolUse{{Kind: TargetFile, Action: "read", Target: "replacement.go", Uses: 2}}
		for _, initial := range []bool{true, false} {
			if !initial {
				apply(t, database, "session", old)
				apply(t, baseline, "session", old)
			}
			page := Page{Session: indexed("session", 2), Reset: !initial, Entries: []Entry{fresh}}
			if err := database.ApplyPage(t.Context(), page, func() error { return refused }); !errors.Is(err, refused) {
				t.Fatalf("refusal = %v", err)
			}
			compareIndexRows(t, database, baseline)
			assertMatches(t, database, map[string]int{"replacement": 0}, map[string]int{"replacement": 0})
			checkSearchIndexes(t, database)
		}
	})
}

// writeReferenceRows applies the previous key and sequence rules one entry at a time.
// The reference does not use the page encoder or any of the bulk statements.
func writeReferenceRows(t *testing.T, database *Store, page Page) {
	t.Helper()
	ctx := t.Context()
	sessionID := page.Session.ID
	if err := database.ApplyPage(ctx, Page{Session: page.Session, Reset: page.Reset}, admitAll); err != nil {
		t.Fatal(err)
	}
	tx, err := database.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	write := func(query string, args ...any) {
		t.Helper()
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, e := range page.Entries {
		if e.Content == "" {
			write("DELETE FROM messages WHERE session_id = ? AND entry_key = ?", sessionID, e.Key)
		} else {
			write(`INSERT INTO messages (session_id, entry_key, sequence, author, occurred_at, content, sender_title)
				VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT (session_id, entry_key) DO UPDATE SET
				sequence = excluded.sequence, author = excluded.author, occurred_at = excluded.occurred_at,
				content = excluded.content, sender_title = excluded.sender_title`,
				sessionID, e.Key, e.Sequence, e.Author, e.OccurredAt, e.Content, e.SenderTitle)
		}
		write("DELETE FROM tool_target_uses WHERE session_id = ? AND sequence = ?", sessionID, e.Sequence)
		for _, use := range e.Uses {
			var id int64
			if err := tx.QueryRowContext(ctx, `INSERT INTO tool_targets
				(session_id, kind, action, target, uses, last_sequence, last_at) VALUES (?, ?, ?, ?, 0, 0, 0)
				ON CONFLICT (session_id, action, target) DO UPDATE SET kind = excluded.kind RETURNING id`,
				sessionID, use.Kind, use.Action, use.Target).Scan(&id); err != nil {
				t.Fatal(err)
			}
			write(`INSERT INTO tool_target_uses (target_id, session_id, sequence, uses, used_at)
				VALUES (?, ?, ?, ?, ?)`, id, sessionID, e.Sequence, use.Uses, e.OccurredAt)
		}
		write(`UPDATE tool_targets SET (uses, last_sequence, last_at) =
			(SELECT COALESCE(SUM(uses), 0), COALESCE(MAX(sequence), 0), COALESCE(MAX(used_at), 0)
			 FROM tool_target_uses WHERE target_id = tool_targets.id) WHERE session_id = ?`, sessionID)
		write("DELETE FROM tool_targets WHERE session_id = ? AND uses = 0", sessionID)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func compareIndexRows(t *testing.T, left, right *Store) {
	t.Helper()
	read := func(database *Store) ([]Session, []Message, []ToolTarget) {
		t.Helper()
		sessions, err := database.Sessions(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		messages, err := database.Messages(t.Context(), "session")
		if err != nil {
			t.Fatal(err)
		}
		targets, err := database.ToolTargets(t.Context(), "session")
		if err != nil {
			t.Fatal(err)
		}
		return sessions, messages, targets
	}
	sessions, messages, targets := read(left)
	wantSessions, wantMessages, wantTargets := read(right)
	if !slices.Equal(sessions, wantSessions) || !slices.Equal(messages, wantMessages) ||
		!slices.Equal(targets, wantTargets) {
		t.Fatalf("page = %+v, %+v, %+v, want %+v, %+v, %+v", sessions, messages, targets,
			wantSessions, wantMessages, wantTargets)
	}
	uses := func(database *Store) []pageUse {
		t.Helper()
		var result []pageUse
		err := readRows(t.Context(), database.readDB, `SELECT t.kind, t.action, t.target, u.uses, u.sequence, u.used_at
			FROM tool_target_uses AS u JOIN tool_targets AS t ON u.target_id = t.id
			WHERE u.session_id = 'session' ORDER BY u.sequence, t.action, t.target`, nil, func(rows *sql.Rows) error {
			var use pageUse
			if err := rows.Scan(
				&use.Kind,
				&use.Action,
				&use.Target,
				&use.Uses,
				&use.Sequence,
				&use.UsedAt,
			); err != nil {
				return err
			}
			result = append(result, use)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	if got, want := uses(left), uses(right); !slices.Equal(got, want) {
		t.Fatalf("entry uses = %+v, want %+v", got, want)
	}
}

func ftsSegments(t *testing.T, database *Store, table string) int {
	t.Helper()
	var record []byte
	if err := database.readDB.QueryRowContext(t.Context(), "SELECT block FROM "+table+"_data WHERE id=10").
		Scan(&record); err != nil {
		t.Fatal(err)
	}
	if len(record) < 6 {
		t.Fatalf("%s: short FTS5 structure record %x", table, record)
	}
	// Skip the cookie and optional V2 marker before the level and segment counts.
	record = record[4:]
	if len(record) >= 4 && string(record[:4]) == "\xff\x00\x00\x01" {
		record = record[4:]
	}
	count := func() int {
		t.Helper()
		n := 0
		for len(record) > 0 {
			b := record[0]
			record = record[1:]
			n = n<<7 | int(b&127)
			if b < 128 {
				return n
			}
		}
		t.Fatalf("%s: incomplete FTS5 count", table)
		return 0
	}
	count()
	return count()
}

func checkSearchIndexes(t *testing.T, database *Store) {
	t.Helper()
	for _, query := range []string{
		"INSERT INTO messages_fts(messages_fts, rank) VALUES ('integrity-check', 1)",
		"INSERT INTO tool_targets_fts(tool_targets_fts, rank) VALUES ('integrity-check', 1)",
	} {
		if _, err := database.db.ExecContext(t.Context(), query); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
}

func TestSearchDatabaseMemory(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should rebuild from files and recall only related active notes outside the startup snapshot",
		func(t *testing.T) {
			t.Parallel()
			db, _ := openTestStore(t)
			ctx := t.Context()
			scope := MemoryScope{ProfileID: "profile", Origin: "user", Agent: "triage"}
			other := scope
			other.ProfileID = "other"
			if _, err := db.SyncMemory(ctx, other, []MemoryNote{{Digest: "other", Text: "pnpm secrets"}}); err != nil {
				t.Fatal(err)
			}
			notes := []MemoryNote{
				{Digest: "startup", Text: "pnpm in startup"},
				{Digest: "archive", Text: "archived pnpm", Archived: true},
				{Digest: "rule", Text: "pnpm rule", Rule: true},
				{Digest: "one", Text: "pnpm one"},
				{Digest: "two", Text: "pnpm two"},
				{Digest: "three", Text: "pnpm three"},
				{Digest: "four", Text: "pnpm four"},
				{Digest: "reviewer", Text: "Ana will be the reviewer"},
				{Digest: "review", Text: "Vou explicar quando a revisão foi concluída"},
				{
					Digest: "dated",
					Text:   "- 2026-12-01 · Global · Use the report, not the logs. Não mais. · until 2027-01-01",
				},
			}
			find := func(query string, recall bool) []MemoryNote {
				t.Helper()
				got, err := db.FindMemory(ctx, scope, notes, query, recall, map[string]bool{"startup": true})
				if err != nil {
					t.Fatal(err)
				}
				return got
			}
			if ready, err := db.MemoryReady(ctx, scope, notes); err != nil || ready {
				t.Fatalf("cold index readiness = %v, %v", ready, err)
			}
			if got := find("pnpm", true); len(got) != 0 {
				t.Fatalf("cold recall = %v", got)
			}
			if ready, err := db.MemoryReady(ctx, scope, notes); err != nil || !ready {
				t.Fatalf("rebuilt index readiness = %v, %v", ready, err)
			}
			if got := find(
				"pnpm",
				true,
			); len(got) != 3 || got[0].Digest != "one" || got[1].Digest != "two" ||
				got[2].Digest != "three" {
				t.Fatalf("recall = %v", got)
			}
			for _, query := range []string{"When will the build finish?", "Quando foi o deploy?", "Vou publicar o site"} {
				if got := find(query, true); len(got) != 0 {
					t.Fatalf("unrelated recall %q = %v", query, got)
				}
			}
			if got := find("Who will be the reviewer?", true); len(got) != 1 || got[0].Digest != "reviewer" {
				t.Fatalf("single topic recall = %v", got)
			}
			if got := find("will", false); len(got) != 1 || got[0].Digest != "reviewer" {
				t.Fatalf("explicit search for a common word = %v", got)
			}
			if got := find("weather", true); len(got) != 0 {
				t.Fatalf("unrelated = %v", got)
			}
			for _, query := range []string{"Why is the build not passing?", "port", "global", "2026", "2027", "Não há mais nada"} {
				if got := find(query, true); len(got) != 0 {
					t.Fatalf("recall %q = %v", query, got)
				}
			}
			if got := find("report", true); len(got) != 1 || got[0].Digest != "dated" {
				t.Fatalf("report recall = %v", got)
			}
			if got := find("port", false); len(got) != 1 || got[0].Digest != "dated" {
				t.Fatalf("explicit partial search = %v", got)
			}
			if got := find("secrets", false); len(got) != 0 {
				t.Fatalf("other profile = %v", got)
			}
			if got := find("archived", false); len(got) != 1 || !got[0].Archived {
				t.Fatalf("archive = %v", got)
			}
			notes = []MemoryNote{
				{Digest: "first", Text: "pnpm " + strings.Repeat("ó", 745)},
				{Digest: "second", Text: "pnpm " + strings.Repeat("ó", 744)},
				{Digest: "third", Text: "pnpm"},
			}
			if got := find("pnpm", true); len(got) != 0 {
				t.Fatalf("stale recall = %v", got)
			}
			if got := find("pnpm", true); len(got) != 2 || got[1].Digest != "second" {
				t.Fatalf("budget = %v", got)
			}
			if err := db.DeleteProfileMemoryNotes(ctx, scope.ProfileID); err != nil {
				t.Error(err)
			}
			profiles, err := db.IndexedMemoryProfiles(ctx)
			if err != nil || len(profiles) != 1 || profiles[0] != other.ProfileID {
				t.Errorf("indexed profiles=%v err=%v", profiles, err)
			}
		},
	)
}
