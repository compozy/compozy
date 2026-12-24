package cases

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func graphAttempt(id, kind, agent, session, caller string, minute int) AttemptRecord {
	at := fmt.Sprintf("2026-01-01T01:%02d:00Z", minute)
	return AttemptRecord{
		ID:              id,
		Status:          "completed",
		StartedAt:       at,
		EndedAt:         at,
		Kind:            kind,
		AgentName:       agent,
		SessionID:       session,
		CallerAttemptID: caller,
		ProfileID:       "profile-demo",
		WorkspaceID:     "workspace-demo",
	}
}

func graphSnapshot(attempts ...AttemptRecord) Snapshot {
	return Snapshot{
		Summary: Summary{
			ID: "case-demo", OpenedAt: "2026-01-01T01:00:00Z", UpdatedAt: "2026-01-01T03:00:00Z",
			Origin: CaseOrigin{
				Label: "Demo alerts", Accessible: true,
				Signals: []Signal{{Key: "DEMO-1", FirstSeenAt: "2026-01-01T01:00:00Z"}},
			},
		},
		Origin:   Origin{ProfileID: "profile-demo", WorkspaceID: "workspace-demo"},
		Attempts: attempts,
	}
}

func graphNodeNamed(t *testing.T, graph Graph, name string) GraphNode {
	t.Helper()
	for _, node := range graph.Nodes {
		if node.Label == name || node.Kind == name {
			return node
		}
	}
	t.Fatalf("graph has no node %q: %#v", name, graph.Nodes)
	return GraphNode{}
}

func graphEdgeBetween(t *testing.T, graph Graph, from, to GraphNode) GraphEdge {
	t.Helper()
	for _, edge := range graph.Edges {
		if edge.From == from.ID && edge.To == to.ID {
			return edge
		}
	}
	t.Fatalf("graph has no edge from %q to %q: %#v", from.Label, to.Label, graph.Edges)
	return GraphEdge{}
}

// assertGraphCloses is property P6: the counts of each node and of the graph close.
func assertGraphCloses(t *testing.T, c *Case, snapshot *Snapshot) {
	t.Helper()
	total := 0
	for _, node := range c.Graph.Nodes {
		incoming := 0
		for _, edge := range c.Graph.Edges {
			if edge.Kind == "requests" && edge.To == node.ID {
				incoming += edge.Count
			}
		}
		fromOriginAttempts := 0
		for index := range snapshot.Attempts {
			a := &snapshot.Attempts[index]
			if (a.Kind == "check" || a.Kind == "pick") && slices.ContainsFunc(c.Steps, func(s Step) bool {
				return slices.Contains(node.StepIDs, s.ID) &&
					slices.ContainsFunc(s.Attempts, func(item Attempt) bool { return item.ID == a.ID })
			}) {
				fromOriginAttempts++
			}
		}
		want := incoming + node.SelfRequests + node.OperatorCalls + node.UnknownCallers + fromOriginAttempts
		if node.AttemptsTotal != want {
			t.Fatalf("node %q attempts_total = %d, want %d", node.Label, node.AttemptsTotal, want)
		}
		total += node.AttemptsTotal
	}
	if total != c.Counts.Attempts {
		t.Fatalf("graph attempts = %d, want %d", total, c.Counts.Attempts)
	}
}

