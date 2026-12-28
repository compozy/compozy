package swarm

import (
	"database/sql"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

func messageFixture(t *testing.T, members ...string) (call, string, *testHost) {
	t.Helper()
	p, c, host := newTestSwarm(t)
	id := startTestSwarm(t, p, c).SwarmID
	for _, name := range members {
		applySQL(t, c.db, `INSERT INTO members (swarm_id, name, kind, state, session_id)
			VALUES (?, ?, 'member', 'live', ?)`, id, name, "sess-"+name)
	}
	return c, id, host
}

func memberCall(c call, name string) call {
	c.caller = sdk.ToolCaller{Kind: callerSession, SessionID: "sess-" + name}
	c.invocation = "invoke-" + name
	return c
}

func requirePost(t *testing.T, c call, in postInput) postResult {
	t.Helper()
	result, err := post(t.Context(), c, in)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestPost(t *testing.T) {
	t.Parallel()
	t.Run("Should append concurrent messages without gaps", testConcurrentAppend)
	t.Run("Should replay the original message number without appending or dispatching again", testPostReplay)
	t.Run("Should validate input and take authorship from the daemon caller", testPostValidation)
	t.Run("Should refill a participant's post budget after two seconds", testPostRate)
	t.Run("Should cap newly reserved wakes for members and exempt the operator", testWakeLimit)
	t.Run("Should post as the selected member and keep the operator as its reporter [IT-006]", testPostAsMember)
	t.Run("Should store the panel as the source of a composer message, also after a retry [IT-006]", testPanelPost)
}

func testConcurrentAppend(t *testing.T) {
	t.Parallel()
	c, id, _ := messageFixture(t)
	offset := number(t, c.db, "SELECT MAX(seq) FROM messages")
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			err := c.db.write(t.Context(), func(tx *sql.Tx) error {
				_, err := appendMessage(t.Context(), tx, id, messageDraft{
					author: roleLead, role: roleLead, kind: kindNote, body: fmt.Sprint(i),
				})
				return err
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if count := number(
		t,
		c.db,
		"SELECT COUNT(*) FROM messages WHERE seq BETWEEN ? AND ?",
		offset+1,
		offset+50,
	); count != 50 {
		t.Fatalf("consecutive messages = %d, want 50", count)
	}
}

func testPostReplay(t *testing.T) {
	t.Parallel()
	c, _, host := messageFixture(t, "api")
	in := postInput{Text: "@api Check the result", RequestID: "p1"}
	first, second := requirePost(t, c, in), requirePost(t, c, in)
	if first.Seq != second.Seq || len(host.prompts) != 1 ||
		number(t, c.db, "SELECT COUNT(*) FROM messages WHERE kind = 'note'") != 1 {
		t.Fatalf("first = %#v, replay = %#v, prompts = %d", first, second, len(host.prompts))
	}
}

func testPostValidation(t *testing.T) {
	t.Parallel()
	c, id, _ := messageFixture(t)
	var in postInput
	if err := jsonv2.Unmarshal([]byte(`{"text":"Hello","author":"operator","request_id":"p1"}`), &in); err != nil {
		t.Fatal(err)
	}
	first := requirePost(t, c, in)
	page, err := read(t.Context(), c, readInput{Seq: new(first.Seq)})
	if err != nil || len(page.Messages) != 1 || page.Messages[0].Author != (messageAuthor{roleLead, roleLead}) {
		t.Fatalf("read stored author = %#v, %v", page, err)
	}
	operator := operatorCall(c, "sess-lead")
	cases := []struct {
		name, code, detail string
		call               call
		input              postInput
	}{
		{"Should reject an unknown kind [UT-005]", "invalid_input", `"field":"kind"`, c,
			postInput{RequestID: "kind", Text: "Hello", Kind: "gossip"}},
		{"Should reject a long headline [UT-005]", "too_large", `"actual":121`, c,
			postInput{RequestID: "headline", Text: "Hello", Headline: strings.Repeat("é", maxHeadline+1)}},
		{"Should reject a headline of two lines [UT-005]", "invalid_input", `"field":"headline"`, c,
			postInput{RequestID: "lines", Text: "Hello", Headline: "One\nTwo"}},
		{"Should reject as_member without a member [UT-005]", "invalid_input", `"field":"as_member"`, operator,
			postInput{RequestID: "member", Text: "Hello", AsMember: true}},
		{"Should reject via from an agent [IT-006]", "invalid_input", `"field":"via"`, c,
			postInput{RequestID: "via", Text: "Hello", Via: viaPanel}},
		{"Should reject a reply to a missing message", "invalid_input", `"field":"reply_to"`, c,
			postInput{RequestID: "reply", Text: "Hello", ReplyTo: new(999)}},
		{"Should reject empty text", "invalid_input", `"field":"text"`, c, postInput{RequestID: "empty"}},
		{"Should enforce byte size", "too_large", `"limit":32768`, c,
			postInput{RequestID: "large", Text: strings.Repeat("x", maxMessageBytes+1)}},
		{"Should reject an outsider", "not_a_participant", "", memberCall(c, "outsider"), in},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := post(t.Context(), tc.call, tc.input)
			wantCode(t, err, tc.code)
			if rpc, ok := err.(*sdk.RPCError); !ok || !strings.Contains(string(rpc.Data), tc.detail) {
				t.Fatalf("error = %v, want details %q", err, tc.detail)
			}
		})
	}
	t.Run("Should reject writes after finish", func(t *testing.T) {
		t.Parallel()
		finished, finishedID, _ := messageFixture(t)
		applySQL(t, finished.db, "UPDATE swarms SET state = 'finished' WHERE id = ?", finishedID)
		_, err := post(t.Context(), finished, postInput{SwarmID: id, Text: "later", RequestID: "later"})
		// A participant always resolves its own swarm.
		wantCode(t, err, "invalid_input")
		_, err = post(t.Context(), finished, postInput{Text: "later", RequestID: "later"})
		wantCode(t, err, codeSwarmState)
	})
}

func testPostRate(t *testing.T) {
	t.Parallel()
	c, _, _ := messageFixture(t)
	at := time.Unix(1000, 0)
	send := func(i int, at time.Time) error {
		_, _, err := sendMessage(t.Context(), c, "", messageDraft{
			kind: kindNote, body: "progress", requestID: fmt.Sprint(i),
		}, at)
		return err
	}
	for i := range 20 {
		if err := send(i, at); err != nil {
			t.Fatalf("post %d: %v", i, err)
		}
	}
	err := send(20, at)
	wantCode(t, err, "rate_limited")
	if rpc, ok := err.(*sdk.RPCError); !ok || !strings.Contains(string(rpc.Data), `"retry_after_ms":2000`) {
		t.Fatalf("want retry time, got %v", err)
	}
	if err := send(20, at.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
}

func testWakeLimit(t *testing.T) {
	t.Parallel()
	names := []string{"sender"}
	var mentions []string
	for i := range 20 {
		name := fmt.Sprintf("m%d", i)
		names = append(names, name)
		mentions = append(mentions, "@"+name)
	}
	c, id, _ := messageFixture(t, names...)
	in := postInput{Text: strings.Join(mentions, " "), RequestID: "batch"}
	got := requirePost(t, memberCall(c, "sender"), in)
	if len(got.Woken) != 16 || len(got.NotWoken) != 4 || got.NotWoken[0] != (wakeOutcome{"m16", "wake_limit"}) {
		t.Fatalf("member result = %#v", got)
	}
	for _, name := range names[1:17] {
		if _, err := read(t.Context(), memberCall(c, name), readInput{}); err != nil {
			t.Fatal(err)
		}
	}
	c.caller, c.invocation = sdk.ToolCaller{Kind: "human"}, "operator-invocation"
	in.SwarmID = id
	got = requirePost(t, c, in)
	if len(got.Woken) != 20 || len(got.NotWoken) != 0 || number(t, c.db, "SELECT COUNT(*) FROM outbox") != 36 {
		t.Fatalf("operator result = %#v", got)
	}
}

func TestMessageReferences(t *testing.T) {
	t.Parallel()
	roster := []wakeTarget{
		{name: roleLead, state: stateLive},
		{name: "api", state: stateLive, group: "ui"},
		{name: "pages", state: stateLive, group: "ui"},
		{name: "old", state: stateRetired, group: "ui"},
	}
	member := actor{role: roleMember, name: "api"}
	cases := []struct {
		name, text string
		author     actor
		want       []string
		cites      []int
		warn       int
	}{
		{name: "Should resolve a member", text: "@api", want: []string{"api"}},
		{name: "Should expand a group in roster order", text: "@ui", want: []string{"api", "pages"}},
		{name: "Should expand all from the lead", text: "@all", author: actor{role: roleLead, name: roleLead},
			want: []string{"api", "pages"}},
		{name: "Should expand all from the operator", text: "@all", author: actor{role: roleOperator},
			want: []string{roleLead, "api", "pages"}},
		{name: "Should warn when a member uses all", text: "@all", author: member, warn: 1},
		{name: "Should warn once for an unknown name", text: "@ghost @ghost", warn: 1},
		{name: "Should ignore a self mention and email", text: "@api pages@api.co", author: member},
		{name: "Should keep unique numeric citations", text: "See #5 and #12 or #5", cites: []int{5, 12}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := parseReferences(tc.text, tc.author, roster, false)
			var names []string
			for _, m := range got.targets {
				names = append(names, m.name)
			}
			if !slices.Equal(names, tc.want) || !slices.Equal(got.cites, tc.cites) || len(got.warnings) != tc.warn {
				t.Fatalf("references = %#v, names = %v", got, names)
			}
		})
	}
}

func TestReadAndDone(t *testing.T) {
	t.Parallel()
	t.Run("Should retain deprecated read and post arguments for the compatibility release", func(t *testing.T) {
		t.Parallel()
		c, _, _ := messageFixture(t)
		var input postInput
		if err := json.Unmarshal(
			[]byte(`{"text":"Legacy note","request_id":"legacy","legacy_field":true}`),
			&input,
		); err != nil {
			t.Fatal(err)
		}
		posted := requirePost(t, c, input)
		if len(posted.Warnings) != 1 {
			t.Fatalf("post did not report its deprecated argument: %+v", posted)
		}
		got, err := read(t.Context(), c, readInput{Limit: new(150)})
		if err != nil || got.Limit != maxReadLimit || len(got.Warnings) != 1 {
			t.Fatalf("compatibility page = %+v, %v", got, err)
		}
	})
	t.Run("Should page, filter and keep a single-message lookup out of the cursor", testFeedRead)
	t.Run("Should allow a named nonparticipant read without a cursor", testNonparticipantRead)
	t.Run("Should include the wire envelope in the read budget [UT-018]", testReadWireLimit)
	t.Run("Should return the sequence of an oversize historical message and continue paging", testReadOversizeMessage)
	t.Run("Should replace the done report and reopen the assignment on a lead mention", testDoneReport)
	t.Run("Should take done checkout facts from the Host API", testDoneWorktree)
	t.Run("Should shorten only messages that do not concern the reader", testFocusedRead)
	t.Run("Should name unread messages that address the author of a report", testReportUnreadMentions)
	t.Run("Should record a report from the CLI as the selected member", testSelectedMemberReport)
	t.Run("Should filter highlights without a loss of the messages between them [IT-019]", testHighlightsRead)
}

func testReadOversizeMessage(t *testing.T) {
	t.Parallel()
	c, id, _ := messageFixture(t, "api")
	applySQL(
		t,
		c.db,
		`UPDATE messages SET text = ? WHERE swarm_id = ? AND seq = 1`,
		strings.Repeat("界", maxReadBytes/2),
		id,
	)
	second := requirePost(t, c, postInput{Text: "Following message", RequestID: "following"})
	member := memberCall(c, "api")
	page, err := read(t.Context(), member, readInput{Limit: new(1)})
	if err != nil || len(page.Messages) != 1 || !page.Messages[0].Truncated || page.Messages[0].Seq != 1 || !page.More {
		t.Fatalf("oversize history page = %#v, %v", page, err)
	}
	following, err := read(t.Context(), member, readInput{After: &page.Messages[0].Seq})
	if err != nil || len(following.Messages) != 1 || following.Messages[0].Seq != second.Seq {
		t.Fatalf("following page = %#v, %v", following, err)
	}
}

func testFeedRead(t *testing.T) {
	t.Parallel()
	c, id, _ := messageFixture(t, "api")
	applySQL(t, c.db, `WITH RECURSIVE n(i) AS (SELECT 2 UNION ALL SELECT i+1 FROM n WHERE i<125)
		INSERT INTO messages(swarm_id,seq,author_name,author_kind,kind,text)
		SELECT ?,i,'lead','lead','note', CASE WHEN i>30 THEN ? ELSE 'small' END FROM n`,
		id, strings.Repeat("x", maxMessageBytes))
	api := memberCall(c, "api")
	page, err := read(t.Context(), api, readInput{})
	if err != nil || len(page.Messages) != 20 || *page.ReadSeq != 20 || !page.More {
		t.Fatalf("default = %#v, %v", page, err)
	}
	page, err = read(t.Context(), api, readInput{Limit: new(500), Author: roleLead, Advance: new(false)})
	if err != nil || page.Limit != 100 || len(page.Messages) != 17 || *page.ReadSeq != 20 || !page.More {
		t.Fatalf("bounded filtered page has %d messages and %+v, %v", len(page.Messages), page.ReadSeq, err)
	}
	page, err = read(t.Context(), api, readInput{Seq: new(5)})
	if err != nil || len(page.Messages) != 1 || page.Messages[0].Seq != 5 || *page.ReadSeq != 20 {
		t.Fatalf("single message = %#v, %v", page, err)
	}
	_, err = read(t.Context(), api, readInput{Seq: new(9999)})
	wantCode(t, err, "message_not_found")
}

func testNonparticipantRead(t *testing.T) {
	t.Parallel()
	c, id, _ := messageFixture(t, "api")
	requirePost(t, c, postInput{Text: "@api hello", RequestID: "notify-api"})
	other := memberCall(c, "api")
	applySQL(t, c.db, `INSERT INTO swarms (id, workspace_id, lead_session_id, objective, title, state, request_id,
		limit_live_members, helpers_enabled, stall_minutes)
		VALUES ('sw_other', ?, 'sess-other', 'Other', 'Other', 'open', 'other', 4, 1, 5)`, c.workspace)
	foreign, err := read(t.Context(), other, readInput{SwarmID: "sw_other", Advance: new(true)})
	if err != nil || foreign.ReadSeq != nil {
		t.Fatalf("participant read of another swarm = %#v, %v", foreign, err)
	}
	_, err = post(t.Context(), other, postInput{SwarmID: "sw_other", Text: "Hello", RequestID: "foreign"})
	wantCode(t, err, "invalid_input")
	outside := memberCall(c, "outsider")
	_, err = read(t.Context(), outside, readInput{})
	wantCode(t, err, "invalid_input")
	result, err := read(t.Context(), outside, readInput{SwarmID: id, Advance: new(true)})
	if err != nil || len(result.Messages) != 2 || result.ReadSeq != nil ||
		number(t, c.db, "SELECT COUNT(*) FROM members WHERE outstanding_wake_id IS NOT NULL AND read_seq = 0") != 1 {
		t.Fatalf("outsider page = %#v, %v", result, err)
	}
}

func testReadWireLimit(t *testing.T) {
	t.Parallel()
	c, id, _ := messageFixture(t, "api")
	applySQL(t, c.db, "DELETE FROM messages WHERE swarm_id = ?", id)
	applySQL(t, c.db, `WITH RECURSIVE n(i) AS (VALUES (1) UNION ALL SELECT i+1 FROM n WHERE i<8)
		INSERT INTO messages(swarm_id, seq, author_name, author_kind, kind, text)
		SELECT ?, i, 'lead', 'lead', 'note', ? FROM n`, id, strings.Repeat("x", maxMessageBytes))
	api := memberCall(c, "api")
	for _, want := range []struct {
		first, last, count int
		more               bool
	}{{1, 7, 7, true}, {8, 8, 1, false}} {
		page, err := read(t.Context(), api, readInput{})
		if err != nil || len(page.Messages) != want.count || page.Messages[0].Seq != want.first ||
			page.ReadSeq == nil || *page.ReadSeq != want.last || page.More != want.more {
			t.Fatalf("read page count %d, cursor %v, more %v, err %v", len(page.Messages), page.ReadSeq, page.More, err)
		}
		envelope, err := sdk.StructuredResult(page)
		if err != nil {
			t.Fatal(err)
		}
		wire, err := json.Marshal(envelope)
		if err != nil || len(wire) > maxReadBytes {
			t.Fatalf("encoded read page size = %d, err %v", len(wire), err)
		}
	}
}

func testDoneWorktree(t *testing.T) {
	t.Parallel()
	c, _, host := messageFixture(t, "api")
	applySQL(t, c.db, `UPDATE members SET workspace_mode = 'own', worktree_id = 'wt-api',
		worktree_path = '/api', branch = 'original' WHERE name = 'api'`)
	host.onRequest = func(method sdk.HostAPIMethod, args, result any) (bool, error) {
		if method != sdk.HostAPIMethodWorktreesGet {
			return false, nil
		}
		if params := args.(contracts.WorktreesGetParams); params.WorktreeID != "wt-api" ||
			params.WorkspaceID != c.workspace {
			t.Fatalf("worktree lookup = %#v", params)
		}
		*result.(*contracts.WorktreesGetResult) = contracts.WorktreesGetResult{Branch: "current", Ahead: 2}
		return true, nil
	}
	got, err := done(t.Context(), memberCall(c, "api"), doneInput{Summary: "Finished", RequestID: "done"})
	if err != nil || got.Branch != "current" || got.Ahead == nil || *got.Ahead != 2 ||
		got.Uncommitted == nil || *got.Uncommitted != 0 {
		t.Fatalf("done worktree report = %#v, %v", got.worktreeReport, err)
	}
}

func testDoneReport(t *testing.T) {
	t.Parallel()
	c, id, _ := messageFixture(t, "api")
	headline := func(report *statusResult) string {
		t.Helper()
		index := slices.IndexFunc(report.Members, func(m memberSummary) bool { return m.Name == "api" })
		if index < 0 || report.Members[index].Assignment == nil {
			t.Fatalf("the member has no assignment: %+v", report.Members)
		}
		return report.Members[index].Assignment.Headline
	}
	_, err := done(t.Context(), c, doneInput{Summary: "complete", RequestID: "lead-done"})
	wantCode(t, err, "forbidden")
	api := memberCall(c, "api")
	first, err := done(t.Context(), api, doneInput{Summary: "finished", RequestID: "first"})
	if err != nil || first.Assignment != stateFinished || !slices.Equal(first.Woken, []string{roleLead}) ||
		first.Next == "" {
		t.Fatalf("done = %#v, %v", first, err)
	}
	replay, err := done(t.Context(), api, doneInput{Summary: "finished", RequestID: "first"})
	if err != nil || replay.Seq != first.Seq || replay.Next != first.Next {
		t.Fatalf("done replay = %#v, %v", replay, err)
	}
	second, err := done(t.Context(), api, doneInput{
		Summary: "revised", RequestID: "second", Headline: "Schema ready",
	})
	if err != nil || first.Seq == second.Seq || second.Next == "" ||
		number(t, c.db, "SELECT done_summary_seq FROM members WHERE name = 'api'") != second.Seq {
		t.Fatalf("revised done = %#v, %v", second, err)
	}
	report, err := readStatus(t.Context(), c.db, id)
	if err != nil || report.Assignments.Finished != 1 {
		t.Fatalf("assignments = %#v, %v", report.Assignments, err)
	}
	requirePost(t, c, postInput{Text: "@api Next assignment", RequestID: "follow-up"})
	report, err = readStatus(t.Context(), c.db, id)
	if err != nil || report.Assignments.Finished != 0 || headline(&report) != "" {
		t.Fatalf("reopened assignments = %#v, %v", report.Assignments, err)
	}
	// The report of a member that left counts again.
	applySQL(t, c.db, "UPDATE members SET state = 'retired' WHERE swarm_id = ? AND name = 'api'", id)
	report, err = readStatus(t.Context(), c.db, id)
	if err != nil || report.Assignments.Finished != 1 ||
		headline(&report) != "Schema ready" {
		t.Fatalf("assignments after the member left = %#v, %v", report.Assignments, err)
	}
}

func testFocusedRead(t *testing.T) {
	t.Parallel()
	c, _, _ := messageFixture(t, "api", "docs")
	api, docs := memberCall(c, "api"), memberCall(c, "docs")
	if _, err := read(t.Context(), api, readInput{}); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("detail ", 200)
	unrelated := "A rapid check of web-api. " + long
	plain := requirePost(t, docs, postInput{Text: unrelated, RequestID: "plain"})
	cited := requirePost(t, docs, postInput{Text: long, RequestID: "cited"})
	named := requirePost(t, docs, postInput{Text: "The api parser fails. " + long, RequestID: "named"})
	addressed := requirePost(t, c, postInput{
		Text: fmt.Sprintf("@api Apply #%d. %s", cited.Seq, long), RequestID: "addressed",
	})
	page, err := read(t.Context(), api, readInput{View: viewFocus})
	if err != nil || len(page.Messages) != 4 || *page.ReadSeq != addressed.Seq {
		t.Fatalf("focused page = %+v, %v", page, err)
	}
	for _, message := range page.Messages {
		short := message.Seq == plain.Seq
		if message.Excerpt != short || (len(message.Text) <= focusExcerpt) != short {
			t.Errorf("message #%d (named #%d) excerpt = %t with %d bytes",
				message.Seq, named.Seq, message.Excerpt, len(message.Text))
		}
	}
	full, err := read(t.Context(), api, readInput{View: viewFocus, Seq: new(plain.Seq)})
	if err != nil || len(full.Messages) != 1 || full.Messages[0].Excerpt || full.Messages[0].Text != unrelated {
		t.Fatalf("message by number = %+v, %v", full, err)
	}
	empty, err := read(t.Context(), api, readInput{})
	if err != nil || len(empty.Messages) != 0 || empty.Next == "" {
		t.Fatalf("empty read = %+v, %v", empty, err)
	}
}

func testReportUnreadMentions(t *testing.T) {
	t.Parallel()
	c, id, _ := messageFixture(t, "api")
	api := memberCall(c, "api")
	if _, err := read(t.Context(), api, readInput{}); err != nil {
		t.Fatal(err)
	}
	change := requirePost(t, c, postInput{Text: "@api Use v2 instead", RequestID: "change"})
	note := requirePost(t, api, postInput{Text: "Checkpoint", RequestID: "note"})
	report, err := done(t.Context(), api, doneInput{Summary: "Finished with v1", RequestID: "report"})
	if err != nil || !slices.Equal(note.UnreadMentions, []int{change.Seq}) ||
		!slices.Equal(report.UnreadMentions, []int{change.Seq}) || report.Next == doneNextHint {
		t.Fatalf("note = %+v, report = %+v, %v", note, report, err)
	}
	roster, err := status(t.Context(), c, statusInput{SwarmID: id, Compact: true})
	if err != nil || roster.Objective != nil || len(roster.Members) != 2 ||
		!slices.Equal(roster.Members[1].UnreadMentions, []int{change.Seq}) || roster.Members[1].Unread != 1 ||
		roster.Members[1].LastMessageSeq != int64(report.Seq) {
		t.Fatalf("member delivery state = %+v, %v", roster.Members, err)
	}
	if _, err := read(t.Context(), api, readInput{}); err != nil {
		t.Fatal(err)
	}
	report, err = done(t.Context(), api, doneInput{Summary: "Finished with v2", RequestID: "revised"})
	if err != nil || len(report.UnreadMentions) != 0 || report.Next != doneNextHint {
		t.Fatalf("report after reading = %+v, %v", report, err)
	}
}

func testSelectedMemberReport(t *testing.T) {
	t.Parallel()
	c, _, host := messageFixture(t, "api")
	c.caller, c.subject = sdk.ToolCaller{Kind: callerHuman}, "sess-api"
	report, err := done(t.Context(), c, doneInput{Summary: "Finished", RequestID: "cli"})
	if err != nil || number(t, c.db, "SELECT COUNT(*) FROM messages WHERE seq = ? AND author_name = 'api'",
		report.Seq) != 1 {
		t.Fatalf("CLI report = %+v, %v", report, err)
	}
	page, err := read(t.Context(), c, readInput{Seq: &report.Seq})
	if err != nil || len(page.Messages) != 1 || page.Messages[0].ReportedBy != roleOperator {
		t.Fatalf("CLI report in the feed = %+v, %v", page, err)
	}
	var origin string
	overview, err := status(t.Context(), c, statusInput{})
	for _, member := range overview.Members {
		if member.Name == "api" && member.Assignment != nil {
			origin = member.Assignment.ReportedBy
		}
	}
	if err != nil || origin != roleOperator {
		t.Fatalf("status origin of the CLI report = %q, %v", origin, err)
	}
	// The host has no sender session for this call. The human stop policy of a member still applies.
	if len(host.prompts) != 1 || !host.prompts[0].ExtensionNotice ||
		!slices.Equal(host.prompts[0].RefuseIfStoppedBy, []string{stopActorHuman, callerSession}) {
		t.Fatalf("wake for the CLI report = %+v", host.prompts)
	}
	c.subject = "sess-lead"
	_, err = done(t.Context(), c, doneInput{Summary: "Finished", RequestID: "cli-lead"})
	wantCode(t, err, "forbidden")
}

func operatorCall(c call, session string) call {
	c.caller, c.subject = sdk.ToolCaller{Kind: callerHuman}, session
	c.invocation = "operator-" + session
	return c
}

func testPostAsMember(t *testing.T) {
	t.Parallel()
	c, _, _ := messageFixture(t, "api")
	operator := operatorCall(c, "sess-api")
	posted := requirePost(t, operator, postInput{
		Text:      "@lead The schema is ready.",
		Kind:      kindHandoff,
		Headline:  "Schema ready",
		AsMember:  true,
		RequestID: "handoff",
	})
	plain := requirePost(t, operator, postInput{Text: "Continue", RequestID: "plain"})
	page, err := read(t.Context(), c, readInput{After: new(posted.Seq - 1)})
	if err != nil || len(page.Messages) != 2 {
		t.Fatalf("feed = %+v, %v", page, err)
	}
	handoff := page.Messages[0]
	if handoff.Author != (messageAuthor{"api", roleMember}) || handoff.Kind != kindHandoff ||
		handoff.Headline != "Schema ready" || handoff.ReportedBy != roleOperator || handoff.Via != "" {
		t.Fatalf("handoff as a member = %+v", handoff)
	}
	if got := page.Messages[1]; got.Seq != plain.Seq || got.Author.Kind != roleOperator || got.Via != "" {
		t.Fatalf("CLI post = %+v", got)
	}
}

func testPanelPost(t *testing.T) {
	t.Parallel()
	c, id, _ := messageFixture(t, "api")
	question := requirePost(t, memberCall(c, "api"), postInput{
		Text: "@operator Which port?", Kind: kindQuestion, RequestID: "ask",
	})
	operator := operatorCall(c, "sess-lead")
	source, err := panelRead(t.Context(), operator, panelReadInput{SessionID: "sess-lead"})
	if err != nil {
		t.Fatal(err)
	}
	send := func(composer contracts.PanelBlock, invocation, text string) feedMessage {
		t.Helper()
		if composer.Submit == nil || composer.Submit.Field != fieldText {
			t.Fatalf("composer = %+v", composer)
		}
		arguments := maps.Clone(composer.Submit.Action.Input)
		arguments[fieldText] = panelJSON(composer.Text + text)
		wire, err := json.Marshal(arguments)
		if err != nil {
			t.Fatal(err)
		}
		var in postInput
		if err := json.Unmarshal(wire, &in); err != nil {
			t.Fatal(err)
		}
		caller := operator
		caller.invocation = invocation
		first, retry := requirePost(t, caller, in), requirePost(t, caller, in)
		if first.Seq != retry.Seq {
			t.Fatalf("a retry added message %d after %d", retry.Seq, first.Seq)
		}
		page, err := read(t.Context(), c, readInput{Seq: &first.Seq})
		if err != nil || len(page.Messages) != 1 || page.Messages[0].Via != viaPanel {
			t.Fatalf("message from a composer = %+v, %v", page, err)
		}
		return page.Messages[0]
	}
	needs := findSwarmPanelBlock(source.Tree.Tabs, needsList)
	if needs == nil || len(needs.Groups[0].Rows) != 1 || needs.Groups[0].Rows[0].Code != needQuestion {
		t.Fatalf("open question = %+v", needs)
	}
	answer := send(needs.Groups[0].Rows[0].Detail[0], "answer", "Port 4000")
	if answer.ReplyTo != question.Seq || answer.Text != "@api Port 4000" {
		t.Fatalf("answer = %+v", answer)
	}
	messages := slices.IndexFunc(source.Tree.Tabs, func(tab contracts.PanelTab) bool { return tab.ID == messagesTab })
	send(source.Tree.Tabs[messages].Blocks[1], "composer", "Continue")
	status, err := readStatus(t.Context(), c.db, id)
	if err != nil || len(status.questions) != 0 {
		t.Fatalf("questions after the answer = %+v, %v", status.questions, err)
	}
}

func testHighlightsRead(t *testing.T) {
	t.Parallel()
	for _, advance := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should keep or move the cursor with advance %t", advance), func(t *testing.T) {
			t.Parallel()
			c, _, _ := messageFixture(t, "api")
			api := memberCall(c, "api")
			if _, err := read(t.Context(), api, readInput{}); err != nil {
				t.Fatal(err)
			}
			note := requirePost(t, c, postInput{Text: "@api Use port 4000", RequestID: "note"})
			decision := requirePost(t, c, postInput{Text: "Keep v2", Kind: kindDecision, RequestID: "decision"})
			in := readInput{Highlights: true}
			if advance {
				in.Advance = new(true)
			}
			page, err := read(t.Context(), api, in)
			if err != nil || len(page.Messages) != 1 || page.Messages[0].Seq != decision.Seq {
				t.Fatalf("highlights = %+v, %v", page, err)
			}
			waiting := number(
				t,
				c.db,
				"SELECT COUNT(*) FROM members WHERE name = 'api' AND outstanding_wake_id IS NOT NULL",
			)
			next, err := read(t.Context(), api, readInput{})
			if err != nil {
				t.Fatal(err)
			}
			if advance {
				if waiting != 0 || len(next.Messages) != 0 {
					t.Fatalf("wakes = %d, next page = %+v", waiting, next.Messages)
				}
				return
			}
			if waiting != 1 || len(next.Messages) != 2 || next.Messages[0].Seq != note.Seq {
				t.Fatalf("wakes = %d, next page = %+v", waiting, next.Messages)
			}
		})
	}
}

