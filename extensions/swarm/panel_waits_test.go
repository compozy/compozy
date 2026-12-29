package swarm

import (
	"fmt"
	"slices"
	"testing"

	"github.com/compozy/compozy/sdk/go/contracts"
)

func testPanelWaits(t *testing.T) {
	t.Parallel()
	_, c, id, _ := reconciliationFixture(t)
	addLiveReconcileMember(t, c, id)
	applySQL(t, c.db, `INSERT INTO members (swarm_id, name, kind, state, session_id, group_name) VALUES
		(?1,'qa','member','live','sess-qa','checks'), (?1,'docs','member','live','sess-docs','')`, id)
	applySQL(t, c.db, `INSERT INTO swarms (id, workspace_id, lead_session_id, objective, title, state,
		request_id, limit_live_members, helpers_enabled, stall_minutes)
		SELECT 'other', workspace_id, lead_session_id, objective, title, 'finished', 'history', 4, 1, 5
		FROM swarms WHERE id = ?`, id)
	const at = "2026-12-11T13:30:00.000Z"
	applySQL(t, c.db, `INSERT INTO messages (swarm_id, seq, author_kind, author_name, kind, text, time, mentions_json)
		VALUES (?1,10,'member','api','blocked','@docs older',?2,'["lead","docs"]'),
			(?1,11,'member','api','note','Retrying',?2,'[]'),
			(?1,12,'member','api','blocked','@checks verify @qa',?2,'["lead","qa"]'),
			(?1,13,'member','qa','blocked','@api receipt',?2,'["lead","api"]'),
			(?1,14,'member','docs','blocked','@api schema',?2,'["lead","api"]'),
			(?1,15,'lead','lead','note','Continue','2026-12-11T13:32:00.000Z','[]'),
			('other',12,'member','api','blocked','@lead elsewhere',?2,'["lead"]'),
			('other',16,'member','api','blocked','@lead later',?2,'["lead"]')`, id, at)

	edge := func(from, to, ref string) contracts.PanelEdge {
		return contracts.PanelEdge{From: from, To: to, Weight: 1, Since: at, Ref: ref}
	}
	outside := edge("docs", "api", "14")
	status := requireWaitEdges(t, c, id, edge("api", "qa", "12"), edge("qa", "api", "13"), outside)
	if got := stateSentence(status, 0); got != "api and qa wait for each other." {
		t.Fatalf("sentence of a mutual wait = %q", got)
	}
	applySQL(t, c.db, `INSERT INTO messages (swarm_id, seq, author_kind, author_name, kind, text)
		VALUES (?1,16,'member','api','done','Fixed')`, id)
	applySQL(t, c.db, `UPDATE members SET done_summary_seq = 16, assignment_state = 'open'
		WHERE swarm_id = ? AND name = 'api'`, id)
	applySQL(t, c.db, "UPDATE swarms SET state = 'paused' WHERE id = ?", id)
	status = requireWaitEdges(t, c, id, edge("qa", "api", "13"), outside)
	if cycles := waitCycles(status.Members); len(cycles) != 0 {
		t.Fatalf("reopened assignment revived an old cycle: %v", cycles)
	}
	applySQL(t, c.db, `INSERT INTO messages (swarm_id, seq, author_kind, author_name, kind, text)
		VALUES (?,17,'member','qa','note','Continued without the receipt')`, id)
	requireWaitEdges(t, c, id, outside)
	applySQL(t, c.db, "UPDATE swarms SET state = 'finished' WHERE id = ?", id)
	requireWaitEdges(t, c, id)
	applySQL(t, c.db, "UPDATE swarms SET state = 'paused' WHERE id = ?", id)
	applySQL(t, c.db, "UPDATE members SET state = 'retired' WHERE swarm_id = ? AND name = 'api'", id)
	requireWaitEdges(t, c, id, outside)
	applySQL(t, c.db, "UPDATE members SET state = 'retired' WHERE swarm_id = ? AND name = 'docs'", id)
	requireWaitEdges(t, c, id)
}