func TestAssembleGraph(t *testing.T) {
	t.Parallel()
	t.Run("Should draw requests only between the one that asked and the one asked", func(t *testing.T) {
		t.Parallel()
		pick := graphAttempt("pick", "pick", "Triage", "s-triage", "", 1)
		pick.SignalKeys, pick.SignalEvidence = []string{"DEMO-1"}, "recorded"
		s := graphSnapshot(
			pick,
			graphAttempt("investigate", "delegated", "Investigator", "s-investigator", "pick", 2),
			graphAttempt("orchestrate", "delegated", "Orchestrator", "s-orchestrator", "pick", 3),
			graphAttempt("back", "delegated", "Triage", "s-second", "orchestrate", 4),
		)
		got := Assemble(&s)
		triage := graphNodeNamed(t, got.Graph, "Triage")
		investigator := graphNodeNamed(t, got.Graph, "Investigator")
		orchestrator := graphNodeNamed(t, got.Graph, "Orchestrator")
		origin := graphNodeNamed(t, got.Graph, "origin")
		if edges := len(got.Graph.Edges); edges != 4 {
			t.Fatalf("len(edges) = %d, want 4: %#v", edges, got.Graph.Edges)
		}
		if edge := graphEdgeBetween(t, got.Graph, origin, triage); edge.Kind != "signals" || edge.Count != 1 {
			t.Fatalf("signals edge = %#v", edge)
		}
		graphEdgeBetween(t, got.Graph, triage, investigator)
		graphEdgeBetween(t, got.Graph, triage, orchestrator)
		graphEdgeBetween(t, got.Graph, orchestrator, triage)
		if !slices.Equal(origin.PathPositions, []int{1}) {
			t.Fatalf("origin.PathPositions = %v, want [1]", origin.PathPositions)
		}
		assertGraphCloses(t, &got, &s)
	})
	t.Run("Should count on a signals line only the signals that an attempt names", func(t *testing.T) {
		t.Parallel()
		unnamed := graphAttempt("unnamed", "pick", "Triage", "s-triage", "", 1)
		check := graphAttempt("check", "check", "Watcher", "s-watcher", "", 2)
		check.SignalKeys, check.SignalEvidence = []string{"DEMO-1"}, "derived"
		s := graphSnapshot(unnamed, check)
		s.Summary.Origin.Signals = append(
			s.Summary.Origin.Signals, Signal{Key: "DEMO-2", FirstSeenAt: "2026-01-01T01:00:00Z"},
		)
		got := Assemble(&s)
		origin := graphNodeNamed(t, got.Graph, "origin")
		edge := graphEdgeBetween(t, got.Graph, origin, graphNodeNamed(t, got.Graph, "Triage"))
		if edge.Count != 0 || edge.Evidence != "recorded" {
			t.Fatalf("unnamed signals edge = %#v, want no count", edge)
		}
		edge = graphEdgeBetween(t, got.Graph, origin, graphNodeNamed(t, got.Graph, "Watcher"))
		if edge.Count != 1 || edge.Evidence != "derived" || edge.EvidenceCounts["derived"] != 1 {
			t.Fatalf("derived signals edge = %#v", edge)
		}
	})
	t.Run("Should count one agent asking itself as general and split its other roles", func(t *testing.T) {
		t.Parallel()
		general := graphAttempt("general", "delegated", "Triage", "s-general", "pick", 2)
		general.Role = "general"
		review := graphAttempt("review", "delegated", "Triage", "s-review", "pick", 3)
		review.Role = "review"
		research := graphAttempt("research", "delegated", "Triage", "s-research", "pick", 4)
		research.Role = "research"
		s := graphSnapshot(graphAttempt("pick", "pick", "Triage", "s-triage", "", 1), general, review, research)
		got := Assemble(&s)
		agents := 0
		self := 0
		for _, node := range got.Graph.Nodes {
			if node.Kind == "agent" {
				agents++
				self += node.SelfRequests
			}
		}
		if agents != 3 || self != 1 {
			t.Fatalf("agents = %d, self = %d, want 3 and 1", agents, self)
		}
		assertGraphCloses(t, &got, &s)
	})
	t.Run("Should keep loose ends, outside senders and results apart from the counts", func(t *testing.T) {
		t.Parallel()
		deleted := graphAttempt("implement", "delegated", "Implementer", "s-implementer", "pick", 2)
		deleted.Deleted = true
		unknown := graphAttempt("unknown", "delegated", "Reviewer", "s-reviewer", "", 3)
		resumed := graphAttempt("resumed", "prompted", "Implementer", "s-implementer", "implement", 4)
		resumed.SenderSessionID = "s-outside"
		resumed.Sender = &Sender{
			ProfileID: "profile-demo",
			Session:   &SessionRef{Accessible: true, AgentName: "Planner", WorkspaceID: "workspace-demo"},
		}
		operator := graphAttempt("operator", "prompted", "Reviewer", "s-reviewer", "unknown", 5)
		operator.Sender = &Sender{}
		s := graphSnapshot(
			graphAttempt("pick", "pick", "Triage", "s-triage", "", 1), deleted, unknown, resumed, operator,
		)
		s.Outcomes = []OutcomeRecord{
			{
				ID: "pr", Kind: "pull_request", Artifact: &Artifact{Ref: "#1", State: "open"}, StatedBy: "forge",
				AttemptID: "implement", At: "2026-01-01T02:00:00Z", Evidence: "recorded",
			},
			{
				ID: "stated", Kind: "no_action", StatedBy: "operator", At: "2026-01-01T02:30:00Z", Evidence: "recorded",
			},
		}
		got := Assemble(&s)
		implementer := graphNodeNamed(t, got.Graph, "Implementer")
		reviewer := graphNodeNamed(t, got.Graph, "Reviewer")
		planner := graphNodeNamed(t, got.Graph, "Planner")
		if planner.Kind != "outside" || planner.AttemptsTotal != 0 {
			t.Fatalf("planner = %#v, want an outside node with no attempts", planner)
		}
		graphEdgeBetween(t, got.Graph, planner, implementer)
		if reviewer.UnknownCallers != 1 || reviewer.OperatorCalls != 1 {
			t.Fatalf("reviewer = %#v, want one unknown caller and one operator request", reviewer)
		}
		results := 0
		for _, edge := range got.Graph.Edges {
			if edge.Kind == "result" {
				results++
			}
		}
		if results != 1 {
			t.Fatalf("result edges = %d, want 1", results)
		}
		outcomes := 0
		for _, node := range got.Graph.Nodes {
			if node.Kind == "outcome" {
				outcomes++
			}
		}
		if outcomes != 2 {
			t.Fatalf("outcome nodes = %d, want 2", outcomes)
		}
		assertGraphCloses(t, &got, &s)
	})
	t.Run("Should mark an edge derived when one of its requests is derived", func(t *testing.T) {
		t.Parallel()
		s := graphSnapshot(graphAttempt("pick", "pick", "Triage", "s-triage", "", 1))
		for i := range 10 {
			id := fmt.Sprintf("work-%d", i)
			s.Attempts = append(s.Attempts, graphAttempt(id, "delegated", "Investigator", id, "pick", i+2))
			evidence, rule := "recorded", ""
			if i == 9 {
				evidence, rule = "derived", "unique_signal_key"
			}
			s.Links = append(s.Links, Link{
				ID: "entry_" + id, From: "pick", To: id, Kind: "delegated", Evidence: evidence, Rule: rule,
			})
		}
		got := Assemble(&s)
		edge := graphEdgeBetween(
			t, got.Graph, graphNodeNamed(t, got.Graph, "Triage"), graphNodeNamed(t, got.Graph, "Investigator"),
		)
		if edge.Evidence != "derived" || edge.EvidenceCounts["recorded"] != 9 || edge.EvidenceCounts["derived"] != 1 {
			t.Fatalf("edge = %#v, want derived with 9 recorded and 1 derived", edge)
		}
		if !slices.Equal(edge.Rules, []string{"unique_signal_key"}) {
			t.Fatalf("edge.Rules = %v", edge.Rules)
		}
	})
	t.Run("Should count every attempt that waits for the operator on its node", func(t *testing.T) {
		t.Parallel()
		s := graphSnapshot(graphAttempt("pick", "pick", "Triage", "s-triage", "", 1))
		for i := range 59 {
			id := fmt.Sprintf("work-%02d", i)
			a := graphAttempt(id, "delegated", "Investigator", id, "pick", 2)
			if i == 44 || i == 57 {
				a.Status, a.WaitingOn, a.EndedAt = "waiting", "operator", ""
			}
			s.Attempts = append(s.Attempts, a)
		}
		got := Assemble(&s)
		node := graphNodeNamed(t, got.Graph, "Investigator")
		if node.WaitingOperator != 2 || node.AttemptsTotal != 59 {
			t.Fatalf("node = %#v, want 2 waiting of 59", node)
		}
		assertGraphCloses(t, &got, &s)
	})
	t.Run("Should keep the operator's words from a reader without the origin", func(t *testing.T) {
		t.Parallel()
		s := graphSnapshot(graphAttempt("pick", "pick", "Triage", "s-triage", "", 1))
		s.Origin.WorkspaceID = "workspace-private"
		s.Outcomes = []OutcomeRecord{{
			ID: "stated", Kind: "resolved", StatedBy: "operator", At: "2026-01-02T00:00:00Z",
			Evidence: "recorded", Strength: 3, Note: "private note",
		}}
		got, err := AssembleForAccess(&s, AccessFilter{
			ProfileID: "profile-demo", WorkspaceIDs: []string{"workspace-demo"},
		})
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		if got.State != "resolved" {
			t.Fatalf("state = %q, want resolved", got.State)
		}
		encoded, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(encoded), "private note") {
			t.Fatalf("the reader got the note of the operator: %s", encoded)
		}
		if s.Outcomes[0].Note != "private note" {
			t.Fatal("the redaction changed the source snapshot")
		}
	})
	t.Run("Should merge inaccessible work into one node that names nobody", func(t *testing.T) {
		t.Parallel()
		hidden := graphAttempt("hidden", "delegated", "Secret", "s-hidden", "pick", 2)
		hidden.WorkspaceID, hidden.Role = "workspace-private", "review"
		other := graphAttempt("other", "delegated", "Another", "s-other", "hidden", 3)
		other.WorkspaceID = "workspace-private"
		s := graphSnapshot(graphAttempt("pick", "pick", "Triage", "s-triage", "", 1), hidden, other)
		s.Links = []Link{
			{ID: "l-hidden", From: "pick", To: "hidden", Kind: "delegated", Evidence: "derived", Rule: "time_window"},
		}
		got, err := AssembleForAccess(&s, AccessFilter{
			ProfileID: "profile-demo", WorkspaceIDs: []string{"workspace-demo"},
		})
		if err != nil {
			t.Fatalf("unexpected error = %v, want nil", err)
		}
		node := graphNodeNamed(t, got.Graph, "no_access")
		if node.AttemptsTotal != 2 || node.AgentName != "" || node.Role != "" || node.Label != "" ||
			node.WorkspaceID != "" {
			t.Fatalf("node = %#v, want two attempts and no name", node)
		}
		for _, item := range got.Graph.Nodes {
			if item.Label == "Secret" || item.Label == "Another" {
				t.Fatalf("node names inaccessible work: %#v", item)
			}
		}
		for _, edge := range got.Graph.Edges {
			if edge.To == node.ID && edge.Kind == "requests" && edge.From != node.ID &&
				(edge.Evidence != "derived" || !slices.Equal(edge.Rules, []string{"time_window"})) {
				t.Fatalf("edge = %#v, want the evidence of the link that the reader loses", edge)
			}
		}
		assertGraphCloses(t, &got, &s)
	})
}
