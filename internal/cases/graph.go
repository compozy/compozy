package cases

import (
	"slices"
	"strings"
)

// Graph answers which agents worked on a case and who asked whom, over all its attempts.
type Graph struct {
	Nodes []GraphNode `json:"nodes"`
	Edges []GraphEdge `json:"edges"`
}

// GraphNode is one agent in one role in one project, the origin, a result, a sender outside the case,
// or all the work that the reader cannot access.
type GraphNode struct {
	ID              string         `json:"id"`
	Kind            string         `json:"kind"`
	Label           string         `json:"label,omitempty"`
	AgentName       string         `json:"agent_name,omitempty"`
	Role            string         `json:"role,omitempty"`
	WorkspaceID     string         `json:"workspace_id,omitempty"`
	StepIDs         []string       `json:"step_ids"`
	PathPositions   []int          `json:"path_positions"`
	AttemptsTotal   int            `json:"attempts_total"`
	StatusTotals    map[string]int `json:"status_totals"`
	WorstStatus     string         `json:"worst_status,omitempty"`
	SelfRequests    int            `json:"self_requests"`
	OperatorCalls   int            `json:"operator_requests"`
	UnknownCallers  int            `json:"unknown_callers"`
	WaitingOperator int            `json:"waiting_operator"`
	Outcome         *Outcome       `json:"outcome,omitempty"`
}

// GraphEdge goes from the one that asked to the one that was asked. A reply is not an edge.
type GraphEdge struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	From string `json:"from"`
	To   string `json:"to"`
	// Count is 0 on a signals edge when no record says how many signals the agent received.
	Count          int            `json:"count"`
	Evidence       string         `json:"evidence"`
	EvidenceCounts map[string]int `json:"evidence_counts"`
	Rules          []string       `json:"rules,omitempty"`
	OnMainPath     bool           `json:"on_main_path"`
	StepIDs        []string       `json:"step_ids"`
}

const (
	graphNodeNoAccess = "no_access"
	graphNodeOutside  = "outside"
	graphEdgeRequests = "requests"
	graphEdgeSignals  = "signals"
	graphEdgeResult   = "result"
)

type graphBuilder struct {
	c        *Case
	attempts []AttemptRecord
	byID     map[string]int
	// links is the entry link of each attempt, by attempt id.
	links map[string]Link
	nodes []*GraphNode
	byKey map[string]*GraphNode
	edges []*GraphEdge
	edge  map[string]*GraphEdge
	// entries are the attempts that brought a step of the main path into the case.
	entries map[string]bool
}

// assembleGraph runs after the steps and the main path are complete.
func assembleGraph(
	c *Case,
	attempts []AttemptRecord,
	byID map[string]int,
	links []Link,
	outcomes []OutcomeRecord,
) Graph {
	b := &graphBuilder{
		c: c, attempts: attempts, byID: byID,
		links: map[string]Link{}, byKey: map[string]*GraphNode{}, edge: map[string]*GraphEdge{},
		entries: map[string]bool{},
	}
	for _, link := range links {
		if link.Kind != kindReturned {
			b.links[link.To] = link
		}
	}
	for i := range c.Steps {
		if step := &c.Steps[i]; step.OnMainPath && len(step.Attempts) > 0 {
			b.entries[step.Attempts[0].ID] = true
		}
	}
	b.addOrigin()
	for i := range attempts {
		b.count(b.attemptNode(&attempts[i]), &attempts[i])
	}
	b.addSignalEdges()
	for i := range attempts {
		b.addRequest(&attempts[i])
	}
	b.addResults(outcomes)
	return b.graph()
}

func (b *graphBuilder) node(key string, value GraphNode) *GraphNode {
	if node, ok := b.byKey[key]; ok {
		return node
	}
	value.ID = stableID("node", b.c.ID+"\x00"+key)
	value.StepIDs, value.PathPositions = []string{}, []int{}
	value.StatusTotals = map[string]int{}
	b.byKey[key] = &value
	b.nodes = append(b.nodes, &value)
	return &value
}

func (b *graphBuilder) addOrigin() {
	node := b.node(actorOrigin, GraphNode{Kind: actorOrigin, Label: b.c.Origin.Label})
	for i := range b.c.Steps {
		if b.c.Steps[i].Kind == actorOrigin {
			node.StepIDs = append(node.StepIDs, b.c.Steps[i].ID)
		}
	}
}