func requireWaitEdges(t *testing.T, c call, id string, want ...contracts.PanelEdge) *statusResult {
	t.Helper()
	status, err := readStatus(t.Context(), c.db, id)
	if err != nil {
		t.Fatal(err)
	}
	block, shown := waitsBlock(&status, waitsMap)
	if shown != (len(want) > 0) || !slices.Equal(block.Edges, want) {
		t.Fatalf("wait edges = %+v, want %+v", block.Edges, want)
	}
	return &status
}

func TestFeedWaits(t *testing.T) {
	t.Parallel()
	t.Run("Should end only the restarted member wait [UT-013]", testRestartWait)
	t.Run("Should end a wait only by its own event [UT-010]", testActiveWaits)
	t.Run("Should report a cycle only when all its members wait for each other [UT-011]", testWaitCycles)
	t.Run("Should end a question to the operator only by its own event [UT-016]", testOpenQuestions)
}

func waitRoster(names ...string) []memberSummary {
	members := []memberSummary{{Name: roleLead, Kind: roleLead, State: stateLive}}
	for _, name := range names {
		members = append(members, memberSummary{Name: name, Kind: roleMember, State: stateLive})
	}
	return members
}

func memberMessage(author, kind string, mentions ...string) waitMessage {
	return waitMessage{author: author, role: roleMember, kind: kind, mentions: mentions}
}

func numberedMessages(messages []waitMessage) []waitMessage {
	for i := range messages {
		messages[i].seq = i + 1
	}
	return messages
}

func testActiveWaits(t *testing.T) {
	t.Parallel()
	blocked := memberMessage("a", kindBlocked, "b")
	reply := memberMessage("b", kindNote)
	reply.replyTo = 1
	for _, tc := range []struct {
		name     string
		messages []waitMessage
		want     []string
	}{
		{"start at a blocked message", []waitMessage{blocked}, []string{"1 a-b"}},
		{"end at a mention by the target", []waitMessage{blocked, memberMessage("b", kindNote, "a")}, nil},
		{"end at a reply without a mention", []waitMessage{blocked, reply}, nil},
		{"keep both waits after a blocked answer", []waitMessage{blocked, memberMessage("b", kindBlocked, "a")},
			[]string{"1 a-b", "2 b-a"}},
		{"end at a note of the waiting member", []waitMessage{blocked, memberMessage("a", kindNote)}, nil},
		{"stay ended after a report and a new instruction", []waitMessage{
			blocked, memberMessage("a", kindDone, roleLead), {author: roleLead, role: roleLead, kind: kindNote, mentions: []string{"a"}},
		}, nil},
		{"continue after a target message for others", []waitMessage{blocked, memberMessage("b", kindNote, "c")},
			[]string{"1 a-b"}},
		{"end only for the target that answers", []waitMessage{
			memberMessage("a", kindBlocked, "b", "c"), memberMessage("b", kindNote, "a"),
		}, []string{"1 a-c"}},
	} {
		t.Run("Should "+tc.name, func(t *testing.T) {
			t.Parallel()
			var got []string
			for _, edge := range activeWaits(waitRoster("a", "b", "c"), numberedMessages(tc.messages)) {
				got = append(got, fmt.Sprintf("%d %s-%s", edge.Seq, edge.Member, edge.Target))
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("active waits = %v, want %v", got, tc.want)
			}
		})
	}
}

func testWaitCycles(t *testing.T) {
	t.Parallel()
	members := waitRoster("a", "b", "c")
	members[3].Activity = activityWorking
	mutual := []waitMessage{memberMessage("a", kindBlocked, "b"), memberMessage("b", kindBlocked, "a")}
	applyWaits(members, activeWaits(members, numberedMessages(mutual)))
	cycles := waitCycles(members)
	if len(cycles) != 2 || !slices.Equal(cycles["a"], []string{"a", "b"}) ||
		!slices.Equal(cycles["b"], []string{"a", "b"}) {
		t.Fatalf("mutual waits = %v", cycles)
	}
	mutual[0].mentions = []string{"b", "c"}
	applyWaits(members, activeWaits(members, mutual))
	if cycles := waitCycles(members); len(cycles) != 0 {
		t.Fatalf("a wait for a working member is not a cycle: %v", cycles)
	}
}