func TestMessageHeadline(t *testing.T) {
	t.Parallel()
	long := strings.TrimSpace(strings.Repeat("palavra ", 40))
	for _, tc := range []struct{ name, authored, text, want string }{
		{"keep the authored line", "Flush fixed", "Other text.", "Flush fixed"},
		{"read the first sentence below a heading", "", "## Done\n\n**Fixed** the flush. More.", "Fixed the flush."},
		{"cut a long text at a word", "", long, long[:len("palavra ")*15-1]},
		{"name the kind of a code block", "", "```go\nfunc main() {}\n```", "Handoff"},
	} {
		t.Run("Should "+tc.name+" [UT-013]", func(t *testing.T) {
			t.Parallel()
			got := messageHeadline(tc.authored, kindHandoff, tc.text, "en")
			if got != tc.want || len([]rune(got)) > maxHeadline {
				t.Fatalf("headline = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMessageReceipts(t *testing.T) {
	t.Parallel()
	t.Run("Should derive the state from the read and the newest notification [UT-014]", testReceiptStates)
	t.Run("Should follow a message through reads, a pause and a refused attempt [IT-018]", testReceiptJourney)
	t.Run("Should record a read after the swarm finished", testReceiptAfterFinish)
}

func testReceiptAfterFinish(t *testing.T) {
	t.Parallel()
	c, id, _ := messageFixture(t, "api")
	message := requirePost(t, operatorCall(c, "sess-lead"), postInput{Text: "@lead @api Last", RequestID: "last"})
	applySQL(t, c.db, "UPDATE swarms SET state = 'finished', finished_at = '2030-01-01T00:00:00.000Z' WHERE id = ?", id)
	applySQL(t, c.db, "UPDATE members SET state = 'retired' WHERE swarm_id = ?", id)
	unread := messageReceipt{Name: "api", State: receiptNotDelivered}
	requireReceipts(t, c, id, message.Seq, messageReceipt{Name: roleLead, State: receiptNotDelivered}, unread)

	cursor := number(t, c.db, "SELECT read_seq FROM members WHERE swarm_id = ? AND name = 'lead'", id)
	if page, err := read(t.Context(), c, readInput{Seq: &message.Seq}); err != nil || len(page.Messages) != 1 {
		t.Fatalf("read after the end = %+v, %v", page, err)
	}
	requireReceipts(t, c, id, message.Seq, messageReceipt{Name: roleLead, State: receiptRead}, unread)
	if _, err := read(t.Context(), c, readInput{}); err != nil {
		t.Fatal(err)
	}
	if got := number(t, c.db, "SELECT read_seq FROM members WHERE swarm_id = ? AND name = 'lead'", id); got != cursor {
		t.Fatalf("a read after the end moved the cursor from %d to %d", cursor, got)
	}
}

func requireReceipts(t *testing.T, c call, id string, seq int, want ...messageReceipt) {
	t.Helper()
	got, err := readReceipts(t.Context(), c.db, id, []int64{int64(seq)})
	if err != nil || !slices.Equal(got[int64(seq)], want) {
		t.Fatalf("receipts of message %d = %+v, %v, want %+v", seq, got, err, want)
	}
}

func testReceiptStates(t *testing.T) {
	t.Parallel()
	const refuse = "UPDATE outbox SET state = 'refused', last_error = 'session_not_active'"
	for _, tc := range []struct {
		name, state, cause string
		changes            []string
	}{
		{"wait although the read cursor passed the message", receiptWaiting, "",
			[]string{"UPDATE members SET read_seq = 99 WHERE name = 'api'"}},
		{"be read after a refused notification", receiptRead, "",
			[]string{refuse, "UPDATE message_receipts SET read_at = '2026-12-11T13:30:00Z'"}},
		{"wait for resume", receiptWaitingForResume, "", []string{"UPDATE outbox SET state = 'held'"}},
		{"name the cause of a refusal", receiptNotNotified, "session_not_active", []string{refuse}},
		{"report a notification without an answer", receiptNotConfirmed, "", []string{"UPDATE outbox SET state = 'lost'"}},
		{"use a later notification that covers the message", receiptWaiting, "", []string{refuse, `INSERT INTO outbox
			(swarm_id, target_name, first_unread_seq, covered_seq, reason, origin, state, idempotency_key, refuse_human_stop)
			SELECT swarm_id, target_name, first_unread_seq, covered_seq, reason, origin, 'pending', 'retry', refuse_human_stop
			FROM outbox`}},
		{"report a member that left", receiptNotDelivered, "", []string{"UPDATE members SET state = 'retired' WHERE name = 'api'"}},
	} {
		t.Run("Should "+tc.name, func(t *testing.T) {
			t.Parallel()
			c, id, _ := messageFixture(t, "api")
			operator := operatorCall(c, "sess-lead")
			first := requirePost(t, operator, postInput{Text: "@api First", RequestID: "first"})
			second := requirePost(t, operator, postInput{Text: "@api Second", RequestID: "second"})
			for _, change := range tc.changes {
				applySQL(t, c.db, change)
			}
			for _, message := range []postResult{first, second} {
				requireReceipts(t, c, id, message.Seq, messageReceipt{"api", tc.state, tc.cause})
			}
		})
	}
	t.Run("Should have no receipt for a message from before the migration", func(t *testing.T) {
		t.Parallel()
		c, id, _ := messageFixture(t, "api")
		applySQL(t, c.db, `INSERT INTO messages (swarm_id, seq, author_name, author_kind, kind, text, mentions_json)
			VALUES (?, 20, 'operator', 'operator', 'note', '@api Hello', '["api"]')`, id)
		requireReceipts(t, c, id, 20)
	})
}

func testReceiptJourney(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	c, id, host := messageFixture(t, "s1", "s2")
	setReconcileCatalog(t, host, snapshot(id, "sess-lead", roleLead, roleLead, "idle"),
		snapshot(id, "sess-s1", roleMember, "s1", "idle"), snapshot(id, "sess-s2", roleMember, "s2", "idle"))
	operator, s1, s2 := operatorCall(c, "sess-lead"), memberCall(c, "s1"), memberCall(c, "s2")
	waiting := func(name string) messageReceipt { return messageReceipt{Name: name, State: receiptWaiting} }
	seen := func(name string) messageReceipt { return messageReceipt{Name: name, State: receiptRead} }

	first := requirePost(t, operator, postInput{Text: "@s1 First", RequestID: "first"})
	all := requirePost(t, operator, postInput{Text: "@all Second", RequestID: "all"})
	if _, err := read(ctx, s1, readInput{Seq: &all.Seq}); err != nil {
		t.Fatal(err)
	}
	requireReceipts(t, c, id, first.Seq, waiting("s1"))
	requireReceipts(t, c, id, all.Seq, waiting(roleLead), seen("s1"), waiting("s2"))

	last := requirePost(t, c, postInput{Text: "Continue", RequestID: "last"})
	page, err := read(ctx, s1, readInput{Author: roleLead, Advance: new(true)})
	if err != nil || page.ReadSeq == nil || *page.ReadSeq != last.Seq {
		t.Fatalf("filtered read = %+v, %v", page, err)
	}
	requireReceipts(t, c, id, first.Seq, waiting("s1"))
	applySQL(t, c.db, `INSERT INTO members (swarm_id, name, kind, state, session_id)
		VALUES (?, 's3', 'member', 'live', 'sess-s3')`, id)
	requireReceipts(t, c, id, all.Seq, waiting(roleLead), seen("s1"), waiting("s2"))

	if _, err := read(ctx, s2, readInput{}); err != nil {
		t.Fatal(err)
	}
	if _, err := pause(ctx, c, controlInput{}); err != nil {
		t.Fatal(err)
	}
	held := requirePost(t, operator, postInput{Text: "@s2 Later", RequestID: "held"})
	requireReceipts(t, c, id, held.Seq, messageReceipt{Name: "s2", State: receiptWaitingForResume})
	refused := true
	host.onPrompt = func(p contracts.SessionsPromptParams) (contracts.SessionPromptResult, error) {
		if refused && p.SessionID == "sess-s2" {
			return contracts.SessionPromptResult{}, hostFailure("session_not_active", "")
		}
		return contracts.SessionPromptResult{Disposition: "started", TurnID: "turn"}, nil
	}
	if _, err := resume(ctx, c, controlInput{}); err != nil {
		t.Fatal(err)
	}
	requireReceipts(t, c, id, held.Seq, messageReceipt{"s2", receiptNotNotified, "session_not_active"})
	refused = false
	requirePost(t, operator, postInput{Text: "@s2 Again", RequestID: "again"})
	requireReceipts(t, c, id, held.Seq, waiting("s2"))
	if _, err := read(ctx, s2, readInput{}); err != nil {
		t.Fatal(err)
	}
	requireReceipts(t, c, id, held.Seq, seen("s2"))
}