// attemptNode names no agent, role or project for an attempt that the reader cannot access.
func (b *graphBuilder) attemptNode(a *AttemptRecord) *GraphNode {
	if a.Denied {
		return b.node(graphNodeNoAccess, GraphNode{Kind: graphNodeNoAccess})
	}
	return b.node(
		strings.Join([]string{actorAgent, a.AgentName, a.Role, a.WorkspaceID}, "\x00"),
		GraphNode{
			Kind: actorAgent, Label: a.AgentName, AgentName: a.AgentName, Role: a.Role, WorkspaceID: a.WorkspaceID,
		},
	)
}

func (b *graphBuilder) count(node *GraphNode, a *AttemptRecord) {
	node.AttemptsTotal++
	status := effectiveStatus(a.Attempt)
	node.StatusTotals[status]++
	if node.WorstStatus == "" || statusRank(status) < statusRank(node.WorstStatus) {
		node.WorstStatus = status
	}
	if a.WaitingOn == actorOperator {
		node.WaitingOperator++
	}
	node.StepIDs = appendMissing(node.StepIDs, a.StepID)
}

func appendMissing(values []string, value string) []string {
	if value == "" || slices.Contains(values, value) {
		return values
	}
	return append(values, value)
}

func fromOrigin(a *AttemptRecord) bool { return a.Kind == kindCheck || a.Kind == kindPick }

// addSignalEdges connects the origin to each agent that received its signals.
func (b *graphBuilder) addSignalEdges() {
	origin := b.byKey[actorOrigin]
	for i := range b.attempts {
		a := &b.attempts[i]
		if !fromOrigin(a) {
			continue
		}
		edge := b.connect(graphEdgeSignals, origin.ID, b.attemptNode(a).ID)
		edge.StepIDs = appendMissing(edge.StepIDs, a.StepID)
		edge.OnMainPath = edge.OnMainPath || b.entries[a.ID]
	}
	for _, edge := range b.edges {
		if edge.Kind == graphEdgeSignals {
			b.countSignals(edge)
		}
	}
}

// countSignals counts the signals that the attempts of the receiver name, each with its evidence.
// A signal is derived while no attempt records it. With no named signal, the number is not known.
func (b *graphBuilder) countSignals(edge *GraphEdge) {
	recorded := map[string]bool{}
	derived := false
	for i := range b.attempts {
		a := &b.attempts[i]
		if !fromOrigin(a) || b.attemptNode(a).ID != edge.To {
			continue
		}
		derived = derived || a.SignalEvidence == evidenceDerived
		for _, key := range a.SignalKeys {
			recorded[key] = recorded[key] || a.SignalEvidence != evidenceDerived
		}
	}
	counts := map[string]int{}
	for _, isRecorded := range recorded {
		if isRecorded {
			counts[evidenceRecorded]++
		} else {
			counts[evidenceDerived]++
		}
	}
	for _, evidence := range []string{evidenceRecorded, evidenceDerived} {
		if counts[evidence] > 0 {
			addEvidenceCount(edge, evidence, counts[evidence])
		}
	}
	if len(recorded) == 0 && derived {
		edge.Evidence = evidenceDerived
	}
}

// addRequest draws one request, or counts it on the node when it has no line.
func (b *graphBuilder) addRequest(a *AttemptRecord) {
	if fromOrigin(a) {
		return
	}
	target := b.attemptNode(a)
	if a.Sender != nil && a.SenderSessionID == "" {
		target.OperatorCalls++
		return
	}
	var from *GraphNode
	if caller, ok := b.caller(a); ok {
		from = b.attemptNode(caller)
	} else if a.Sender != nil {
		from = b.outsideNode(a.Sender)
	}
	switch from {
	case nil:
		target.UnknownCallers++
	case target:
		target.SelfRequests++
	default:
		b.addRequestEdge(from, target, a)
	}
}

// caller is the attempt that asked. A message names its sender session, which wins over the attempt that
// the ledger joined it to.
func (b *graphBuilder) caller(a *AttemptRecord) (*AttemptRecord, bool) {
	if a.Sender != nil {
		return nil, false
	}
	var caller *AttemptRecord
	if index, ok := b.byID[a.CallerAttemptID]; ok {
		caller = &b.attempts[index]
	}
	if a.Kind != kindPrompted || a.SenderSessionID == "" ||
		caller != nil && caller.SessionID == a.SenderSessionID {
		return caller, caller != nil
	}
	for i := range b.attempts {
		if b.attempts[i].SessionID == a.SenderSessionID && b.attempts[i].StartedAt <= a.StartedAt {
			caller = &b.attempts[i]
		}
	}
	return caller, caller != nil
}