func testOpenQuestions(t *testing.T) {
	t.Parallel()
	question := memberMessage("a", kindQuestion, roleOperator)
	operator := func(message waitMessage) waitMessage {
		message.author, message.role, message.kind = roleOperator, roleOperator, kindNote
		return message
	}
	ownReply := memberMessage("a", kindNote)
	ownReply.replyTo = 1
	for _, tc := range []struct {
		name     string
		messages []waitMessage
		left     bool
		want     []int
	}{
		{name: "stay open after other messages",
			messages: []waitMessage{question, memberMessage("a", kindNote), memberMessage("b", kindNote, "a")}, want: []int{1}},
		{name: "ignore a question to another member", messages: []waitMessage{memberMessage("a", kindQuestion, "b")}},
		{name: "end at an operator reply", messages: []waitMessage{question, operator(waitMessage{replyTo: 1})}},
		{name: "end at an operator citation", messages: []waitMessage{question, operator(waitMessage{cites: []int{1}})}},
		{name: "end at a mention for the only question",
			messages: []waitMessage{question, operator(waitMessage{mentions: []string{"a"}})}},
		{name: "keep two questions after a plain mention",
			messages: []waitMessage{question, question, operator(waitMessage{mentions: []string{"a"}})}, want: []int{1, 2}},
		{name: "end only the question that a reply names",
			messages: []waitMessage{question, question, operator(waitMessage{replyTo: 2, mentions: []string{"a"}})}, want: []int{1}},
		{name: "end at a later report", messages: []waitMessage{question, memberMessage("a", kindDone, roleLead)}},
		{name: "end at a reply of the author", messages: []waitMessage{question, ownReply}},
		{name: "end when the author leaves", messages: []waitMessage{question}, left: true},
	} {
		t.Run("Should "+tc.name, func(t *testing.T) {
			t.Parallel()
			members := waitRoster("a", "b")
			if tc.left {
				members[1].State = stateRetired
			}
			var got []int
			for _, q := range openQuestions(members, numberedMessages(tc.messages)) {
				got = append(got, q.Seq)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("open questions = %v, want %v", got, tc.want)
			}
		})
	}
	t.Run("Should stay open after a session request ended", func(t *testing.T) {
		t.Parallel()
		c, id, _ := messageFixture(t, "api")
		asked := requirePost(t, memberCall(c, "api"), postInput{
			Text: "@operator Which port?", Kind: kindQuestion, RequestID: "ask",
		})
		status, err := readStatus(t.Context(), c.db, id)
		if err != nil {
			t.Fatal(err)
		}
		waiting := snapshot(id, "sess-api", roleMember, "api", activityWorking)
		waiting.Pending.Questions = 1
		for _, row := range []contracts.AnnotatedSessionSummary{
			waiting, snapshot(id, "sess-api", roleMember, "api", activityWorking),
		} {
			status.applySessionActivity(map[string]contracts.AnnotatedSessionSummary{"sess-api": row})
			if len(status.questions) != 1 || status.questions[0].Seq != asked.Seq {
				t.Fatalf("feed questions with session requests %+v = %+v", row.Pending, status.questions)
			}
		}
	})
}

func testRestartWait(t *testing.T) {
	t.Parallel()
	p, c, _, in := restartFixture(t, checkoutShared)
	applySQL(t, c.db, "UPDATE members SET group_name=''")
	applySQL(t, c.db, "DELETE FROM groups")
	for _, name := range []string{"pages", "peer"} {
		applySQL(
			t,
			c.db,
			"INSERT INTO members(swarm_id,name,kind,state,session_id) SELECT id,?,'member','live',? FROM swarms",
			name,
			"sess-"+name,
		)
	}
	for _, name := range []string{"stream", "peer"} {
		requirePost(
			t,
			memberCall(c, name),
			postInput{Text: "@pages Need the schema", Kind: kindBlocked, RequestID: name},
		)
	}
	before, err := status(t.Context(), c, statusInput{})
	if err != nil || !slices.Contains(before.Members[1].BlockedOn, "pages") {
		t.Fatalf("before = %+v, %v", before.Members, err)
	}
	requireRestart(t, p, c, in)
	after, err := status(t.Context(), c, statusInput{})
	if err != nil || len(after.Members[1].BlockedOn) != 0 || !slices.Contains(after.Members[3].BlockedOn, "pages") {
		t.Fatalf("after = %+v, %v", after.Members, err)
	}
}