// outsideNode is one agent outside the case. All senders that the reader cannot name share one node.
func (b *graphBuilder) outsideNode(sender *Sender) *GraphNode {
	value := GraphNode{Kind: graphNodeOutside}
	if session := sender.Session; session != nil && session.Accessible {
		value.AgentName = session.AgentName
		value.Label = session.AgentName
		if value.Label == "" {
			value.Label = sender.Title
		}
		value.WorkspaceID = session.WorkspaceID
	}
	return b.node(strings.Join([]string{graphNodeOutside, value.Label, value.WorkspaceID}, "\x00"), value)
}

func (b *graphBuilder) addRequestEdge(from, to *GraphNode, a *AttemptRecord) {
	edge := b.connect(graphEdgeRequests, from.ID, to.ID)
	entry, ok := b.links[a.ID]
	if !ok {
		entry = Link{Evidence: a.HiddenEvidence, Rule: a.HiddenRule}
	}
	evidence := evidenceRecorded
	if entry.Evidence == evidenceDerived {
		evidence = evidenceDerived
	}
	edge.Rules = appendMissing(edge.Rules, entry.Rule)
	addEvidenceCount(edge, evidence, 1)
	edge.StepIDs = appendMissing(edge.StepIDs, a.StepID)
	edge.OnMainPath = edge.OnMainPath || b.entries[a.ID]
}

func (b *graphBuilder) connect(kind, from, to string) *GraphEdge {
	key := kind + "\x00" + from + "\x00" + to
	if edge, ok := b.edge[key]; ok {
		return edge
	}
	edge := &GraphEdge{
		ID: stableID("edge", key), Kind: kind, From: from, To: to,
		Evidence: evidenceRecorded, EvidenceCounts: map[string]int{}, StepIDs: []string{},
	}
	b.edge[key] = edge
	b.edges = append(b.edges, edge)
	return edge
}

// addEvidenceCount keeps an edge recorded only while each of its requests is recorded.
func addEvidenceCount(edge *GraphEdge, evidence string, count int) {
	edge.Count += count
	edge.EvidenceCounts[evidence] += count
	if evidence == evidenceDerived {
		edge.Evidence = evidenceDerived
	}
}

// addResults adds each result that stands. The first one is the result of the case and ends its path.
func (b *graphBuilder) addResults(outcomes []OutcomeRecord) {
	for i := range outcomes {
		o := &outcomes[i]
		value := o.Outcome
		node := b.node(
			kindOutcome+"\x00"+o.ID,
			GraphNode{Kind: kindOutcome, Label: o.Label, Outcome: &value},
		)
		if i == 0 {
			for j := range b.c.Steps {
				if b.c.Steps[j].Kind == kindOutcome {
					node.StepIDs = append(node.StepIDs, b.c.Steps[j].ID)
				}
			}
		}
		index, ok := b.byID[o.AttemptID]
		if !ok {
			continue
		}
		producer := &b.attempts[index]
		edge := b.connect(graphEdgeResult, b.attemptNode(producer).ID, node.ID)
		addEvidenceCount(edge, evidenceOfResult(o.Evidence), 1)
		edge.StepIDs = appendMissing(edge.StepIDs, producer.StepID)
		edge.OnMainPath = edge.OnMainPath || i == 0
	}
}

func evidenceOfResult(evidence string) string {
	if evidence == evidenceRecorded {
		return evidenceRecorded
	}
	return evidenceDerived
}

// graph numbers the nodes of the main path in reading order and returns the result.
func (b *graphBuilder) graph() Graph {
	result := Graph{Nodes: make([]GraphNode, 0, len(b.nodes)), Edges: make([]GraphEdge, 0, len(b.edges))}
	for _, node := range b.nodes {
		for position, stepID := range b.c.MainPath {
			if slices.Contains(node.StepIDs, stepID) {
				node.PathPositions = append(node.PathPositions, position+1)
			}
		}
		result.Nodes = append(result.Nodes, *node)
	}
	for _, edge := range b.edges {
		slices.Sort(edge.Rules)
		result.Edges = append(result.Edges, *edge)
	}
	return result
}
